package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// setupTime 은 기준표 시간·과거 시간·공통 함수를 가진 서버를 준비한다.
// OS 재설치는 기준표에 30분, 장애 점검은 기준표에 없고 과거에 45분이 세 번 있다.
func setupTime(t *testing.T, common string) (*Server, *Store, *fakeExcel) {
	t.Helper()
	s, st, f := newTestServer(t)
	f.refs[2].Time = "30"
	hist := []HistRow{
		{Gubun: "인시던트관리", Detail: "장애 점검", Work: "a", No: "x1", Minutes: 45},
		{Gubun: "인시던트관리", Detail: "장애 점검", Work: "b", No: "x2", Minutes: 45},
		{Gubun: "인시던트관리", Detail: "장애 점검", Work: "c", No: "x3", Minutes: 20},
	}
	if err := st.SaveHistory(`C:\a\과거.xlsx`, "2026-12-20 09:00", hist); err != nil {
		t.Fatal(err)
	}
	st.Update(func(d *Data) {
		d.Refs = f.refs
		d.Settings = &Settings{Target: 450, TimeFormula: common, UsePhrases: true, UseHistory: true}
	})
	upload(t, s, "a.csv", csvBody("REQ1112222|홍길동/개발1팀|"+osDetail, "REQ1112223|김철수/개발2팀|서버 장애 점검 부탁드립니다"), 200)
	return s, st, f
}

func TestServerRowsTime(t *testing.T) {
	s, st, f := setupTime(t, "")
	out := rowsOf(t, s, "2026-12-18 REQ1112222\n2026-12-18 REQ1112223\n2026-12-18 REQ1112299")
	a, b, none := out.Rows[0], out.Rows[1], out.Rows[2]
	if a.Ref == nil || a.Ref.Detail != "OS 재설치" || a.Time != "30" || a.TimeFrom != "ref" {
		t.Errorf("기준표 시간 = %+v %q %q", a.Ref, a.Time, a.TimeFrom)
	}
	if b.Ref == nil || b.Ref.Detail != "장애 점검" || b.Time != "45" || b.TimeFrom != "past" {
		t.Errorf("과거 시간 = %+v %q %q", b.Ref, b.Time, b.TimeFrom)
	}
	if none.Time != "" || none.TimeFrom != "" {
		t.Errorf("시간 없음 = %q %q", none.Time, none.TimeFrom)
	}

	// 공통 함수는 기준표 시간 다음, 과거 시간 앞이다. 행을 고르지 못한 행에도 들어간다.
	st.Update(func(d *Data) { d.Settings.TimeFormula = "=INDEX(기준표!D:D,MATCH(D3,기준표!B:B,0))" })
	out = rowsOf(t, s, "2026-12-18 REQ1112222\n2026-12-18 REQ1112223\n2026-12-18 REQ1112299")
	common := "=INDEX(기준표!D:D,MATCH(D3,기준표!B:B,0))"
	if a, b, none := out.Rows[0], out.Rows[1], out.Rows[2]; a.Time != "30" || a.TimeFrom != "ref" ||
		b.Time != common || b.TimeFrom != "common" || none.Time != common || none.TimeFrom != "common" {
		t.Errorf("공통 함수 = %q/%q %q/%q %q/%q", a.Time, a.TimeFrom, b.Time, b.TimeFrom, none.Time, none.TimeFrom)
	}

	// 기준표 칸이 함수면 고치지 않은 함수 글 그대로 준다
	f.refs[2].Time = "=XLOOKUP(D3,기준표!B:B,기준표!D:D)"
	st.Update(func(d *Data) { d.Refs = f.refs })
	if a := rowsOf(t, s, "2026-12-18 REQ1112222").Rows[0]; a.Time != f.refs[2].Time || a.TimeFrom != "ref" {
		t.Errorf("기준표 함수 = %q %q", a.Time, a.TimeFrom)
	}
	// 화면이 보내는 JSON 이름
	js, _ := json.Marshal(out.Rows[0])
	for _, key := range []string{`"time":`, `"timeFrom":`} {
		if !strings.Contains(string(js), key) {
			t.Errorf("%s 없음: %s", key, js)
		}
	}
}

