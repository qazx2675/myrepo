package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	ole "github.com/go-ole/go-ole"
)

// 직접 읽지 못하는 인시던트 목록을 설치된 엑셀로 연다. 기준표와 과거 업무량을 읽는 방법과 같다(withExcel, withSource).
// 회사 보안(DRM) 파일은 이 프로그램에는 암호로 보이고, 권한이 있는 사용자의 엑셀에서만 내용이 보인다.
// 보안을 푸는 코드는 없다. 엑셀이 열지 못하면 읽지 않는다.

const (
	incTempPrefix = "worklog_inc_"
	incMaxCols    = 30 // 줄이 비었는지 볼 때 읽는 열 수
)

// incidentExts 는 고를 수 있는 목록 파일의 확장자다.
var incidentExts = []string{".xlsx", ".csv", ".xls", ".xlsm", ".xlsb"}

// needsExcel 은 직접 읽지 못한 까닭이 엑셀로 열면 풀릴 수 있는 것인지 본다.
func needsExcel(name string, b []byte, err error) bool {
	switch {
	case len(b) == 0, errors.Is(err, errXLSXTooBig):
		return false
	case errors.Is(err, errNoIncident): // 이름은 엑셀인데 내용은 글로 읽힌 파일만 다시 본다
		return !isZip(b) && !strings.EqualFold(filepath.Ext(name), ".csv")
	}
	return true
}

// incidentExt 는 엑셀에 줄 사본의 확장자다. 내용과 확장자가 다르면 엑셀이 열지 않으므로 아는 형식은 내용에 맞춘다.
func incidentExt(name string, b []byte, err error) string {
	switch {
	case errors.Is(err, errXLSB):
		return ".xlsb"
	case errors.Is(err, errXLS), errors.Is(err, errMarkup):
		return ".xls"
	case errors.Is(err, errXLSXLocked):
		return ".xlsx"
	}
	if ext := strings.ToLower(filepath.Ext(name)); slices.Contains(incidentExts, ext) {
		return ext
	}
	return ".xlsx"
}

// withIncidentCopy 는 받은 바이트를 임시 파일로 두고 fn 을 부른 뒤, 성공하든 실패하든 지운다.
func withIncidentCopy(ext string, b []byte, fn func(path string) error) error {
	cleanIncidentTemp(time.Now())
	dir, err := os.MkdirTemp("", incTempPrefix)
	if err != nil {
		return errors.New("임시 파일을 만들지 못했습니다. 디스크 공간을 확인하세요")
	}
	defer func() {
		// 엑셀이나 보안 프로그램이 잠시 더 쥐고 있을 수 있다. 끝내 못 지운 것은 다음에 지운다.
		for i := 0; i < 25 && os.RemoveAll(dir) != nil; i++ {
			time.Sleep(200 * time.Millisecond)
		}
	}()
	path := filepath.Join(dir, "incident"+ext) // 파일 이름에 업무 내용을 남기지 않는다
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return errors.New("임시 파일을 만들지 못했습니다. 디스크 공간을 확인하세요")
	}
	return fn(path)
}

// cleanIncidentTemp 는 비정상 종료로 남은 임시 폴더를 지운다. 다른 창이 쓰는 중일 수 있어 한 시간이 지난 것만 지운다.
func cleanIncidentTemp(now time.Time) {
	left, _ := filepath.Glob(filepath.Join(os.TempDir(), incTempPrefix+"*"))
	for _, p := range left {
		if st, err := os.Stat(p); err == nil && st.IsDir() && now.Sub(st.ModTime()) > time.Hour {
			os.RemoveAll(p)
		}
	}
}

// garbled 는 보안이 풀리지 않은 내용을 글로 읽은 것인지 본다.
func garbled(items []CSVItem) bool {
	return slices.ContainsFunc(items, func(it CSVItem) bool {
		return strings.ContainsFunc(it.No+it.User+it.Dept, unicode.IsControl) || strings.ContainsRune(it.No+it.User+it.Dept+it.Detail, unicode.ReplacementChar)
	})
}

var reFolder = regexp.MustCompile(`(?i)(?:[a-z]:|\\)\\[^'"\r\n]*\\`)

// excelReason 은 엑셀이 준 설명과 오류 번호다. 설명에 든 폴더 경로는 뺀다.
func excelReason(err error) string {
	code := strings.TrimSpace(comCode(err))
	var oe *ole.OleError
	if !errors.As(err, &oe) {
		return code
	}
	desc := oneLine(reFolder.ReplaceAllString(oe.Description(), ""))
	if desc == "" || desc == "<nil>" {
		return code
	}
	if rs := []rune(desc); len(rs) > 300 {
		desc = string(rs[:300]) + "…"
	}
	return "엑셀이 준 이유: " + desc + " " + code
}

// addGrid 는 A열부터 읽은 줄들을 더한다.
func (sh *incSheet) addGrid(grid [][]string) {
	for _, line := range grid {
		switch {
		case strings.TrimSpace(cellAt(line, csvColNo)) != "":
			sh.rows = append(sh.rows, incRow{cellAt(line, csvColNo), cellAt(line, csvColUser), cellAt(line, csvColDetail)})
		case strings.TrimSpace(strings.Join(line, "")) != "":
			sh.skipped++
		}
	}
}

// ReadIncidentExcel 은 엑셀로 파일을 읽기 전용으로 열어 인시던트 목록을 읽는다. 결과는 ReadIncidentFile 과 같다.
func ReadIncidentExcel(path string) (items []CSVItem, skipped int, sheet string, err error) {
	var read []incSheet
	err = withExcel(func(_, books *ole.IDispatch) error {
		return withSource(books, path, func(wb *ole.IDispatch) error {
			return with(wb, "Worksheets", func(sheets *ole.IDispatch) error {
				for i, n := 1, int(getNum(sheets, "Count")); i <= n; i++ {
					err := with(sheets, "Item", func(ws *ole.IDispatch) error {
						if getNum(ws, "Visible") != xlSheetVisible {
							return nil
						}
						sh := incSheet{name: getStr(ws, "Name")}
						if err := readIncidentCells(ws, &sh); err != nil {
							return err
						}
						read = append(read, sh)
						return nil
					}, i)
					if err != nil {
						return err
					}
				}
				return nil
			})
		})
	})
	var open *openError
	var oe *ole.OleError
	switch {
	case errors.As(err, &open):
		return nil, 0, "", fmt.Errorf("엑셀이 파일을 열지 못했습니다. %s", excelReason(open.cause))
	case errors.As(err, &oe):
		return nil, 0, "", fmt.Errorf("엑셀로 열었지만 내용을 읽지 못했습니다. %s", excelReason(err))
	case err != nil:
		return nil, 0, "", err
	}
	return pickIncidentSheet(read)
}

// readIncidentCells 는 3번째 줄부터 끝까지 나누어 읽는다.
func readIncidentCells(ws *ole.IDispatch, sh *incSheet) error {
	rows, cols, err := usedEnd(ws)
	if err != nil {
		return err
	}
	cols = max(csvColDetail+1, min(cols, incMaxCols))
	for r := csvFirstRow + 1; r <= rows; r += readChunk {
		grid, err := readBlock(ws, "Value2", addr(r, 1, min(r+readChunk-1, rows), cols))
		if err != nil {
			return err
		}
		sh.addGrid(grid)
	}
	return nil
}
