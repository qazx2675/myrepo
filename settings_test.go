package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsDefaults(t *testing.T) {
	// 설정이 없는 옛 파일은 기본값을 받는다
	p := filepath.Join(t.TempDir(), "worklog-data.json")
	os.WriteFile(p, []byte(`{"refPath":"a.xlsx"}`), 0o600)
	st, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	got := st.Snapshot().Cfg()
	if got.Target != 450 || got.TimeFormula != "" || !got.UsePhrases || !got.UseHistory {
		t.Errorf("기본값이 다름: %+v", got)
	}
	if got.Infra == nil || got.Phrases == nil {
		t.Error("목록이 nil 임")
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "null") {
		t.Errorf("JSON 에 null 이 있음: %s", b)
	}
	// 설정을 저장하지 않은 파일에는 settings 가 생기지 않는다
	if err := st.Update(func(d *Data) { d.RefPath = "b.xlsx" }); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	if strings.Contains(string(raw), `"settings"`) {
		t.Errorf("저장하지 않은 설정이 파일에 생김: %s", raw)
	}
}

func TestSettingsSaveKeepsFalseAndEmpty(t *testing.T) {
	p := filepath.Join(t.TempDir(), "worklog-data.json")
	st, _ := OpenStore(p)
	in := Settings{Target: 300, UsePhrases: false, UseHistory: false, Infra: []string{}, Phrases: []string{}}
	if err := st.Update(func(d *Data) { d.Settings = &in }); err != nil {
		t.Fatal(err)
	}
	st2, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	got := st2.Snapshot().Cfg()
	if got.Target != 300 || got.UsePhrases || got.UseHistory {
		t.Errorf("저장한 false 가 사라짐: %+v", got)
	}
}

