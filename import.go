package main

// 결과 9열(과거 업무량과 같은 A~I 순서, 선택 J 상태·K 참고)을 붙여넣기나 파일로 받아 표의 행으로 만든다.
// 빈 칸과 중간의 빈 줄은 그대로 두고, 값을 지어내지 않는다.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	importCols      = 11
	importStatusCol = 9
	importNoteCol   = 10
	// xlsx 에서 읽는 줄의 한도. 서식만 있는 빈 줄이 뒤에 많을 수 있어 maxRows 보다 넉넉히 둔다.
	importMaxLines = 20000
)

var (
	errImportLocked  = errors.New("보안(DRM)·암호가 걸렸거나 옛 형식(xls)인 파일은 읽지 못합니다. 엑셀에서 열고 A열부터 셀을 복사해 붙여넣기 칸에 Ctrl+V 하세요")
	errImportEmpty   = errors.New("넣을 내용이 없습니다. A열(날짜)부터 I열(번호)까지 복사하세요")
	errImportOneCell = errors.New("칸이 나뉘지 않았습니다. 엑셀에서 A열부터 셀을 선택해 복사한 뒤 붙여넣으세요")

	reImportYMD = regexp.MustCompile(`^(\d{4}|\d{2})\s*[-./]\s*(\d{1,2})\s*[-./]\s*(\d{1,2})\.?(?:$|[\sT(（]|[월화수목금토일])`)
	reImportKor = regexp.MustCompile(`^(?:(\d{4}|\d{2})\s*년\s*)?(\d{1,2})\s*월\s*(\d{1,2})\s*일`)
	reImportMD  = regexp.MustCompile(`^(\d{1,2})\s*[-./]\s*(\d{1,2})\.?(?:$|[\s(（]|[월화수목금토일])`)
)

// ImportRow 는 받은 한 줄이다. 모든 값은 받은 그대로이고 칸 안의 줄바꿈과 탭만 빈칸으로 바꾼다.
type ImportRow struct {
	Date   string  `json:"date"` // 읽을 수 있으면 YYYY-MM-DD, 아니면 받은 글
	Infra  string  `json:"infra"`
	Gubun  string  `json:"gubun"`
	Sub    string  `json:"sub"` // 세부내용
	Work   string  `json:"work"`
	Time   string  `json:"time"`
	User   string  `json:"user"`
	Dept   string  `json:"dept"`
	No     string  `json:"no"`
	Status string  `json:"status"`
	Note   string  `json:"note"`
	Unsure bool    `json:"unsure"`
	Ref    *RefRow `json:"ref"` // 구분·세부내용이 같은 기준표 행
}

// importDate 는 날짜 칸을 YYYY-MM-DD 로 바꾼다. 읽지 못하면 받은 글을 그대로 준다.
func importDate(s string, year int) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return s
	}
	if n, err := strconv.ParseFloat(t, 64); err == nil && n >= 30000 && n < 80000 { // 엑셀 날짜 값
		return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(n)).Format("2006-01-02")
	}
	atoi := func(v string) int { n, _ := strconv.Atoi(v); return n }
	full := func(y string) int {
		switch len(y) {
		case 0:
			return year
		case 2:
			return 2000 + atoi(y)
		}
		return atoi(y)
	}
	var y, m, d string
	if g := reImportYMD.FindStringSubmatch(t); g != nil {
		y, m, d = g[1], g[2], g[3]
	} else if g := reImportKor.FindStringSubmatch(t); g != nil {
		y, m, d = g[1], g[2], g[3]
	} else if g := reImportMD.FindStringSubmatch(t); g != nil {
		m, d = g[1], g[2]
	} else if g := reDate8.FindStringSubmatch(t); g != nil {
		y, m, d = g[1], g[2], g[3]
	} else {
		return s
	}
	if out, ok := validDate(full(y), atoi(m), atoi(d)); ok {
		return out
	}
	return s
}

// parsePaste 는 엑셀에서 복사한 글이나 탭으로 나눈 파일을 읽는다.
// 엑셀은 칸에 줄바꿈이나 탭이 있을 때만 따옴표로 감싼다. 그 밖의 따옴표는 글자 그대로 둔다.
func parsePaste(text string) [][]string {
	var rows [][]string
	var rec []string
	rs := []rune(text)
	i := 0
	for i < len(rs) {
		field, end := quotedField(rs, i)
		if end < 0 {
			end = i
			for end < len(rs) && rs[end] != '\t' && rs[end] != '\n' && rs[end] != '\r' {
				end++
			}
			field = string(rs[i:end])
		}
		rec = append(rec, field)
		i = end
		if i >= len(rs) {
			break
		}
		if rs[i] == '\t' {
			i++
			if i == len(rs) {
				rec = append(rec, "")
			}
			continue
		}
		if rs[i] == '\r' && i+1 < len(rs) && rs[i+1] == '\n' {
			i++
		}
		i++
		rows = append(rows, rec)
		rec = nil
	}
	if rec != nil {
		rows = append(rows, rec)
	}
	return rows
}

