package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// settingsRev 는 지금 설정의 번호다.
func settingsRev(t *testing.T, s *Server) int64 {
	t.Helper()
	return int64(get(t, s, "/api/settings")["rev"].(float64))
}

// saveSettings 는 번호를 읽어 설정을 저장한다.
func saveSettings(t *testing.T, s *Server, body map[string]any) map[string]any {
	t.Helper()
	body["rev"] = settingsRev(t, s)
	return post(t, s, "/api/settings", body, 200)
}

func rawPost(s *Server, path string, body []byte) *httptest.ResponseRecorder {
	return do(s, "POST", path, string(body), nil)
}

func decode(t *testing.T, w *httptest.ResponseRecorder, want int) map[string]any {
	t.Helper()
	if w.Code != want {
		t.Fatalf("%d, want %d: %s", w.Code, want, w.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("JSON 이 아님: %s", w.Body)
	}
	return out
}

// shareServer 는 기준표가 있는 시험 서버다.
func shareServer(t *testing.T) (*Server, *Store, string) {
	t.Helper()
	s, st, f := newTestServer(t)
	st.Update(func(d *Data) { d.Refs = f.refs })
	return s, st, filepath.Dir(st.path)
}

func file(parts map[string]any) []byte {
	m := map[string]any{"kind": "worklog-settings", "version": 1}
	for k, v := range parts {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	return b
}

func ruleJSON(words []string, mode, gubun, detail string, pts int) map[string]any {
	return map[string]any{"on": true, "words": words, "mode": mode, "gubun": gubun, "detail": detail, "points": pts}
}

func hasKorean(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r >= '가' && r <= '힣' })
}

// ---------- 번호 ----------

func TestSettingsRevProtocol(t *testing.T) {
	s, st, _ := shareServer(t)
	first := get(t, s, "/api/settings")
	if first["rev"] != float64(0) || first["hasBackup"] != false {
		t.Fatalf("처음 번호와 백업: %v", first)
	}
	// 번호가 없으면 거절
	r := post(t, s, "/api/settings", map[string]any{"target": 450}, 400)
	if msg, _ := r["error"].(string); !hasKorean(msg) {
		t.Errorf("번호 없음 메시지: %v", r)
	}
	out := post(t, s, "/api/settings", map[string]any{"target": 480, "rev": 0}, 200)
	rev1 := out["rev"].(float64)
	if rev1 == 0 || out["target"] != float64(480) {
		t.Fatalf("저장 응답: %v", out)
	}
	// 옛 번호로는 덮어쓸 수 없다
	c := post(t, s, "/api/settings", map[string]any{"target": 300, "rev": 0}, 409)
	if msg, _ := c["error"].(string); !hasKorean(msg) || c["conflict"] != true {
		t.Errorf("충돌 응답: %v", c)
	}
	if st.Snapshot().Cfg().Target != 480 {
		t.Error("충돌했는데 설정이 바뀜")
	}
	// 새 번호로는 저장되고 번호가 다시 바뀐다
	out = post(t, s, "/api/settings", map[string]any{"target": 300, "rev": rev1}, 200)
	if out["rev"] == rev1 || out["target"] != float64(300) {
		t.Errorf("두 번째 저장: %v", out)
	}
	// 번호는 파일에 남아 다시 열어도 같다
	st2, _ := OpenStore(st.path)
	if st2.Snapshot().SettingsRev != int64(out["rev"].(float64)) {
		t.Error("번호가 파일에 없음")
	}
}

func TestSettingsRejectedValueNamesCard(t *testing.T) {
	s, st, _ := shareServer(t)
	cases := map[string]map[string]any{
		"time":    {"target": 5000},
		"rules":   {"target": 450, "rules": []any{ruleJSON([]string{}, "any", "인시던트관리", "", 10)}},
		"weights": {"target": 450, "weights": []any{map[string]any{"word": "LDAP", "value": 99}}},
		"infra":   {"target": 450, "infra": []string{strings.Repeat("가", 101)}},
		"phrases": {"target": 450, "phrases": []string{strings.Repeat("가", 501)}},
		"ignore":  {"target": 450, "ignore": []string{strings.Repeat("a", 101)}},
	}
	for field, body := range cases {
		body["rev"] = 0
		r := post(t, s, "/api/settings", body, 400)
		if r["field"] != field {
			t.Errorf("%s: field=%v error=%v", field, r["field"], r["error"])
		}
		if msg, _ := r["error"].(string); !hasKorean(msg) {
			t.Errorf("%s: 한글 메시지가 아님: %q", field, msg)
		}
	}
	if st.Snapshot().Settings != nil {
		t.Error("잘못된 값이 저장됨")
	}
}

