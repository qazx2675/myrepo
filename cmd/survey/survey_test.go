package main

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
	"time"
)

func TestParsePdshLine(t *testing.T) {
	cases := []struct {
		in         string
		host, rest string
		ok         bool
	}{
		{"web01: /appl -ro nas-a:/appl2/appl2", "web01", "/appl -ro nas-a:/appl2/appl2", true},
		{"web01:/appl", "web01", "/appl", true},
		{"db-02: ssh: connect to host db-02 port 22: Connection refused", "db-02", "ssh: connect to host db-02 port 22: Connection refused", true},
		{"no colon here", "", "", false},
		{": leading", "", "", false},
		{"has space: x", "", "", false},
	}
	for _, c := range cases {
		h, r, ok := parsePdshLine(c.in)
		if ok != c.ok || h != c.host || r != c.rest {
			t.Errorf("parsePdshLine(%q) = (%q,%q,%v), want (%q,%q,%v)", c.in, h, r, ok, c.host, c.rest, c.ok)
		}
	}
}

func TestExtractConfigValue(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		{[]string{"/appl -ro,soft nas-a:/appl2/appl2"}, "nas-a:/appl2/appl2"},
		{[]string{"# comment", "/appl  -fstype=nfs  nas-b:/appl2/appl2"}, "nas-b:/appl2/appl2"},
		{[]string{""}, ""},
		{[]string{"/appl nomount"}, "nomount"},
		{[]string{"ERROR: grep exited 1"}, ""},              // '/' 로 시작 안 함 → 설정값 없음
		{[]string{"bash: cat: command not found"}, ""},      // 에러 라인 무시
	}
	for _, c := range cases {
		if got := extractConfigValue(c.in); got != c.want {
			t.Errorf("extractConfigValue(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestApplStatus(t *testing.T) {
	mounts := []MountRule{{Name: "nas-a", Location: "A센터"}, {Name: "nas-b", Location: "B센터"}}
	cases := []struct {
		cv, loc    string
		mark, note string
	}{
		{"nas-a:/appl2/appl2", "A센터", "O", ""},
		{"nas-a:/appl2/appl2", "B센터", "X", ""},
		{"nas-x:/appl2/appl2", "A센터", "X", "mountpoint 미정의"},
		{"", "A센터", "", ""},
	}
	for _, c := range cases {
		m, n := ApplStatus(mounts, c.cv, c.loc)
		if m != c.mark || n != c.note {
			t.Errorf("ApplStatus(%q,%q) = (%q,%q), want (%q,%q)", c.cv, c.loc, m, n, c.mark, c.note)
		}
	}
}

func TestApplStatusLocationWithSpaces(t *testing.T) {
	mounts := []MountRule{{Name: "nas-a", Location: "/asdf/qwer/z xcv/g h jk"}}
	cases := []struct {
		loc  string
		mark string
	}{
		{"/asdf/qwer/z xcv/g h jk", "O"},
		{"  /asdf/qwer/z  xcv/g h jk ", "O"}, // 내부/앞뒤 공백 개수 차이는 무시
		{"/asdf/qwer/z", "X"},                // 위치가 잘린 경우
	}
	for _, c := range cases {
		if m, _ := ApplStatus(mounts, "nas-a:/appl2/appl2", c.loc); m != c.mark {
			t.Errorf("ApplStatus(loc=%q) = %q, want %q", c.loc, m, c.mark)
		}
	}
}

func TestSplitSpaceCols(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"A001 web01 운영 /asdf/qwer/z xcv/g h jk", []string{"A001", "web01", "운영", "/asdf/qwer/z xcv/g h jk"}},
		{"A002  web02   운영   /asdf/qw er/g h h", []string{"A002", "web02", "운영", "/asdf/qw er/g h h"}},
		{"A003 web03", []string{"A003", "web03"}},
		{"A004 web04 운영", []string{"A004", "web04", "운영"}},
	}
	for _, c := range cases {
		got := splitSpaceCols(c.in, 4)
		if len(got) != len(c.want) {
			t.Errorf("splitSpaceCols(%q) = %q, want %q", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("splitSpaceCols(%q)[%d] = %q, want %q", c.in, i, got[i], c.want[i])
			}
		}
	}
}

