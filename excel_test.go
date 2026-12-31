//go:build excel

package main

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

// ---------- 엑셀 프로세스 확인 ----------

var csvPid = regexp.MustCompile(`(?i)"EXCEL\.EXE","(\d+)"`)

func excelPids() map[string]bool {
	out, _ := exec.Command("tasklist", "/FI", "IMAGENAME eq EXCEL.EXE", "/FO", "CSV", "/NH").Output()
	pids := map[string]bool{}
	for _, m := range csvPid.FindAllStringSubmatch(string(out), -1) {
		pids[m[1]] = true
	}
	return pids
}

// waitNoNewExcel 은 before 에 없던 엑셀이 끝나기를 기다리고, 남은 것을 돌려준다.
func waitNoNewExcel(before map[string]bool) (left []string) {
	for i := 0; i < 60; i++ {
		left = nil
		for p := range excelPids() {
			if !before[p] {
				left = append(left, p)
			}
		}
		if len(left) == 0 {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return left
}

func TestMain(m *testing.M) {
	before := excelPids()
	code := m.Run()
	left := waitNoNewExcel(before)
	fmt.Printf("EXCEL.EXE 시작 전 %d개, 남은 새 프로세스 %v\n", len(before), left)
	if len(left) > 0 {
		code = 1
	}
	os.Exit(code)
}

// ---------- 도우미 ----------

func set(t *testing.T, ws *ole.IDispatch, a string, v any) {
	t.Helper()
	if err := rangePut(ws, a, "Value2", v); err != nil {
		t.Fatalf("%s: %v", a, err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func rangeStr(ws *ole.IDispatch, a, prop string) (s string) {
	with(ws, "Range", func(r *ole.IDispatch) error { s = getStr(r, prop); return nil }, a)
	return
}

func rangeNum(ws *ole.IDispatch, a, prop string) (n float64) {
	with(ws, "Range", func(r *ole.IDispatch) error { n = getNum(r, prop); return nil }, a)
	return
}

func rangeBool(ws *ole.IDispatch, a, prop string) (b bool) {
	with(ws, "Range", func(r *ole.IDispatch) error { b = getBool(r, prop); return nil }, a)
	return
}

func fill(ws *ole.IDispatch, a string) (n int) {
	with(ws, "Range", func(r *ole.IDispatch) error {
		return with(r, "Interior", func(in *ole.IDispatch) error { n = int(getNum(in, "Color")); return nil })
	}, a)
	return
}

func setFill(ws *ole.IDispatch, a string, color int) error {
	return with(ws, "Range", func(r *ole.IDispatch) error {
		return with(r, "Interior", func(in *ole.IDispatch) error { return put(in, "Color", color) })
	}, a)
}

// makeBook 은 새 통합 문서를 만들어 저장한다. ws 는 첫 시트다.
func makeBook(t *testing.T, name string, format int, fn func(wb, ws *ole.IDispatch)) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	must(t, withExcel(func(_, books *ole.IDispatch) error {
		wb, err := getDisp(books, "Add", xlWBATWorksheet)
		if err != nil {
			return err
		}
		defer wb.Release()
		defer call(wb, "Close", false)
		if err := with(wb, "ActiveSheet", func(ws *ole.IDispatch) error { fn(wb, ws); return nil }); err != nil {
			return err
		}
		return call(wb, "SaveAs", path, format)
	}))
	return path
}

// addSheet 는 맨 앞에 시트를 더한다.
func addSheet(t *testing.T, wb *ole.IDispatch, name string, fn func(ws *ole.IDispatch)) {
	t.Helper()
	must(t, with(wb, "Worksheets", func(s *ole.IDispatch) error {
		ws, err := getDisp(s, "Add")
		if err != nil {
			return err
		}
		defer ws.Release()
		if err := put(ws, "Name", name); err != nil {
			return err
		}
		fn(ws)
		return nil
	}))
}

func inspect(t *testing.T, path string, fn func(wb, ws *ole.IDispatch)) {
	t.Helper()
	must(t, withExcel(func(_, books *ole.IDispatch) error {
		return withSource(books, path, func(wb *ole.IDispatch) error {
			return with(wb, "ActiveSheet", func(ws *ole.IDispatch) error { fn(wb, ws); return nil })
		})
	}))
}

func sum(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	must(t, err)
	return sha256.Sum256(b)
}

// partsText 는 xlsx 안의 파일 이름과 전체 글을 돌려준다.
func partsText(t *testing.T, path string) (names, text string) {
	t.Helper()
	z, err := zip.OpenReader(path)
	must(t, err)
	defer z.Close()
	for _, f := range z.File {
		r, err := f.Open()
		must(t, err)
		b, err := io.ReadAll(r)
		r.Close()
		must(t, err)
		names += f.Name + "\n"
		text += string(b)
	}
	return
}

// pastBook 은 제목 위에 병합된 줄과 합계가 있는 과거 업무량이다. 제목은 4행, 자료는 5행부터.
func pastBook(t *testing.T, name string, format, dataRows int, extra func(wb, ws *ole.IDispatch)) string {
	return makeBook(t, name, format, func(wb, ws *ole.IDispatch) {
		must(t, put(ws, "Name", "업무량"))
		set(t, ws, "A1", "2026년 팀 업무량")
		must(t, rangeCall(ws, "A1:I1", "Merge"))
		set(t, ws, "A2", "건수")
		for i, h := range histColumns {
			set(t, ws, addr(4, i+1, 4, i+1), strings.Replace(h, "(", "\n(", 1))
			must(t, rangePut(ws, addr(4, i+1, 4, i+1), "ColumnWidth", 10+i))
		}
		must(t, setFill(ws, "A4:I4", 0x00CC99))
		if dataRows > 0 {
			end := 4 + dataRows
			rng := func(col string) string { return fmt.Sprintf("%s5:%s%d", col, col, end) }
			set(t, ws, rng("A"), 46000)
			must(t, rangePut(ws, rng("A"), "NumberFormat", "m/d/yyyy"))
			set(t, ws, rng("B"), "x86")
			set(t, ws, rng("C"), "인시던트관리")
			set(t, ws, rng("D"), "과거세부")
			set(t, ws, rng("E"), "과거작업")
			must(t, rangePut(ws, rng("F"), "Formula", "=ROW()/24"))
			must(t, rangePut(ws, rng("F"), "NumberFormat", "h:mm"))
			set(t, ws, rng("G"), "과거사람")
			set(t, ws, rng("H"), "과거부서")
			must(t, rangePut(ws, rng("I"), "Formula", `="REQ-"&(ROW()+1000)`))
			must(t, rangePut(ws, "E5", "HorizontalAlignment", -4108))
			must(t, rangePut(ws, "B2", "Formula", fmt.Sprintf("=COUNTA(%s)", rng("D"))))
		}
		if extra != nil {
			extra(wb, ws)
		}
	})
}

var fixedNow = time.Date(2026, 12, 22, 9, 8, 7, 0, time.Local)

var sampleRows = []OutRow{
	{Date: "2026-12-18", Gubun: "서비스 요청관리", Detail: "OS 재설치", Work: "web01 등 12대 OO인프라 OS재설치 (Rocky 8.10)", User: "홍길동", Dept: "개발1팀", No: "REQ-1001"},
	{Date: "", Gubun: "", Detail: "", Work: "", User: "", Dept: "", No: "REQ-1002"},
	{Date: "2026-12-20", Gubun: "인시던트관리", Detail: "장애 점검", Work: "=1+1", User: "+82", Dept: "1-2", No: "00123456789012345678", Unsure: true},
	{Date: "2026-02-31", Gubun: "인시던트관리", Detail: "장애 점검", Work: "@SUM(A1)", User: "-3", Dept: "'따옴표", No: "2026-12-18"},
}

// checkSample 은 sampleRows 가 first 행부터 맞게 쓰였는지 본다.
func checkSample(t *testing.T, wb, ws *ole.IDispatch, first int) {
	t.Helper()
	want := [][]string{
		{"46374", "OO", "서비스 요청관리", "OS 재설치", sampleRows[0].Work, "", "홍길동", "개발1팀", "REQ-1001"},
		{needCheck, "OO", needCheck, needCheck, needCheck, "", needCheck, needCheck, "REQ-1002"},
		{"46376", "OO", "인시던트관리", "장애 점검", "=1+1", "", "+82", "1-2", "00123456789012345678"},
		{needCheck, "OO", "인시던트관리", "장애 점검", "@SUM(A1)", "", "-3", "'따옴표", "2026-12-18"},
	}
	got, err := readBlock(ws, "Value2", addr(first, 1, first+3, 9))
	must(t, err)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	yellowCells := []string{"010011000", "111111110", "011111000", "110001000"}
	for r, line := range yellowCells {
		for c, y := range line {
			a := addr(first+r, c+1, first+r, c+1)
			if isY := fill(ws, a) == yellow; isY != (y == '1') {
				t.Errorf("%s 노란색 %v", a, isY)
			}
			if rangeBool(ws, a, "HasFormula") {
				t.Errorf("%s 가 수식임", a)
			}
		}
	}
	if rows := tableEnd(t, ws); rows != first+3 {
		t.Errorf("끝 행 %d, want %d", rows, first+3)
	}
	with(wb, "Sheets", func(s *ole.IDispatch) error {
		if n := getNum(s, "Count"); n != 1 {
			t.Errorf("시트 %v개", n)
		}
		return nil
	})
}

// tableEnd 는 표(A~I열)에 값이 있는 끝 행이다. 오른쪽 날짜별 통계는 표보다 아래까지 이어지므로 시트의 끝 행을 쓰지 않는다.
func tableEnd(t *testing.T, ws *ole.IDispatch) (end int) {
	t.Helper()
	rows, _, err := usedEnd(ws)
	must(t, err)
	grid, err := readBlock(ws, "Value2", addr(1, 1, rows, 9))
	must(t, err)
	for r, line := range grid {
		if strings.Join(line, "") != "" {
			end = r + 1
		}
	}
	return end
}

// checkNoLeak 은 결과 파일에 외부 연결과 과거 내용이 없는지 zip 안까지 본다.
func checkNoLeak(t *testing.T, path string, banned ...string) {
	t.Helper()
	names, text := partsText(t, path)
	for _, s := range []string{"externalLink", "vbaProject", "connections"} {
		if strings.Contains(names, s) {
			t.Errorf("결과에 %s 가 있음:\n%s", s, names)
		}
	}
	if strings.Contains(text, "<definedName") {
		t.Error("결과에 정의된 이름이 있음: " + text[strings.Index(text, "<definedName"):][:400])
	}
	for _, s := range append(banned, "과거작업", "과거사람") {
		if strings.Contains(text, s) {
			t.Errorf("결과에 %q 가 남음: …%s…", s, text[max(0, strings.Index(text, s)-200):][:400])
		}
	}
}

// ---------- 읽기 ----------

func TestExcelReadReference(t *testing.T) {
	path := makeBook(t, "기준표.xlsx", xlOpenXMLWorkbook, func(wb, ws *ole.IDispatch) {
		for i, line := range [][]string{
			{"구분", "세부 내용", "작업내용"},
			{"인시던트관리", "하드웨어 교체", "OO 교체"},
			{"", "장애 점검", "OO 점검"},
			{"", "", ""},
			{"서비스 요청관리", "OS 재설치", "OO 재설치"},
			{"", "OS 재설치", "OO 재설치"},
			{"", "계정 생성", "OO 계정"},
		} {
			for j, v := range line {
				if v != "" {
					set(t, ws, addr(i+1, j+1, i+1, j+1), v)
				}
			}
		}
		must(t, rangeCall(ws, "A2:A3", "Merge"))
		addSheet(t, wb, "안내", func(ws *ole.IDispatch) { set(t, ws, "A1", "이 파일은 기준표입니다") })
	})
	before := sum(t, path)
	got, err := readRefRows(path)
	must(t, err)
	want := []RefRow{
		{"인시던트관리", "하드웨어 교체", "OO 교체", "", false},
		{"인시던트관리", "장애 점검", "OO 점검", "", false},
		{"서비스 요청관리", "OS 재설치", "OO 재설치", "", false},
		{"서비스 요청관리", "계정 생성", "OO 계정", "", false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if before != sum(t, path) {
		t.Error("원본이 바뀜")
	}
}

// 제목 이름이 달라도 열 위치로 읽고, 앞에 있는 안내 시트에 끌려가지 않는다.
func TestExcelReadReferenceRenamed(t *testing.T) {
	fillRef := func(ws *ole.IDispatch, lines [][]string) {
		for i, line := range lines {
			for j, v := range line {
				set(t, ws, addr(i+1, j+1, i+1, j+1), v)
			}
		}
	}
	path := makeBook(t, "다른제목.xlsx", xlOpenXMLWorkbook, func(wb, ws *ole.IDispatch) {
		fillRef(ws, [][]string{
			{"기준표 2026", "", ""},
			{"분류", "상세", "작업"},
			{"인시던트관리", "하드웨어 교체", "OO 교체"},
			{"분류", "상세", "작업"},
			{"서비스 요청관리", "OS 재설치", "OO 등 OO대 재설치"},
		})
		addSheet(t, wb, "안내", func(ws *ole.IDispatch) { // 3칸이 모두 찬 안내 시트는 칸(OO)이 없어 기준표로 뽑히지 않는다
			fillRef(ws, [][]string{{"항목", "설명", "비고"}, {"사용법", "아래 시트를 보세요", "문의는 팀장"}})
		})
	})
	got, err := readRefRows(path)
	must(t, err)
	want := []RefRow{{"인시던트관리", "하드웨어 교체", "OO 교체", "", false}, {"서비스 요청관리", "OS 재설치", "OO 등 OO대 재설치", "", false}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	// 어느 시트에도 칸이 없으면 기준표 행이 나온 첫 시트를 쓴다.
	plain := makeBook(t, "칸없음.xlsx", xlOpenXMLWorkbook, func(wb, ws *ole.IDispatch) {
		fillRef(ws, [][]string{{"a", "b", "c"}, {"인시던트관리", "장애 점검", "점검"}})
		addSheet(t, wb, "빈시트", func(*ole.IDispatch) {})
	})
	got, err = readRefRows(plain)
	must(t, err)
	if want := []RefRow{{"인시던트관리", "장애 점검", "점검", "", false}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestExcelReadErrors(t *testing.T) {
	one := makeBook(t, "한칸.xlsx", xlOpenXMLWorkbook, func(_, ws *ole.IDispatch) { set(t, ws, "A1", "x") })
	_, err := readRefRows(one)
	if err == nil || !strings.Contains(err.Error(), "한칸.xlsx") || !strings.Contains(err.Error(), "기준표를 찾지 못했습니다") {
		t.Error(err)
	}
	part := makeBook(t, "일부.xlsx", xlOpenXMLWorkbook, func(_, ws *ole.IDispatch) {
		for i, h := range histColumns[:6] { // 6칸뿐이면 제목 줄이 아니다
			set(t, ws, addr(3, i+1, 3, i+1), h)
		}
	})
	if _, err = ReadHistory(part); err == nil || !strings.Contains(err.Error(), "일부.xlsx") || !strings.Contains(err.Error(), "업무량 표를 찾지 못했습니다") {
		t.Error(err)
	}
	if _, err = plainWrite(part, t.TempDir(), sampleRows, fixedNow); err == nil || !strings.Contains(err.Error(), "업무량 표를 찾지 못했습니다") {
		t.Error(err)
	}
	// 암호 파일은 숨은 암호 창에서 멈추지 않고 오류가 나야 한다.
	locked := filepath.Join(t.TempDir(), "암호.xlsx")
	must(t, withExcel(func(_, books *ole.IDispatch) error {
		wb, err := getDisp(books, "Add")
		if err != nil {
			return err
		}
		defer wb.Release()
		defer call(wb, "Close", false)
		return call(wb, "SaveAs", locked, xlOpenXMLWorkbook, "synthetic")
	}))
	if _, err = ReadHistory(locked); err == nil || !strings.Contains(err.Error(), "암호.xlsx") || strings.Contains(err.Error(), `Temp`) {
		t.Error(err)
	}
	bad := filepath.Join(t.TempDir(), "깨짐.xlsx")
	must(t, os.WriteFile(bad, []byte("PK\x03\x04 not a workbook"), 0o644))
	if _, err = ReadHistory(bad); err == nil || !strings.Contains(err.Error(), "깨짐.xlsx") {
		t.Error(err)
	}
}

// 제목 이름이 달라도 A~I 위치로 읽는다. 통계 시트와 안내 시트는 읽지 않는다.
func TestExcelReadHistoryOrderAndSheets(t *testing.T) {
	renamed := []string{"일자", "인프라", "분류", "상세", "작업", "시간", "요청", "팀", "번호"}
	path := makeBook(t, "과거.xlsx", xlOpenXMLWorkbook, func(wb, ws *ole.IDispatch) {
		fillSheet := func(ws *ole.IDispatch, top int, no, minutes any) {
			for i, h := range renamed {
				set(t, ws, addr(top, i+1, top, i+1), h)
			}
			must(t, rangeCall(ws, addr(top, 1, top+1, 1), "Merge")) // 세로로 병합된 제목
			set(t, ws, addr(top+2, 1, top+2, 1), 46000)
			for i, v := range []any{"구분1", "세부1", "작업1"} {
				set(t, ws, addr(top+2, i+3, top+2, i+3), v)
			}
			for i, v := range []any{minutes, "홍길동", "개발1팀", no} {
				set(t, ws, addr(top+2, i+6, top+2, i+6), v)
			}
			set(t, ws, addr(top+2, 2, top+2, 2), "x86")
		}
		fillSheet(ws, 18, 1001, 30)
		addSheet(t, wb, "12월", func(ws *ole.IDispatch) {
			fillSheet(ws, 2, "REQ-7", "45분")
			for i, h := range renamed { // 중간에 반복된 제목은 읽지 않는다
				set(t, ws, addr(5, i+1, 5, i+1), h)
			}
		})
		addSheet(t, wb, "통계", func(ws *ole.IDispatch) {
			for i, h := range []string{"구분", "1월", "2월", "3월", "4월", "5월", "6월", "7월", "8월"} {
				set(t, ws, addr(1, i+1, 1, i+1), h)
				set(t, ws, addr(2, i+1, 2, i+1), map[bool]any{true: "서버", false: i}[i == 0])
			}
		})
		addSheet(t, wb, "안내", func(ws *ole.IDispatch) { set(t, ws, "A1", "이 파일은 업무량입니다") })
	})
	got, err := ReadHistory(path)
	must(t, err)
	want := []HistRow{
		{Gubun: "구분1", Detail: "세부1", Work: "작업1", No: "REQ-7", Infra: "x86", Minutes: 45, User: "홍길동", Dept: "개발1팀"},
		{Gubun: "구분1", Detail: "세부1", Work: "작업1", No: "1001", Infra: "x86", Minutes: 30, User: "홍길동", Dept: "개발1팀"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestExcelReadHistory5000(t *testing.T) {
	path := pastBook(t, "큰파일.xlsx", xlOpenXMLWorkbook, 5000, nil)
	before := sum(t, path)
	start := time.Now()
	got, err := ReadHistory(path)
	took := time.Since(start)
	must(t, err)
	t.Logf("5,000행 읽기 %v", took)
	if len(got) != 5000 || got[0].No != "REQ-1005" || got[4999] != (HistRow{Gubun: "인시던트관리", Detail: "과거세부", Work: "과거작업", No: "REQ-6004", Infra: "x86", User: "과거사람", Dept: "과거부서"}) {
		t.Fatalf("%d행, %v, %v", len(got), got[0], got[len(got)-1])
	}
	if took > 10*time.Second {
		t.Errorf("너무 느림 %v", took)
	}
	if before != sum(t, path) {
		t.Error("원본이 바뀜")
	}
}

// 사용자가 자기 엑셀에서 열어 둔 파일도 읽고, 그 엑셀은 건드리지 않는다.
func TestExcelReadWhileOpen(t *testing.T) {
	path := pastBook(t, "열린파일.xlsx", xlOpenXMLWorkbook, 3, nil)
	ready, done, ended := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	excelMuFree := func(fn func()) { excelMu.Unlock(); defer excelMu.Lock(); fn() }
	go func() {
		ended <- withExcel(func(_, books *ole.IDispatch) error { // 사용자의 엑셀 역할
			wb, err := getDisp(books, "Open", path)
			if err != nil {
				close(ready)
				return err
			}
			defer wb.Release()
			defer call(wb, "Close", false)
			excelMuFree(func() { close(ready); <-done })
			if _, err := oleutil.GetProperty(wb, "FullName"); err != nil {
				return fmt.Errorf("사용자의 파일을 쓸 수 없음%s", comCode(err))
			}
			return nil
		})
	}()
	<-ready
	got, err := ReadHistory(path)
	_, err2 := plainWrite(path, t.TempDir(), sampleRows, fixedNow)
	close(done)
	must(t, <-ended)
	must(t, err)
	must(t, err2)
	if len(got) != 3 {
		t.Fatalf("%d행", len(got))
	}
}

func TestExcelQuitsAfterErrorAndPanic(t *testing.T) {
	before := excelPids()
	path := pastBook(t, "패닉.xlsx", xlOpenXMLWorkbook, 1, nil)
	err := withExcel(func(_, books *ole.IDispatch) error {
		return withSource(books, path, func(*ole.IDispatch) error { panic("시험") })
	})
	if err == nil || !strings.Contains(err.Error(), "내부 오류") || strings.Contains(err.Error(), "시험") {
		t.Error(err)
	}
	if left := waitNoNewExcel(before); left != nil {
		t.Errorf("남은 엑셀 %v", left)
	}
}

// ---------- 쓰기 ----------

func TestExcelWriteResult(t *testing.T) {
	for _, dataRows := range []int{1, 2, 4, 30} {
		t.Run(fmt.Sprint(dataRows), func(t *testing.T) {
			hist := pastBook(t, "과거.xlsx", xlOpenXMLWorkbook, dataRows, nil)
			before, dir := sum(t, hist), t.TempDir()
			out, err := plainWrite(hist, dir, sampleRows, fixedNow)
			must(t, err)
			if filepath.Base(out) != "업무량_20261222_090807.xlsx" || filepath.Dir(out) != dir {
				t.Error(out)
			}
			if before != sum(t, hist) {
				t.Error("원본이 바뀜")
			}
			inspect(t, out, func(wb, ws *ole.IDispatch) {
				checkSample(t, wb, ws, 5)
				for i, h := range histColumns {
					a := addr(4, i+1, 4, i+1)
					if got := rangeStr(ws, a, "Value2"); normHeader(got) != h {
						t.Errorf("제목 %q", got)
					}
					if w := rangeNum(ws, a, "ColumnWidth"); w != float64(10+i) {
						t.Errorf("%s 너비 %v", a, w)
					}
					if fill(ws, a) != 0x00CC99 {
						t.Errorf("%s 제목 색", a)
					}
				}
				if rangeStr(ws, "A1", "Value2") != "2026년 팀 업무량" || !rangeBool(ws, "A1", "MergeCells") {
					t.Error("제목 위 줄이 바뀜")
				}
				for r := 5; r <= 8; r++ {
					if f := rangeStr(ws, fmt.Sprintf("A%d", r), "NumberFormat"); f != "m/d/yyyy" {
						t.Errorf("날짜 형식 %q", f)
					}
					if f := rangeStr(ws, fmt.Sprintf("F%d", r), "NumberFormat"); f != "h:mm" {
						t.Errorf("처리시간 형식 %q", f)
					}
					if a := rangeNum(ws, fmt.Sprintf("E%d", r), "HorizontalAlignment"); a != -4108 {
						t.Errorf("정렬 %v", a)
					}
				}
				if dataRows > 1 {
					if n := rangeNum(ws, "B2", "Value2"); n != 4 {
						t.Errorf("제목 위 건수 %v", n)
					}
				}
			})
			checkNoLeak(t, out)

			again, err := plainWrite(hist, dir, sampleRows[:1], fixedNow)
			must(t, err)
			if filepath.Base(again) != "업무량_20261222_090807_2.xlsx" {
				t.Error(again)
			}
			inspect(t, again, func(_, ws *ole.IDispatch) {
				if rows := tableEnd(t, ws); rows != 5 {
					t.Errorf("한 행 결과의 끝 행 %d", rows)
				}
			})
		})
	}
}

// 제목 이름이 달라도 A~I 위치로 쓰고, 과거 제목은 그대로 둔다. 자료가 있는 시트가 제목만 있는 시트보다 먼저 뽑힌다.
func TestExcelWriteRenamedHeaders(t *testing.T) {
	renamed := []string{"일자", "인프라", "분류", "상세", "작업", "시\n간", "요청", "팀", "번호"}
	hist := pastBook(t, "다른제목.xlsx", xlOpenXMLWorkbook, 3, func(wb, ws *ole.IDispatch) {
		for i, h := range renamed {
			set(t, ws, addr(4, i+1, 4, i+1), h)
		}
		addSheet(t, wb, "제목만", func(ws *ole.IDispatch) {
			for i, h := range renamed {
				set(t, ws, addr(1, i+1, 1, i+1), h)
			}
		})
		addSheet(t, wb, "통계", func(ws *ole.IDispatch) {
			for i := 1; i <= 9; i++ {
				set(t, ws, addr(1, i, 1, i), fmt.Sprintf("열%d", i))
				set(t, ws, addr(2, i, 2, i), "서버")
			}
		})
	})
	out, err := plainWrite(hist, t.TempDir(), sampleRows, fixedNow)
	must(t, err)
	inspect(t, out, func(wb, ws *ole.IDispatch) {
		checkSample(t, wb, ws, 5)
		for i, h := range renamed {
			if got := rangeStr(ws, addr(4, i+1, 4, i+1), "Value2"); got != h {
				t.Errorf("제목 %q, want %q", got, h)
			}
		}
	})
	checkNoLeak(t, out)
}

func TestExcelWritePlain(t *testing.T) {
	out, err := plainWrite("", t.TempDir(), sampleRows, fixedNow)
	must(t, err)
	inspect(t, out, func(wb, ws *ole.IDispatch) {
		checkSample(t, wb, ws, 2)
		got, err := readBlock(ws, "Value2", "A1:I1")
		must(t, err)
		if !reflect.DeepEqual(got[0], histColumns) {
			t.Error(got)
		}
		if f := rangeStr(ws, "A2:A5", "NumberFormat"); f != "yyyy-mm-dd" {
			t.Error(f)
		}
	})
}

// 사용자가 고친 인프라구분과 문장이 그대로 들어가고, 남은 O.O 자리는 노란색이다.
func TestExcelWriteInfraAndMarkers(t *testing.T) {
	row := func(infra, work string) OutRow {
		return OutRow{Date: "2026-12-18", Infra: infra, Gubun: "서비스 요청관리", Detail: "펌웨어", Work: work, User: "홍길동", Dept: "개발1팀", No: "REQ1112222"}
	}
	rows := []OutRow{
		row("서버", "db03 서버인프라 펌웨어 8.10 적용"),
		row("", "db03 서버인프라 펌웨어 O.O 적용"),
		row("○○", "db03 펌웨어 vO.O.O 적용"),
		row("네트워크", strings.Repeat("가", maxCellRunes)),
	}
	hist := pastBook(t, "과거.xlsx", xlOpenXMLWorkbook, 2, nil)
	for path, first := range map[string]int{"": 2, hist: 5} {
		out, err := plainWrite(path, t.TempDir(), rows, fixedNow)
		must(t, err)
		inspect(t, out, func(_, ws *ole.IDispatch) {
			for i, r := range rows {
				infra, work := addr(first+i, 2, first+i, 2), addr(first+i, 5, first+i, 5)
				want := r.Infra
				if want == "" {
					want = "OO"
				}
				if got := rangeStr(ws, infra, "Value2"); got != want {
					t.Errorf("%s 인프라구분 %q, want %q", infra, got, want)
				}
				if got := rangeStr(ws, work, "Value2"); got != r.Work {
					t.Errorf("%s 작업내용 %q", work, got)
				}
				marked := i == 1 || i == 2
				if (fill(ws, infra) == yellow) != marked || (fill(ws, work) == yellow) != marked {
					t.Errorf("%d번째 행 노란색이 맞지 않음", i+1)
				}
			}
		})
	}
}

func TestExcelWriteNoPastRow(t *testing.T) {
	hist := pastBook(t, "제목만.xlsx", xlOpenXMLWorkbook, 0, func(_, ws *ole.IDispatch) {
		must(t, setFill(ws, "A5:I9", 0x0000FF))
	})
	out, err := plainWrite(hist, t.TempDir(), sampleRows, fixedNow)
	must(t, err)
	inspect(t, out, func(wb, ws *ole.IDispatch) {
		checkSample(t, wb, ws, 5)
		if fill(ws, "C5") != 0xFFFFFF || rangeStr(ws, "A5:A8", "NumberFormat") != "yyyy-mm-dd" {
			t.Error("기본 서식이 아님")
		}
	})
}

// 표, 필터, 숨긴 행, 병합, 이름, 다른 시트 참조, 드롭다운, 그림, 메모가 모두 있는 파일.
func TestExcelWriteMessySheet(t *testing.T) {
	hist := pastBook(t, "복잡.xlsx", xlOpenXMLWorkbook, 40, func(wb, ws *ole.IDispatch) {
		addSheet(t, wb, "비밀설정", func(s *ole.IDispatch) {
			set(t, s, "A1", "비밀값")
			set(t, s, "A2", 7)
		})
		must(t, with(wb, "Names", func(n *ole.IDispatch) error {
			if err := call(n, "Add", "비밀이름", "=비밀설정!$A$2"); err != nil {
				return err
			}
			return call(n, "Add", "업무목록", "=업무량!$D$5:$D$44")
		}))
		must(t, rangePut(ws, "C2", "Formula", "=비밀설정!A2+1"))
		must(t, rangePut(ws, "D2", "Formula", "=비밀이름*2"))
		must(t, rangePut(ws, "E2", "Formula", "=1+2"))
		must(t, rangePut(ws, "G2", "Formula", "=ROWS(업무목록)"))
		must(t, rangePut(ws, "C5:C44", "Formula", "=비밀설정!$A$1"))
		must(t, rangePut(ws, "J5:J44", "Formula", "=비밀이름"))
		must(t, rangePut(ws, "A5:A44", "NumberFormat", "G/표준"))
		must(t, setFill(ws, "B5", yellow))
		must(t, with(ws, "Range", func(r *ole.IDispatch) error {
			if err := with(r, "Validation", func(v *ole.IDispatch) error { return call(v, "Add", 3, 1, 1, "=비밀설정!$A$1:$A$2") }); err != nil {
				return err
			}
			return with(r, "FormatConditions", func(f *ole.IDispatch) error { return call(f, "Add", 2, 1, `=D5=비밀설정!$A$1`) })
		}, "D5:D44"))
		must(t, rangeCall(ws, "G6", "AddComment", "과거사람 메모"))
		must(t, rangeCall(ws, "G5", "AddComment", "과거사람 메모"))
		must(t, with(ws, "Shapes", func(s *ole.IDispatch) error {
			if err := call(s, "AddShape", 1, 10, 400, 30, 30); err != nil {
				return err
			}
			return call(s, "AddShape", 1, 300, 2, 10, 10)
		}))
		must(t, rangeCall(ws, "H5:H8", "Merge"))
		must(t, rangeCall(ws, "20:22", "Delete"))
		must(t, with(ws, "Range", func(r *ole.IDispatch) error {
			return with(r, "EntireRow", func(e *ole.IDispatch) error { return put(e, "Hidden", true) })
		}, "A5:A6"))
		must(t, rangeCall(ws, "A4:J41", "AutoFilter", 5, "없는값"))
	})
	before := sum(t, hist)
	out, err := plainWrite(hist, t.TempDir(), sampleRows, fixedNow)
	must(t, err)
	if before != sum(t, hist) {
		t.Error("원본이 바뀜")
	}
	inspect(t, out, func(wb, ws *ole.IDispatch) {
		checkSample(t, wb, ws, 5)
		if getBool(ws, "AutoFilterMode") {
			t.Error("필터가 남음")
		}
		for r := 4; r <= 8; r++ {
			if rangeNum(ws, rowsAddr(r, r), "RowHeight") == 0 {
				t.Errorf("%d행이 숨겨짐", r)
			}
		}
		for a, want := range map[string]float64{"C2": 8, "D2": 14, "E2": 3, "G2": 4} {
			if n := rangeNum(ws, a, "Value2"); n != want {
				t.Errorf("%s = %v, want %v", a, n, want)
			}
		}
		if !rangeBool(ws, "E2", "HasFormula") || rangeBool(ws, "C2", "HasFormula") || rangeBool(ws, "D2", "HasFormula") {
			t.Error("제목 위 수식 처리")
		}
		if f := rangeStr(ws, "A5:A8", "NumberFormat"); f != "yyyy-mm-dd" {
			t.Errorf("날짜 형식 %q", f)
		}
		if s := rangeStr(ws, "J5", "Formula"); s != "" {
			t.Errorf("추가 열에 과거 내용 %q", s)
		}
		with(ws, "Shapes", func(s *ole.IDispatch) error {
			if n := getNum(s, "Count"); n != 1 {
				t.Errorf("도형 %v개", n)
			}
			return nil
		})
	})
	checkNoLeak(t, out, "비밀", "복잡.xlsx")
}

func TestExcelWriteTable(t *testing.T) {
	hist := pastBook(t, "표.xlsx", xlOpenXMLWorkbook, 6, func(_, ws *ole.IDispatch) {
		must(t, with(ws, "ListObjects", func(l *ole.IDispatch) error {
			return with(ws, "Range", func(r *ole.IDispatch) error {
				lo, err := getDisp(l, "Add", 1, r, false, 1)
				if err != nil {
					return err
				}
				defer lo.Release()
				if err := put(lo, "ShowTotals", true); err != nil {
					return err
				}
				return with(lo, "Range", func(r *ole.IDispatch) error { return call(r, "AutoFilter", 5, "없는값") })
			}, "A4:I10")
		}))
	})
	out, err := plainWrite(hist, t.TempDir(), sampleRows, fixedNow)
	must(t, err)
	inspect(t, out, func(wb, ws *ole.IDispatch) {
		checkSample(t, wb, ws, 5)
		if fill(ws, "F5") == 0xFFFFFF || fill(ws, "F5") != fill(ws, "F6") {
			t.Errorf("표 첫 행의 색이 이어지지 않음 %06X %06X", fill(ws, "F5"), fill(ws, "F6"))
		}
	})
	checkNoLeak(t, out)
	if names, _ := partsText(t, out); strings.Contains(names, "tables/") {
		t.Error("표가 남음")
	}
}

// 글 서식 열, 보호된 시트, 숨긴 시트, 1904 날짜, xls 파일.
func TestExcelWriteVariants(t *testing.T) {
	cases := map[string]func(wb, ws *ole.IDispatch){
		"글서식": func(_, ws *ole.IDispatch) { must(t, rangePut(ws, "A5:I6", "NumberFormat", "@")) },
		"보호":  func(_, ws *ole.IDispatch) { must(t, call(ws, "Protect")) },
		"숨김": func(wb, ws *ole.IDispatch) {
			addSheet(t, wb, "표지", func(*ole.IDispatch) {})
			must(t, put(ws, "Visible", 2))
		},
	}
	for name, extra := range cases {
		t.Run(name, func(t *testing.T) {
			hist := pastBook(t, name+".xlsx", xlOpenXMLWorkbook, 2, extra)
			out, err := plainWrite(hist, t.TempDir(), sampleRows, fixedNow)
			must(t, err)
			inspect(t, out, func(wb, ws *ole.IDispatch) { checkSample(t, wb, ws, 5) })
		})
	}
	t.Run("xls", func(t *testing.T) {
		hist := pastBook(t, "옛날.xls", 56, 2, nil)
		out, err := plainWrite(hist, t.TempDir(), sampleRows, fixedNow)
		must(t, err)
		inspect(t, out, func(wb, ws *ole.IDispatch) { checkSample(t, wb, ws, 5) })
	})
	t.Run("1904", func(t *testing.T) {
		hist := pastBook(t, "맥.xlsx", xlOpenXMLWorkbook, 2, func(wb, _ *ole.IDispatch) { must(t, put(wb, "Date1904", true)) })
		out, err := plainWrite(hist, t.TempDir(), sampleRows[:1], fixedNow)
		must(t, err)
		inspect(t, out, func(_, ws *ole.IDispatch) {
			if s := rangeStr(ws, "A5", "Text"); s != "12/18/2026" {
				t.Error(s)
			}
		})
	})
	t.Run("시트 암호", func(t *testing.T) {
		hist := pastBook(t, "잠금.xlsx", xlOpenXMLWorkbook, 2, func(_, ws *ole.IDispatch) { must(t, call(ws, "Protect", "synthetic")) })
		_, err := plainWrite(hist, t.TempDir(), sampleRows, fixedNow)
		if err == nil || !strings.Contains(err.Error(), "잠금.xlsx") || !strings.Contains(err.Error(), "보호") {
			t.Error(err)
		}
	})
	t.Run("문서 구조 보호", func(t *testing.T) {
		hist := pastBook(t, "구조.xlsx", xlOpenXMLWorkbook, 2, func(wb, _ *ole.IDispatch) { must(t, call(wb, "Protect", "synthetic", true)) })
		out, err := plainWrite(hist, t.TempDir(), sampleRows, fixedNow)
		t.Log(out, err)
		if err != nil && !strings.Contains(err.Error(), "보호") {
			t.Error(err)
		}
	})
}

// 시트 끝까지 서식이 있는 파일은 쓰인 범위가 100만 행이 넘는다.
func TestExcelHugeUsedRange(t *testing.T) {
	hist := pastBook(t, "긴서식.xlsx", xlOpenXMLWorkbook, 3, func(_, ws *ole.IDispatch) { must(t, setFill(ws, "K1048576", 255)) })
	start := time.Now()
	got, err := ReadHistory(hist)
	must(t, err)
	t.Logf("읽기 %v", time.Since(start))
	if len(got) != 3 {
		t.Errorf("%d행", len(got))
	}
	start = time.Now()
	out, err := plainWrite(hist, t.TempDir(), sampleRows, fixedNow)
	must(t, err)
	t.Logf("쓰기 %v", time.Since(start))
	inspect(t, out, func(wb, ws *ole.IDispatch) { checkSample(t, wb, ws, 5) })
}

// 3만 행을 나누어 읽는다. 읽는 동안 화면의 신호가 없어도 서버가 끝나지 않는다.
func TestExcelReadHistory30000(t *testing.T) {
	path := pastBook(t, "아주큰파일.xlsx", xlOpenXMLWorkbook, 30000, func(_, ws *ole.IDispatch) {
		must(t, rangePut(ws, "E5:E30004", "Formula", `="web"&ROW()&" 등 "&MOD(ROW(),40)&"대 OS 패치 진행 "&MOD(ROW(),700)`))
		must(t, rangePut(ws, "F5:F30004", "Formula", "=10*(1+MOD(ROW(),6))"))
	})
	s, st, _ := newTestServer(t)
	during := make(chan bool, 1)
	s.xl.ReadHistory = func(p string) ([]HistRow, error) {
		go func() { time.Sleep(200 * time.Millisecond); during <- s.shouldExit(time.Now().Add(time.Hour)) }()
		return ReadHistory(p)
	}
	start := time.Now()
	post(t, s, "/api/pick", map[string]string{"kind": "hist", "path": path}, 200)
	took := time.Since(start)
	start = time.Now()
	ix, ok := s.index(t.Context())
	if !ok || ix.past.total != 30000 || st.Snapshot().HistCount != 30000 {
		t.Fatalf("읽은 행 = %+v", st.Snapshot().HistCount)
	}
	t.Logf("30,000행: 엑셀 읽기와 저장 %v, 색인 %v", took, time.Since(start))
	if <-during {
		t.Error("읽는 동안 종료하려 함")
	}
	if n, ok := ix.m.Minutes("인시던트관리", "과거세부"); !ok || n < 10 || n > 60 {
		t.Errorf("과거 시간 = %d %v", n, ok)
	}
	if took > 30*time.Second {
		t.Errorf("너무 느림 %v", took)
	}
}

// plainWrite 는 처리시간·기준표 없이 결과 파일 경로만 돌려주는 WriteResult 다. 옛 시험이 쓴다.
func plainWrite(hist, dir string, rows []OutRow, now time.Time) (string, error) {
	rep, err := WriteResult(hist, dir, rows, WriteOptions{Target: 450}, now)
	return rep.Path, err
}

// readRefRows 는 기준표 행만 돌려주는 ReadReference 다.
func readRefRows(path string) ([]RefRow, error) {
	rows, _, err := ReadReference(path)
	return rows, err
}