func TestSettingsReplyMarksUnknownItems(t *testing.T) {
	s, _, _ := shareServer(t)
	out := saveSettings(t, s, map[string]any{"target": 450, "rules": []any{
		ruleJSON([]string{"LDAP"}, "any", "인시던트관리", "장애 점검", -10),
		ruleJSON([]string{"LDAP"}, "any", "서비스 요청관리", "", 10), // 구분 전체
		ruleJSON([]string{"LDAP"}, "any", "없는 구분", "없는 세부", 10),
		ruleJSON([]string{"LDAP"}, "any", "인시던트관리", "없는 세부", 10),
	}})
	u := out["unknown"].([]any)
	if len(u) != 2 || u[0] != float64(2) || u[1] != float64(3) || out["refCount"] != float64(4) {
		t.Errorf("기준표에 없는 항목: %v, refCount=%v", u, out["refCount"])
	}
}

// ---------- 시험 ----------

func settingsTestBody(text string, rules ...any) map[string]any {
	return map[string]any{"text": text, "settings": map[string]any{"target": 450, "usePhrases": true, "useHistory": true, "rules": rules}}
}

func TestSettingsTestDoesNotSave(t *testing.T) {
	s, st, _ := shareServer(t)
	before := st.Rev()
	off := ruleJSON([]string{"서버"}, "any", "인시던트관리", "", 5)
	off["on"] = false
	out := post(t, s, "/api/settings/test", settingsTestBody("서버 하드웨어 교체 디스크 불량 LDAP 계정 생성",
		ruleJSON([]string{"ldap"}, "any", "서비스 요청관리", "계정 생성", 30),
		ruleJSON([]string{"없는글자"}, "any", "인시던트관리", "", -10),
		ruleJSON([]string{"디스크", "없는글자"}, "all", "인시던트관리", "", -10),
		off,
		ruleJSON([]string{"ldap"}, "any", "없는 구분", "없는 세부", 10)), 200)
	if st.Rev() != before || st.Snapshot().Settings != nil {
		t.Error("시험이 설정을 저장함")
	}
	m := out["matched"].([]any)
	if !slices.Equal(m, []any{true, false, false, false, true}) {
		t.Errorf("맞은 조건: %v", m)
	}
	if u := out["unknown"].([]any); len(u) != 1 || u[0] != float64(4) {
		t.Errorf("없는 항목: %v", u)
	}
	cands := out["candidates"].([]any)
	if len(cands) == 0 {
		t.Fatalf("후보가 없음: %v", out)
	}
	found := false
	for _, c := range cands {
		c := c.(map[string]any)
		if c["gubun"] == "" || c["detail"] == "" {
			t.Errorf("후보에 구분·세부내용이 없음: %v", c)
		}
		if c["gubun"] == "서비스 요청관리" && c["detail"] == "계정 생성" {
			why := c["why"].([]any)
			if len(why) != 1 || why[0].(map[string]any)["points"] != float64(30) {
				t.Errorf("조건 이유: %v", c)
			}
			found = true
		}
	}
	if !found {
		t.Errorf("계정 생성 후보가 없음: %v", cands)
	}
	if _, ok := out["suggestion"].(map[string]any); !ok || out["refCount"] != float64(4) {
		t.Errorf("제안이나 기준표 수가 없음: %v", out)
	}
	// 잘못된 설정은 어느 카드의 것인지 알려 준다
	bad := post(t, s, "/api/settings/test", map[string]any{"text": "x", "settings": map[string]any{"target": 0}}, 400)
	if bad["field"] != "time" {
		t.Errorf("시험의 오류: %v", bad)
	}
}

