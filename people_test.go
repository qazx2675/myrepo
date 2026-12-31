package main

import "testing"

func TestFindPeople(t *testing.T) {
	past := NewPast([]HistRow{{User: "홍길동", Dept: "인프라팀"}, {User: "홍길동", Dept: "인프라팀"}, {User: "홍길동", Dept: "개발팀"},
		{User: "홍길", Dept: "A"}, {User: "홍길순", Dept: ""}, {User: "확인 필요", Dept: "B"}})
	got := findPeople("홍길", past.people, map[string]map[string]int{"홍길동": {"개발팀": 5}})
	if len(got) != 3 || got[0].Dept != "A" || got[1].Dept != "개발팀" || got[2].Dept != "인프라팀" {
		t.Fatalf("%+v", got)
	}
	if n := len(findPeople("", past.people)); n != 0 {
		t.Fatal(n)
	}
}

func TestBundleSettings(t *testing.T) {
	c := defaultSettings()
	c.Bundles = []string{" 서비스 요청관리 계정 생성 [계정] ", ""}
	out, err := NormalizeSettings(c)
	if err != nil || len(out.Bundles) != 1 {
		t.Fatalf("%v %v", out.Bundles, err)
	}
	c.Bundles = []string{"보안 관리\tSSI 취약점 조치\t보안/점검 (월)", "a\tb"}
	if out, err := NormalizeSettings(c); err != nil || len(out.Bundles) != 2 || out.Bundles[0] != c.Bundles[0] {
		t.Fatal(out.Bundles, err)
	}
	for _, bad := range []string{"계정 생성", "[계정]", "계정 [ ]", "계정\t "} {
		c.Bundles = []string{bad}
		if _, err := NormalizeSettings(c); fieldOf(err) != "bundles" {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
