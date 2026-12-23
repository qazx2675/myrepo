package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// 인시던트 목록 xlsx 를 엑셀 없이 읽는다. 이렇게 읽지 못하는 파일은 incident_excel.go 가 엑셀로 연다. 열 위치와 시작 줄은 CSV 와 같다(csvlist.go 의 상수).
// 빈 칸과 빈 줄은 XML 에 없을 수 있어서 순서가 아니라 칸 주소와 줄 번호로 자리를 맞춘다.

// xlsxMaxUnpacked 는 파일 하나에서 압축을 풀어 읽는 최대 크기다. 작게 눌린 큰 파일이 프로그램을 멈추지 않게 한다.
var xlsxMaxUnpacked int64 = 256 << 20

const (
	xlsxMaxRows  = 1 << 20 // 엑셀 시트의 최대 줄 수
	xlsxMaxDepth = 64      // XML 이 겹치는 최대 깊이
	xlsxMaxToken = 8 << 20 // 꼬리표나 글 한 조각의 최대 크기. 칸 하나는 32,767자까지라 넉넉하다
)

var (
	errXLSXBroken  = errors.New("엑셀 파일이 손상되었거나 끝까지 내려받지 못했습니다. 다시 내려받거나, 엑셀로 열어 다시 저장한 뒤 첨부하세요")
	errXLSXTooBig  = errors.New("압축을 푼 내용이 너무 큽니다. 기간을 나누어 내려받은 뒤 첨부하세요")
	errXLSXLocked  = errors.New("암호나 보안(DRM)이 걸린 엑셀 파일입니다. 해제한 뒤 다시 첨부하세요")
	errNotXLSX     = errors.New("엑셀 파일(.xlsx)이 아닙니다. 인시던트 목록 파일인지, 보안(DRM)이 걸려 있지 않은지 확인하세요")
	errXLSB        = errors.New("바이너리 엑셀 형식(.xlsb)은 읽지 못합니다. 엑셀로 열어 .xlsx 로 다시 저장한 뒤 첨부하세요")
	errXLS         = errors.New("옛 엑셀 형식(.xls)은 읽지 못합니다. 엑셀로 열어 .xlsx 로 다시 저장한 뒤 첨부하세요")
	reXLSXEscape   = regexp.MustCompile(`_x[0-9A-Fa-f]{4}_`)
	oleMagic       = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
	oleEncrypted   = utf16Pattern("EncryptedPackage")
	oleOldWorkbook = [][]byte{utf16Pattern("Workbook"), utf16Pattern("Book")}
)

func utf16Pattern(s string) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

// ReadIncidentFile 은 인시던트 목록 파일을 읽는다. 확장자가 아니라 내용으로 xlsx 와 CSV 를 가린다.
// sheet 는 보이는 시트가 둘 이상일 때 읽은 시트의 이름이다.
func ReadIncidentFile(b []byte) (items []CSVItem, skipped int, sheet string, err error) {
	switch {
	case isZip(b):
		return readIncidentXLSX(b)
	case bytes.HasPrefix(b, oleMagic):
		return nil, 0, "", oleError(b)
	}
	items, skipped, err = ReadIncidentCSV(b)
	return items, skipped, "", err
}

func isZip(b []byte) bool {
	return bytes.HasPrefix(b, []byte("PK\x03\x04")) || bytes.HasPrefix(b, []byte("PK\x05\x06"))
}

// oleError 는 옛 형식 상자(OLE)에 든 파일이 무엇인지 알려 준다. 암호나 권한 보호를 건 xlsx 도 이 상자에 들어간다.
func oleError(b []byte) error {
	if bytes.Contains(b, oleEncrypted) {
		return errXLSXLocked
	}
	for _, p := range oleOldWorkbook {
		if bytes.Contains(b, p) {
			return errXLS
		}
	}
	return errCSVUnreadable
}

// xlsxCell 은 칸 하나의 값이다. shared 가 참이면 text 는 공유 문자열 번호다.
type xlsxCell struct {
	text   string
	shared bool
}

// xlsxRow 는 C, H, K 열이다.
type xlsxRow struct{ no, user, detail xlsxCell }

