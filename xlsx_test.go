package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// 시험용 xlsx 는 모두 지어낸 자료다. 실제 회사 파일이 아니다.

const (
	xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	nsMain  = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	relBase = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
)

// zipOf 는 이름과 내용을 차례로 받아 zip 을 만든다.
func zipOf(t *testing.T, nameBody ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for i := 0; i+1 < len(nameBody); i += 2 {
		w, err := z.Create(nameBody[i])
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, nameBody[i+1])
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type testSheet struct{ name, state, data string } // data 는 <sheetData> 안쪽

// bookOf 는 시트와 공유 문자열(<si>...</si> 목록)로 xlsx 를 만든다.
func bookOf(t *testing.T, shared string, sheets ...testSheet) []byte {
	t.Helper()
	parts := []string{
		"_rels/.rels", xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + relBase + `officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/sharedStrings.xml", xmlHead + `<sst ` + nsMain + `>` + shared + `</sst>`,
	}
	list, rels := "", `<Relationship Id="rIdS" Type="`+relBase+`sharedStrings" Target="sharedStrings.xml"/>`
	for i, s := range sheets {
		state := ""
		if s.state != "" {
			state = ` state="` + s.state + `"`
		}
		// 파일 번호를 시트 순서와 거꾸로 둔다. 순서는 workbook.xml 을 따라야 한다.
		file := fmt.Sprintf("sheet%d.xml", len(sheets)-i)
		list += fmt.Sprintf(`<sheet name="%s" sheetId="%d"%s r:id="rId%d"/>`, s.name, i+1, state, i+1)
		rels += fmt.Sprintf(`<Relationship Id="rId%d" Type="%sworksheet" Target="worksheets/%s"/>`, i+1, relBase, file)
		parts = append(parts, "xl/worksheets/"+file, xmlHead+`<worksheet `+nsMain+`><dimension ref="A1"/><sheetData>`+s.data+`</sheetData></worksheet>`)
	}
	parts = append(parts,
		"xl/workbook.xml", xmlHead+`<workbook `+nsMain+`><sheets>`+list+`</sheets></workbook>`,
		"xl/_rels/workbook.xml.rels", xmlHead+`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+rels+`</Relationships>`)
	return zipOf(t, parts...)
}

func inl(ref, text string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "_x000D_")
	return `<c r="` + ref + `" t="inlineStr"><is><t xml:space="preserve">` + r.Replace(text) + `</t></is></c>`
}

// xlsxBody 는 csvBody 와 같은 자료를 xlsx 로 만든다.
func xlsxBody(t *testing.T, rows ...string) string {
	t.Helper()
	data := `<row r="1">` + inl("A1", "인시던트 목록") + `</row><row r="2">` + inl("A2", "머리글") + `</row>`
	for i, r := range rows {
		f, n := strings.Split(r, "|"), i+3
		data += fmt.Sprintf(`<row r="%d">`, n)
		for j, col := range []string{"C", "H", "K"} {
			if f[j] != "" {
				data += inl(fmt.Sprintf("%s%d", col, n), f[j])
			}
		}
		data += `</row>`
	}
	return string(bookOf(t, "", testSheet{"목록", "", data}))
}

func readOK(t *testing.T, b []byte) ([]CSVItem, int, string) {
	t.Helper()
	items, skipped, sheet, err := ReadIncidentFile(b)
	if err != nil {
		t.Fatalf("읽기 실패: %v", err)
	}
	return items, skipped, sheet
}

func TestXLSXSameAsCSV(t *testing.T) {
	rows := []string{
		"REQ1112222|홍길동/개발1팀/서버파트|" + osDetail,
		"REQ1112223|김철수|쉼표, \"\"따옴표\"\" <꺾쇠> & 기호",
		"|이름/부서|번호 없음",
		"REQ1112224|이영희／개발3팀|",
		" REQ1112225 | 박민수 / 운영팀 |  앞뒤 공백\r\n둘째 줄\r셋째 줄  ",
	}
	fromCSV, skipCSV, _ := readOK(t, []byte(csvBody(rows...)))
	rows[1] = strings.ReplaceAll(rows[1], `""`, `"`) // CSV 의 "" 는 " 하나다
	fromXLSX, skipXLSX, _ := readOK(t, []byte(xlsxBody(t, rows...)))
	if len(fromCSV) != 4 || skipCSV != 1 {
		t.Fatalf("CSV %d건 건너뜀 %d", len(fromCSV), skipCSV)
	}
	if !reflect.DeepEqual(fromCSV, fromXLSX) || skipCSV != skipXLSX {
		t.Errorf("CSV 와 xlsx 가 다름\nCSV  %d %+v\nxlsx %d %+v", skipCSV, fromCSV, skipXLSX, fromXLSX)
	}
}

