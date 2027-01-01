package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestInfraGuess(t *testing.T) {
	custom := newHostCfg(Settings{InfraOnpremName: "사내", InfraDefault: "Cloud"})
	off := newHostCfg(Settings{})
	off.noInfra = true
	for _, c := range []struct {
		name       string
		h          *hostCfg
		names      []string
		value, why string
	}{
		{"규칙 없는 이름", newHostCfg(Settings{}), []string{"was013"}, "On-Prem", "none"},
		{"호스트 없음", newHostCfg(Settings{}), nil, "On-Prem", "none"},
		{"섞임", newHostCfg(Settings{}), []string{"H1ABC0001", "S2SBR0001"}, "On-Prem", "mixed"},
		{"확실", newHostCfg(Settings{}), []string{"S2SBR0001"}, "Cloud", ""},
		{"설정 없이", nil, nil, "On-Prem", "none"},
		{"기능 끔", off, []string{"was013"}, "", ""},
		{"바꾼 기본값", custom, nil, "Cloud", "none"},
		{"바꾼 표기", custom, []string{"H1ABC0001"}, "사내", ""},
		{"기본값이 온프레미스", newHostCfg(Settings{InfraOnpremName: "사내", InfraDefault: "On-Prem"}), nil, "사내", "none"},
	} {
		if v, why := c.h.infraGuess(c.names); v != c.value || why != c.why {
			t.Errorf("%s: %q %q, want %q %q", c.name, v, why, c.value, c.why)
		}
	}
}

func TestInfraNames(t *testing.T) {
	cfg, err := NormalizeSettings(Settings{Target: 450, InfraOnpremName: " 사내 ", InfraDefault: "on - premises",
		Infra: []string{"사내", "On-Premises", "온프레미즈", "cloud2"}, InfraRules: []string{"H1*####\tON-PREM"}})
	if err != nil || cfg.InfraOnpremName != "사내" || cfg.InfraDefault != "On-Prem" || cfg.InfraRules[0] != "H1*####\tOn-Prem" ||
		!slices.Equal(cfg.Infra, []string{"On-Prem", "cloud2"}) {
		t.Fatalf("%+v %v", cfg, err)
	}
	if got := infraValues(cfg); !slices.Equal(got, []string{"사내", "cloud2", "Cloud", "Private Cloud"}) {
		t.Errorf("목록: %v", got)
	}
	for _, s := range []Settings{
		{InfraOnpremName: "cloud"}, {InfraOnpremName: "Private  Cloud"}, {InfraOnpremName: "클라우드"}, {InfraOnpremName: "oo"}, {InfraOnpremName: "확인 필요"}, {InfraDefault: "확인필요"},
		{InfraOnpremName: "a\nb"}, {InfraOnpremName: strings.Repeat("가", maxInfraRunes+1)},
		{InfraDefault: "OO"}, {InfraDefault: "a\nb"}, {InfraDefault: strings.Repeat("a", maxInfraRunes+1)},
	} {
		s.Target = 450
		if _, err := NormalizeSettings(s); err == nil || fieldOf(err) != "infra" {
			t.Errorf("%q %q: 오류가 나야 함 %v", s.InfraOnpremName, s.InfraDefault, err)
		}
	}
	// 못 쓰는 함수가 남아 있어도 저장을 막지 않는다
	if c, err := NormalizeSettings(Settings{Target: 450, TimeFormula: "=RTD(1)"}); err != nil || c.TimeFormula != "" {
		t.Errorf("함수: %q %v", c.TimeFormula, err)
	}
}

func TestInfraOldSettings(t *testing.T) {
	var d Data
	if err := json.Unmarshal([]byte(`{"settings":{"target":450,"infra":["On-Premises","On-Prem"],"infraRules":["H1*####\tOn-Premises"]}}`), &d); err != nil {
		t.Fatal(err)
	}
	c := d.Cfg()
	if c.InfraOnpremName != "On-Prem" || c.InfraDefault != "On-Prem" || !slices.Equal(c.Infra, []string{"On-Prem"}) || c.InfraRules[0] != "H1*####\tOn-Prem" {
		t.Errorf("%+v", c)
	}
	if d.Settings.InfraRules[0] != "H1*####\tOn-Premises" {
		t.Error("저장된 값을 바꿈")
	}
}

func TestInfraSpellingOnPastValues(t *testing.T) {
	// 설정의 목록이 먼저 답하지 못하는 글로, 과거 기록 쪽 변환만 본다
	got := showEntries(newPastWords([]HistRow{{Infra: "온프레미스"}, {Infra: "Zone"}, {Infra: "사내"}}, make([][]string, 3)).infra, "사내")
	if len(got) != 2 || got[0].text != "Zone" || got[1].text != "사내" || got[1].n != 2 {
		t.Errorf("과거 목록: %+v", got)
	}
	cfg := defaultSettings()
	cfg.InfraOnpremName = "사내"
	c := NewCompleter(cfg, []HistRow{{Infra: "온프레미스"}}, nil)
	if got := c.Complete("infra", "On"); got != "" {
		t.Errorf("바꾸기 전 표기를 제안함: %q", got)
	}
}