func TestNormalizeSettings(t *testing.T) {
	got, err := NormalizeSettings(Settings{
		Target:      450,
		TimeFormula: "  =XLOOKUP(D3,기준표!B:B,기준표!D:D) ",
		Infra:       []string{" 서버 ", "", "스토리지\r\n", "서버", "Server", "server", "네트\n워크"},
		Phrases:     []string{"  OS 패치 진행  ", "OS 패치 진행", "", "OS 패치\r\n진행", "\n\n"},
		UsePhrases:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.TimeFormula != "=XLOOKUP(D3,기준표!B:B,기준표!D:D)" {
		t.Errorf("함수 앞뒤 공백: %q", got.TimeFormula)
	}
	wantInfra := []string{"서버", "스토리지", "Server", "server", "네트 워크"}
	if strings.Join(got.Infra, "|") != strings.Join(wantInfra, "|") {
		t.Errorf("infra = %q, want %q", got.Infra, wantInfra)
	}
	if strings.Join(got.Phrases, "|") != "OS 패치 진행" {
		t.Errorf("phrases = %q", got.Phrases)
	}
	if got.UseHistory {
		t.Error("보내지 않은 useHistory 는 false 로 저장되어야 함(전체 교체)")
	}

	// nil 목록은 빈 목록
	got, err = NormalizeSettings(Settings{Target: 1})
	if err != nil || got.Infra == nil || got.Phrases == nil {
		t.Errorf("nil 목록: %+v %v", got, err)
	}
}

func TestNormalizeSettingsLimits(t *testing.T) {
	many := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "항목" + strings.Repeat("a", 3) + string(rune('가'+i%1000)) + string(rune('가'+i/1000))
		}
		return out
	}
	bad := map[string]Settings{
		"목표 0":       {Target: 0},
		"목표 1441":    {Target: 1441},
		"목표 음수":      {Target: -1},
		"함수":         {Target: 450, TimeFormula: "=HYPERLINK(A1)"},
		"infra 201":  {Target: 450, Infra: many(201)},
		"문구 1001":    {Target: 450, Phrases: many(1001)},
		"문구 501자":    {Target: 450, Phrases: []string{strings.Repeat("가", 501)}},
		"infra 101자": {Target: 450, Infra: []string{strings.Repeat("a", 101)}},
	}
	for name, s := range bad {
		if _, err := NormalizeSettings(s); err == nil {
			t.Errorf("%s: 오류가 나야 함", name)
		}
	}
	good := map[string]Settings{
		"목표 1440":    {Target: 1440},
		"infra 200":  {Target: 450, Infra: many(200)},
		"문구 1000":    {Target: 450, Phrases: many(1000)},
		"문구 500자":    {Target: 450, Phrases: []string{strings.Repeat("가", 500)}},
		"infra 100자": {Target: 450, Infra: []string{strings.Repeat("a", 100)}},
	}
	for name, s := range good {
		if _, err := NormalizeSettings(s); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSettingsRoutes(t *testing.T) {
	s, st, _ := newTestServer(t)

	// 처음에는 기본값
	got := get(t, s, "/api/settings")
	if got["target"] != float64(450) || got["usePhrases"] != true || got["useHistory"] != true {
		t.Errorf("기본값: %v", got)
	}
	if _, ok := got["infra"].([]any); !ok {
		t.Errorf("infra 가 목록이 아님: %v", got["infra"])
	}

	// 저장하면 정리된 값을 돌려주고 파일에도 남는다
	out := post(t, s, "/api/settings", map[string]any{
		"target": 480, "timeFormula": "=XLOOKUP(D3,기준표!B:B,기준표!D:D)",
		"infra": []string{" 서버 ", "서버", ""}, "phrases": []string{},
		"usePhrases": false, "useHistory": true, "rev": 0,
	}, 200)
	if out["target"] != float64(480) || out["usePhrases"] != false {
		t.Errorf("저장 응답: %v", out)
	}
	if l := out["infra"].([]any); len(l) != 1 || l[0] != "서버" {
		t.Errorf("infra 정리: %v", out["infra"])
	}
	c := st.Snapshot().Cfg()
	if c.Target != 480 || c.UsePhrases {
		t.Errorf("저장 안 됨: %+v", c)
	}
	// false 와 빈 목록이 다시 읽어도 유지된다
	got = get(t, s, "/api/settings")
	if got["usePhrases"] != false {
		t.Errorf("false 가 사라짐: %v", got)
	}

	// 잘못된 값은 400, 이전 설정은 그대로
	tooMany := make([]string, 201)
	for i := range tooMany {
		tooMany[i] = "a" + string(rune('가'+i))
	}
	for name, body := range map[string]map[string]any{
		"목표":    {"target": 5000},
		"함수":    {"target": 450, "timeFormula": "=RTD(1)"},
		"너무 많음": {"target": 450, "infra": tooMany},
	} {
		body["rev"] = settingsRev(t, s)
		r := post(t, s, "/api/settings", body, 400)
		msg, _ := r["error"].(string)
		if msg == "" || !strings.ContainsFunc(msg, func(r rune) bool { return r >= '가' && r <= '힣' }) {
			t.Errorf("%s: 오류 메시지가 한글이 아님: %q", name, msg)
		}
	}
	if st.Snapshot().Cfg().Target != 480 {
		t.Error("잘못된 요청이 설정을 바꿈")
	}

	// 토큰이 없으면 거절
	w := do(s, "GET", "/api/settings", "", func(r *http.Request) { r.Header.Del("X-Token") })
	if w.Code == 200 {
		t.Error("토큰 없이 설정을 읽음")
	}
}

// 다른 창이 저장한 설정을 Update 가 지우지 않는다.
func TestUpdateKeepsOtherWindowSettings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "worklog-data.json")
	a, _ := OpenStore(p)
	b, _ := OpenStore(p)
	cfg := Settings{Target: 333, Infra: []string{"서버"}, Phrases: []string{}, UsePhrases: false, UseHistory: true}
	if err := a.Update(func(d *Data) { d.Settings = &cfg }); err != nil {
		t.Fatal(err)
	}
	// b 는 설정이 저장된 것을 모른 채 다른 값을 저장한다
	if err := b.Update(func(d *Data) { d.RefPath = "x.xlsx" }); err != nil {
		t.Fatal(err)
	}
	got := b.Snapshot().Cfg()
	if got.Target != 333 || got.UsePhrases || len(got.Infra) != 1 {
		t.Errorf("다른 창의 설정을 잃음: %+v", got)
	}
	raw, _ := os.ReadFile(p)
	if !strings.Contains(string(raw), "333") {
		t.Errorf("파일에서 설정이 사라짐: %s", raw)
	}
}