// quotedField 는 i 에서 시작하는 따옴표 칸을 읽는다. 아니면 end 가 -1 이다.
func quotedField(rs []rune, i int) (field string, end int) {
	if rs[i] != '"' {
		return "", -1
	}
	var b []rune
	special := false
	for j := i + 1; j < len(rs); j++ {
		c := rs[j]
		if c != '"' {
			special = special || c == '\n' || c == '\t'
			b = append(b, c)
			continue
		}
		if j+1 < len(rs) && rs[j+1] == '"' {
			b = append(b, '"')
			j++
			continue
		}
		if special && (j+1 == len(rs) || rs[j+1] == '\t' || rs[j+1] == '\n' || rs[j+1] == '\r') {
			return string(b), j + 1
		}
		break
	}
	return "", -1
}

// readGrid 는 시트의 A~K 열을 줄 번호 자리에 맞춰 읽는다. 빈 줄도 자리를 지킨다.
func (x *xlsxFile) readGrid(name string) (grid [][]xlsxCell, err error) {
	var (
		inData, inCell, inV bool
		row, col            = 0, -1
		kind                string
		val                 textIn
		cur                 []xlsxCell
	)
	err = x.walk(name, func(tok xml.Token) error {
		switch e := tok.(type) {
		case xml.StartElement:
			switch {
			case e.Name.Local == "sheetData":
				inData = true
			case !inData:
			case e.Name.Local == "row":
				row++
				if n, err := strconv.Atoi(attr(e, "r")); err == nil && n > 0 {
					row = n
				}
				col, cur = -1, nil
			case e.Name.Local == "c":
				col++
				if n := columnOf(attr(e, "r")); n >= 0 {
					col = n
				}
				inCell, kind, val = true, attr(e, "t"), textIn{}
			case e.Name.Local == "v":
				inV = inCell
			case inCell:
				val.token(tok)
			}
		case xml.CharData:
			if inV {
				val.buf.Write(e)
			} else if inCell {
				val.token(tok)
			}
		case xml.EndElement:
			switch {
			case e.Name.Local == "sheetData":
				return errStop
			case !inData:
			case e.Name.Local == "v":
				inV = false
			case e.Name.Local == "c":
				inCell = false
				c := cellValue(kind, val.buf.String())
				if col < importCols && c.text != "" {
					for len(cur) <= col {
						cur = append(cur, xlsxCell{})
					}
					cur[col] = c
				}
			case e.Name.Local == "row":
				if cur == nil {
					return nil // 빈 줄은 다음 줄의 번호로 자리가 남는다
				}
				if row > importMaxLines {
					return fmt.Errorf("줄이 너무 많습니다(최대 %d줄). 필요한 범위만 복사해 붙여넣으세요", importMaxLines)
				}
				for len(grid) < row-1 {
					grid = append(grid, nil)
				}
				if len(grid) == row-1 {
					grid = append(grid, cur)
				}
			case inCell:
				val.token(tok)
			}
		}
		return nil
	})
	return grid, err
}

// importXLSX 는 제목 줄(A열이 날짜)이 있는 첫 시트를, 없으면 값이 있는 첫 시트를 읽는다.
func importXLSX(b []byte) (grid [][]string, err error) {
	x, err := openXLSX(b)
	if err != nil {
		return nil, err
	}
	sheets, sharedPath, err := x.sheets()
	if err != nil {
		return nil, err
	}
	var read [][][]xlsxCell
	need := map[int]string{}
	for _, s := range sheets {
		g, err := x.readGrid(s.path)
		if err != nil {
			return nil, err
		}
		for _, line := range g {
			for _, c := range line {
				if c.shared {
					n, err := strconv.Atoi(c.text)
					if err != nil {
						return nil, errXLSXBroken
					}
					need[n] = ""
				}
			}
		}
		read = append(read, g)
	}
	if len(need) > 0 {
		if err := x.readShared(sharedPath, need); err != nil {
			return nil, err
		}
	}
	for _, g := range read {
		out := make([][]string, len(g))
		for i, line := range g {
			for _, c := range line {
				v := c.text
				if c.shared {
					n, _ := strconv.Atoi(c.text)
					v = need[n]
				}
				out[i] = append(out[i], v)
			}
		}
		if importHeader(out) >= 0 {
			return out, nil
		}
		if grid == nil && len(out) > 0 {
			grid = out
		}
	}
	return grid, nil
}

// importHeader 는 처음 20줄에서 A열이 "날짜"인 제목 줄을 찾는다. 없으면 -1.
func importHeader(grid [][]string) int {
	for i, line := range grid[:min(len(grid), headerScanRows)] {
		if a := normHeader(cellAt(line, 0)); len(line) > 1 && (a == colDate || a == "일자" || normHeader(cellAt(line, 4)) == colWork) {
			return i
		}
	}
	return -1
}