func TestLoadAssetLocationWithSpaces(t *testing.T) {
	// 공백 구분(탭 없음) 줄과 탭 구분 줄 모두 위치의 공백이 보존돼야 한다
	p := t.TempDir() + "/asset.txt"
	data := "A001 web01 운영 /asdf/qwer/z xcv/g h jk\n" +
		"A002\tweb02\t운영\t/asdf/qw er/g h h\n"
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	_, rows, err := LoadAsset(p)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"web01": "/asdf/qwer/z xcv/g h jk", "web02": "/asdf/qw er/g h h"}
	for h, loc := range want {
		if got := rows[h].Location; got != loc {
			t.Errorf("%s 위치 = %q, want %q", h, got, loc)
		}
	}
}

func TestApplyInfraRegex(t *testing.T) {
	// gossh 출력 "hostname: 출력값" 에서 파싱된 '출력값' 에 적용된다.
	re := regexp.MustCompile(`^INFO\s+\S+\s+(\S+)`)
	fb := regexp.MustCompile(`ou=([^,[:space:]]+)`)
	cases := []struct {
		re   *regexp.Regexp
		out  string
		want string
	}{
		{re, "INFO ldap infra site match", "infra"},    // 정상 → 3번째 토큰
		{re, "INFO\tLDAP\t[infra]", "[infra]"},         // 탭 구분도 매칭
		{re, "FAIL LDAP 확인필요", ""},                 // INFO 로 시작 안 함 → 폴백
		{re, "FAIL LDAP undefined", ""},
		{fb, `binddn cn=proxy,ou=SDC,dc=corp`, "SDC"},  // 폴백: binddn 에서 ou 추출
		{nil, "그대로", "그대로"},
		{re, "", ""},
	}
	for _, c := range cases {
		if got := applyInfraRegex(c.re, c.out); got != c.want {
			t.Errorf("applyInfraRegex(%v, %q) = %q, want %q", c.re, c.out, got, c.want)
		}
	}
}

func TestSplitSDC(t *testing.T) {
	rows := [][]string{
		{"h1", "loc", "st", "cv", "업무망", "O", ""},
		{"h2", "loc", "st", "cv", "SDC", "O", ""},
		{"h3", "loc", "st", "cv", " SDC ", "X", ""},
	}
	sdc, rest := splitSDC(nil, rows)
	if len(sdc) != 2 || len(rest) != 1 || rest[0][0] != "h1" {
		t.Errorf("splitSDC = sdc %d, rest %d (rest0=%v)", len(sdc), len(rest), rest[0])
	}
}

func TestMatchInfraLines(t *testing.T) {
	re := regexp.MustCompile(`^INFO\s+\S+\s+(\S+)`)
	// 두 줄 중 INFO 로 시작하는 줄만 고른다
	if got := matchInfraLines(re, []string{"FAIL ldap_site", "INFO ldap infra"}); got != "infra" {
		t.Errorf("matchInfraLines(2줄) = %q, want infra", got)
	}
	if got := matchInfraLines(re, []string{"INFO ldap infra site match"}); got != "infra" {
		t.Errorf("matchInfraLines(1줄) = %q, want infra", got)
	}
	if got := matchInfraLines(re, []string{"FAIL ldap_site", "FAIL LDAP 확인필요"}); got != "" {
		t.Errorf("matchInfraLines(매칭없음) = %q, want empty", got)
	}
	// re 가 nil 이면 첫 비어있지 않은 줄
	if got := matchInfraLines(nil, []string{"", "  ", "second"}); got != "second" {
		t.Errorf("matchInfraLines(nil) = %q, want second", got)
	}
}

func TestFirstNonEmptyLine(t *testing.T) {
	if got := firstNonEmptyLine("\n  \r\n ldap infra site \n more"); got != "ldap infra site" {
		t.Errorf("firstNonEmptyLine = %q", got)
	}
}

