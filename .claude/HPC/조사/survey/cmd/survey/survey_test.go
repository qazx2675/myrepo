package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"sync"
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

func TestDiscoverVMsDynamic(t *testing.T) {
	// 1) 0 VMs -> stops after ev01..ev03 (3 probes)
	var mu sync.Mutex
	var probed0 []string
	vms0, max0, cap0 := discoverVMsForEsxi("esx0", func(name string) bool {
		mu.Lock()
		probed0 = append(probed0, name)
		mu.Unlock()
		return false
	}, 3, 200, 3)
	if len(vms0) != 0 || max0 != 0 || cap0 {
		t.Errorf("0-VM case = (%v, %d, %v), want ([], 0, false)", vms0, max0, cap0)
	}
	if len(probed0) != 3 {
		t.Errorf("0-VM probes = %d (%v), want 3", len(probed0), probed0)
	}

	// 2) 20 VMs (ev01..ev20)
	exists20 := map[string]bool{}
	for i := 1; i <= 20; i++ {
		exists20[vmName("esx20", i)] = true
	}
	vms20, max20, cap20 := discoverVMsForEsxi("esx20", func(n string) bool { return exists20[n] }, 3, 200, 3)
	if len(vms20) != 20 || max20 != 20 || cap20 {
		t.Fatalf("20-VM case = (len=%d, max=%d, cap=%v), want (20, 20, false)", len(vms20), max20, cap20)
	}
	if vms20[0] != "esx20ev01" || vms20[19] != "esx20ev20" {
		t.Errorf("20-VM endpoints = %q..%q, want esx20ev01..esx20ev20", vms20[0], vms20[19])
	}

	// 3) 2-slot gap (ev01, ev02, skip ev03..ev04, ev05) -> finds ev01, ev02, ev05 and stops after ev06..ev08
	existsGap := map[string]bool{"esxgapev01": true, "esxgapev02": true, "esxgapev05": true}
	var gapProbed int
	vmsGap, maxGap, capGap := discoverVMsForEsxi("esxgap", func(n string) bool {
		mu.Lock()
		gapProbed++
		mu.Unlock()
		return existsGap[n]
	}, 3, 200, 3)
	wantGap := []string{"esxgapev01", "esxgapev02", "esxgapev05"}
	if !reflect.DeepEqual(vmsGap, wantGap) || maxGap != 5 || capGap {
		t.Errorf("gap case = (%v, %d, %v), want (%v, 5, false)", vmsGap, maxGap, capGap, wantGap)
	}
	if gapProbed != 9 { // batches 1..3, 4..6, 7..9
		t.Errorf("gap probes = %d, want 9", gapProbed)
	}

	// 4) Always resolving (wildcard DNS) stops at maxPerEsxi with hitCap=true
	vmsCap, maxCap, hitCap := discoverVMsForEsxi("wild", func(string) bool { return true }, 3, 10, 3)
	if len(vmsCap) != 10 || maxCap != 10 || !hitCap {
		t.Errorf("cap case = (len=%d, max=%d, hitCap=%v), want (10, 10, true)", len(vmsCap), maxCap, hitCap)
	}

	// 5) Multi-ESXi deterministic order
	origInt := progressInterval
	progressInterval = 0
	defer func() { progressInterval = origInt }()
	multi := map[string]bool{
		"b-esxev01": true, "b-esxev02": true,
		"a-esxev01": true,
	}
	names, byEsxi := discoverVMs([]string{"b-esx", "zero-esx", "a-esx"}, func(n string) bool { return multi[n] })
	wantNames := []string{"b-esxev01", "b-esxev02", "a-esxev01"}
	if !reflect.DeepEqual(names, wantNames) {
		t.Errorf("discoverVMs order = %v, want %v", names, wantNames)
	}
	if len(byEsxi["zero-esx"]) != 0 || len(byEsxi["b-esx"]) != 2 || len(byEsxi["a-esx"]) != 1 {
		t.Errorf("discoverVMs byEsxi = %v", byEsxi)
	}
}

func TestDNSResolvableTimeoutRetry(t *testing.T) {
	orig := dnsLookupHostFn
	defer func() { dnsLookupHostFn = orig }()

	var calls int
	dnsLookupHostFn = func(ctx context.Context, host string) ([]string, error) {
		calls++
		if calls == 1 {
			return nil, &net.DNSError{IsTimeout: true, Name: host, Err: "i/o timeout"}
		}
		return []string{"10.0.0.1"}, nil
	}
	if !dnsResolvable("esx01ev01") {
		t.Errorf("dnsResolvable should succeed on 2nd try after timeout")
	}
	if calls != 2 {
		t.Errorf("timeout retry calls = %d, want 2", calls)
	}

	calls = 0
	dnsLookupHostFn = func(ctx context.Context, host string) ([]string, error) {
		calls++
		return nil, &net.DNSError{IsNotFound: true, Name: host, Err: "no such host"}
	}
	if dnsResolvable("esx01ev99") {
		t.Errorf("dnsResolvable should return false on NXDOMAIN")
	}
	if calls != 1 {
		t.Errorf("not-found should not retry: calls = %d, want 1", calls)
	}
}