func TestServerStateRefTime(t *testing.T) {
	s, _, f := newTestServer(t)
	f.refs[2].Time = "30"
	f.sheet = RefSheet{Name: "기준표", Top: 1, Left: 1, Cells: [][]string{{"a", "b"}}}
	post(t, s, "/api/pick", map[string]string{"kind": "ref", "path": writeTemp(t, "기준표.xlsx")}, 200)
	st := get(t, s, "/api/state")
	refs := st["refs"].([]any)
	if refs[2].(map[string]any)["time"] != "30" || refs[0].(map[string]any)["time"] != nil {
		t.Errorf("refs = %v", refs)
	}
	if st["refSheet"] != "기준표" {
		t.Errorf("refSheet = %v", st["refSheet"])
	}
	// 다시 읽었는데 시트가 없으면 비운다
	f.sheet = RefSheet{}
	post(t, s, "/api/reload", map[string]string{"kind": "ref"}, 200)
	if got := get(t, s, "/api/state")["refSheet"]; got != "" {
		t.Errorf("refSheet = %v", got)
	}
}

func writeTemp(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	os.WriteFile(p, []byte("x"), 0o600)
	return p
}

func TestServerSlotsTime(t *testing.T) {
	s, st, f := setupTime(t, "")
	slot := func(ref any) map[string]any {
		return post(t, s, "/api/slots", map[string]any{"detail": osDetail, "template": f.refs[2].Template, "ref": ref}, 200)
	}
	// 화면이 보낸 time 은 믿지 않고 저장된 기준표에서 찾는다
	out := slot(RefRow{f.refs[2].Gubun, f.refs[2].Detail, f.refs[2].Template, "99", false})
	if out["time"] != "30" || out["timeFrom"] != "ref" || out["text"] == "" {
		t.Errorf("기준표 = %v", out)
	}
	out = slot(f.refs[1])
	if out["time"] != "45" || out["timeFrom"] != "past" {
		t.Errorf("과거 = %v", out)
	}
	st.Update(func(d *Data) { d.Settings.TimeFormula = "=F3" })
	if out = slot(f.refs[1]); out["time"] != "=F3" || out["timeFrom"] != "common" {
		t.Errorf("공통 = %v", out)
	}
	if out = slot(nil); out["time"] != "=F3" || out["timeFrom"] != "common" {
		t.Errorf("행 없음 = %v", out)
	}
	if out = slot(RefRow{"없는", "행", "OO", "", false}); out["time"] != "=F3" || out["timeFrom"] != "common" {
		t.Errorf("없는 행 = %v", out)
	}
}

func timeRow(no string, ref *RefRow, time any, from string) map[string]any {
	m := map[string]any{"date": "2026-12-18", "no": no, "user": "홍길동", "detail": osDetail, "ref": ref, "text": "web01 OS재설치", "timeFrom": from}
	if time != nil {
		m["time"] = time
	}
	return m
}