func TestDetectError(t *testing.T) {
	cases := []struct{ in, want string }{
		{"ssh: Could not resolve hostname bm01ev09: Name or service not known", "DNS 미등록"},
		{"dial tcp: lookup bm01ev09 on 10.0.0.1:53: no such host", "DNS 미등록"},
		{"ERROR: DNS 조회 실패: lookup bm01 on 10.0.0.1:53: no such host", "DNS 미등록"},
		{"ssh: connect to host x port 22: Connection timed out", "타임아웃"},
		{"ERROR: SSH 접속 실패: dial tcp 10.0.0.1:22: i/o timeout", "타임아웃"},
		{"ssh: connect to host x port 22: Connection refused", "접속불가"},
		{"ERROR: SSH 접속 실패: dial tcp 10.0.0.1:22: socket: too many open files", "접속불가"},
		{"ERROR: SSH 접속 실패: read tcp: connection reset by peer", "접속불가"},
		{"ERROR: SSH 접속 실패: dial tcp 10.0.0.1:22: connect: network is unreachable", "접속불가"},
		{"/appl -ro nas-a:/x", ""},
	}
	for _, c := range cases {
		if got := detectError([]string{c.in}); got != c.want {
			t.Errorf("detectError(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestVMName(t *testing.T) {
	if got := vmName("bm01", 2); got != "bm01ev02" {
		t.Errorf("vmName(bm01,2) = %q, want bm01ev02", got)
	}
}

func TestMapInfraValue(t *testing.T) {
	if got := mapInfraValue("VIP"); got != "SLSI_VIP" {
		t.Errorf("mapInfraValue(VIP) = %q, want SLSI_VIP", got)
	}
	if got := mapInfraValue(" VIP "); got != "SLSI_VIP" {
		t.Errorf("mapInfraValue( VIP ) = %q, want SLSI_VIP", got)
	}
	if got := mapInfraValue("infra"); got != "infra" {
		t.Errorf("mapInfraValue(infra) = %q, want infra", got)
	}
}

func TestFallbackRegexUid(t *testing.T) {
	re := regexp.MustCompile(`uid=([^,\s]+)`)
	cases := map[string]string{
		"binddn uid=svc_ldap,ou=SDC,dc=corp": "svc_ldap",
		"binddn ou=SDC,uid=svc_ldap,dc=corp": "svc_ldap", // 순서 무관, uid 만 뽑음
		`binddn "cn=mgr,ou=SDC,dc=corp"`:     "",          // uid 없음 → 매칭 실패
		"binddn cn=mgr,dc=corp":              "",
	}
	for in, want := range cases {
		if got := matchInfraLines(re, []string{in}); got != want {
			t.Errorf("uid 정규식(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeField(t *testing.T) {
	if got := normalizeField("a\tb\nc\r"); got != "a b c" {
		t.Errorf("normalizeField = %q, want %q", got, "a b c")
	}
}

func TestLoadConfigClamp(t *testing.T) {
	dir := t.TempDir()
	overPath := filepath.Join(dir, "over.toml")
	overBody := `
[input]
asset_file = "/tmp/a.txt"
[gossh]
concurrency = 2000
timeout = 100
retry_timeout = 90
[scripts]
config_value = "uname"
`
	if err := os.WriteFile(overPath, []byte(overBody), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(overPath)
	if err != nil {
		t.Fatalf("LoadConfig(over) err = %v", err)
	}
	if cfg.GosshConc != maxGosshConc {
		t.Errorf("GosshConc = %d, want %d", cfg.GosshConc, maxGosshConc)
	}
	if cfg.GosshTimeout != maxGosshTimeout {
		t.Errorf("GosshTimeout = %d, want %d", cfg.GosshTimeout, maxGosshTimeout)
	}
	if cfg.GosshRetryTimeout != maxGosshRetryTimeout {
		t.Errorf("GosshRetryTimeout = %d, want %d", cfg.GosshRetryTimeout, maxGosshRetryTimeout)
	}

	okPath := filepath.Join(dir, "ok.toml")
	okBody := `
[input]
asset_file = "/tmp/a.txt"
[gossh]
concurrency = 300
timeout = 10
retry_timeout = 20
[scripts]
config_value = "uname"
`
	if err := os.WriteFile(okPath, []byte(okBody), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg2, err := LoadConfig(okPath)
	if err != nil {
		t.Fatalf("LoadConfig(ok) err = %v", err)
	}
	if cfg2.GosshConc != 300 || cfg2.GosshTimeout != 10 || cfg2.GosshRetryTimeout != 20 {
		t.Errorf("normal values modified: %+v", cfg2)
	}
}

func TestCollectBatchTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake gossh runs on unix")
	}
	dir := t.TempDir()
	fakeGossh := filepath.Join(dir, "fake_gossh.sh")
	script := `#!/bin/sh
echo "h1: /appl nas-a:/appl"
sleep 5
`
	if err := os.WriteFile(fakeGossh, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := batchTimeoutFn
	batchTimeoutFn = func(_, _ int) time.Duration { return 150 * time.Millisecond }
	defer func() { batchTimeoutFn = orig }()

	cfg := &Config{
		GosshBin:     fakeGossh,
		GosshConc:    10,
		GosshTimeout: 10,
		ConfigValue:  "uname",
	}
	res := Collect(cfg, []string{"h1", "h2"})
	if res["h1"].ConfigValue != "nas-a:/appl" || !res["h1"].Reached {
		t.Errorf("h1 = %+v, want ConfigValue=nas-a:/appl Reached=true", res["h1"])
	}
	if res["h2"].Note != "타임아웃" || res["h2"].Reached {
		t.Errorf("h2 = %+v, want Note=타임아웃 Reached=false", res["h2"])
	}
}

func TestResolveGosshHome(t *testing.T) {
	dir := t.TempDir()
	envHome := filepath.Join(dir, "envhome")
	pwHome := filepath.Join(dir, "pwhome")
	if err := os.MkdirAll(filepath.Join(envHome, ".ssh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pwHome, ".ssh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pwHome, ".ssh", "id_rsa"), []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got := resolveGosshHome(envHome, pwHome); got != pwHome {
		t.Errorf("resolveGosshHome(%q, %q) = %q, want %q", envHome, pwHome, got, pwHome)
	}

	if err := os.WriteFile(filepath.Join(envHome, ".ssh", "id_ed25519"), []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := resolveGosshHome(envHome, pwHome); got != "" {
		t.Errorf("resolveGosshHome with existing key = %q, want empty", got)
	}
}

func TestWithHomeEnv(t *testing.T) {
	got := withHomeEnv([]string{"PATH=/bin", "HOME=/root"}, "/")
	if len(got) != 2 || got[0] != "PATH=/bin" || got[1] != "HOME=/" {
		t.Errorf("withHomeEnv replace = %v", got)
	}

	got2 := withHomeEnv([]string{"PATH=/bin"}, "/")
	if len(got2) != 2 || got2[1] != "HOME=/" {
		t.Errorf("withHomeEnv append = %v", got2)
	}
}

func TestWriteTSVAtomic(t *testing.T) {
	dir := t.TempDir()
	atomicPath := filepath.Join(dir, "progress.tsv")
	plainPath := filepath.Join(dir, "plain.tsv")
	rows := [][]string{
		{"web01", "A센터", "운영", "nas-a:/appl", "infra", "O", ""},
		{"web02", "B센터", "운영", "", "", "", "조사중"},
	}
	if err := WriteTSVAtomic(atomicPath, rows); err != nil {
		t.Fatalf("WriteTSVAtomic err = %v", err)
	}
	if err := WriteTSV(plainPath, rows); err != nil {
		t.Fatalf("WriteTSV err = %v", err)
	}
	got, err := os.ReadFile(atomicPath)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(plainPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("WriteTSVAtomic mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
	if _, err := os.Stat(atomicPath + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("tmp file should not remain: %v", err)
	}
}

func TestCollectLiveProgress(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake gossh runs on unix")
	}
	dir := t.TempDir()
	fakeGossh := filepath.Join(dir, "fake_gossh.sh")
	script := `#!/bin/sh
echo "h1: /appl nas-a:/appl"
sleep 0.2
echo "h2: /appl nas-b:/appl"
`
	if err := os.WriteFile(fakeGossh, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := progressInterval
	progressInterval = 50 * time.Millisecond
	defer func() { progressInterval = orig }()

	cfg := &Config{
		GosshBin:     fakeGossh,
		GosshConc:    10,
		GosshTimeout: 10,
		ConfigValue:  "uname",
	}
	var sawPartial bool
	res := CollectWithProgress(cfg, []string{"h1", "h2"}, "테스트", func(partial map[string]CollectResult) {
		if partial["h1"].ConfigValue == "nas-a:/appl" && partial["h2"].Note == "조사중" {
			sawPartial = true
		}
	})
	if !sawPartial {
		t.Errorf("expected mid-run progress snapshot with h1 done and h2 조사중")
	}
	if res["h1"].ConfigValue != "nas-a:/appl" || res["h2"].ConfigValue != "nas-b:/appl" {
		t.Errorf("final results unexpected: %+v", res)
	}
}
