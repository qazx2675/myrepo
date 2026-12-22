package main

import (
	"strings"
	"testing"
	"unicode/utf16"
)

// cp949 로 "홍길동/인프라팀" 을 쓴 바이트다.
var cp949Sample = []byte{0xC8, 0xAB, 0xB1, 0xE6, 0xB5, 0xBF, '/', 0xC0, 0xCE, 0xC7, 0xC1, 0xB6, 0xF3, 0xC6, 0xC0}

func utf16le(s string, bom bool) []byte {
	var out []byte
	if bom {
		out = append(out, 0xFF, 0xFE)
	}
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

func TestDecodeText(t *testing.T) {
	const want = "홍길동/인프라팀"
	cases := map[string][]byte{
		"utf8":    []byte(want),
		"utf8bom": append([]byte{0xEF, 0xBB, 0xBF}, []byte(want)...),
		"utf16le": utf16le(want, true),
		"cp949":   cp949Sample,
	}
	for name, b := range cases {
		got, err := decodeText(b)
		if err != nil || got != want {
			t.Errorf("%s: got %q err %v", name, got, err)
		}
	}
	if got, err := decodeText(nil); err != nil || got != "" {
		t.Errorf("empty: %q %v", got, err)
	}
	if _, err := decodeText([]byte{'a', 0, 'b', 0, 0, 1}); err == nil {
		t.Error("NUL without BOM must fail")
	} else if !strings.Contains(err.Error(), "DRM") {
		t.Errorf("message: %v", err)
	}
}

func TestParseCSVKeepsRows(t *testing.T) {
	rows := parseCSV("\r\n제목,x\r\n\"a,b\",\"say \"\"hi\"\"\nline2\",c\r\n")
	if len(rows) != 3 {
		t.Fatalf("rows %d: %q", len(rows), rows)
	}
	if len(rows[0]) != 1 || rows[0][0] != "" {
		t.Errorf("row1 %q", rows[0])
	}
	if rows[1][0] != "제목" || rows[1][1] != "x" {
		t.Errorf("row2 %q", rows[1])
	}
	r := rows[2]
	if len(r) != 3 || r[0] != "a,b" || r[1] != "say \"hi\"\nline2" || r[2] != "c" {
		t.Errorf("row3 %q", r)
	}
	if got := parseCSV(""); len(got) != 0 {
		t.Errorf("empty: %q", got)
	}
}

func TestReadIncidentCSV(t *testing.T) {
	csv := "헤더1\n" +
		"x,x,INC-0,x,x,x,x,가짜/부서,x,x,가짜\n" +
		"a,b,INC-1,d,e,f,g,홍길동/인프라팀/서버파트,i,j,\"첫 줄\r\n둘째, 줄 \"\n" +
		"a,b,,d,e,f,g,누구/부서,i,j,내용\n" +
		"a,b,=\"REQ-1\",d,e,f,g,김철수,i,j,본문\n"
	items, skipped, err := ReadIncidentCSV([]byte(csv))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || skipped != 1 {
		t.Fatalf("items %d skipped %d", len(items), skipped)
	}
	a := items[0]
	if a.No != "INC-1" || a.User != "홍길동" || a.Dept != "인프라팀/서버파트" || a.Detail != "첫 줄\n둘째, 줄" {
		t.Errorf("item0 %+v", a)
	}
	if items[1].No != "REQ-1" || items[1].User != "김철수" || items[1].Dept != "" {
		t.Errorf("item1 %+v", items[1])
	}
	// 3번째 줄에 번호가 없고 이후도 없으면 오류
	if _, _, err := ReadIncidentCSV([]byte("a\nb\n,,\n")); err == nil {
		t.Error("no number must fail")
	}
	// 줄이 3개 미만이면 오류
	if _, _, err := ReadIncidentCSV([]byte("a\nb\n")); err == nil {
		t.Error("short file must fail")
	}
	// 탭 구분
	tsv := "h\nh\nx\tx\tT-1\tx\tx\tx\tx\t나/팀\tx\tx\t내용\n"
	items, _, err = ReadIncidentCSV([]byte(tsv))
	if err != nil || len(items) != 1 || items[0].No != "T-1" || items[0].Detail != "내용" {
		t.Errorf("tsv %+v %v", items, err)
	}
}

func TestSplitUserDept(t *testing.T) {
	cases := []struct{ in, u, d string }{
		{"홍길동/인프라팀/서버파트", "홍길동", "인프라팀/서버파트"},
		{"홍길동", "홍길동", ""},
		{"홍길동／인프라팀", "홍길동", "인프라팀"},
		{" 홍길동 / 인프라팀 ", "홍길동", "인프라팀"},
	}
	for _, c := range cases {
		u, d := splitUserDept(c.in)
		if u != c.u || d != c.d {
			t.Errorf("%q: %q %q", c.in, u, d)
		}
	}
}

func TestPoolMerge(t *testing.T) {
	p := &Pool{}
	added, merged := p.Add("a.csv", []CSVItem{
		{No: "inc-1", User: "갑", Dept: "팀1", Detail: "옛 내용"},
		{No: "INC-2", User: "을"},
	})
	if added != 2 || merged != 0 {
		t.Fatalf("add1 %d %d", added, merged)
	}
	added, merged = p.Add("b.csv", []CSVItem{
		{No: " INC-1 ", User: "병", Dept: "", Detail: "새 내용"},
		{No: "INC-3"},
	})
	if added != 1 || merged != 1 {
		t.Fatalf("add2 %d %d", added, merged)
	}
	g, ok := p.Get("Inc-1")
	if !ok || g.User != "병" || g.Dept != "팀1" || g.Detail != "새 내용" {
		t.Errorf("merged %+v", g)
	}
	if _, ok := p.Get("nope"); ok {
		t.Error("unexpected")
	}
	fs := p.Files()
	if len(fs) != 2 || fs[0].Name != "a.csv" || fs[0].Count != 2 || fs[0].Sample.No != "inc-1" {
		t.Errorf("files %+v", fs)
	}
	// 같은 이름을 다시 붙이면 그 이름의 개수를 바꾼다
	p.Add("a.csv", []CSVItem{{No: "INC-9"}})
	fs = p.Files()
	if len(fs) != 2 || fs[0].Count != 1 {
		t.Errorf("replace %+v", fs)
	}
	p.Clear()
	if len(p.Files()) != 0 {
		t.Error("clear")
	}
	if _, ok := p.Get("INC-1"); ok {
		t.Error("clear items")
	}
}
