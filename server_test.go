package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testToken = "tok-test"
	testHost  = "127.0.0.1:5555"
)

// fakeExcel 은 엑셀 없이 부른 값을 기록한다.
type fakeExcel struct {
	refs    []RefRow
	hist    []HistRow
	err     error
	written []OutRow
	hold    chan struct{} // 있으면 닫힐 때까지 쓰기를 멈춘다
	started chan struct{}
}

func (f *fakeExcel) api() ExcelAPI {
	return ExcelAPI{
		ReadReference: func(string) ([]RefRow, error) { return f.refs, f.err },
		ReadHistory:   func(string) ([]HistRow, error) { return f.hist, f.err },
		WriteResult: func(_, dir string, rows []OutRow, _ time.Time) (string, error) {
			if f.hold != nil {
				close(f.started)
				<-f.hold
			}
			if f.err != nil {
				return "", f.err
			}
			f.written = rows
			return filepath.Join(dir, "업무량_20261222_101112.xlsx"), nil
		},
	}
}

func newTestServer(t *testing.T) (*Server, *Store, *fakeExcel) {
	t.Helper()
	dir := t.TempDir()
	st, err := OpenStore(filepath.Join(dir, "worklog-data.json"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeExcel{refs: testRefs(), hist: []HistRow{{Gubun: "인시던트관리", Detail: "장애 점검", Work: "x", No: "req-1002"}}}
	s := NewServer(st, f.api(), testToken, testHost, dir)
	s.pickFile = func(string, string) (string, error) { t.Error("파일 창이 열림"); return "", nil }
	s.openPath = func(string, bool) error { t.Error("파일을 엶"); return nil }
	return s, st, f
}

func do(s http.Handler, method, path, body string, edit func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = testHost
	r.Header.Set("X-Token", testToken)
	r.Header.Set("Origin", "http://"+testHost)
	if edit != nil {
		edit(r)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

// post 는 요청을 보내고 상태 코드를 확인한 뒤 JSON 을 돌려준다.
func post(t *testing.T, s http.Handler, path string, body any, want int) map[string]any {
	t.Helper()
	b, _ := json.Marshal(body)
	w := do(s, "POST", path, string(b), nil)
	if w.Code != want {
		t.Fatalf("%s = %d, want %d: %s", path, w.Code, want, w.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s 응답이 JSON 이 아님: %s", path, w.Body)
	}
	return out
}

func TestServerGuards(t *testing.T) {
	s, _, _ := newTestServer(t)
	cases := []struct {
		name, method, path string
		edit               func(*http.Request)
		want               int
	}{
		{"정상", "GET", "/api/state", nil, 200},
		{"토큰 없음", "GET", "/api/state", func(r *http.Request) { r.Header.Del("X-Token") }, 403},
		{"토큰 틀림", "POST", "/api/heartbeat", func(r *http.Request) { r.Header.Set("X-Token", "x") }, 403},
		{"없는 API 도 토큰 필요", "GET", "/api/none", func(r *http.Request) { r.Header.Del("X-Token") }, 403},
		{"Host 틀림", "GET", "/api/state", func(r *http.Request) { r.Host = "evil.test:5555" }, 403},
		{"화면도 Host 확인", "GET", "/", func(r *http.Request) { r.Host = "evil.test:5555" }, 403},
		{"Origin 틀림", "POST", "/api/heartbeat", func(r *http.Request) { r.Header.Set("Origin", "http://evil.test") }, 403},
		{"Origin null", "POST", "/api/heartbeat", func(r *http.Request) { r.Header.Set("Origin", "null") }, 403},
		{"화면은 토큰 불필요", "GET", "/", func(r *http.Request) { r.Header.Del("X-Token"); r.Header.Del("Origin") }, 200},
		{"없는 파일", "GET", "/server.go", nil, 404},
	}
	for _, p := range []string{"pick", "reload", "parse", "slots", "generate", "open", "heartbeat", "closing"} {
		cases = append(cases, struct {
			name, method, path string
			edit               func(*http.Request)
			want               int
		}{"GET " + p, "GET", "/api/" + p, nil, 405})
	}
	for _, c := range cases {
		w := do(s, c.method, c.path, "{}", c.edit)
		if w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		}
		h := w.Header()
		if csp := h.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || strings.Contains(csp, "unsafe") {
			t.Errorf("%s: CSP %q", c.name, csp)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: 보안 헤더 없음 %v", c.name, h)
		}
		if h.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: CORS 헤더가 있음", c.name)
		}
	}
}

func TestServerBodyLimit(t *testing.T) {
	s, _, _ := newTestServer(t)
	post(t, s, "/api/parse", map[string]string{"text": strings.Repeat("가", 1<<20)}, 413)
	if w := do(s, "POST", "/api/parse", "{깨짐", nil); w.Code != 400 {
		t.Errorf("깨진 JSON = %d", w.Code)
	}
}

func TestServerPick(t *testing.T) {
	s, st, f := newTestServer(t)
	path := filepath.Join(t.TempDir(), "기준표.xlsx")
	os.WriteFile(path, []byte("x"), 0o600)

	s.pickFile = func(kind, _ string) (string, error) {
		if kind != "ref" {
			t.Errorf("kind = %q", kind)
		}
		return path, nil
	}
	out := post(t, s, "/api/pick", map[string]string{"kind": "ref"}, 200)
	ref := out["ref"].(map[string]any)
	if ref["path"] != path || ref["count"] != 4.0 || ref["time"] == "" || ref["missing"] != false || len(out["refs"].([]any)) != 4 {
		t.Errorf("상태 = %v", out)
	}

	// 취소하면 그대로다
	s.pickFile = func(string, string) (string, error) { return "", nil }
	if out := post(t, s, "/api/pick", map[string]string{"kind": "ref"}, 200); out["cancelled"] != true {
		t.Errorf("취소 = %v", out)
	}
	if st.Snapshot().RefPath != path {
		t.Error("취소했는데 경로가 바뀜")
	}

	// 직접 입력한 경로. 탐색기의 "경로로 복사"는 따옴표를 붙인다
	s.pickFile = func(string, string) (string, error) { t.Error("창이 열림"); return "", nil }
	post(t, s, "/api/pick", map[string]string{"kind": "hist", "path": ` "` + path + `" `}, 200)
	if d := st.Snapshot(); d.HistPath != path || len(d.Hist) != 1 || d.HistTime == "" {
		t.Errorf("과거 업무량 = %+v", d)
	}
	for _, bad := range []string{"기준표.xlsx", "http://a.test/b.xlsx", `C:\a\b.exe`} {
		post(t, s, "/api/pick", map[string]string{"kind": "ref", "path": bad}, 400)
	}
	post(t, s, "/api/pick", map[string]string{"kind": "x"}, 400)

	// 읽기 오류면 이전 자료를 둔다
	f.err = errors.New("제목 행을 찾지 못했습니다")
	if out := post(t, s, "/api/reload", map[string]string{"kind": "ref"}, 502); out["error"] != "제목 행을 찾지 못했습니다" {
		t.Errorf("오류 = %v", out)
	}
	if len(st.Snapshot().Refs) != 4 {
		t.Error("오류 뒤 기준표가 사라짐")
	}

	// 파일이 없어지면 알린다
	os.Remove(path)
	w := do(s, "GET", "/api/state", "", nil)
	var state struct{ Ref, Hist fileState }
	json.Unmarshal(w.Body.Bytes(), &state)
	if !state.Ref.Missing || !state.Hist.Missing || state.Ref.Count != 4 {
		t.Errorf("없어진 파일 = %+v", state)
	}
}

func TestServerReloadWithoutPath(t *testing.T) {
	s, _, _ := newTestServer(t)
	post(t, s, "/api/reload", map[string]string{"kind": "ref"}, 400)
}

const twoSummary = `[업무량요약 v1]
날짜: 2026-12-18
인시던트: REQ-1001
제목: 제목
요청자: 홍길동
부서: 개발1팀
작업내용: web01 등 12대 Rocky 8.10 재설치 완료
출처: 상세
---
날짜: 확인 필요
인시던트: REQ-1002
작업내용: 확인 필요
출처: 없음
`

func TestServerParse(t *testing.T) {
	s, st, f := newTestServer(t)
	st.Update(func(d *Data) { d.Refs, d.Hist, d.Known = f.refs, f.hist, []string{"REQ-1003"} })
	parse := func(text string) []parsedItem {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"text": text})
		w := do(s, "POST", "/api/parse", string(b), nil)
		var out struct{ Items []parsedItem }
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return out.Items
	}
	it := parse(twoSummary)
	if len(it) != 2 {
		t.Fatalf("%d건", len(it))
	}
	a, b := it[0], it[1]
	if a.No != "REQ-1001" || a.Ref == nil || a.Ref.Detail != "OS 재설치" || len(a.Slots) != len(a.Values) || len(a.Parts) != len(a.Slots)+1 || a.Values[0] != "web01" || a.Duplicate {
		t.Errorf("첫 건 = %+v", a)
	}
	// 작업내용이 "확인 필요"면 제안도 추출도 없다. 과거 업무량 번호는 대소문자를 가리지 않는다
	if b.Suggestion.Row != -1 || b.Ref != nil || len(b.Values) != 0 || b.Work != "" || !b.Duplicate || !b.DupPast || b.DupPaste {
		t.Errorf("둘째 건 = %+v", b)
	}
	if x := parse(strings.ReplaceAll(twoSummary, "REQ-1002", "REQ-1001")); !x[0].DupPaste || !x[1].DupPaste || x[0].DupPast {
		t.Errorf("붙여넣기 안 중복 = %+v", x)
	}
	if x := parse(strings.ReplaceAll(twoSummary, "REQ-1002", "REQ-1003")); !x[1].DupPast {
		t.Error("이미 만든 번호 경고가 없음")
	}
	if out := post(t, s, "/api/parse", map[string]string{"text": "아무 글"}, 400); !strings.Contains(out["error"].(string), "업무량요약 v1 형식이 아닙니다") {
		t.Errorf("%v", out)
	}
	post(t, s, "/api/parse", map[string]string{"text": summaryHeader}, 400)
}

func TestServerSlots(t *testing.T) {
	s, _, _ := newTestServer(t)
	out := post(t, s, "/api/slots", map[string]string{"work": "db03 교체 완료", "template": "OO 등 OO대 교체"}, 200)
	if v := out["values"].([]any); len(v) != 2 || v[0] != "db03" || v[1] != "1" {
		t.Errorf("%v", out)
	}
	out = post(t, s, "/api/slots", map[string]string{"work": needCheck, "template": "점검"}, 200)
	if v, ok := out["values"].([]any); !ok || len(v) != 0 || len(out["parts"].([]any)) != 1 {
		t.Errorf("자리 없는 양식 = %v", out)
	}
}

func TestServerGenerate(t *testing.T) {
	s, st, f := newTestServer(t)
	st.Update(func(d *Data) { d.Refs, d.Known = f.refs, []string{"REQ-1"} })
	os_ := f.refs[2] // 서비스 요청관리, OS 재설치
	parts, slots := SplitTemplate(os_.Template)
	values := ExtractValues("web01 등 12대 Rocky 8.10 재설치 완료", slots)
	row := func(no, work string, ref *RefRow, unsure bool) genRow {
		return genRow{Date: "2026-12-18", No: no, User: "홍길동", Work: work, Ref: ref, Values: values, Unsure: unsure}
	}
	partial := row("REQ-5", "부분 선택", nil, true)
	partial.Gubun = "인시던트관리"
	rows := []genRow{
		row("REQ-1", "확인한 작업", &os_, false),
		row("REQ-2", "추정 작업", &os_, true),
		row("REQ-3", needCheck, &os_, false),
		row("REQ-4", "", &os_, false),
		partial,
		row("REQ-6", "선택 안 함", nil, false),
	}
	out := post(t, s, "/api/generate", map[string]any{"rows": rows}, 200)
	if out["name"] != "업무량_20261222_101112.xlsx" || out["learned"] != 1.0 {
		t.Errorf("결과 = %v", out)
	}
	d := st.Snapshot()
	if len(d.Learned) != 1 || d.Learned[0] != (Learned{"확인한 작업", os_.Gubun, os_.Detail, os_.Template}) {
		t.Errorf("학습 = %+v", d.Learned)
	}
	if strings.Join(d.Known, ",") != "REQ-1,REQ-2,REQ-3,REQ-4,REQ-5,REQ-6" {
		t.Errorf("번호 = %v", d.Known)
	}
	w := f.written
	if len(w) != 6 || w[0].Work != Render(parts, slots, values) || w[0].Unsure || !w[1].Unsure || w[0].Gubun != os_.Gubun || w[0].Dept != "" {
		t.Fatalf("쓴 행 = %+v", w)
	}
	if w[4].Gubun != "인시던트관리" || w[4].Detail != "" || w[4].Work != "" || w[4].Unsure || w[5].Gubun != "" {
		t.Errorf("선택하지 않은 행 = %+v", w[4:])
	}

	post(t, s, "/api/generate", map[string]any{"rows": []genRow{}}, 400)
	post(t, s, "/api/generate", map[string]any{"rows": []genRow{row("REQ-7", "작업", &RefRow{"없는", "행", "OO"}, false)}}, 400)

	f.err = errors.New("저장할 수 없습니다")
	if out := post(t, s, "/api/generate", map[string]any{"rows": []genRow{row("REQ-8", "새 작업", &os_, false)}}, 502); out["error"] != "저장할 수 없습니다" {
		t.Errorf("%v", out)
	}
	if d := st.Snapshot(); len(d.Learned) != 1 || len(d.Known) != 6 {
		t.Error("실패했는데 저장함")
	}
}

func TestServerGenerateStoreFail(t *testing.T) {
	s, st, f := newTestServer(t)
	st.Update(func(d *Data) { d.Refs = f.refs })
	st.path = filepath.Join(t.TempDir(), "없는폴더", "d.json")
	out := post(t, s, "/api/generate", map[string]any{"rows": []genRow{{No: "REQ-1", Work: "작업", Ref: &f.refs[0]}}}, 200)
	msg, _ := out["warning"].(string)
	if out["name"] == "" || msg == "" || strings.Contains(msg, "없는폴더") {
		t.Errorf("저장 실패 = %v", out)
	}
}

func TestServerBusy(t *testing.T) {
	s, _, f := newTestServer(t)
	f.hold, f.started = make(chan struct{}), make(chan struct{})
	done := make(chan int)
	body := `{"rows":[{"no":"REQ-1"}]}`
	go func() { done <- do(s, "POST", "/api/generate", body, nil).Code }()
	<-f.started
	post(t, s, "/api/generate", map[string]any{"rows": []genRow{{No: "REQ-1"}}}, 409)
	post(t, s, "/api/pick", map[string]string{"kind": "ref"}, 409)
	post(t, s, "/api/closing", nil, 200)
	if s.shouldExit(time.Now().Add(24 * time.Hour)) {
		t.Error("엑셀 작업 중에 종료하려 함")
	}
	close(f.hold)
	if c := <-done; c != 200 {
		t.Errorf("첫 요청 = %d", c)
	}
}

func TestServerOpen(t *testing.T) {
	s, _, f := newTestServer(t)
	post(t, s, "/api/open", map[string]string{"what": "file", "path": `C:\Windows\notepad.exe`}, 400)
	post(t, s, "/api/generate", map[string]any{"rows": []genRow{{No: "REQ-1"}}}, 200)
	post(t, s, "/api/open", map[string]string{"what": "file"}, 404) // 만든 뒤 지운 경우
	last := filepath.Join(s.outDir, "업무량_20261222_101112.xlsx")
	os.WriteFile(last, nil, 0o600)
	var got []string
	s.openPath = func(p string, folder bool) error {
		got = append(got, p)
		if folder != (len(got) == 2) {
			t.Error("파일과 폴더를 바꿔 엶")
		}
		return nil
	}
	post(t, s, "/api/open", map[string]string{"what": "file", "path": `C:\Windows\notepad.exe`}, 200)
	post(t, s, "/api/open", map[string]string{"what": "folder"}, 200)
	if len(got) != 2 || got[0] != last || got[1] != last {
		t.Errorf("연 경로 = %v (%d행)", got, len(f.written))
	}
	post(t, s, "/api/open", map[string]string{"what": "x"}, 400)
}

func TestServerExit(t *testing.T) {
	s, _, _ := newTestServer(t)
	now := time.Now()
	after := func(d time.Duration) bool { return s.shouldExit(now.Add(d)) }
	if after(time.Minute) || !after(heartbeatTimeout+5*time.Second) {
		t.Error("하트비트 한도가 맞지 않음")
	}
	post(t, s, "/api/closing", nil, 200)
	if after(closeGrace-3*time.Second) || !after(closeGrace+3*time.Second) {
		t.Error("창 닫힘 대기가 맞지 않음")
	}
	post(t, s, "/api/heartbeat", nil, 200) // 새로고침
	if after(closeGrace + 3*time.Second) {
		t.Error("새로고침 뒤에 종료하려 함")
	}
}

// 화면 파일에 인라인 코드, 외부 주소, innerHTML 이 없어야 한다.
func TestWebFilesSafe(t *testing.T) {
	s, _, _ := newTestServer(t)
	for path, typ := range map[string]string{"/": "text/html", "/app.js": "javascript", "/style.css": "text/css", "/icon.svg": "image/svg"} {
		w := do(s, "GET", path, "", nil)
		b, _ := io.ReadAll(w.Body)
		text := strings.ReplaceAll(string(b), "http://www.w3.org/2000/svg", "")
		if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), typ) {
			t.Errorf("%s: %d %s", path, w.Code, w.Header().Get("Content-Type"))
		}
		for _, bad := range []string{"innerHTML", "insertAdjacentHTML", "outerHTML", "document.write", "http://", "https://", "eval(", " style=", " onclick=", "<style", "window.confirm"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s 에 %q 가 있음", path, bad)
			}
		}
	}
}