// 빈 칸과 빈 줄은 XML 에 없다. 순서가 아니라 주소로 자리를 맞춘다.
func TestXLSXUsesCellAddress(t *testing.T) {
	data := `<row r="2">` + inl("C2", "REQ0000002") + `</row>` + // 2번째 줄은 머리글 자리다
		`<row r="7">` + inl("C7", "REQ0000007") + inl("K7", "상세") + inl("AK7", "먼 칸") + `</row>`
	items, skipped, _ := readOK(t, bookOf(t, "", testSheet{"s", "", data}))
	if len(items) != 1 || skipped != 0 || items[0] != (CSVItem{No: "REQ0000007", Detail: "상세"}) {
		t.Errorf("items %+v skipped %d", items, skipped)
	}
}

// 주소를 쓰지 않는 파일은 차례대로 센다.
func TestXLSXWithoutAddress(t *testing.T) {
	c := func(s string) string { return `<c t="inlineStr"><is><t>` + s + `</t></is></c>` }
	data := `<row/><row/><row><c/><c/>` + c("REQ0000003") + `<c/><c/><c/><c/>` + c("갑/팀") + `<c/><c/>` + c("상세") + `</row>`
	items, _, _ := readOK(t, bookOf(t, "", testSheet{"s", "", data}))
	if len(items) != 1 || items[0] != (CSVItem{No: "REQ0000003", User: "갑", Dept: "팀", Detail: "상세"}) {
		t.Errorf("items %+v", items)
	}
}

func TestXLSXCellKinds(t *testing.T) {
	shared := `<si><t>안 씀</t></si>` +
		`<si><r><rPr><b/></rPr><t xml:space="preserve">굵은 </t></r><r><t>글자</t></r><rPh sb="0" eb="1"><t>발음</t></rPh></si>` +
		`<si><t>첫 줄_x000D_
둘째 줄 _x005F_x000D_</t></si>`
	data := `<row r="3"><c r="C3"><v>1112222</v></c><c r="H3" t="str"><f>A1&amp;B1</f><v>갑/팀</v></c><c r="K3" t="s"><v>1</v></c></row>` +
		`<row r="4"><c r="C4"><v>1.112223E6</v></c><c r="K4" t="s"><v>2</v></c></row>` +
		`<row r="5"><c r="C5" t="b"><v>1</v></c><c r="K5"><v>0.1</v></c></row>` +
		`<row r="6" spans="1:11"><c r="A6" s="3"/><c r="C6" s="3"/></row>` // 서식만 있는 빈 줄은 건너뛴 줄로 세지 않는다
	items, skipped, _ := readOK(t, bookOf(t, shared, testSheet{"s", "", data}))
	want := []CSVItem{
		{No: "1112222", User: "갑", Dept: "팀", Detail: "굵은 글자"},
		{No: "1112223", Detail: "첫 줄\n둘째 줄 _x000D_"},
		{No: "TRUE", Detail: "0.1"},
	}
	if !reflect.DeepEqual(items, want) || skipped != 0 {
		t.Errorf("got  %+v (건너뜀 %d)\nwant %+v", items, skipped, want)
	}
}

// 접두어(x:)를 쓰는 파일, 절대 경로 Target, 대소문자가 다른 파일 이름도 읽는다.
func TestXLSXOtherWriters(t *testing.T) {
	b := zipOf(t,
		"_rels/.rels", `<Relationships><Relationship Id="a" Type="`+relBase+`officeDocument" Target="/xl/Book.xml"/></Relationships>`,
		`xl\_rels\book.xml.rels`, `<Relationships><Relationship Id="w" Type="http://purl.oclc.org/ooxml/officeDocument/relationships/worksheet" Target="/xl/worksheets/Data.xml"/></Relationships>`,
		"xl/book.xml", `<x:workbook xmlns:x="m" xmlns:r="q"><x:sheets><x:sheet name="d" r:id="w"/></x:sheets></x:workbook>`,
		"xl/worksheets/data.xml", `<x:worksheet xmlns:x="m"><x:sheetData><x:row r="3"><x:c r="c3" t="inlineStr"><x:is><x:t>REQ0000003</x:t></x:is></x:c></x:row></x:sheetData></x:worksheet>`)
	items, _, _ := readOK(t, b)
	if len(items) != 1 || items[0].No != "REQ0000003" {
		t.Errorf("items %+v", items)
	}
}

