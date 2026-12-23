package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// 미리 거르는 단계가 정규식에 맞는 줄을 버리면 장애를 놓친다. 모든 규칙과 시험 줄의 조합에서 확인한다.
func TestRequiredLiteralsNeverDropMatch(t *testing.T) {
	cfg := defaultConfig()
	if err := cfg.compile(); err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, f := range []string{"testdata/coverage/cases.txt", "council_test.go", "rules_test.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range strings.Split(string(b), "\n") {
			texts = append(texts, l, strings.ToUpper(l))
		}
	}
	skipped := 0
	check := func(id string, re *regexp.Regexp, lits []string) {
		if lits == nil {
			skipped++
			t.Logf("항상 정규식을 돌리는 규칙: %s", id)
		}
		for _, x := range texts {
			if re.MatchString(x) && !mayMatch(lits, strings.ToLower(x)) {
				t.Errorf("%s: 정규식은 맞는데 글자 %q 가 없다고 버림\n%s", id, lits, x)
			}
		}
	}
	for _, r := range append(append([]Rule{}, cfg.Rules...), cfg.WarnRules...) {
		check(r.ID, r.re, r.lits)
	}
	for _, e := range cfg.ExcludeRules {
		check(e.ID, e.re, e.lits)
	}
	if skipped > 15 {
		t.Errorf("거르지 못하는 규칙이 %d개로 너무 많음", skipped)
	}
}

func TestRequiredLiterals(t *testing.T) {
	for _, c := range []struct {
		pat  string
		want string
	}{
		{`(?i)Kernel panic`, "kernel panic"},
		{`(?i)(foo.*barbar|bazqux)`, "barbar,bazqux"},
		{`(?i)(foo|[0-9]+)`, ""},
		{`(?i)(?:abcdef)?xyz`, "xyz"},
		{`(?i)a|b`, ""},
	} {
		if got := strings.Join(requiredLiterals(c.pat), ","); got != c.want {
			t.Errorf("%s: %q, 원하는 것 %q", c.pat, got, c.want)
		}
	}
}