func TestServerGenerateTime(t *testing.T) {
	s, st, f := setupTime(t, "=F3")
	os_, check := st.Snapshot().Refs[2], st.Snapshot().Refs[1]
	gen := func(want int, rows ...map[string]any) map[string]any {
		t.Helper()
		return post(t, s, "/api/generate", map[string]any{"rows": rows}, want)
	}
	// 사용자가 쓴 분, 기준표 시간, 공통 함수, 비움, 필드 없음(옛 화면)
	gen(200,
		timeRow("REQ1110001", &os_, "45", ""),
		timeRow("REQ1110002", &os_, "30", "ref"),
		timeRow("REQ1110003", &check, "=F3", "common"),
		timeRow("REQ1110004", &check, "", ""),
		timeRow("REQ1110005", &os_, nil, ""),
		timeRow("REQ1110006", &check, nil, ""),
		timeRow("REQ1110007", &check, " 20분 ", ""),
	)
	var got []string
	for _, o := range f.written {
		got = append(got, o.Time)
	}
	if want := []string{"45", "30", "=F3", "", "30", "=F3", "20"}; !reflect.DeepEqual(got, want) {
		t.Errorf("쓴 시간 = %q, want %q", got, want)
	}

	// 학습: 사용자가 직접 넣은 분(출처가 빈 글)만 Learned.Minutes 로 남는다
	post(t, s, "/api/draft/clear", map[string]any{}, 200)
	st.Update(func(d *Data) { d.Learned = nil })
	acct := st.Snapshot().Refs[3]
	gen(200, timeRow("REQ1110011", &os_, "45", ""))
	gen(200, map[string]any{"date": "2026-12-18", "no": "REQ1110012", "detail": "계정 생성 부탁드립니다", "ref": &acct, "text": "x", "time": "30", "timeFrom": "ref"})
	l := st.Snapshot().Learned
	if len(l) != 2 || l[0].Detail != os_.Detail || l[0].Minutes != 45 || l[1].Detail != acct.Detail || l[1].Minutes != 0 {
		t.Errorf("학습 = %+v", l)
	}

	// 잘못된 시간과 출처는 400 이고 행 번호를 알린다
	for _, bad := range []any{"1시간", "-5", "1441", "=SUM(A1", `=WEBSERVICE("x")`, "='[a.xlsx]S'!A1", "abc"} {
		msg := gen(400, timeRow("REQ1110001", &os_, "30", ""), timeRow("REQ1110002", &os_, bad, ""))["error"].(string)
		if !strings.Contains(msg, "2번째 행") || strings.Contains(msg, "REQ") {
			t.Errorf("%v: %q", bad, msg)
		}
	}
	if msg := gen(400, timeRow("REQ1110001", &os_, "30", "몰라"))["error"].(string); !strings.Contains(msg, "1번째 행") {
		t.Errorf("출처 = %q", msg)
	}
}

func TestServerGenerateManual(t *testing.T) {
	s, st, f := setupTime(t, "")
	os_ := st.Snapshot().Refs[2]
	manual := func(no string, ref *RefRow, text string) map[string]any {
		return map[string]any{"date": "2026-12-18", "no": no, "manual": true, "ref": ref, "text": text, "user": "홍길동", "time": "60", "timeFrom": ""}
	}
	before := len(st.Snapshot().Learned)
	out := post(t, s, "/api/generate", map[string]any{"rows": []map[string]any{
		manual("", nil, "주간 회의 참석"),
		manual("  ", &os_, "서버 점검 보조"),
		manual("MEMO-1", nil, "문서 정리"),
	}}, 200)
	w := f.written
	if len(w) != 3 || w[0].No != "-" || w[1].No != "-" || w[2].No != "MEMO-1" || !w[0].Manual || w[0].Work != "주간 회의 참석" || w[0].Time != "60" {
		t.Fatalf("쓴 행 = %+v", w)
	}
	d := st.Snapshot()
	// 번호가 없거나 직접 더한 행은 쓴 번호 목록에 넣지 않는다
	if len(d.Known) != 0 {
		t.Errorf("번호 = %v", d.Known)
	}
	// 기준표 행을 고른 직접 행만 배운다
	if len(d.Learned) != before+1 || d.Learned[before].Detail != os_.Detail || d.Learned[before].Minutes != 60 || out["learned"] != 1.0 {
		t.Errorf("학습 = %+v %v", d.Learned, out["learned"])
	}
}