func TestXLSXPicksSheet(t *testing.T) {
	row := func(no string) string { return `<row r="3">` + inl("C3", no) + `</row>` }
	cases := []struct {
		name, no, sheet string
		sheets          []testSheet
	}{
		{"시트 하나는 이름을 알리지 않는다", "REQ1000001", "", []testSheet{{"목록", "", row("REQ1000001")}}},
		{"숨은 시트는 보지 않는다", "REQ1000002", "", []testSheet{{"옛것", "hidden", row("REQ1000001")}, {"옛것2", "veryHidden", row("REQ1000009")}, {"목록", "", row("REQ1000002")}}},
		{"번호가 있는 시트를 고른다", "REQ1000003", "목록", []testSheet{{"요약", "", row("합계")}, {"목록", "", row("REQ1000003")}}},
		{"빈 시트는 넘긴다", "REQ1000004", "목록", []testSheet{{"표지", "", ""}, {"목록", "", row("REQ1000004")}}},
		{"번호 모양이 다르면 첫 시트", "INC-1", "가", []testSheet{{"가", "", row("INC-1")}, {"나", "", row("INC-2")}}},
	}
	for _, c := range cases {
		items, _, sheet := readOK(t, bookOf(t, "", c.sheets...))
		if len(items) != 1 || items[0].No != c.no || sheet != c.sheet {
			t.Errorf("%s: %+v 시트 %q", c.name, items, sheet)
		}
	}
}

func utf16Bytes(s string) string { return string(utf16le(s, false)) }

func TestIncidentFileErrors(t *testing.T) {
	good := bookOf(t, "", testSheet{"s", "", `<row r="3">` + inl("C3", "REQ0000003") + `</row>`})
	locked := bytes.ReplaceAll(good, []byte("PK\x01\x02"), []byte("PK\x01\x02")) // 복사본
	for i := 0; i+10 < len(locked); i++ {                                        // zip 자체 암호 표시(범용 플래그 0번 비트)
		if string(locked[i:i+4]) == "PK\x01\x02" {
			locked[i+8] |= 1
		}
	}
	const ole = "\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1"
	pad := strings.Repeat("\x00", 600)
	cases := []struct{ name, body, want string }{
		{"보안 파일", "\x9bDRM\x00\x01\x02", "보안(DRM)"},
		{"암호 건 엑셀", ole + pad + utf16Bytes("EncryptedPackage"), "암호"},
		{"옛 xls", ole + pad + utf16Bytes("Workbook"), ".xls"},
		{"알 수 없는 OLE", ole + pad, "보안(DRM)"},
		{"HTML 표", "\r\n<html><body><table><tr><td>a,b,c</td></tr></table></body></html>", "웹 페이지"},
		{"HTML BOM", "\xEF\xBB\xBF<!DOCTYPE html>\n<table>", "웹 페이지"},
		{"XML 스프레드시트", `<?xml version="1.0"?><Workbook/>`, "웹 페이지"},
		{"잘린 xlsx", string(good[:len(good)/2]), "손상"},
		{"zip 암호", string(locked), "보안(DRM)"},
		{"엑셀이 아닌 zip", string(zipOf(t, "a.txt", "x")), "엑셀 파일(.xlsx)이 아닙니다"},
		{"워드 문서", string(zipOf(t, "_rels/.rels", `<Relationships><Relationship Type="`+relBase+`officeDocument" Target="word/document.xml"/></Relationships>`, "word/document.xml", "<document/>")), "엑셀 파일(.xlsx)이 아닙니다"},
		{"xlsb", string(zipOf(t, "_rels/.rels", `<Relationships><Relationship Type="`+relBase+`officeDocument" Target="xl/workbook.bin"/></Relationships>`, "xl/workbook.bin", "\x01")), ".xlsb"},
		{"번호 없음", string(bookOf(t, "", testSheet{"s", "", `<row r="3">` + inl("A3", "x") + `</row>`})), "C열에 번호"},
		{"숨은 시트뿐", string(bookOf(t, "", testSheet{"s", "hidden", `<row r="3">` + inl("C3", "REQ0000003") + `</row>`})), "C열에 번호"},
		{"깨진 XML", string(bookOf(t, "", testSheet{"s", "", `<row r="3"><c`})), "손상"},
		{"없는 공유 문자열", string(bookOf(t, "", testSheet{"s", "", `<row r="3"><c r="C3" t="s"><v>5</v></c></row>`})), "손상"},
		{"끝없이 겹친 XML", string(bookOf(t, "", testSheet{"s", "", strings.Repeat("<a>", 100000)})), "손상"},
	}
	for _, c := range cases {
		items, _, _, err := ReadIncidentFile([]byte(c.body))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v (%d건), want %q", c.name, err, len(items), c.want)
		}
	}
}

