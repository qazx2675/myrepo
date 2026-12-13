package main

import (
	"strings"
	"testing"
)

func TestNormalizeQuery(t *testing.T) {
	for in, want := range map[string]string{
		"1000대 서버":  " 여러서버  서버",
		"서버 50 대에서": "서버  여러서버 에서",
		"RHEL8 대상":  "rhel8 대상",
		"x1000대":    "x1000대",
		"LDAP설정":    "ldap설정",
	} {
		if got := normalizeQuery(in); got != want {
			t.Errorf("normalizeQuery(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFeatures(t *testing.T) {
	got := strings.Join(features(normalizeQuery("LDAP설정파일을 봐 ip_change -w host.txt. a")), "|")
	want := "ldap|설정|정파|파일|일을|봐|ip_change|ip|change|-w|host.txt|host|txt"
	if got != want {
		t.Fatalf("features:\n got %s\nwant %s", got, want)
	}
}

const searchRec = `[gossh]
K 여러서버, 원격, 일괄
O -w 호스트 목록 파일
O -b 결과가 같은 호스트를 한 그룹으로 묶는다
Q 여러 서버에서 같은 명령을 동시에 실행하고 싶다
A gossh -w hosts.txt "uptime"
Q 결과가 같은 서버끼리 묶어서 보고 싶다
K 그룹, 그룹별, 설정파일, 비교, 다른 서버
A gossh -w hosts.txt -b "cat /etc/redhat-release"
[ldap_check]
K ldap, 인증
Q 이 서버의 LDAP 상태를 점검하고 싶다
A ldap_check
[pm_monitor]
Q OS 설치 진행 상황을 보고 싶다
A bash install_mn.sh hosts.txt
`

func TestSearchRanks(t *testing.T) {
	r := recFrom(t, searchRec, &Conf{})
	ix := buildQIndex(r)
	hits := ix.Search("1000대 서버에 대한 ldap설정파일을 그룹별로 확인하려면 어떻게 해야해?", 3)
	if len(hits) == 0 || r.Tools[hits[0].Tool].Name != "gossh" || hits[0].Task != 1 {
		t.Fatalf("top hit: %+v", hits)
	}
	tl := &r.Tools[hits[0].Tool]
	opts := taskOpts(r.Tools, tl, &tl.Tasks[hits[0].Task])
	if len(opts) != 2 || opts[0].Flag != "-w" || opts[1].Flag != "-b" {
		t.Fatalf("options of the hit: %+v", opts)
	}
	if h := ix.Search("설치 진행", 0); len(h) == 0 || r.Tools[h[0].Tool].Name != "pm_monitor" {
		t.Fatalf("설치 진행: %+v", h)
	}
	if h := ix.Search("어떻게 해야해?", 0); len(h) != 0 {
		t.Fatalf("question words alone must not match: %+v", h)
	}
	if h := ix.Search("", 0); len(h) != 0 {
		t.Fatal("empty query")
	}
}

func TestTaskOptsWord(t *testing.T) {
	tl := &Tool{Opts: []Opt{{"-w", "a"}, {"-b", "b"}, {"-rpm", "c"}}}
	tk := &Task{A: []string{`gossh -w=h.txt "echo -b"`, "gossh -rpmx"}}
	o := taskOpts(nil, tl, tk)
	if len(o) != 1 || o[0].Flag != "-w" {
		t.Fatalf("only real option words count: %+v", o)
	}
}

func TestRunQuery(t *testing.T) {
	a := newTestApp(t, tuiConf, searchRec)
	var errb strings.Builder
	if Dispatch(a, &errb, []string{"-q", "1000대", "서버", "ldap설정파일", "그룹별"}) != 0 {
		t.Fatalf("exit: %s", errb.String())
	}
	out := a.Out.(interface{ String() string }).String()
	for _, w := range []string{"[1] gossh - 결과가 같은 서버끼리", `    $ gossh -w hosts.txt -b "cat /etc/redhat-release"`, "    옵션 -w: 호스트 목록 파일", "    옵션 -b: 결과가", "(명령만 출력: mnc -r gossh 2)"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in\n%s", w, out)
		}
	}
	errb.Reset()
	if Dispatch(a, &errb, []string{"-q", "zzzz"}) != 1 || !strings.Contains(errb.String(), "일치하는 추천 작업이 없습니다: zzzz") {
		t.Fatalf("no hit: %s", errb.String())
	}
	if Dispatch(a, &errb, []string{"-q"}) != 1 || !strings.Contains(errb.String(), "사용법: mnc -q") {
		t.Fatal("usage")
	}
}
