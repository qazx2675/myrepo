package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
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
	sheet   RefSheet
	hist    []HistRow
	err     error
	written []OutRow
	opt     WriteOptions  // 마지막 WriteResult 의 옵션
	warns   []string      // WriteResult 가 돌려줄 경고
	hold    chan struct{} // 있으면 닫힐 때까지 쓰기를 멈춘다
	started chan struct{}

	incident func(path string) ([]CSVItem, int, string, error) // 없으면 열지 못한 것으로 답한다
	times    []TimeRow
}

func (f *fakeExcel) api() ExcelAPI {
	return ExcelAPI{
		ReadReference: func(string) ([]RefRow, RefSheet, error) { return f.refs, f.sheet, f.err },
		ReadHistory:   func(string) ([]HistRow, error) { return f.hist, f.err },
		ReadTimes:     func(string) ([]TimeRow, error) { return f.times, f.err },
		ReadIncident: func(path string) ([]CSVItem, int, string, error) {
			if f.incident == nil {
				return nil, 0, "", errors.New("엑셀이 파일을 열지 못했습니다")
			}
			return f.incident(path)
		},
		WriteResult: func(_, dir string, rows []OutRow, opt WriteOptions, _ time.Time) (WriteReport, error) {
			if f.hold != nil {
				close(f.started)
				<-f.hold
			}
			if f.err != nil {
				return WriteReport{}, f.err
			}
			f.written, f.opt = rows, opt
			return WriteReport{Path: filepath.Join(dir, "업무량_20261222_101112.xlsx"), Warnings: f.warns}, nil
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
		{"첨부도 토큰 필요", "POST", "/api/csv?name=a.csv", func(r *http.Request) { r.Header.Del("X-Token") }, 403},
		{"초안도 토큰 필요", "GET", "/api/draft", func(r *http.Request) { r.Header.Del("X-Token") }, 403},
		{"초안도 Origin 확인", "POST", "/api/draft", func(r *http.Request) { r.Header.Set("Origin", "http://evil.test") }, 403},
		{"없어진 붙여넣기", "POST", "/api/parse", nil, 404},
		{"Host 틀림", "GET", "/api/state", func(r *http.Request) { r.Host = "evil.test:5555" }, 403},
		{"화면도 Host 확인", "GET", "/", func(r *http.Request) { r.Host = "evil.test:5555" }, 403},
		{"Origin 틀림", "POST", "/api/heartbeat", func(r *http.Request) { r.Header.Set("Origin", "http://evil.test") }, 403},
		{"Origin null", "POST", "/api/heartbeat", func(r *http.Request) { r.Header.Set("Origin", "null") }, 403},
		{"화면은 토큰 불필요", "GET", "/", func(r *http.Request) { r.Header.Del("X-Token"); r.Header.Del("Origin") }, 200},
		{"없는 파일", "GET", "/server.go", nil, 404},
	}
	for _, p := range []string{"pick", "reload", "csv", "csv/clear", "rows", "slots", "draft/clear", "generate", "open", "heartbeat", "closing", "complete"} {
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
	big := strings.Repeat("가", 1<<20) // 3MB
	post(t, s, "/api/rows", map[string]string{"text": big}, 413)
	post(t, s, "/api/slots", map[string]string{"detail": big}, 413)
	post(t, s, "/api/draft", map[string]any{"text": "", "rows": []string{big}, "rev": 0}, 200)
	post(t, s, "/api/draft", map[string]any{"rows": []string{strings.Repeat(big, 7)}}, 413)
	post(t, s, "/api/generate", map[string]any{"rows": []genRow{{No: "REQ1112222", Detail: big}}}, 200)
	if w := do(s, "POST", "/api/rows", "{깨짐", nil); w.Code != 400 {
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
	if d := st.Snapshot(); d.HistPath != path || d.HistCount != 1 || d.HistTime == "" {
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

// csvBody 는 "번호|이름/부서|상세" 를 CSV 로 만든다. 자료는 3번째 줄부터다.
func csvBody(rows ...string) string {
	b := "인시던트 목록\r\n머리글,,,,,,,,,,\r\n"
	for _, r := range rows {
		f := strings.Split(r, "|")
		b += ",," + f[0] + ",,,,," + f[1] + `,,,"` + f[2] + `"` + "\r\n"
	}
	return b
}

// upload 는 CSV 한 개를 첨부한다.
func upload(t *testing.T, s http.Handler, name, body string, want int) map[string]any {
	t.Helper()
	w := do(s, "POST", "/api/csv?name="+url.QueryEscape(name), body, nil)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != want {
		t.Fatalf("첨부 = %d, want %d: %s", w.Code, want, w.Body)
	}
	return out
}

func get(t *testing.T, s http.Handler, path string) map[string]any {
	t.Helper()
	w := do(s, "GET", path, "", nil)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatalf("%s = %d: %s", path, w.Code, w.Body)
	}
	return out
}

type rowsReply struct {
	Rows              []gridRow
	Warnings, Missing []string
}

func rowsOf(t *testing.T, s http.Handler, text string) rowsReply {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"text": text})
	w := do(s, "POST", "/api/rows", string(b), nil)
	var out rowsReply
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatalf("rows = %d %s", w.Code, w.Body)
	}
	return out
}

const osDetail = "안녕하세요. 홍길동입니다.\nweb01 등 12대 Rocky 8.10 OS 재설치 부탁드립니다.\n감사합니다."

func TestServerCSV(t *testing.T) {
	s, _, _ := newTestServer(t)
	out := upload(t, s, "12월 상.csv", csvBody("REQ1112222|홍길동/개발1팀|점검", "REQ1112223|김철수/개발2팀|교체", "|이름/부서|번호 없음"), 200)
	if out["added"] != 2.0 || out["merged"] != 0.0 || out["skipped"] != 1.0 || out["total"] != 2.0 {
		t.Errorf("첫 첨부 = %v", out)
	}
	long := strings.Repeat("긴", 300) + ".csv"
	out = upload(t, s, "C:\\비밀\\폴더/"+"\x00\n"+long, csvBody("REQ1112223|김철수/개발3팀|교체", "REQ1112224|이영희/개발1팀|생성"), 200)
	files := out["files"].([]any)
	if out["added"] != 1.0 || out["merged"] != 1.0 || out["total"] != 3.0 || len(files) != 2 {
		t.Errorf("둘째 첨부 = %v", out)
	}
	if n := files[1].(map[string]any)["name"].(string); n != strings.Repeat("긴", 200) {
		t.Errorf("파일 이름 = %q", n)
	}
	if it, _ := s.pool.Get("REQ1112223"); it.Dept != "개발3팀" {
		t.Errorf("나중 파일이 이겨야 함: %+v", it)
	}

	// 읽지 못하는 파일은 첨부 목록을 바꾸지 않는다
	if out := upload(t, s, "보안.csv", "DRM\x00\x01\x02", 400); !strings.Contains(out["error"].(string), "엑셀이 파일을 열지 못했습니다") {
		t.Errorf("DRM = %v", out)
	}
	upload(t, s, "다른표.csv", "a\r\nb\r\nc\r\n", 400)
	if out := upload(t, s, "큰.csv", strings.Repeat("a", 21<<20), 413); !strings.Contains(out["error"].(string), "20MB") {
		t.Errorf("큰 파일 = %v", out)
	}
	st := get(t, s, "/api/state")
	if len(st["files"].([]any)) != 2 || st["total"] != 3.0 || st["version"] != version {
		t.Errorf("상태 = %v", st)
	}

	out = post(t, s, "/api/csv/clear", map[string]any{}, 200)
	if len(out["files"].([]any)) != 0 || out["total"] != 0.0 {
		t.Errorf("비우기 = %v", out)
	}
	if out := upload(t, s, "", csvBody("REQ1112222|홍길동|점검"), 200); out["files"].([]any)[0].(map[string]any)["name"] == "" {
		t.Error("이름이 비어 있음")
	}
}

func TestServerRows(t *testing.T) {
	s, st, f := newTestServer(t)
	hist := append(f.hist, HistRow{Gubun: "인시던트관리", Detail: "장애 점검", Work: "x", No: "req1112223"})
	st.Update(func(d *Data) { d.Refs, d.Known = f.refs, []string{"REQ1112224"} })
	if err := st.SaveHistory(`C:\a\과거.xlsx`, "2026-12-20 09:00", hist); err != nil {
		t.Fatal(err)
	}
	upload(t, s, "a.csv", csvBody("REQ1112222|홍길동/개발1팀|"+osDetail, "REQ1112223|김철수|"), 200)

	calls := atomic.Int64{}
	analyze := s.analyze
	s.analyze = func(m *Matcher, detail string) Analysis { calls.Add(1); return analyze(m, detail) }

	text := "2026-12-18 REQ1112222\n2026-12-17 REQ1112224\n2026-12-19 req1112222\nREQ1112223\n2026-12-20 REQ1112225\n2026-12-20 REQ1112224"
	out := rowsOf(t, s, text)
	var nos []string
	for _, r := range out.Rows {
		nos = append(nos, r.Date+" "+r.No)
		if r.Parts == nil || r.Slots == nil || r.Values == nil {
			t.Errorf("%s: null 배열", r.No)
		}
	}
	want := "2026-12-18 REQ1112222|2026-12-17 REQ1112224|2026-12-19 req1112222| REQ1112223|2026-12-20 REQ1112225|2026-12-20 REQ1112224"
	if got := strings.Join(nos, "|"); got != want {
		t.Fatalf("순서\n%s\n%s", got, want)
	}
	if calls.Load() != 2 {
		t.Errorf("같은 번호를 다시 계산함: %d번", calls.Load())
	}
	if strings.Join(out.Missing, ",") != "REQ1112224,REQ1112225" || len(out.Warnings) != 1 {
		t.Errorf("없는 번호 %v, 경고 %v", out.Missing, out.Warnings)
	}
	a, miss, again, b := out.Rows[0], out.Rows[1], out.Rows[2], out.Rows[3]
	if !a.Found || a.User != "홍길동" || a.Dept != "개발1팀" || a.Detail != osDetail || a.Ref == nil || a.Ref.Detail != "OS 재설치" ||
		a.Text != "web01 등 12대 OO인프라 OS재설치 (Rocky 8.10)" || a.Text != Render(a.Parts, a.Slots, a.Values) || !a.DupList || a.DupPast {
		t.Errorf("찾은 행 = %+v", a)
	}
	if again.Text != a.Text || !again.DupList {
		t.Errorf("같은 번호 둘째 행 = %+v", again)
	}
	if miss.Found || miss.User != "" || miss.Dept != "" || miss.Detail != "" || miss.Ref != nil || miss.Text != "" || miss.Suggestion.Row != -1 || !miss.DupList || !miss.DupPast {
		t.Errorf("없는 행 = %+v", miss)
	}
	if !b.Found || b.Ref != nil || b.Text != "" || b.DupList || !b.DupPast {
		t.Errorf("상세 내용이 빈 행 = %+v", b)
	}

	// 나중에 첨부하면 채워진다
	upload(t, s, "b.csv", csvBody("REQ1112224|이영희/개발3팀|계정 생성 요청", "REQ1112225|이영희/개발3팀|계정 생성 요청"), 200)
	out = rowsOf(t, s, text)
	if len(out.Missing) != 0 || !out.Rows[1].Found || out.Rows[1].User != "이영희" || out.Rows[1].Date != "2026-12-17" {
		t.Errorf("둘째 첨부 뒤 = %+v", out.Rows[1])
	}

	if out := rowsOf(t, s, " \n"); out.Rows == nil || len(out.Rows) != 0 || out.Warnings == nil || out.Missing == nil {
		t.Errorf("빈 목록 = %+v", out)
	}
	post(t, s, "/api/rows", map[string]string{"text": strings.Repeat("2026-12-18 REQ1112222\n", maxRows+1)}, 400)
}

func TestServerSlots(t *testing.T) {
	s, _, _ := newTestServer(t)
	out := post(t, s, "/api/slots", map[string]string{"detail": "안녕하세요\ndb03 펌웨어를\n8.10 으로 올려 주세요", "template": "OO 등 OO대 OO인프라 펌웨어 O.O 적용"}, 200)
	v := out["values"].([]any)
	if len(v) != 4 || v[0] != "db03" || v[1] != "1" || v[2] != "" || v[3] != "8.10" || out["text"] != "db03 등 1대 OO인프라 펌웨어 8.10 적용" {
		t.Errorf("%v", out)
	}
	out = post(t, s, "/api/slots", map[string]string{"detail": "", "template": "점검"}, 200)
	if v, ok := out["values"].([]any); !ok || len(v) != 0 || len(out["parts"].([]any)) != 1 || out["text"] != "점검" {
		t.Errorf("자리 없는 양식 = %v", out)
	}
}

func TestServerGenerate(t *testing.T) {
	s, st, f := newTestServer(t)
	st.Update(func(d *Data) { d.Refs, d.Known = f.refs, []string{"REQ1110001"} })
	os_ := f.refs[2] // 서비스 요청관리, OS 재설치
	row := func(no, detail string, ref *RefRow, unsure bool) genRow {
		return genRow{Date: "2026-12-18", No: no, User: "홍길동", Detail: detail, Ref: ref, Text: "web01 OS재설치", Unsure: unsure}
	}
	partial := row("REQ1110005", osDetail, nil, true)
	partial.Gubun, partial.Text = "인시던트관리", "직접 쓴 문장"
	edited := row("REQ1110001", osDetail, &os_, false)
	edited.Infra, edited.User, edited.Dept = " 서버\n", " 홍길동\r\n", "개발1팀\t서버파트"
	edited.Text = "  web01 등 12대\r\n서버인프라\tOS재설치 (O.O) \n"
	empty := row("REQ1110006", "", nil, false)
	empty.Text = " \n "
	rows := []genRow{
		edited,
		row("REQ1110002", osDetail, &os_, true),
		row("REQ1110003", "\n", &os_, false),
		row("REQ1110004", "감사합니다", &os_, false),
		partial,
		empty,
	}
	out := post(t, s, "/api/generate", map[string]any{"rows": rows, "rev": 0}, 200)
	if out["name"] != "업무량_20261222_101112.xlsx" || out["learned"] != 1.0 || out["rev"] != 0.0 || out["warning"] != nil {
		t.Errorf("결과 = %v", out)
	}
	d := st.Snapshot()
	if len(d.Learned) != 1 || d.Learned[0].Template != os_.Template || d.Learned[0].Detail != os_.Detail || d.Learned[0].Work == "" {
		t.Errorf("학습 = %+v", d.Learned)
	}
	if strings.Join(d.Known, ",") != "REQ1110001,REQ1110002,REQ1110003,REQ1110004,REQ1110005,REQ1110006" {
		t.Errorf("번호 = %v", d.Known)
	}
	w := f.written
	if len(w) != 6 {
		t.Fatalf("쓴 행 = %+v", w)
	}
	wantFirst := OutRow{Date: "2026-12-18", Infra: "서버", Gubun: os_.Gubun, Detail: os_.Detail, Work: "web01 등 12대 서버인프라 OS재설치 (O.O)", User: "홍길동", Dept: "개발1팀 서버파트", No: "REQ1110001"}
	if w[0] != wantFirst || !w[1].Unsure || w[1].Infra != "" {
		t.Errorf("쓴 행\n%+v\n%+v", w[0], wantFirst)
	}
	if w[4].Gubun != "인시던트관리" || w[4].Detail != "" || w[4].Work != "직접 쓴 문장" || w[4].Unsure || w[5].Gubun != "" || w[5].Work != "" {
		t.Errorf("선택하지 않은 행 = %+v", w[4:])
	}

	post(t, s, "/api/generate", map[string]any{"rows": []genRow{}}, 400)
	post(t, s, "/api/generate", map[string]any{"rows": []genRow{row("REQ1110007", "작업", &RefRow{"없는", "행", "OO", "", false}, false)}}, 400)
	long := row("REQ1110008", "", nil, false)
	long.Text = strings.Repeat("가", maxCellRunes+1)
	f.written = nil
	msg := post(t, s, "/api/generate", map[string]any{"rows": []genRow{edited, long}}, 400)["error"].(string)
	if !strings.Contains(msg, "2번째 행") || strings.Contains(msg, "가가") || strings.Contains(msg, "REQ") || f.written != nil {
		t.Errorf("긴 글 = %q", msg)
	}
	long.Text = strings.Repeat("가", maxCellRunes)
	post(t, s, "/api/generate", map[string]any{"rows": []genRow{long}}, 200)

	f.err = errors.New("저장할 수 없습니다")
	if out := post(t, s, "/api/generate", map[string]any{"rows": []genRow{row("REQ1110009", osDetail, &os_, false)}}, 502); out["error"] != "저장할 수 없습니다" {
		t.Errorf("%v", out)
	}
	if d := st.Snapshot(); len(d.Learned) != 1 || len(d.Known) != 7 {
		t.Error("실패했는데 저장함")
	}
}

// 자료 파일에는 정규화한 한 줄만 남는다.
func TestServerLearnedIsNormalized(t *testing.T) {
	s, st, f := newTestServer(t)
	st.Update(func(d *Data) { d.Refs = f.refs })
	long := "OS 재설치 " + strings.Repeat("디스크 점검과 계정 확인 ", 60)
	rows := []genRow{
		{No: "REQ1112222", Detail: osDetail, Ref: &f.refs[2], Text: "x"},
		{No: "REQ1112223", Detail: long, Ref: &f.refs[2], Text: "x"},
	}
	post(t, s, "/api/generate", map[string]any{"rows": rows}, 200)
	b, err := os.ReadFile(st.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"web01", "8.10", "12대", "안녕하세요", "홍길동", "OS 재설치 부탁"} {
		if strings.Contains(string(b), bad) {
			t.Errorf("자료 파일에 %q 가 있음", bad)
		}
	}
	l := st.Snapshot().Learned
	_, seg := NewMatcher(f.refs, nil, nil).Suggest(osDetail)
	if len(l) != 2 || l[0].Work != seg || len([]rune(l[1].Work)) != maxLearnRunes {
		t.Errorf("학습 = %+v", l)
	}
}

func TestServerGenerateStoreFail(t *testing.T) {
	s, st, f := newTestServer(t)
	st.Update(func(d *Data) { d.Refs = f.refs })
	st.path = filepath.Join(t.TempDir(), "없는폴더", "d.json")
	out := post(t, s, "/api/generate", map[string]any{"rows": []genRow{{No: "REQ1112222", Detail: osDetail, Ref: &f.refs[2]}}}, 200)
	msg, _ := out["warning"].(string)
	if out["name"] == "" || out["learned"] != 0.0 || msg == "" || strings.Contains(msg, "없는폴더") {
		t.Errorf("저장 실패 = %v", out)
	}
}

// reopen 은 같은 폴더에서 프로그램을 다시 켠 것과 같다.
func reopen(t *testing.T, s *Server, f *fakeExcel) *Server {
	t.Helper()
	st, err := OpenStore(s.st.path)
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(st, f.api(), testToken, testHost, s.outDir)
}

func TestServerDraftRestart(t *testing.T) {
	s, _, f := newTestServer(t)
	if w := do(s, "GET", "/api/draft", "", nil); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "null" {
		t.Fatalf("초안 없음 = %d %s", w.Code, w.Body)
	}
	upload(t, s, "a.csv", csvBody("REQ1112222|홍길동/개발1팀|"+osDetail, "REQ1112223|김철수/개발2팀|목록에 없는 건"), 200)
	text := "2026-12-18 REQ1112222\n2026-12-19 REQ1112222\n2026-12-20 REQ1119999"
	out := post(t, s, "/api/draft", map[string]any{"text": text, "rows": []any{map[string]any{"key": "REQ1112222#1", "text": "고친 <문장>"}}, "rev": 0}, 200)
	rev := out["rev"].(float64)
	b, _ := os.ReadFile(filepath.Join(s.outDir, "worklog-draft.json"))
	if rev <= 0 || strings.Contains(string(b), "REQ1112223") || strings.Contains(string(b), "김철수") {
		t.Errorf("초안에 목록 밖의 건이 있음: %s", b)
	}

	s = reopen(t, s, f)
	d := get(t, s, "/api/draft")
	r0 := d["rows"].([]any)[0].(map[string]any)
	if d["text"] != text || d["rev"] != rev || len(d["items"].([]any)) != 1 || r0["text"] != "고친 <문장>" {
		t.Errorf("다시 열기 = %v", d)
	}
	rows := rowsOf(t, s, text)
	if !rows.Rows[0].Found || !rows.Rows[1].Found || rows.Rows[2].Found || rows.Rows[0].Detail != osDetail {
		t.Errorf("다시 켠 뒤 행 = %+v", rows.Rows)
	}
	st := get(t, s, "/api/state")
	if fs := st["files"].([]any); len(fs) != 1 || fs[0].(map[string]any)["name"] != "이어서 수정" {
		t.Errorf("첨부 목록 = %v", fs)
	}
	get(t, s, "/api/draft") // 새로고침해도 첨부 목록이 늘지 않는다
	if n := len(s.pool.Files()); n != 1 {
		t.Errorf("새로고침 뒤 첨부 %d개", n)
	}
	// 다시 저장해도 인시던트가 남는다
	post(t, s, "/api/draft", map[string]any{"text": text, "rows": []any{}, "rev": rev}, 200)
	if d := get(t, reopen(t, s, f), "/api/draft"); len(d["items"].([]any)) != 1 {
		t.Errorf("둘째 저장 = %v", d)
	}
}

func TestServerDraft(t *testing.T) {
	s, _, f := newTestServer(t)
	path := filepath.Join(s.outDir, "worklog-draft.json")
	exists := func() bool { _, err := os.Stat(path); return err == nil }
	save := func(srv *Server, rev any, want int) any {
		t.Helper()
		return post(t, srv, "/api/draft", map[string]any{"text": "2026-12-18 REQ1112222", "rows": []any{1}, "rev": rev}, want)["rev"]
	}
	gen := func(srv *Server, rev any, want int) map[string]any {
		t.Helper()
		return post(t, srv, "/api/generate", map[string]any{"rows": []genRow{{No: "REQ1112222"}}, "rev": rev}, want)
	}

	// 실패한 만들기는 초안을 남기고, 성공하면 지운다. 받은 번호로 계속 저장할 수 있다
	rev := save(s, 0, 200)
	f.err = errors.New("실패")
	gen(s, rev, 502)
	if !exists() {
		t.Fatal("실패했는데 초안이 없어짐")
	}
	f.err = nil
	old := rev
	rev = gen(s, rev, 200)["rev"]
	if exists() {
		t.Error("성공했는데 초안이 남음")
	}
	save(s, old, 409)
	if exists() {
		t.Error("옛 번호로 초안이 되살아남")
	}
	rev = save(s, rev, 200)

	// 새로 시작
	rev = post(t, s, "/api/draft/clear", map[string]any{}, 200)["rev"]
	if exists() || rev == nil {
		t.Errorf("지운 뒤 번호 %v", rev)
	}
	rev = save(s, rev, 200)

	// 지우지 못하면 오류가 아니라 경고다
	p, _ := syscall.UTF16PtrFromString(path)
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := gen(s, rev, 200)
	syscall.CloseHandle(h)
	if msg, _ := out["warning"].(string); msg == "" || strings.Contains(msg, s.outDir) || out["rev"] != rev {
		t.Errorf("지우기 실패 = %v", out)
	}
	rev = save(s, out["rev"], 200)

	// 깨진 초안은 옮겨 두고 null 로 시작한다
	os.WriteFile(path, []byte("{깨짐"), 0o600)
	s = reopen(t, s, f)
	if w := do(s, "GET", "/api/draft", "", nil); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "null" {
		t.Errorf("깨진 초안 = %d %s", w.Code, w.Body)
	}
	save(s, 0, 200)

	// 저장 실패는 500 이고, 번호가 그대로라 다시 시도할 수 있다. 경로는 보여주지 않는다
	good := s.draft.path
	s.draft.path = filepath.Join(t.TempDir(), "없는폴더", "d.json")
	msg := post(t, s, "/api/draft", map[string]any{"rows": []any{}, "rev": 0}, 500)["error"].(string)
	if strings.Contains(msg, "없는폴더") {
		t.Errorf("경로가 보임: %q", msg)
	}
	s.draft.path = good
}

func TestDraftRevision(t *testing.T) {
	a, _, f := newTestServer(t)
	upload(t, a, "a.csv", csvBody("REQ1112222|홍길동/개발1팀|점검"), 200)
	body := func(text string, rev any) map[string]any {
		return map[string]any{"text": text, "rows": []any{}, "rev": rev}
	}
	rev := post(t, a, "/api/draft", body("REQ1112222", 0), 200)["rev"]
	b := reopen(t, a, f)
	if got := get(t, b, "/api/draft")["rev"]; got != rev {
		t.Fatalf("둘째 창 번호 = %v", got)
	}
	newer := post(t, b, "/api/draft", body("REQ1112222 둘째", rev), 200)["rev"]
	out := post(t, a, "/api/draft", body("REQ1112222 첫째", rev), 409)
	if out["error"] != "다른 창에서 수정 중입니다. 이 창을 닫고 그 창에서 이어서 하세요" {
		t.Errorf("409 = %v", out)
	}
	post(t, a, "/api/draft", body("번호 없음", nil), 409)
	post(t, a, "/api/draft/clear", map[string]any{}, 409)

	// 늦은 창도 엑셀은 만들지만 다른 창의 초안은 지우지 않는다
	out = post(t, a, "/api/generate", map[string]any{"rows": []genRow{{No: "REQ1112222"}}, "rev": rev}, 200)
	if out["name"] == nil || out["warning"] != nil {
		t.Errorf("늦은 창 만들기 = %v", out)
	}
	post(t, a, "/api/draft", body("또 첫째", out["rev"]), 409)
	if d := get(t, b, "/api/draft"); d["text"] != "REQ1112222 둘째" || d["rev"] != newer {
		t.Errorf("남은 초안 = %v", d)
	}
}

// 패닉이 나도 프로그램은 계속되고, 화면은 이유를 알 수 있는 오류를 받는다.
func TestServerPanic(t *testing.T) {
	s, st, f := newTestServer(t)
	st.Update(func(d *Data) { d.Refs = f.refs })
	upload(t, s, "a.csv", csvBody("REQ1112222|홍길동/개발1팀|"+osDetail), 200)
	check := func(out map[string]any) {
		t.Helper()
		if msg, _ := out["error"].(string); msg == "" || strings.Contains(msg, "비밀") {
			t.Errorf("오류 = %v", out)
		}
		if s.busy.Load() {
			t.Error("busy 가 남음")
		}
	}

	write, read := s.xl.WriteResult, s.xl.ReadReference
	s.xl.WriteResult = func(string, string, []OutRow, WriteOptions, time.Time) (WriteReport, error) { panic("비밀 내용") }
	gen := map[string]any{"rows": []genRow{{No: "REQ1112222", Detail: osDetail, Ref: &f.refs[2]}}}
	check(post(t, s, "/api/generate", gen, 500))
	s.xl.WriteResult = write
	post(t, s, "/api/generate", gen, 200)

	s.xl.ReadReference = func(string) ([]RefRow, RefSheet, error) { panic("비밀 내용") }
	check(post(t, s, "/api/pick", map[string]string{"kind": "ref", "path": `C:\a\b.xlsx`}, 500))
	s.xl.ReadReference = read

	analyze := s.analyze
	s.analyze = func(*Matcher, string) Analysis { panic("비밀 내용") }
	check(post(t, s, "/api/rows", map[string]string{"text": "REQ1112222"}, 500))
	check(post(t, s, "/api/generate", gen, 500))
	s.analyze = analyze
	if out := rowsOf(t, s, "REQ1112222"); !out.Rows[0].Found {
		t.Errorf("패닉 뒤 행 = %+v", out)
	}
}

// 엑셀이 일하는 동안에도 첨부, 행 만들기, 초안 저장은 된다.
func TestServerWhileExcelWorks(t *testing.T) {
	s, _, f := newTestServer(t)
	f.hold, f.started = make(chan struct{}), make(chan struct{})
	rev := post(t, s, "/api/draft", map[string]any{"rows": []any{}, "rev": 0}, 200)["rev"].(float64)
	done := make(chan *httptest.ResponseRecorder)
	body, _ := json.Marshal(map[string]any{"rows": []genRow{{No: "REQ1112222"}}, "rev": int64(rev)})
	go func() { done <- do(s, "POST", "/api/generate", string(body), nil) }()
	<-f.started
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			name := fmt.Sprintf("%d.csv", i)
			if w := do(s, "POST", "/api/csv?name="+name, csvBody(fmt.Sprintf("REQ111222%d|홍길동|점검", i)), nil); w.Code != 200 {
				t.Errorf("첨부 %d = %d", i, w.Code)
			}
		})
	}
	wg.Wait()
	if out := rowsOf(t, s, "REQ1112223"); !out.Rows[0].Found || len(s.pool.Files()) != 8 {
		t.Errorf("동시에 첨부 = %+v", out)
	}
	newer := post(t, s, "/api/draft", map[string]any{"rows": []any{"더 고침"}, "rev": rev}, 200)["rev"]
	close(f.hold)
	w := <-done
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || out["rev"] != newer {
		t.Errorf("만드는 동안 고친 초안 = %d %v, want %v", w.Code, out, newer)
	}
	if get(t, s, "/api/draft")["rev"] != newer {
		t.Error("만드는 동안 고친 초안이 지워짐")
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
	for path, typ := range map[string]string{"/": "text/html", "/app.js": "javascript", "/grid.js": "javascript", "/pure.js": "javascript", "/complete.js": "javascript", "/settings.js": "javascript", "/style.css": "text/css", "/settings.css": "text/css", "/look.css": "text/css", "/detail.css": "text/css", "/icon.svg": "image/svg", "/ic-row.svg": "image/svg", "/ic-goal.svg": "image/svg", "/ic-undo.svg": "image/svg", "/ic-pin.svg": "image/svg", "/ic-auto.svg": "image/svg"} {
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