// 작게 눌린 큰 파일은 한도에서 멈춘다.
func TestXLSXSizeLimit(t *testing.T) {
	old := xlsxMaxUnpacked
	defer func() { xlsxMaxUnpacked = old }()
	xlsxMaxUnpacked = 1 << 20
	big := strings.Repeat(" ", 2<<20)
	row := `<row r="3"><c r="C3" t="s"><v>0</v></c></row>`
	for name, b := range map[string][]byte{
		"시트":     bookOf(t, `<si><t>REQ0000003</t></si>`, testSheet{"s", "", big + row}),
		"공유 문자열": bookOf(t, big+`<si><t>REQ0000003</t></si>`, testSheet{"s", "", row}),
	} {
		if _, _, _, err := ReadIncidentFile(b); err == nil || !strings.Contains(err.Error(), "너무 큽니다") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// 꼬리표 하나가 지나치게 크면 메모리를 다 쓰기 전에 멈춘다.
func TestXLSXTokenLimit(t *testing.T) {
	b := bookOf(t, "", testSheet{"s", "", `<row ` + strings.Repeat(`a="" `, 4<<20) + `/><row r="3">` + inl("C3", "REQ0000003") + `</row>`})
	if _, _, _, err := ReadIncidentFile(b); err == nil || !strings.Contains(err.Error(), "너무 큽니다") {
		t.Errorf("%v", err)
	}
}

// 다른 프로그램이 만든 파일도 원본 CSV 와 같아야 한다. testdata 의 셋은 같은 가상 자료다.
func TestXLSXFromRealWriters(t *testing.T) {
	read := func(name string) []byte {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	want, skipped, _ := readOK(t, read("incident.csv"))
	if len(want) != 5 || skipped != 1 {
		t.Fatalf("CSV %d건, 건너뜀 %d", len(want), skipped)
	}
	for _, name := range []string{"incident_openpyxl.xlsx", "incident_libreoffice.xlsx"} {
		got, n, _ := readOK(t, read(name))
		if !reflect.DeepEqual(got, want) || n != skipped {
			t.Errorf("%s 건너뜀 %d\ngot  %+v\nwant %+v", name, n, got, want)
		}
	}
}

// 확장자가 아니라 내용으로 가린다. CSV 와 xlsx 를 섞어 붙여도 하나로 합친다.
func TestServerXLSX(t *testing.T) {
	s, _, _ := newTestServer(t)
	upload(t, s, "11월.csv", csvBody("REQ1112222|홍길동/개발1팀|점검", "REQ1112223|김철수/개발2팀|교체"), 200)
	out := upload(t, s, "12월.xlsx", xlsxBody(t, "REQ1112223|김철수/개발3팀|", "REQ1112224|이영희/개발1팀|"+osDetail), 200)
	if out["added"] != 1.0 || out["merged"] != 1.0 || out["total"] != 3.0 || out["sheet"] != "" {
		t.Errorf("xlsx 첨부 = %v", out)
	}
	if it, _ := s.pool.Get("REQ1112223"); it.Dept != "개발3팀" || it.Detail != "교체" {
		t.Errorf("합친 값 = %+v", it)
	}
	out = upload(t, s, "이름만.xlsx", csvBody("REQ1112225|박민수|생성"), 200)
	if out["total"] != 4.0 {
		t.Errorf("내용이 CSV 인 xlsx = %v", out)
	}
	upload(t, s, "보안.xlsx", "\x9bDRM\x00\x01", 400)
	if st := get(t, s, "/api/state"); st["total"] != 4.0 || len(st["files"].([]any)) != 3 {
		t.Errorf("실패한 첨부가 목록을 바꿈: %v", st)
	}
	if got := rowsOf(t, s, "2026-12-18 REQ1112224"); !got.Rows[0].Found || got.Rows[0].User != "이영희" || got.Rows[0].Detail != osDetail {
		t.Errorf("행 = %+v", got.Rows)
	}
}

func TestXLSXLarge(t *testing.T) {
	var sb, ss strings.Builder
	const n = 30000
	for i := range n {
		fmt.Fprintf(&ss, `<si><t>상세 %d %s</t></si>`, i, base64.StdEncoding.EncodeToString([]byte(strings.Repeat(fmt.Sprint(i), 40))))
		fmt.Fprintf(&sb, `<row r="%d">%s<c r="K%d" t="s"><v>%d</v></c></row>`, i+3, inl(fmt.Sprintf("C%d", i+3), fmt.Sprintf("REQ%07d", i)), i+3, i)
	}
	b := bookOf(t, ss.String(), testSheet{"s", "", sb.String()})
	start := time.Now()
	items, _, _ := readOK(t, b)
	if len(items) != n || !strings.HasPrefix(items[n-1].Detail, fmt.Sprintf("상세 %d ", n-1)) {
		t.Errorf("%d건", len(items))
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("%v 걸림", d)
	}
}
