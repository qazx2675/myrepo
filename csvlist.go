package main

import (
	"errors"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// 인시던트 목록(CSV, xlsx)의 열 위치다(0부터). 머리글 이름은 보지 않고 위치만 쓴다.
const (
	csvColNo     = 2  // C열 인시던트번호
	csvColUser   = 7  // H열 이름/부서
	csvColDetail = 10 // K열 상세 내용
	csvFirstRow  = 2  // 3번째 줄부터 실제 내용
)

var (
	errCSVUnreadable = errors.New("파일 내용을 읽을 수 없습니다. 보안(DRM)이 걸린 파일이면 해제한 뒤 다시 첨부하세요")
	errNoIncident    = errors.New("인시던트번호를 찾을 수 없습니다. 인시던트 목록 파일인지, C열에 번호가 있는지 확인하세요")
	errMarkup        = errors.New("내용이 웹 페이지(HTML, XML) 형식이라 읽지 못합니다. 엑셀로 열어 .xlsx 로 다시 저장한 뒤 첨부하세요")
)

// CSVItem 은 목록 한 줄에서 읽은 인시던트다.
type CSVItem struct {
	No     string `json:"no"`
	User   string `json:"user"`
	Dept   string `json:"dept"`
	Detail string `json:"detail"`
}

var procMultiByteToWideChar = syscall.NewLazyDLL("kernel32.dll").NewProc("MultiByteToWideChar")

// cp949ToString 은 코드 페이지 949 바이트를 문자열로 바꾼다. 잘못된 바이트가 있으면 오류다.
func cp949ToString(b []byte) (string, error) {
	if len(b) == 0 {
		return "", nil
	}
	const cp, mbErrInvalidChars = 949, 0x8
	n, _, _ := procMultiByteToWideChar.Call(cp, mbErrInvalidChars,
		uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, 0)
	if n == 0 {
		return "", errCSVUnreadable
	}
	buf := make([]uint16, n)
	r, _, _ := procMultiByteToWideChar.Call(cp, mbErrInvalidChars,
		uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)),
		uintptr(unsafe.Pointer(&buf[0])), n)
	if r == 0 {
		return "", errCSVUnreadable
	}
	return string(utf16.Decode(buf[:r])), nil
}

func decodeUTF16(b []byte, bigEndian bool) (string, error) {
	if len(b)%2 != 0 {
		return "", errCSVUnreadable
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		if bigEndian {
			u[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
		} else {
			u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
		}
	}
	return string(utf16.Decode(u)), nil
}

// decodeText 는 파일 바이트를 문자열로 바꾼다. 순서: BOM, UTF-8, CP949.
func decodeText(b []byte) (string, error) {
	if len(b) == 0 {
		return "", nil
	}
	switch {
	case len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF:
		if !utf8.Valid(b[3:]) {
			return "", errCSVUnreadable
		}
		return string(b[3:]), nil
	case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE:
		return decodeUTF16(b[2:], false)
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		return decodeUTF16(b[2:], true)
	}
	for _, c := range b {
		if c == 0 {
			return "", errCSVUnreadable
		}
	}
	if utf8.Valid(b) {
		return string(b), nil
	}
	return cp949ToString(b)
}

// parseCSV 는 쉼표로 나눈 레코드 목록이다. 빈 줄도 한 레코드로 센다.
func parseCSV(text string) [][]string { return parseDelim(text, ',') }

// parseDelim 은 따옴표 안의 구분자, "" 와 줄바꿈을 지키며 읽는다.
func parseDelim(text string, sep rune) [][]string {
	var rows [][]string
	var rec []string
	var field []rune
	inQuote, pending := false, false
	endField := func() {
		rec = append(rec, string(field))
		field = field[:0]
	}
	endRecord := func() {
		endField()
		rows = append(rows, rec)
		rec = nil
		pending = false
	}
	rs := []rune(text)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		pending = true
		if inQuote {
			if c == '"' {
				if i+1 < len(rs) && rs[i+1] == '"' {
					field = append(field, '"')
					i++
				} else {
					inQuote = false
				}
			} else {
				field = append(field, c)
			}
			continue
		}
		switch {
		case c == '"' && len(field) == 0:
			inQuote = true
		case c == sep:
			endField()
		case c == '\r':
			if i+1 < len(rs) && rs[i+1] == '\n' {
				i++
			}
			endRecord()
		case c == '\n':
			endRecord()
		default:
			field = append(field, c)
		}
	}
	if pending {
		endRecord()
	}
	return rows
}

func cell(r []string, i int) string {
	if i < len(r) {
		return r[i]
	}
	return ""
}

// cleanNo 는 번호 칸을 정리한다. ="REQ-1" 같은 엑셀 문자 표시를 벗긴다.
func cleanNo(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, `="`) && strings.HasSuffix(s, `"`) && len(s) >= 3 {
		s = s[2 : len(s)-1]
	}
	return strings.TrimSpace(s)
}