func TestSettingsTestBeforePastIndexReady(t *testing.T) {
	s, st, f := newTestServer(t)
	st.Update(func(d *Data) { d.Refs = f.refs })
	hold := make(chan struct{})
	s.startPast(func() ([]HistRow, string) { <-hold; return f.hist, "" })
	start := time.Now()
	out := post(t, s, "/api/settings/test", settingsTestBody("하드웨어 교체 디스크 불량"), 200)
	if time.Since(start) > 2*time.Second {
		t.Fatal("색인을 기다림")
	}
	if out["ready"] != false || len(out["candidates"].([]any)) == 0 {
		t.Errorf("준비 전 응답: %v", out)
	}
	close(hold)
	for i := 0; ; i++ {
		if ok, _ := s.past.ready(); ok {
			break
		}
		if i > 500 {
			t.Fatal("색인이 끝나지 않음")
		}
		time.Sleep(10 * time.Millisecond)
	}
	out = post(t, s, "/api/settings/test", settingsTestBody("하드웨어 교체 디스크 불량"), 200)
	if out["ready"] != true {
		t.Errorf("준비 뒤 응답: %v", out)
	}
	if st.Snapshot().Settings != nil {
		t.Error("설정이 저장됨")
	}
	// 기준표가 없으면 후보는 없고 안내할 수 있게 refCount 가 0 이다
	s2, _, _ := newTestServer(t)
	e := post(t, s2, "/api/settings/test", settingsTestBody("x"), 200)
	if e["refCount"] != float64(0) || len(e["candidates"].([]any)) != 0 {
		t.Errorf("기준표 없음: %v", e)
	}
}

// ---------- 내보내기 ----------

func TestSettingsExport(t *testing.T) {
	s, st, _ := shareServer(t)
	st.Update(func(d *Data) {
		d.RefPath, d.HistPath = `C:\업무\기준표_비밀.xlsx`, `C:\업무\과거_비밀.xlsx`
		d.Learned = []Learned{{Work: "홍길동 REQ1112222 비밀 작업", Gubun: "인시던트관리", Detail: "장애 점검"}}
		d.Known = []string{"REQ1112222"}
	})
	saveSettings(t, s, map[string]any{"target": 480, "timeFormula": "=XLOOKUP(D3,기준표!B:B,기준표!D:D)",
		"infra": []string{"운영", "개발"}, "phrases": []string{"OS 패치 진행"}, "usePhrases": false, "useHistory": true,
		"weights": []any{map[string]any{"word": "LDAP", "value": 2}}, "ignore": []string{"corp.local"},
		"rules": []any{ruleJSON([]string{"LDAP"}, "any", "인시던트관리", "장애 점검", -30)}})

	keys := func(parts ...string) (map[string]any, string) {
		out := post(t, s, "/api/settings/export", map[string]any{"parts": parts}, 200)
		if out["name"] != "업무량_설정.json" {
			t.Errorf("파일 이름: %v", out["name"])
		}
		text := out["content"].(string)
		var m map[string]any
		if err := json.Unmarshal([]byte(text), &m); err != nil {
			t.Fatalf("내용이 JSON 이 아님: %v", err)
		}
		return m, text
	}
	m, _ := keys("rules", "time")
	got := []string{}
	for k := range m {
		got = append(got, k)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"kind", "rules", "time", "version"}) || m["kind"] != "worklog-settings" || m["version"] != float64(1) {
		t.Errorf("고른 것만 들어야 함: %v", m)
	}
	if tm := m["time"].(map[string]any); tm["target"] != float64(480) || tm["formula"] != "=XLOOKUP(D3,기준표!B:B,기준표!D:D)" || len(tm) != 2 {
		t.Errorf("처리시간: %v", tm)
	}
	all, text := keys("rules", "weights", "ignore", "infra", "phrases", "time")
	if len(all) != 8 {
		t.Errorf("모두 고르면 8개 키: %v", all)
	}
	if ph := all["phrases"].(map[string]any); ph["usePhrases"] != false || ph["useHistory"] != true || len(ph["items"].([]any)) != 1 {
		t.Errorf("문구와 스위치: %v", ph)
	}
	for _, bad := range []string{"비밀", "REQ1112222", "홍길동", "refPath", "histPath", "learned", "known", "C:\\"} {
		if strings.Contains(text, bad) {
			t.Errorf("내보낸 파일에 %q 가 있음", bad)
		}
	}
	// 고르지 않았거나 모르는 항목은 거절
	post(t, s, "/api/settings/export", map[string]any{"parts": []string{}}, 400)
	post(t, s, "/api/settings/export", map[string]any{"parts": []string{"learned"}}, 400)
}