func TestInfraHTTP(t *testing.T) {
	s, st, _ := setupTime(t, "")
	if err := st.SaveHistory(`C:\a\과거.xlsx`, "2026-12-20 09:00", []HistRow{{Infra: "On-Premises", No: "y1"}, {Infra: "사내", No: "y2"}}); err != nil {
		t.Fatal(err)
	}
	saveSettings(t, s, map[string]any{"target": 450, "infraOnpremName": "사내", "infraDefault": "On-Premises"})
	cfg := decode(t, do(s, "GET", "/api/settings", "", nil), 200)
	if cfg["infraOnpremName"] != "사내" || cfg["infraDefault"] != "On-Prem" {
		t.Errorf("설정: %v", cfg)
	}
	if row := rowsOf(t, s, "2026-12-18 REQ1112222").Rows[0]; row.Infra != "사내" || row.InfraWhy != "none" {
		t.Errorf("행: %q %q", row.Infra, row.InfraWhy)
	}
	if w := do(s, "GET", "/api/infra", "", nil); strings.Count(w.Body.String(), "사내") != 1 || strings.Contains(w.Body.String(), "On-Prem") {
		t.Errorf("과거 목록: %d %s", w.Code, w.Body)
	}
}

func TestInfraRowAndJudge(t *testing.T) {
	s, st, _ := setupTime(t, "")
	row := rowsOf(t, s, "2026-12-18 REQ1112222\n2026-12-18 REQ1112299").Rows
	if row[0].Infra != "On-Prem" || row[0].InfraWhy != "none" || row[1].Infra != "" || row[1].InfraWhy != "" {
		t.Errorf("행: %q %q / %q %q", row[0].Infra, row[0].InfraWhy, row[1].Infra, row[1].InfraWhy)
	}
	judge := func(sel string) map[string]any {
		return post(t, s, "/api/judge", map[string]any{"mode": "host", "selection": sel, "work": "x"}, 200)
	}
	if out := judge("SBR0001\nL0001"); out["infra"] != "On-Prem" || out["infraWhy"] != "mixed" {
		t.Errorf("섞임: %v", out)
	}
	if out := judge("was013"); out["infra"] != "" || out["infraWhy"] != nil {
		t.Errorf("모르는 이름: %v", out)
	}
	st.Update(func(d *Data) { d.UI.Off = []string{"infra"} })
	if row := rowsOf(t, s, "2026-12-18 REQ1112222").Rows[0]; row.Infra != "" || row.InfraWhy != "" {
		t.Errorf("기능 끔: %q %q", row.Infra, row.InfraWhy)
	}
	if out := judge("SBR0001\nL0001"); out["infra"] != "" || out["infraWhy"] != nil {
		t.Errorf("기능 끔 판단: %v", out)
	}
}

func TestInfraShare(t *testing.T) {
	s, st, _ := shareServer(t)
	saveSettings(t, s, baseSettings())
	// 함수가 든 예전 파일. 함수는 글이 아니어도 읽지 않는다
	old := file(map[string]any{"infra": []string{"On-Premises"}, "time": map[string]any{"target": 300, "formula": 7}})
	decode(t, apply(s, "replace", false, settingsRev(t, s), old), 200)
	if c := st.Snapshot().Cfg(); c.Target != 300 || c.TimeFormula != "" || c.InfraOnpremName != "On-Prem" || !slices.Equal(c.Infra, []string{"On-Prem"}) {
		t.Errorf("예전 파일: %+v", c)
	}
	neu := file(map[string]any{"infra": []string{"사내"}, "infraOnpremName": "사내", "infraDefault": "Cloud"})
	decode(t, apply(s, "merge", false, settingsRev(t, s), neu), 200)
	if c := st.Snapshot().Cfg(); c.InfraOnpremName != "On-Prem" || c.InfraDefault != "On-Prem" || !slices.Equal(c.Infra, []string{"On-Prem"}) {
		t.Errorf("합치기: %+v", c)
	}
	decode(t, apply(s, "replace", false, settingsRev(t, s), neu), 200)
	if c := st.Snapshot().Cfg(); c.InfraOnpremName != "사내" || c.InfraDefault != "Cloud" || !slices.Equal(c.Infra, []string{"On-Prem"}) {
		t.Errorf("바꾸기: %+v", c)
	}
	out := post(t, s, "/api/settings/export", map[string]any{"parts": []string{"infra"}}, 200)
	var m map[string]any
	if err := json.Unmarshal([]byte(out["content"].(string)), &m); err != nil || m["infraOnpremName"] != "사내" || m["infraDefault"] != "Cloud" {
		t.Errorf("내보내기: %v %v", m, err)
	}
	bad := file(map[string]any{"infra": []string{"a"}, "infraDefault": "OO"})
	decode(t, apply(s, "replace", false, settingsRev(t, s), bad), 400)
}

// 가져오기 전에 온프레미스 표기와 기본값이 바뀌는 것을 보여 준다.
func TestImportPreviewInfraNames(t *testing.T) {
	s, _, _ := newTestServer(t)
	body := []byte(`{"kind":"worklog-settings","version":1,"infra":["사내"],"infraOnpremName":"사내","infraDefault":"Cloud"}`)
	got, _ := json.Marshal(decode(t, rawPost(s, "/api/settings/import/preview", body), 200)["infraNames"])
	want := `[{"cur":"On-Prem","label":"온프레미스 표기","value":"사내"},{"cur":"On-Prem","label":"판단이 어려울 때 넣을 값","value":"Cloud"}]`
	if string(got) != want {
		t.Errorf("미리보기: %s", got)
	}
}