type xlsxSheet struct {
	name    string
	rows    []xlsxRow // C열에 값이 있는 줄
	skipped int       // 다른 칸에만 값이 있는 줄 수
}

func readIncidentXLSX(b []byte) (items []CSVItem, skipped int, sheet string, err error) {
	x, err := openXLSX(b)
	if err != nil {
		return nil, 0, "", err
	}
	sheets, sharedPath, err := x.sheets()
	if err != nil {
		return nil, 0, "", err
	}
	var read []xlsxSheet
	need := map[int]string{} // 쓰는 공유 문자열만 담는다
	for _, s := range sheets {
		sh := xlsxSheet{name: s.name}
		if err := x.readSheet(s.path, &sh); err != nil {
			return nil, 0, "", err
		}
		for _, r := range sh.rows {
			for _, c := range []xlsxCell{r.no, r.user, r.detail} {
				if c.shared {
					n, err := strconv.Atoi(c.text)
					if err != nil {
						return nil, 0, "", errXLSXBroken
					}
					need[n] = ""
				}
			}
		}
		read = append(read, sh)
	}
	if len(need) > 0 {
		if err := x.readShared(sharedPath, need); err != nil {
			return nil, 0, "", err
		}
	}
	text := func(c xlsxCell) string {
		if !c.shared {
			return c.text
		}
		n, _ := strconv.Atoi(c.text)
		return need[n]
	}
	list := make([]incSheet, len(read))
	for i, sh := range read {
		list[i] = incSheet{name: sh.name, skipped: sh.skipped}
		for _, r := range sh.rows {
			list[i].rows = append(list[i].rows, incRow{text(r.no), text(r.user), text(r.detail)})
		}
	}
	return pickIncidentSheet(list)
}

// incRow 는 한 줄의 C, H, K 열이다.
type incRow struct{ no, user, detail string }

// incSheet 는 보이는 시트 하나에서 읽은 줄이다. skipped 는 C열이 빈 줄 수다.
type incSheet struct {
	name    string
	rows    []incRow
	skipped int
}

// pickIncidentSheet 는 실제 번호 양식(REQ1112222)이 있는 첫 시트를 고른다. 없으면 C열에 값이 있는 첫 시트다.
func pickIncidentSheet(sheets []incSheet) (items []CSVItem, skipped int, sheet string, err error) {
	found := false
	for _, sh := range sheets {
		list, skip, real := []CSVItem{}, sh.skipped, false
		for _, r := range sh.rows {
			it, ok := newIncident(r.no, r.user, r.detail)
			if !ok {
				skip++
				continue
			}
			real = real || reIncNo.MatchString(it.No)
			list = append(list, it)
		}
		if len(list) > 0 && (real || !found) {
			items, skipped, sheet, found = list, skip, sh.name, true
		}
		if real {
			break
		}
	}
	if !found {
		return nil, 0, "", errNoIncident
	}
	if len(sheets) < 2 {
		sheet = ""
	}
	return items, skipped, sheet, nil
}

// xlsxFile 은 연 zip 이다. left 는 더 풀어도 되는 크기다.
type xlsxFile struct {
	parts map[string]*zip.File
	left  int64
}

