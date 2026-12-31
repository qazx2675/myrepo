package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var importNow = time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)

const importHead = "날짜\t인프라구분\t구분\t세부내용\t작업내용\t처리시간\t요청자\t부서\t구분(인시던트)\t상태\t참고"

func TestImportKeepsBlanksAndBlankLines(t *testing.T) {
	text := "\uFEFF" + importHead + "\r\n" +
		"2026-12-30\t\t서비스 요청관리\t계정 생성\t  계정 생성 (서버)  \t\t홍길동\t\tREQ1112222\t\t추정 / 시간 없음\r\n" +
		"\t\t\t\t\t\t\t\t\r\n" +
		"2026. 12. 31.\tOO\t\t\t\"두 줄\n작업\"\t30\t\t\t\r\n\r\n\r\n"
	rows, warn, err := ReadImport([]byte(text), true, importNow)
	if err != nil || warn != "" || len(rows) != 3 {
		t.Fatalf("rows=%d warn=%q err=%v", len(rows), warn, err)
	}
	a := rows[0]
	if a.Work != "  계정 생성 (서버)  " || a.Infra != "" || a.Time != "" || a.Dept != "" || !a.Unsure || a.Note != "추정 / 시간 없음" {
		t.Errorf("첫 행 %+v", a)
	}
	if rows[1] != (ImportRow{}) {
		t.Errorf("빈 줄 %+v", rows[1])
	}
	if c := rows[2]; c.Date != "2026-12-31" || c.Work != "두 줄 작업" || c.Time != "30" || c.Infra != "OO" {
		t.Errorf("셋째 %+v", c)
	}
}

func TestImportQuotesStayLiteral(t *testing.T) {
	rows, _, err := ReadImport([]byte("2026-12-30\tA\tB\tC\t\"web01\" 재시작\t10\tu\td\tREQ1\n"), true, importNow)
	if err != nil || len(rows) != 1 || rows[0].Work != `"web01" 재시작` {
		t.Fatalf("%+v %v", rows, err)
	}
}

func TestImportErrorsAndWarnings(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"", "넣을 내용이 없습니다"},
		{importHead + "\n", "넣을 내용이 없습니다"},
		{"REQ1112222\nREQ1112223\n", "칸이 나뉘지 않았습니다"},
		{strings.Repeat("2026-12-30\ta\n", maxRows+1), "너무 많습니다"},
	} {
		if _, _, err := ReadImport([]byte(c.text), true, importNow); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%.30q: %v, want %s", c.text, err, c.want)
		}
	}
	if _, warn, err := ReadImport([]byte("서버\t계정\n"), true, importNow); err != nil || !strings.Contains(warn, "첫 열") {
		t.Errorf("warn=%q err=%v", warn, err)
	}
	if _, _, err := ReadImport(append(bytes.Clone(oleMagic), 0, 0), false, importNow); err != errImportLocked {
		t.Errorf("OLE: %v", err)
	}
}