// ---------- 가져오기 검사 ----------

func TestSettingsImportRejectsBadFiles(t *testing.T) {
	s, st, dir := shareServer(t)
	saveSettings(t, s, map[string]any{"target": 480})
	snap := fmt.Sprint(st.Snapshot().Settings, st.Snapshot().SettingsRev)
	over := make([]string, maxInfra+1)
	for i := range over {
		over[i] = fmt.Sprint("서버", i)
	}
	bom := append([]byte{0xEF, 0xBB, 0xBF}, file(map[string]any{"infra": []string{"운영"}})...)
	cases := map[string]struct {
		body []byte
		code int
	}{
		"JSON 아님":    {[]byte("안녕하세요"), 400},
		"다른 JSON":    {[]byte(`{"name":"x","version":1}`), 400},
		"다른 종류":      {[]byte(`{"kind":"other","version":1,"infra":["a"]}`), 400},
		"새 버전":       {[]byte(`{"kind":"worklog-settings","version":2,"infra":["a"]}`), 400},
		"버전 없음":      {[]byte(`{"kind":"worklog-settings","infra":["a"]}`), 400},
		"UTF-8 아님":   {append([]byte(`{"kind":"worklog-settings","version":1,"infra":["`), 0xff, 0xfe, '"', ']', '}'), 400},
		"1MB 넘음":     {append(bytes.Repeat([]byte(" "), 1<<20), file(map[string]any{"infra": []string{"a"}})...), 413},
		"항목 없음":      {file(nil), 400},
		"형식 틀림":      {file(map[string]any{"rules": "x"}), 400},
		"가중치 값 글자":   {file(map[string]any{"weights": []any{map[string]any{"word": "a1", "value": "많이"}}}), 400},
		"한도 넘음":      {file(map[string]any{"infra": over}), 400},
		"조건에 문자열 없음": {file(map[string]any{"rules": []any{ruleJSON([]string{}, "any", "인시던트관리", "", 10)}}), 400},
		"함수 틀림":      {file(map[string]any{"time": map[string]any{"target": 450, "formula": "=RTD(1)"}}), 400},
		"목표 0":       {file(map[string]any{"time": map[string]any{"target": 0, "formula": ""}}), 400},
		"문구 객체 아님":   {file(map[string]any{"phrases": []string{"a"}}), 400},
	}
	for name, c := range cases {
		for _, path := range []string{"/api/settings/import/preview", fmt.Sprintf("/api/settings/import/apply?how=merge&rev=%d", settingsRev(t, s))} {
			w := rawPost(s, path, c.body)
			if w.Code != c.code {
				t.Errorf("%s %s: %d, want %d: %.200s", name, path, w.Code, c.code, w.Body)
				continue
			}
			var r map[string]any
			json.Unmarshal(w.Body.Bytes(), &r)
			if msg, _ := r["error"].(string); !hasKorean(msg) {
				t.Errorf("%s: 한글 메시지가 아님: %v", name, r)
			}
		}
	}
	if got := fmt.Sprint(st.Snapshot().Settings, st.Snapshot().SettingsRev); got != snap {
		t.Error("잘못된 파일이 설정을 바꿈")
	}
	if _, err := os.Stat(filepath.Join(dir, backupName)); err == nil {
		t.Error("잘못된 파일인데 백업 파일이 생김")
	}
	// 새 버전 메시지는 이유를 말한다
	w := rawPost(s, "/api/settings/import/preview", cases["새 버전"].body)
	if !strings.Contains(w.Body.String(), "새") {
		t.Errorf("새 버전 안내: %s", w.Body)
	}
	// BOM 이 있어도, 모르는 항목이 있어도 읽는다
	extra := bytes.Replace(bom, []byte(`"kind"`), []byte(`"memo":{"a":1},"kind"`), 1)
	for name, b := range map[string][]byte{"BOM": bom, "모르는 항목": extra} {
		w := rawPost(s, "/api/settings/import/preview", b)
		out := decode(t, w, 200)
		parts := out["parts"].([]any)
		if len(parts) != 1 || parts[0].(map[string]any)["key"] != "infra" {
			t.Errorf("%s: 미리보기 %v", name, out)
		}
	}
}