func TestServerGenerateOptionsAndWarnings(t *testing.T) {
	s, st, f := setupTime(t, "")
	os_ := st.Snapshot().Refs[2]
	one := func() map[string]any {
		return post(t, s, "/api/generate", map[string]any{"rows": []map[string]any{timeRow("REQ1110001", &os_, "30", "")}}, 200)
	}
	out := one()
	if f.opt.Target != 450 || f.opt.Ref != nil || len(out["warnings"].([]any)) != 0 || out["warning"] != nil {
		t.Errorf("기본 = %+v %v", f.opt, out)
	}
	st.Update(func(d *Data) {
		d.Settings.Target = 480
		d.RefSheet = &RefSheet{Name: "기준표", Top: 2, Left: 1, Cells: [][]string{{"x"}}}
	})
	f.warns = []string{"2번째 행: 처리시간을 비워 두었습니다. 함수 오류", "통계 경고"}
	out = one()
	if f.opt.Target != 480 || f.opt.Ref == nil || f.opt.Ref.Name != "기준표" || f.opt.Ref.Top != 2 {
		t.Errorf("옵션 = %+v", f.opt)
	}
	ws := out["warnings"].([]any)
	if len(ws) != 2 || ws[0] != f.warns[0] || !strings.Contains(out["warning"].(string), f.warns[0]) || !strings.Contains(out["warning"].(string), "통계 경고") {
		t.Errorf("경고 = %v / %v", ws, out["warning"])
	}
}

// 초안은 화면이 만든 행을 그대로 두므로 새 필드도 남는다.
func TestDraftKeepsTimeFields(t *testing.T) {
	s, _, _ := newTestServer(t)
	rows := []map[string]any{{"no": "", "manual": true, "time": "=F3", "timeFrom": "common"}, {"no": "REQ1112222", "time": "30", "timeFrom": "ref"}}
	post(t, s, "/api/draft", map[string]any{"text": "2026-12-18 REQ1112222", "rows": rows, "rev": 0}, 200)
	out := get(t, s, "/api/draft")
	got, _ := json.Marshal(out["rows"])
	want, _ := json.Marshal(rows)
	if string(got) != string(want) {
		t.Errorf("초안 행\n%s\n%s", got, want)
	}
}

// v0.2.0 이 만든 자료(기준표 시간·기준표 시트 없음)도 읽고, 옛 화면이 보낸 행도 받는다.
func TestOldDataAndClient(t *testing.T) {
	dir := t.TempDir()
	old := `{"refPath":"","histPath":"","refTime":"","histTime":"","refs":[{"gubun":"서비스 요청관리","detail":"OS 재설치","template":"OO 등 OO대 OO인프라 OS재설치 (OO)"}],"learned":[{"work":"os 재설치","gubun":"서비스 요청관리","detail":"OS 재설치","template":"OO 등 OO대 OO인프라 OS재설치 (OO)"}],"known":["REQ1"]}`
	p := filepath.Join(dir, "worklog-data.json")
	os.WriteFile(p, []byte(old), 0o600)
	st, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeExcel{}
	s := NewServer(st, f.api(), testToken, testHost, dir)
	if d := st.Snapshot(); d.RefSheet != nil || d.Refs[0].Time != "" || d.Cfg().Target != 450 {
		t.Errorf("옛 자료 = %+v", d)
	}
	if got := get(t, s, "/api/state"); got["refSheet"] != "" || len(got["refs"].([]any)) != 1 {
		t.Errorf("상태 = %v", got)
	}
	// 옛 화면은 time, timeFrom, manual 이 없고 ref 에 time 도 없다
	rows := `{"rows":[{"date":"2026-12-18","no":"REQ1112222","ref":{"gubun":"서비스 요청관리","detail":"OS 재설치","template":"OO 등 OO대 OO인프라 OS재설치 (OO)"},"text":"web01 OS재설치"}]}`
	if w := do(s, "POST", "/api/generate", rows, nil); w.Code != 200 {
		t.Fatalf("옛 화면 행 = %d %s", w.Code, w.Body)
	}
	if len(f.written) != 1 || f.written[0].Time != "" || f.written[0].Manual {
		t.Errorf("쓴 행 = %+v", f.written)
	}
}