func TestImportDate(t *testing.T) {
	for in, want := range map[string]string{
		"2026-12-30": "2026-12-30", "2026/1/2": "2026-01-02", "26.12.30": "2026-12-30", "12/30": "2026-12-30",
		"12월 30일": "2026-12-30", "20261230": "2026-12-30", "46386": "2026-12-30", "2026-12-30 (수)": "2026-12-30",
		"": "", "어제": "어제", "2026-13-40": "2026-13-40",
	} {
		if got := importDate(in, 2026); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

func testXLSX(t *testing.T, sheet string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, body := range map[string]string{
		"_rels/.rels":                `<Relationships><Relationship Id="r1" Type="http://x/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            `<workbook xmlns:r="r"><sheets><sheet name="s" r:id="r1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="r1" Type="http://x/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData>` + sheet + `</sheetData></worksheet>`,
	} {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(body))
	}
	z.Close()
	return b.Bytes()
}

func TestImportXLSX(t *testing.T) {
	str := func(ref, v string) string { return `<c r="` + ref + `" t="inlineStr"><is><t>` + v + `</t></is></c>` }
	sheet := `<row r="1">` + str("A1", "날짜") + str("B1", "인프라구분") + str("K1", "날짜") + `</row>` +
		`<row r="2"><c r="A2"><v>46386</v></c>` + str("E2", "작업") + `<c r="F2"><v>30</v></c><c r="K2"><v>46386</v></c></row>` +
		`<row r="4">` + str("I4", "REQ9") + `</row><row r="9"/>`
	rows, _, err := ReadImport(testXLSX(t, sheet), false, importNow)
	if err != nil || len(rows) != 3 {
		t.Fatalf("%+v %v", rows, err)
	}
	// K 열은 제목이 참고가 아니면(만든 파일의 통계 자리) 읽지 않는다
	if rows[0].Date != "2026-12-30" || rows[0].Work != "작업" || rows[0].Time != "30" || rows[0].Note != "" {
		t.Errorf("%+v", rows[0])
	}
	if rows[1] != (ImportRow{}) || rows[2].No != "REQ9" {
		t.Errorf("%+v %+v", rows[1], rows[2])
	}
}

func TestServerImportAndGenerate(t *testing.T) {
	s, st, f := newTestServer(t)
	if err := st.Update(func(d *Data) { d.Refs = testRefs() }); err != nil {
		t.Fatal(err)
	}
	ref := testRefs()[0]
	w := do(s, "POST", "/api/import?paste=1", "2026-12-30\t\t"+ref.Gubun+"\t"+ref.Detail+"\t작업\t\t\t\tREQ7\n", nil)
	var got struct{ Rows []ImportRow }
	if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != 200 || err != nil || len(got.Rows) != 1 || got.Rows[0].Ref == nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	empty := ""
	raw := func(m map[string]any) map[string]any { m["raw"], m["manual"], m["time"] = true, true, &empty; return m }
	post(t, s, "/api/generate", map[string]any{"rows": []any{
		raw(map[string]any{"date": "2026-12-30", "gubun": "없는 구분", "sub": "없는 세부", "text": "  그대로  "}),
		raw(map[string]any{}),
		raw(map[string]any{"date": "어제", "no": "REQ7", "gubun": ref.Gubun, "sub": ref.Detail, "ref": ref, "text": "작업"}),
	}}, 200)
	a, b, c := f.written[0], f.written[1], f.written[2]
	if a.Work != "  그대로  " || a.Gubun != "없는 구분" || a.Detail != "없는 세부" || a.No != "" || a.Infra != "" || !a.Raw {
		t.Errorf("a %+v", a)
	}
	if !b.blank() || a.blank() {
		t.Errorf("빈 줄 %+v", b)
	}
	if c.Date != "어제" || c.No != "REQ7" || c.Gubun != ref.Gubun {
		t.Errorf("c %+v", c)
	}
	if known := st.Snapshot().Known; len(known) != 1 || known[0] != "REQ7" {
		t.Errorf("Known %v", known)
	}
}

func TestServerIncidentDetailForRawRows(t *testing.T) {
	s, _, _ := newTestServer(t)
	s.pool.Add("a.csv", []CSVItem{{No: "REQ7", Detail: "K열 내용"}})
	got := post(t, s, "/api/incident", map[string]any{"nos": []string{" req7 ", "REQ8"}}, 200)
	if d := got["details"].(map[string]any); len(d) != 1 || d["REQ7"] != "K열 내용" {
		t.Fatalf("%v", got)
	}
	post(t, s, "/api/draft", map[string]any{"rev": 0, "text": "", "rows": []any{map[string]any{"key": "m1", "manual": true, "raw": true, "no": "REQ7"}}}, 200)
	d, err := s.draft.Load()
	if err != nil || len(d.Items) != 1 || d.Items[0].Detail != "K열 내용" {
		t.Fatalf("%+v %v", d, err)
	}
}