// cleanDetail 은 줄바꿈을 LF 로 맞추고 바깥 공백을 지운다.
func cleanDetail(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}

// splitUserDept 는 "이름/부서" 를 첫 / 에서 나눈다. 전각 ／ 도 쓴다.
func splitUserDept(h string) (user, dept string) {
	h = strings.ReplaceAll(h, "／", "/")
	if i := strings.Index(h, "/"); i >= 0 {
		return strings.TrimSpace(h[:i]), strings.TrimSpace(h[i+1:])
	}
	return strings.TrimSpace(h), ""
}

// newIncident 는 C, H, K 열의 글로 인시던트를 만든다. 번호가 없으면 ok 가 거짓이다.
func newIncident(no, user, detail string) (it CSVItem, ok bool) {
	if no = cleanNo(no); no == "" {
		return it, false
	}
	u, d := splitUserDept(user)
	return CSVItem{No: no, User: u, Dept: d, Detail: cleanDetail(detail)}, true
}

// isMarkup 은 확장자만 엑셀이나 CSV 이고 내용은 HTML, XML 인 파일인지 본다.
func isMarkup(text string) bool {
	head := strings.ToLower(strings.TrimSpace(text[:min(len(text), 512)]))
	for _, p := range []string{"<!doctype", "<html", "<head", "<meta", "<style", "<table", "<?xml", "<!--", "mime-version:"} {
		if strings.HasPrefix(head, p) {
			return true
		}
	}
	return false
}

// ReadIncidentCSV 는 3번째 줄부터 C, H, K 열을 읽는다. skipped 는 번호가 없어 건너뛴 줄 수다.
func ReadIncidentCSV(b []byte) (items []CSVItem, skipped int, err error) {
	text, err := decodeText(b)
	if err != nil {
		return nil, 0, err
	}
	if isMarkup(text) {
		return nil, 0, errMarkup
	}
	rows := parseCSV(text)
	if len(rows) > csvFirstRow {
		r := strings.Join(rows[csvFirstRow], ",")
		if len(rows[csvFirstRow]) == 1 && strings.Contains(r, "\t") {
			rows = parseDelim(text, '\t')
		}
	}
	for i := csvFirstRow; i < len(rows); i++ {
		r := rows[i]
		it, ok := newIncident(cell(r, csvColNo), cell(r, csvColUser), cell(r, csvColDetail))
		if !ok {
			skipped++
			continue
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return nil, skipped, errNoIncident
	}
	return items, skipped, nil
}

// PoolFile 은 첨부한 파일 하나의 요약이다. Sample 은 첫 인시던트로, 열이 틀렸는지 화면에서 알아보게 한다.
type PoolFile struct {
	Name   string  `json:"name"`
	Count  int     `json:"count"`
	Sample CSVItem `json:"sample"`
}

// Pool 은 첨부한 모든 목록 파일을 번호 기준으로 합친 목록이다.
type Pool struct {
	mu    sync.Mutex
	items map[string]CSVItem
	files []PoolFile
}

func pick(later, earlier string) string {
	if later != "" {
		return later
	}
	return earlier
}

// Add 는 나중에 붙인 파일을 우선해 합친다. 빈 값은 채워진 값을 지우지 않는다.
func (p *Pool) Add(name string, items []CSVItem) (added, merged int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.items == nil {
		p.items = map[string]CSVItem{}
	}
	seen := map[string]bool{}
	var sample CSVItem
	for i, it := range items {
		k := incKey(it.No)
		if k == "" {
			continue
		}
		it.No = strings.TrimSpace(it.No)
		if old, ok := p.items[k]; ok {
			it = CSVItem{
				No:     it.No,
				User:   pick(it.User, old.User),
				Dept:   pick(it.Dept, old.Dept),
				Detail: pick(it.Detail, old.Detail),
			}
			merged++
		} else {
			added++
		}
		p.items[k] = it
		seen[k] = true
		if i == 0 || sample.No == "" {
			sample = items[i]
		}
	}
	pf := PoolFile{Name: name, Count: len(seen), Sample: sample}
	for i := range p.files {
		if p.files[i].Name == name {
			p.files[i] = pf
			return
		}
	}
	p.files = append(p.files, pf)
	return
}

// Get 은 번호로 인시던트를 찾는다. 대소문자와 바깥 공백은 무시한다.
func (p *Pool) Get(no string) (CSVItem, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	it, ok := p.items[incKey(no)]
	return it, ok
}

// Len 은 합친 인시던트 수다.
func (p *Pool) Len() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.items)
}

// Details 는 첨부한 인시던트의 상세 내용이다.
func (p *Pool) Details() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.items))
	for _, it := range p.items {
		out = append(out, it.Detail)
	}
	return out
}

// Files 는 첨부한 파일 목록의 복사본이다.
func (p *Pool) Files() []PoolFile {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]PoolFile{}, p.files...)
}

// Clear 는 첨부를 모두 비운다.
func (p *Pool) Clear() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.items = nil
	p.files = nil
}