func TestSurveyVMsSkipUnreachableInfraAndRetryTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake gossh runs on unix")
	}
	origDNS := dnsLookupHostFn
	defer func() { dnsLookupHostFn = origDNS }()

	dnsLookupHostFn = func(ctx context.Context, host string) ([]string, error) {
		switch host {
		case "esxi01ev01", "esxi01ev02", "esxi01ev03", "esxi01ev04":
			return []string{"10.0.0.1"}, nil
		default:
			return nil, &net.DNSError{IsNotFound: true, Name: host, Err: "no such host"}
		}
	}

	dir := t.TempDir()
	callLog := filepath.Join(dir, "gossh_calls.log")
	stateFile := filepath.Join(dir, "ev03_seen")
	fakeGossh := filepath.Join(dir, "fake_gossh.sh")
	script := `#!/bin/sh
LOG="` + callLog + `"
STATE="` + stateFile + `"
HOSTS=""
SCRIPT_ARG=""
TIMEOUT_ARG=""
prev=""
for a in "$@"; do
  case "$prev" in
    -w) HOSTS="$a"; prev="" ;;
    -script) SCRIPT_ARG="$a"; prev="" ;;
    -t) TIMEOUT_ARG="$a"; prev="" ;;
    *) prev="$a" ;;
  esac
done
HOST_LIST=$(tr '\n' ',' < "$HOSTS" | sed 's/,$//')
echo "TIMEOUT=$TIMEOUT_ARG|HOSTS=$HOST_LIST|SCRIPT=$SCRIPT_ARG" >> "$LOG"
while IFS= read -r h; do
  [ -z "$h" ] && continue
  case "$SCRIPT_ARG" in
    *"bash "*)
      echo "$h: INFO ldap infra site match"
      ;;
    *)
      case "$h" in
        esxi01ev01) echo "$h: /appl -ro nas-a:/appl2/appl2" ;;
        esxi01ev02) echo "$h: ssh: connect to host $h: Connection refused" ;;
        esxi01ev03)
          if [ ! -f "$STATE" ]; then
            touch "$STATE"
            echo "$h: ssh: connect to host $h: Connection timed out"
          else
            echo "$h: /appl -ro nas-a:/appl2/appl2"
          fi
          ;;
        esxi01ev04)
          # 응답은 되지만 /appl 설정값 없음
          ;;
      esac
      ;;
  esac
done < "$HOSTS"
`
	if err := os.WriteFile(fakeGossh, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	origInt := progressInterval
	progressInterval = 0
	defer func() { progressInterval = origInt }()

	cfg := &Config{
		GosshBin:          fakeGossh,
		GosshConc:         10,
		GosshTimeout:      10,
		GosshRetryTimeout: 25,
		ConfigValue:       "cat /etc/auto.appl",
		InfraNet:          "/usr/local/bin/infra_survey.sh",
		InfraRe:           regexp.MustCompile(`^INFO\s+\S+\s+(\S+)`),
		Mounts:            []MountRule{{Name: "nas-a", Location: "A센터"}},
	}
	assets := map[string]AssetRow{
		"esxi01": {Location: "A센터", Status: "운영"},
		"esxi02": {Location: "B센터", Status: "운영"},
	}

	rows := SurveyVMs(cfg, []string{"esxi01", "esxi02"}, assets)
	if len(rows) != 5 {
		t.Fatalf("rows len = %d, want 5: %v", len(rows), rows)
	}

	rowByHost := map[string][]string{}
	for _, r := range rows {
		rowByHost[r[0]] = r
	}
	if r := rowByHost["esxi01ev01"]; !reflect.DeepEqual(r, []string{"esxi01ev01", "A센터", "운영", "nas-a:/appl2/appl2", "infra", "O", ""}) {
		t.Errorf("esxi01ev01 row = %v", r)
	}
	if r := rowByHost["esxi01ev02"]; !reflect.DeepEqual(r, []string{"esxi01ev02", "A센터", "운영", "", "", "", "접속불가"}) {
		t.Errorf("esxi01ev02 row = %v", r)
	}
	if r := rowByHost["esxi01ev03"]; !reflect.DeepEqual(r, []string{"esxi01ev03", "A센터", "운영", "nas-a:/appl2/appl2", "infra", "O", ""}) {
		t.Errorf("esxi01ev03 row = %v", r)
	}
	if r := rowByHost["esxi01ev04"]; !reflect.DeepEqual(r, []string{"esxi01ev04", "A센터", "운영", "없음", "infra", "없음", ""}) {
		t.Errorf("esxi01ev04 row = %v", r)
	}
	if r := rowByHost["esxi02"]; !reflect.DeepEqual(r, []string{"esxi02", "B센터", "운영", "", "", "", "접속불가"}) {
		t.Errorf("esxi02 fallback row = %v", r)
	}

	logBytes, err := os.ReadFile(callLog)
	if err != nil {
		t.Fatal(err)
	}
	logLines := strings.Split(strings.TrimSpace(string(logBytes)), "\n")
	if len(logLines) != 4 {
		t.Fatalf("expected 4 gossh invocations (1st appl, 1st infra, retry appl, retry infra), got %d:\n%s", len(logLines), string(logBytes))
	}
	// 1st infra must exclude esxi01ev02 (Connection refused) and esxi01ev03 (timeout)
	if !strings.Contains(logLines[1], "HOSTS=esxi01ev01,esxi01ev04|") {
		t.Errorf("1st infra hosts unexpected: %s", logLines[1])
	}
	// retry appl and retry infra must use retry_timeout=25 and only include esxi01ev03
	if !strings.Contains(logLines[2], "TIMEOUT=25|HOSTS=esxi01ev03|") {
		t.Errorf("retry appl unexpected: %s", logLines[2])
	}
	if !strings.Contains(logLines[3], "TIMEOUT=25|HOSTS=esxi01ev03|") {
		t.Errorf("retry infra unexpected: %s", logLines[3])
	}
}