// ---------- 합치기와 바꾸기 ----------

func baseSettings() map[string]any {
	return map[string]any{"target": 480, "infra": []string{"운영"}, "phrases": []string{"OS 패치 진행"}, "usePhrases": false, "useHistory": true,
		"weights": []any{map[string]any{"word": "LDAP", "value": 2}}, "ignore": []string{"Corp.local"},
		"rules": []any{ruleJSON([]string{"LDAP"}, "any", "인시던트관리", "장애 점검", -10)}}
}

func fullFile() []byte {
	return file(map[string]any{
		"rules": []any{
			ruleJSON([]string{"ldap"}, "any", "인시던트관리", "장애 점검", -50), // 내 조건과 같다(대소문자만 다름)
			ruleJSON([]string{"방화벽"}, "any", "서비스 요청관리", "", 20)},
		"weights": []any{map[string]any{"word": "ldap", "value": 5}, map[string]any{"word": "커널", "value": 3}},
		"ignore":  []string{"corp.LOCAL", "새도메인"},
		"infra":   []string{"운영", "개발"},
		"phrases": map[string]any{"items": []string{"OS 패치 진행", "새 문구"}, "usePhrases": true, "useHistory": false},
		"time":    map[string]any{"target": 300, "formula": "=XLOOKUP(D3,기준표!B:B,기준표!D:D)"},
	})
}

func apply(s *Server, how string, formula bool, rev int64, body []byte) *httptest.ResponseRecorder {
	f := 0
	if formula {
		f = 1
	}
	return rawPost(s, fmt.Sprintf("/api/settings/import/apply?how=%s&formula=%d&rev=%d", how, f, rev), body)
}

func TestSettingsImportPreview(t *testing.T) {
	s, st, dir := shareServer(t)
	saveSettings(t, s, baseSettings())
	before := fmt.Sprint(st.Snapshot().Settings, st.Snapshot().SettingsRev)
	out := decode(t, rawPost(s, "/api/settings/import/preview", fullFile()), 200)
	count := map[string][3]float64{}
	for _, p := range out["parts"].([]any) {
		p := p.(map[string]any)
		count[p["key"].(string)] = [3]float64{p["count"].(float64), p["add"].(float64), p["have"].(float64)}
	}
	want := map[string][3]float64{"rules": {2, 1, 1}, "weights": {2, 1, 1}, "ignore": {2, 1, 1}, "infra": {2, 1, 1}, "phrases": {2, 1, 1}}
	for k, v := range want {
		if count[k] != v {
			t.Errorf("%s 개수(파일, 새로, 지금) = %v, want %v", k, count[k], v)
		}
	}
	tm := out["time"].(map[string]any)
	if tm["target"] != float64(300) || tm["formula"] != "=XLOOKUP(D3,기준표!B:B,기준표!D:D)" {
		t.Errorf("처리시간 미리보기: %v", tm)
	}
	if out["mergeError"] != "" || out["replaceError"] != "" {
		t.Errorf("오류가 없어야 함: %v", out)
	}
	if got := fmt.Sprint(st.Snapshot().Settings, st.Snapshot().SettingsRev); got != before {
		t.Error("미리보기가 설정을 바꿈")
	}
	if _, err := os.Stat(filepath.Join(dir, backupName)); err == nil {
		t.Error("미리보기가 백업을 만듦")
	}
}