// partKey 는 zip 안의 이름을 비교하는 모양으로 바꾼다. 대소문자와 \ 는 무시한다.
func partKey(name string) string {
	return strings.ToLower(strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, `\`, "/")), "/"))
}

func openXLSX(b []byte) (*xlsxFile, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, errXLSXBroken
	}
	x := &xlsxFile{parts: map[string]*zip.File{}, left: xlsxMaxUnpacked}
	for _, f := range z.File {
		if f.Flags&1 != 0 { // zip 자체에 암호가 걸렸다
			return nil, errXLSXLocked
		}
		x.parts[partKey(f.Name)] = f
	}
	return x, nil
}

// limited 는 파일 전체의 한도(left)나 조각 하나의 한도(token)를 넘게 풀면 오류를 낸다.
type limited struct {
	r     io.Reader
	left  *int64
	token int
}

func (l *limited) Read(p []byte) (int, error) {
	if *l.left <= 0 || l.token > xlsxMaxToken {
		return 0, errXLSXTooBig
	}
	if int64(len(p)) > *l.left {
		p = p[:*l.left]
	}
	n, err := l.r.Read(p)
	*l.left -= int64(n)
	l.token += n
	return n, err
}

var errStop = errors.New("stop")

// walk 는 XML 한 개를 차례로 읽는다. 이름공간 접두어는 보지 않는다. fn 이 errStop 을 주면 그만 읽는다.
func (x *xlsxFile) walk(name string, fn func(xml.Token) error) error {
	f := x.parts[partKey(name)]
	if f == nil {
		return errXLSXBroken
	}
	rc, err := f.Open()
	if err != nil {
		return errXLSXBroken
	}
	defer rc.Close()
	in := &limited{r: rc, left: &x.left}
	d := xml.NewDecoder(in)
	for depth := 0; ; {
		in.token = 0
		tok, err := d.Token()
		switch {
		case err == io.EOF:
			return nil
		case errors.Is(err, errXLSXTooBig):
			return errXLSXTooBig
		case err != nil:
			return errXLSXBroken
		}
		switch tok.(type) {
		case xml.StartElement:
			if depth++; depth > xlsxMaxDepth {
				return errXLSXBroken
			}
		case xml.EndElement:
			depth--
		}
		if err := fn(tok); err == errStop {
			return nil
		} else if err != nil {
			return err
		}
	}
}

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

type xlsxRel struct{ id, kind, target string }

// rels 는 어느 부분이 가리키는 다른 부분들이다. kind 는 형식 주소의 마지막 낱말, target 은 zip 안의 이름이다.
func (x *xlsxFile) rels(part string) ([]xlsxRel, error) {
	dir, base := path.Split(part)
	var out []xlsxRel
	err := x.walk(dir+"_rels/"+base+".rels", func(tok xml.Token) error {
		if e, ok := tok.(xml.StartElement); ok && e.Name.Local == "Relationship" {
			target := strings.ReplaceAll(attr(e, "Target"), `\`, "/")
			if !strings.HasPrefix(target, "/") {
				target = dir + target
			}
			out = append(out, xlsxRel{attr(e, "Id"), path.Base(attr(e, "Type")), partKey(target)})
		}
		return nil
	})
	return out, err
}

type sheetRef struct{ name, path string }

// sheets 는 보이는 시트를 책에 적힌 순서로 찾는다. 차트 시트와 숨은 시트는 뺀다.
func (x *xlsxFile) sheets() (list []sheetRef, shared string, err error) {
	if x.parts["_rels/.rels"] == nil {
		return nil, "", errNotXLSX
	}
	top, err := x.rels("")
	if err != nil {
		return nil, "", err
	}
	book := ""
	for _, r := range top {
		if r.kind == "officeDocument" {
			book = r.target
		}
	}
	switch {
	case strings.HasSuffix(book, ".bin"):
		return nil, "", errXLSB
	case x.parts[book] == nil:
		return nil, "", errNotXLSX
	}
	isBook := false
	type entry struct{ name, id string }
	var entries []entry
	err = x.walk(book, func(tok xml.Token) error {
		e, ok := tok.(xml.StartElement)
		switch {
		case !ok:
		case e.Name.Local == "workbook":
			isBook = true
		case !isBook:
			return errNotXLSX
		case e.Name.Local == "sheet" && (attr(e, "state") == "" || attr(e, "state") == "visible"):
			entries = append(entries, entry{attr(e, "name"), attr(e, "id")})
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	rels, err := x.rels(book)
	if err != nil {
		return nil, "", err
	}
	byID := map[string]xlsxRel{}
	for _, r := range rels {
		byID[r.id] = r
		if r.kind == "sharedStrings" {
			shared = r.target
		}
	}
	for _, e := range entries {
		if r := byID[e.id]; r.kind == "worksheet" {
			list = append(list, sheetRef{e.name, r.target})
		}
	}
	return list, shared, nil
}

// columnOf 는 칸 주소 "K5" 의 열 번호(0부터)다. 주소가 없거나 틀리면 -1 이다.
func columnOf(ref string) int {
	n := 0
	for i := 0; i < len(ref) && i < 4; i++ {
		c := ref[i] | 0x20
		if c < 'a' || c > 'z' {
			break
		}
		n = n*26 + int(c-'a') + 1
	}
	return n - 1
}

// textIn 은 <t> 글을 모은다. 서식 조각(r)은 잇고 발음 표시(rPh)는 뺀다.
type textIn struct {
	buf   strings.Builder
	inT   bool
	inRPh bool
}

func (t *textIn) token(tok xml.Token) {
	switch e := tok.(type) {
	case xml.StartElement:
		t.inT = t.inT || e.Name.Local == "t"
		t.inRPh = t.inRPh || e.Name.Local == "rPh"
	case xml.EndElement:
		if e.Name.Local == "t" {
			t.inT = false
		} else if e.Name.Local == "rPh" {
			t.inRPh = false
		}
	case xml.CharData:
		if t.inT && !t.inRPh {
			t.buf.Write(e)
		}
	}
}

// unescapeXLSX 는 엑셀이 제어 문자를 적는 방식(_x000D_)을 되돌린다.
func unescapeXLSX(s string) string {
	if !strings.Contains(s, "_x") {
		return s
	}
	return reXLSXEscape.ReplaceAllStringFunc(s, func(m string) string {
		n, _ := strconv.ParseUint(m[2:6], 16, 16)
		if n == 0 || utf16.IsSurrogate(rune(n)) {
			return m
		}
		return string(rune(n))
	})
}

// cellValue 는 칸 형식에 맞게 값을 글로 바꾼다. 숫자는 1.112222E6 같은 표기를 푼다.
func cellValue(kind, v string) xlsxCell {
	switch kind {
	case "s":
		v = strings.TrimSpace(v)
		return xlsxCell{v, v != ""}
	case "", "n":
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			v = strconv.FormatFloat(f, 'f', -1, 64)
		}
	case "e": // #N/A 같은 오류 값은 빈 칸으로 본다. 엑셀로 읽을 때와 같다
		v = ""
	case "b":
		v = map[string]string{"1": "TRUE", "0": "FALSE"}[strings.TrimSpace(v)]
	default:
		v = unescapeXLSX(v)
	}
	return xlsxCell{text: v}
}

// readSheet 는 3번째 줄부터 C, H, K 열을 읽는다. dimension 은 틀린 파일이 있어 보지 않는다.
func (x *xlsxFile) readSheet(name string, sh *xlsxSheet) error {
	var (
		inData, inCell, inV, hasValue bool
		row, col                      = 0, -1 // row 는 1부터, col 은 0부터
		kind                          string
		val                           textIn
		cur                           xlsxRow
	)
	return x.walk(name, func(tok xml.Token) error {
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
				col, hasValue, cur = -1, false, xlsxRow{}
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
				hasValue = hasValue || strings.TrimSpace(c.text) != ""
				switch col {
				case csvColNo:
					cur.no = c
				case csvColUser:
					cur.user = c
				case csvColDetail:
					cur.detail = c
				}
			case e.Name.Local == "row":
				if row <= csvFirstRow || !hasValue {
					return nil
				}
				if cur.no.text == "" {
					sh.skipped++
					return nil
				}
				if len(sh.rows) >= xlsxMaxRows {
					return errXLSXBroken
				}
				sh.rows = append(sh.rows, cur)
			case inCell:
				val.token(tok)
			}
		}
		return nil
	})
}

// readShared 는 need 에 든 번호의 공유 문자열만 채운다.
func (x *xlsxFile) readShared(name string, need map[int]string) error {
	n, got := -1, 0
	inSI, want := false, false
	var val textIn
	err := x.walk(name, func(tok xml.Token) error {
		switch e := tok.(type) {
		case xml.StartElement:
			if e.Name.Local == "si" {
				n++
				_, want = need[n]
				inSI, val = true, textIn{}
				return nil
			}
		case xml.EndElement:
			if e.Name.Local == "si" {
				if want {
					need[n] = unescapeXLSX(val.buf.String())
					if got++; got == len(need) {
						return errStop
					}
				}
				inSI = false
				return nil
			}
		}
		if inSI && want {
			val.token(tok)
		}
		return nil
	})
	if err == nil && got != len(need) {
		return errXLSXBroken
	}
	return err
}
