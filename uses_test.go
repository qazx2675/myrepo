package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// 화면은 내보낼 항목을 모두 골라 보낸다. 사용 횟수는 저장되고, 파일로 옮겨지고, 되돌려진다.
func TestUsesAndExportAllParts(t *testing.T) {
	s, st, _ := newTestServer(t)
	st.Update(func(d *Data) {
		cfg := d.Cfg()
		cfg.Bundles = []string{"g1\t점검\t점검묶음"}
		cfg.Follow = []string{"g1\t점검\tg1\t보고"}
		cfg.Repeat = []string{"매일\tg1\t보고"}
		d.Settings, d.SettingsRev = &cfg, 5
	})
	call := func(method, path, body string) (int, map[string]any) {
		r := httptest.NewRequest(method, "http://"+s.host+path, strings.NewReader(body))
		r.Header.Set("X-Token", s.token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		out := map[string]any{}
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	for range 3 {
		call("POST", "/api/use", `{"key":"i\tsw01"}`)
	}
	if _, out := call("GET", "/api/uses", ""); out["uses"].(map[string]any)["i\tsw01"] != 3.0 {
		t.Fatalf("횟수: %v", out)
	}
	code, out := call("POST", "/api/settings/export", `{"parts":["rules","weights","ignore","infra","phrases","time","bundles","follow","repeat","uses"]}`)
	if code != 200 {
		t.Fatalf("모두 내보내기: %d %v", code, out)
	}
	file := out["content"].(string)
	st.Update(func(d *Data) {
		cfg := d.Cfg()
		cfg.Bundles, cfg.Follow, cfg.Repeat = []string{}, []string{}, []string{}
		d.Settings = &cfg
	})
	s.writeUses(map[string]int{"i\tsw01": 1, "i\tsw02": 9})
	code, out = call("POST", "/api/settings/import/apply?how=merge&formula=0&rev=5", file)
	if code != 200 || len(out["bundles"].([]any)) != 1 || len(out["follow"].([]any)) != 1 || len(out["repeat"].([]any)) != 1 {
		t.Fatalf("가져오기: %d %v", code, out)
	}
	if u := s.uses(); u["i\tsw01"] != 3 || u["i\tsw02"] != 9 {
		t.Fatalf("합친 횟수: %v", u)
	}
	b, _ := json.Marshal(map[string]any{"rev": out["rev"]})
	if code, out = call("POST", "/api/settings/import/undo", string(b)); code != 200 {
		t.Fatalf("되돌리기: %d %v", code, out)
	}
	if u := s.uses(); u["i\tsw01"] != 1 || u["i\tsw02"] != 9 {
		t.Fatalf("되돌린 횟수: %v", u)
	}
}
