package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInfraRules(t *testing.T) {
	h := newHostCfg(Settings{})
	for _, c := range []struct {
		names []string
		want  string
	}{
		{[]string{"S2SBR0001"}, "Cloud"},
		{[]string{"SVR0001ev01", "SVR0001ev02"}, "Private Cloud"},
		{[]string{"H1ABC0001"}, "On-Premises"},
		{[]string{"H1ABC0001", "S2SBR0001"}, "OO"},
		{[]string{"SVR0001ev01", "SVR0001"}, "OO"},
		{[]string{"web01", "10.0.0.1"}, ""},
	} {
		if got := h.infraFor(c.names); got != c.want {
			t.Errorf("%v = %q, want %q", c.names, got, c.want)
		}
	}
	if got := newHostCfg(Settings{InfraRules: []string{"H1@@@####\t개발"}}).infraFor([]string{"H1ABC0001"}); got != "개발" {
		t.Errorf("더한 규칙: %q", got)
	}
}

func TestVMNamesAndRanges(t *testing.T) {
	h := newHostCfg(Settings{})
	for _, c := range []struct{ text, want string }{
		{"SVR0001ev01, SVR0001ev02 증설", "SVR0001ev01 SVR0001ev02"},
		{"SVR0001ev01~03 증설", "SVR0001ev01 SVR0001ev02 SVR0001ev03"},
		{"S2SBR0001~0003 서버", "S2SBR0001 S2SBR0002 S2SBR0003"},
		{"S2SBR0009~11 서버", "S2SBR0009 S2SBR0010 S2SBR0011"},
		{"S2SBR0001~10시 점검", "S2SBR0001"},
		{"webdev01 접속", ""},
	} {
		if got := strings.Join(h.knownHosts(c.text), " "); got != c.want {
			t.Errorf("%q = %q, want %q", c.text, got, c.want)
		}
	}
	if got := h.replaceHosts("OO 서버 점검", h.knownHosts("SVR0001ev01~03")); got != "SVR 서버 점검" {
		t.Errorf("VM 여러 대: %q", got)
	}
	if got := h.replaceHosts("S2SBR0001~3 서버 점검", h.knownHosts("S3ABC0001, S3ABC0002")); got != "S3ABC 서버 점검" {
		t.Errorf("범위 자리 바꾸기: %q", got)
	}
}

func TestNeverLearnHosts(t *testing.T) {
	h := newHostCfg(Settings{})
	detail := "S2SBR0001 서버의 SBR 펌웨어 gpu-node03 esx01.corp.local SVR0001ev01 재부팅"
	known := h.hostPrefixes([]string{detail})
	words := h.learnable(teachWords(detail, h), known)
	for _, w := range words {
		if strings.ContainsAny(strings.ToLower(w), "0123456789") || slices.Contains([]string{"sbr", "s2sbr", "svr", "node", "esx", "corp", "local"}, strings.ToLower(w)) {
			t.Errorf("호스트 낱말: %v", words)
		}
	}
	if len(words) == 0 {
		t.Error("남는 낱말이 있어야 한다")
	}
	if got := h.blankHosts("s2sbr0001 서버 SVR0001ev01 점검 SBR0002.corp.local"); strings.ContainsAny(got, "0123456789") || strings.Contains(got, "corp") {
		t.Errorf("지우기: %q", got)
	}

	s, st, _ := newTestServer(t)
	st.Update(func(d *Data) {
		d.Refs = []RefRow{{Gubun: "장애", Detail: "디스크", Template: "OO 서버 디스크 교체"}}
	})
	post(t, s, "/api/teach", map[string]any{"words": []string{"S2SBR0001"}, "gubun": "장애", "item": "디스크"}, 400)
	out := post(t, s, "/api/teach", map[string]any{"words": []string{"SVR0001ev01", "디스크"}, "gubun": "장애", "item": "디스크"}, 200)
	if r := st.Snapshot().Cfg().Rules; len(r) != 1 || !slices.Equal(r[0].Words, []string{"디스크"}) || out["skipped"] != float64(1) {
		t.Errorf("조건: %v %v", r, out)
	}
}

func TestCombinedRules(t *testing.T) {
	refs := []RefRow{{Gubun: "a", Detail: "하나", Template: "x"}, {Gubun: "a", Detail: "둘", Template: "y"}}
	rule := func(item string, words ...string) Rule {
		return Rule{On: true, Words: words, Mode: "all", Gubun: "a", Detail: item, Points: maxRulePoints}
	}
	m := NewMatcher(refs, nil, nil)
	a := m.With(Settings{Rules: []Rule{rule("하나", "펌웨어"), rule("둘", "펌웨어", "디스크")}}).Analyze("펌웨어 디스크 교체")
	if a.Suggestion.Row != 1 || a.Suggestion.Unsure {
		t.Errorf("낱말이 더 많은 조건: %+v", a.Suggestion)
	}
	a = m.With(Settings{Rules: []Rule{rule("하나", "펌웨어"), rule("둘", "디스크")}}).Analyze("펌웨어 디스크 교체")
	if !a.Suggestion.Unsure {
		t.Errorf("같으면 추정: %+v", a.Suggestion)
	}
}

func TestCleanHostLearning(t *testing.T) {
	s, st, _ := newTestServer(t)
	st.Update(func(d *Data) {
		cfg := d.Cfg()
		cfg.Rules = []Rule{{On: true, Words: []string{"S2SBR0001", "디스크"}, Mode: "all", Detail: "디스크", Points: 100},
			{On: true, Words: []string{"SBR"}, Mode: "all", Detail: "디스크", Points: 100},
			{On: true, Words: []string{"L4"}, Mode: "all", Detail: "디스크", Points: 100}}
		d.Settings = &cfg
		d.Learned = []Learned{{Work: "s2sbr0001 디스크 교체", Detail: "디스크"}}
	})
	s.cleanHostLearning([]HistRow{{Work: "S2SBR0002 서버 점검"}})
	d := st.Snapshot()
	r := d.Cfg().Rules
	if len(r) != 2 || !slices.Equal(r[0].Words, []string{"디스크"}) || !slices.Equal(r[1].Words, []string{"L4"}) || d.Learned[0].Work != "디스크 교체" {
		t.Errorf("정리: %v %v", r, d.Learned)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(st.path), strings.TrimSuffix(filepath.Base(st.path), ".json")+".before-host-clean.json")); err != nil {
		t.Error("복사본이 없다")
	}
}

func TestInfraList(t *testing.T) {
	cfg, err := NormalizeSettings(Settings{Target: 450, Infra: []string{"클라우드", "Cloud", "개발"}, InfraRules: []string{"H1*####\t온프레미스"}})
	if err != nil || !slices.Equal(cfg.Infra, []string{"Cloud", "개발"}) || cfg.InfraRules[0] != "H1*####\tOn-Premises" {
		t.Fatalf("%v %v %v", cfg.Infra, cfg.InfraRules, err)
	}
	if got := infraValues(cfg); !slices.Equal(got, []string{"Cloud", "개발", "On-Premises", "Private Cloud"}) {
		t.Errorf("목록: %v", got)
	}
	c := NewCompleter(defaultSettings(), []HistRow{{Infra: "온프레미스"}}, nil)
	if c.Complete("infra", "Clo") != "ud" || c.Complete("infra", "온") != "" {
		t.Errorf("회색 완성: %q %q", c.Complete("infra", "Clo"), c.Complete("infra", "온"))
	}
}