func TestSettingsImportMerge(t *testing.T) {
	s, st, _ := shareServer(t)
	saveSettings(t, s, baseSettings())
	out := decode(t, apply(s, "merge", false, settingsRev(t, s), fullFile()), 200)
	c := st.Snapshot().Cfg()
	if len(c.Rules) != 2 || c.Rules[0].Points != -10 || c.Rules[1].Words[0] != "방화벽" {
		t.Errorf("조건: 같은 것은 하나, 내 값 유지: %+v", c.Rules)
	}
	if len(c.Weights) != 2 || c.Weights[0] != (Weight{"LDAP", 2}) || c.Weights[1] != (Weight{"커널", 3}) {
		t.Errorf("가중치: %+v", c.Weights)
	}
	if !slices.Equal(c.Ignore, []string{"Corp.local", "새도메인"}) || !slices.Equal(c.Infra, []string{"운영", "개발"}) || !slices.Equal(c.Phrases, []string{"OS 패치 진행", "새 문구"}) {
		t.Errorf("목록: %+v", c)
	}
	if c.UsePhrases || !c.UseHistory {
		t.Errorf("합치기는 내 스위치를 유지: %+v", c)
	}
	if c.Target != 480 || c.TimeFormula != "" {
		t.Errorf("합치기는 내 시간 설정을 유지하고 함수는 고르지 않으면 쓰지 않음: %d %q", c.Target, c.TimeFormula)
	}
	if out["hasBackup"] != true {
		t.Errorf("응답에 백업 표시가 없음: %v", out)
	}
	// 함수 칸을 고르면, 내 함수가 비어 있을 때만 파일의 함수를 쓴다
	s2, st2, _ := shareServer(t)
	saveSettings(t, s2, baseSettings())
	decode(t, apply(s2, "merge", true, settingsRev(t, s2), fullFile()), 200)
	if c := st2.Snapshot().Cfg(); c.TimeFormula == "" || c.Target != 480 {
		t.Errorf("빈 함수는 채움: %+v", c)
	}
	own := baseSettings()
	own["timeFormula"] = "=VLOOKUP(D3,기준표!B:D,3,0)"
	s3, st3, _ := shareServer(t)
	saveSettings(t, s3, own)
	decode(t, apply(s3, "merge", true, settingsRev(t, s3), fullFile()), 200)
	if c := st3.Snapshot().Cfg(); c.TimeFormula != "=VLOOKUP(D3,기준표!B:D,3,0)" {
		t.Errorf("내 함수가 이겨야 함: %q", c.TimeFormula)
	}
}

func TestSettingsImportReplace(t *testing.T) {
	s, st, _ := shareServer(t)
	saveSettings(t, s, baseSettings())
	only := file(map[string]any{"rules": []any{ruleJSON([]string{"방화벽"}, "all", "서비스 요청관리", "", 20)},
		"time": map[string]any{"target": 300, "formula": "=XLOOKUP(D3,기준표!B:B,기준표!D:D)"}})
	decode(t, apply(s, "replace", false, settingsRev(t, s), only), 200)
	c := st.Snapshot().Cfg()
	if len(c.Rules) != 1 || c.Rules[0].Words[0] != "방화벽" || c.Rules[0].Mode != "all" {
		t.Errorf("조건 바꾸기: %+v", c.Rules)
	}
	if len(c.Weights) != 1 || len(c.Infra) != 1 || len(c.Ignore) != 1 || len(c.Phrases) != 1 {
		t.Errorf("파일에 없는 항목은 그대로여야 함: %+v", c)
	}
	if c.Target != 300 || c.TimeFormula != "" {
		t.Errorf("목표는 바뀌고 함수는 고르지 않으면 그대로: %d %q", c.Target, c.TimeFormula)
	}
	decode(t, apply(s, "replace", true, settingsRev(t, s), only), 200)
	if c := st.Snapshot().Cfg(); c.TimeFormula == "" {
		t.Error("함수를 고르면 바뀌어야 함")
	}
	// 문구 항목은 스위치까지 바뀐다
	decode(t, apply(s, "replace", false, settingsRev(t, s), fullFile()), 200)
	c = st.Snapshot().Cfg()
	if !c.UsePhrases || c.UseHistory || len(c.Ignore) != 2 {
		t.Errorf("바꾸기 결과: %+v", c)
	}
	decode(t, apply(s, "other", false, settingsRev(t, s), only), 400)
}