// ReadImport 는 붙여넣은 글(paste)이나 파일 내용을 행으로 만든다. warn 은 사용자에게 보일 안내다.
func ReadImport(b []byte, paste bool, now time.Time) (rows []ImportRow, warn string, err error) {
	var grid [][]string
	isText := false
	switch {
	case !paste && isZip(b):
		if grid, err = importXLSX(b); err != nil {
			return nil, "", err
		}
	case !paste && bytes.HasPrefix(b, oleMagic):
		return nil, "", errImportLocked
	default:
		text, err := decodeText(b)
		if err != nil {
			return nil, "", errImportLocked
		}
		if !paste && isMarkup(text) {
			return nil, "", errMarkup
		}
		isText = true
		if paste || strings.Contains(text, "\t") {
			grid = parsePaste(text)
		} else {
			grid = parseCSV(text)
		}
	}

	statusAt, noteAt := -1, -1
	head := importHeader(grid)
	var headLine []string
	if head >= 0 {
		for _, h := range grid[head] {
			headLine = append(headLine, normHeader(h))
		}
		statusAt, noteAt = slices.Index(headLine, "상태"), slices.Index(headLine, "참고")
		grid = grid[head+1:]
	} else if isText {
		statusAt, noteAt = importStatusCol, importNoteCol
	}

	blankLine := func(line []string) bool {
		for i := 0; i < len(line) && i < len(histColumns); i++ {
			if strings.TrimSpace(line[i]) != "" {
				return false
			}
		}
		return true
	}
	for len(grid) > 0 && blankLine(grid[len(grid)-1]) { // 끝의 빈 줄은 복사할 때 따라온 것이다
		grid = grid[:len(grid)-1]
	}
	if len(grid) == 0 {
		return nil, "", errImportEmpty
	}
	if len(grid) > maxRows {
		return nil, "", fmt.Errorf("줄이 너무 많습니다(최대 %d줄). 나누어 넣으세요", maxRows)
	}

	flat := strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ")
	widest, filled, odd := 0, 0, 0
	for _, line := range grid {
		if headLine != nil && sameHeader(line, headLine[:min(len(headLine), len(histColumns))]) { // 중간에 반복된 제목
			continue
		}
		at := func(i int) string {
			if i < 0 {
				return ""
			}
			return flat.Replace(cellAt(line, i))
		}
		r := ImportRow{Infra: at(1), Gubun: at(2), Sub: at(3), Work: at(4), Time: at(5), User: at(6), Dept: at(7), No: at(8),
			Status: strings.TrimSpace(at(statusAt)), Note: strings.TrimSpace(at(noteAt))}
		r.Date = importDate(at(0), now.Year())
		r.Unsure = importUnsure(r.Status + " / " + r.Note)
		if !blankLine(line) {
			filled++
			widest = max(widest, len(line))
			if strings.TrimSpace(at(0)) != "" && !isDateLike(at(0)) {
				odd++
			}
		}
		rows = append(rows, r)
	}
	switch {
	case filled == 0:
		return nil, "", errImportEmpty
	case widest < 2:
		return nil, "", errImportOneCell
	case odd*2 > filled:
		warn = "첫 열이 날짜가 아닌 줄이 많습니다. A열(날짜)부터 복사했는지 확인하세요"
	case widest < len(histColumns):
		warn = fmt.Sprintf("가장 긴 줄이 %d칸입니다. I열(번호)까지 복사했는지 확인하세요", widest)
	}
	return rows, warn, nil
}

// importUnsure 는 상태·참고 글에 확실하지 않다는 표시가 있는지 본다.
func importUnsure(note string) bool {
	for _, tok := range strings.Split(note, "/") {
		t := strings.TrimSpace(tok)
		if t == needCheck || t == "추정" || t == "AI매칭없음" || strings.HasPrefix(t, "AI잘못된후보") || strings.HasPrefix(t, "AI오류") {
			return true
		}
	}
	return false
}

// uniqueGubun 은 이 세부내용이 한 구분에만 있는지 본다.
func uniqueGubun(refs []RefRow, detail string) bool {
	gubun := map[string]bool{}
	for _, x := range refs {
		if squash(x.Detail) == squash(detail) {
			gubun[squash(x.Gubun)] = true
		}
	}
	return len(gubun) == 1
}

// handleImport 는 붙여넣은 글(?paste=1)이나 파일 바이트를 행으로 바꾼다. 아무것도 저장하지 않는다.
func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(r.Body)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		fail(w, http.StatusRequestEntityTooLarge, "내용이 너무 큽니다(최대 20MB). 나누어 넣으세요")
		return
	case err != nil:
		fail(w, http.StatusBadRequest, "내용을 끝까지 받지 못했습니다. 다시 넣으세요")
		return
	}
	rows, warn, err := ReadImport(b, r.URL.Query().Get("paste") == "1", time.Now())
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	refs := s.st.Snapshot().Refs
	for i := range rows {
		g, d := strings.TrimSpace(rows[i].Gubun), strings.TrimSpace(rows[i].Sub)
		if g == "" && d == "" {
			continue
		}
		if at := slices.IndexFunc(refs, func(x RefRow) bool { return squash(x.Detail) == squash(d) && (g == "" || squash(x.Gubun) == squash(g)) }); at >= 0 && (g != "" || uniqueGubun(refs, d)) {
			rows[i].Ref = &refs[at]
		}
	}
	reply(w, http.StatusOK, map[string]any{"rows": rows, "warning": warn})
}