func TestSettingsImportLimitAfterMerge(t *testing.T) {
	s, st, dir := shareServer(t)
	cur, add := make([]string, maxInfra-2), make([]string, 5)
	for i := range cur {
		cur[i] = fmt.Sprint("기존", i)
	}
	for i := range add {
		add[i] = fmt.Sprint("새것", i)
	}
	saveSettings(t, s, map[string]any{"target": 450, "infra": cur})
	f := file(map[string]any{"infra": add})
	pv := decode(t, rawPost(s, "/api/settings/import/preview", f), 200)
	if msg, _ := pv["mergeError"].(string); !hasKorean(msg) || pv["replaceError"] != "" {
		t.Errorf("미리보기의 한도 안내: %v", pv)
	}
	rev := settingsRev(t, s)
	r := decode(t, apply(s, "merge", false, rev, f), 400)
	if msg, _ := r["error"].(string); !strings.Contains(msg, "합친") {
		t.Errorf("합친 뒤 한도 메시지: %v", r)
	}
	if len(st.Snapshot().Cfg().Infra) != maxInfra-2 || settingsRev(t, s) != rev {
		t.Error("한도를 넘었는데 설정이 바뀜")
	}
	if _, err := os.Stat(filepath.Join(dir, backupName)); err == nil {
		t.Error("실패한 가져오기가 백업을 만듦")
	}
	decode(t, apply(s, "replace", false, rev, f), 200)
}

func TestSettingsImportRevConflict(t *testing.T) {
	s, st, dir := shareServer(t)
	saveSettings(t, s, baseSettings())
	old := settingsRev(t, s)
	saveSettings(t, s, baseSettings()) // 다른 창이 먼저 저장
	r := decode(t, apply(s, "replace", false, old, fullFile()), 409)
	if r["conflict"] != true {
		t.Errorf("충돌 표시: %v", r)
	}
	if len(st.Snapshot().Cfg().Rules) != 1 {
		t.Error("충돌했는데 설정이 바뀜")
	}
	if _, err := os.Stat(filepath.Join(dir, backupName)); err == nil {
		t.Error("충돌했는데 백업을 만듦")
	}
}

// ---------- 백업과 되돌리기 ----------

func TestSettingsBackupAndUndo(t *testing.T) {
	s, st, dir := shareServer(t)
	saveSettings(t, s, baseSettings())
	want := st.Snapshot().Cfg()
	if get(t, s, "/api/settings")["hasBackup"] != false {
		t.Error("백업이 없는데 있다고 함")
	}
	decode(t, rawPost(s, "/api/settings/import/undo", []byte(fmt.Sprintf(`{"rev":%d}`, settingsRev(t, s)))), 404)
	decode(t, apply(s, "replace", true, settingsRev(t, s), fullFile()), 200)
	b, err := os.ReadFile(filepath.Join(dir, backupName))
	if err != nil {
		t.Fatalf("백업 파일이 없음: %v", err)
	}
	var bk struct {
		Settings Settings `json:"settings"`
	}
	if json.Unmarshal(b, &bk) != nil || bk.Settings.Target != 480 || len(bk.Settings.Rules) != 1 {
		t.Errorf("백업 내용이 옛 설정이 아님: %s", b)
	}
	if st.Snapshot().Cfg().Target != 300 || get(t, s, "/api/settings")["hasBackup"] != true {
		t.Error("가져오기 결과나 백업 표시가 틀림")
	}
	// 옛 번호로는 되돌리지 않는다
	decode(t, rawPost(s, "/api/settings/import/undo", []byte(`{"rev":1}`)), 409)
	out := decode(t, rawPost(s, "/api/settings/import/undo", []byte(fmt.Sprintf(`{"rev":%d}`, settingsRev(t, s)))), 200)
	got := st.Snapshot().Cfg()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("되돌린 설정이 다름:\n%+v\n%+v", got, want)
	}
	if out["hasBackup"] != false || out["target"] != float64(480) {
		t.Errorf("되돌린 뒤 응답: %v", out)
	}
	if _, err := os.Stat(filepath.Join(dir, backupName)); err == nil {
		t.Error("되돌린 뒤에는 백업을 지움")
	}
	// 깨진 백업은 거절하고 설정을 건드리지 않는다
	os.WriteFile(filepath.Join(dir, backupName), []byte("깨짐"), 0o600)
	decode(t, rawPost(s, "/api/settings/import/undo", []byte(fmt.Sprintf(`{"rev":%d}`, settingsRev(t, s)))), 500)
	if fmt.Sprint(st.Snapshot().Cfg()) != fmt.Sprint(want) {
		t.Error("깨진 백업이 설정을 바꿈")
	}
}

func TestSettingsBackupIgnoredByGit(t *testing.T) {
	b, err := os.ReadFile(".gitignore")
	if err != nil || !strings.Contains(string(b), "worklog-settings") {
		t.Errorf(".gitignore 에 설정 백업이 없음: %v", err)
	}
}
