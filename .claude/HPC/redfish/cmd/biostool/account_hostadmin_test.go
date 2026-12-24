//go:build acctonly

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"biostool/internal/mockbmc"
)

// 2026-12-19 추가: 서버별 관리자 계정(rf.conf host:<호스트>_user + rf.enc host:<호스트>)과
// 계정 생성 대상 지정(account create -from todo·mgmt_account.log) 시험.

const (
	hostAdmUser = "factory-adm"
	hostAdmPass = `Fact#Def'9<>`
)

// hostAdminConf 는 hpe 벤더 계정(fbUser) + host 하나의 서버별 계정 rf.conf 본문입니다 (비밀번호는 평문 줄).
func hostAdminConf(host string) string {
	return fbConf("hpe") + "host:" + host + "_user=" + hostAdmUser + "\nhost:" + host + "_pass=" + hostAdmPass + "\n"
}

// rf.conf 의 host:<호스트>_user 는 입력·hostname·IP 어느 쪽으로도 그 서버에만 맞고, 벤더 계정보다 우선한다.
func TestRFConfHostAdminParse(t *testing.T) {
	text := fbConf("hpe") +
		"Host:SRV_01-m_user=" + hostAdmUser + "\n" + // 대소문자·밑줄이 섞인 호스트
		"host:10.0.0.7_user=ip-adm\n" +
		"host:empty_user=\n" // 계정명이 비면 없는 것으로 봄
	enc := map[string]string{"host:srv_01-m": hostAdmPass, "host:10.0.0.7": "ip-pw"}
	fb, plain, err := parseRFConfEnc(text, "rf.conf", enc)
	must(t, err)
	if len(plain) != 1 || plain[0] != "hpe" { // fbConf 의 평문 hpe_pass 만
		t.Errorf("평문 경고 대상 %v", plain)
	}
	if fb.hostCount() != 2 {
		t.Fatalf("서버별 계정 %d개 (기대 2)", fb.hostCount())
	}
	for _, tg := range []Target{{Input: "srv_01-m"}, {Input: "x", Hostname: "SRV_01-M"}, {Input: " Srv_01-m "}} {
		f := fb.forTarget(tg)
		if !f.hostSet() {
			t.Errorf("%+v: 서버별 계정이 골라지지 않음", tg)
			continue
		}
		if u, p, ok := f.lookup("dell"); !ok || u != hostAdmUser || p != hostAdmPass {
			t.Errorf("%+v: lookup = %q", tg, u)
		}
		if len(f.vendors()) != len(fallbackVendors) {
			t.Errorf("서버별 계정이면 모든 벤더 %v", f.vendors())
		}
	}
	if f := fb.forTarget(Target{Input: "srv02", IP: "10.0.0.7"}); !f.hostSet() {
		t.Error("IP 로 맞아야 함")
	} else if u, _, _ := f.lookup("hpe"); u != "ip-adm" {
		t.Errorf("IP 계정 %q", u)
	}
	other := fb.forTarget(Target{Input: "srv03", IP: "10.0.0.8"})
	if other.hostSet() {
		t.Fatal("다른 서버에 서버별 계정이 붙음")
	}
	if u, p, ok := other.lookup("hpe"); !ok || u != fbUser || p != fbPass {
		t.Error("다른 서버는 벤더 계정 그대로")
	}
	if _, _, ok := other.lookup("dell"); ok {
		t.Error("다른 서버의 dell 은 계정 없음이어야 함")
	}
	if fb.hostSet() {
		t.Error("forTarget 이 원본을 바꿈")
	}
	// 비밀번호가 어디에도 없으면 그 서버만 건너뜀 (전체 오류 아님): 벤더 계정으로 시도, 경고용 이름만 남김
	nf, _, err := parseRFConfEnc(fbConf("hpe")+"host:srv9_user=adm\n", "rf.conf", nil)
	must(t, err)
	if nf.hostCount() != 0 || len(nf.hostNoPass) != 1 || nf.hostNoPass[0] != "srv9" || nf.forTarget(Target{Input: "srv9"}).hostSet() {
		t.Errorf("비밀번호 없는 서버별 계정: count %d noPass %v", nf.hostCount(), nf.hostNoPass)
	}
	if u, _, _ := nf.forTarget(Target{Input: "srv9"}).lookup("hpe"); u != fbUser {
		t.Errorf("벤더 계정으로 시도해야 함: %q", u)
	}
	// 평문 host 비밀번호는 경고 대상, 값은 메시지에 없음
	fb, plain, err = parseRFConfEnc(hostAdminConf("srv5"), "rf.conf", nil)
	must(t, err)
	if strings.Join(plain, ",") != "hpe,host:srv5" {
		t.Errorf("평문 경고 대상 %v", plain)
	}
	// 쓸 수 없는 글자가 섞인 host 키는 오류 (키를 보여 주지 않음)
	for _, bad := range []string{"host:a b_user=x\n", "host:_user=x\n", "host:a/b_user=x\n", "hostx:a_user=x\n"} {
		if _, _, err := parseRFConfEnc(bad, "rf.conf", nil); err == nil {
			t.Errorf("%q 가 거부되지 않음", bad)
		}
	}
	if fb.forTarget(Target{Input: "SRV5"}).hostSet() != true {
		t.Error("대소문자 무시")
	}
}

// rf.enc 에 host:<호스트> 항목을 벤더 항목과 따로 저장하고, 한쪽을 갱신해도 다른 항목은 그대로.
func TestRFEncHostEntries(t *testing.T) {
	dir := t.TempDir()
	enc, key, conf := filepath.Join(dir, "rf.enc"), filepath.Join(dir, "key.bin"), filepath.Join(dir, "rf.conf")
	must(t, saveRFEncVendor(enc, key, "hpe", rfEncPassHPE))
	r, w, err := os.Pipe()
	must(t, err)
	_, _ = w.WriteString(hostAdmPass + "\n")
	w.Close()
	var prompt bytes.Buffer
	must(t, encryptRFVendor(r, &prompt, normRFVendor("Host:Srv_01"), enc, key))
	r.Close()
	if strings.Contains(prompt.String(), hostAdmPass) { // 파이프 입력이면 안내 없음
		t.Errorf("안내: %s", prompt.String())
	}
	must(t, saveRFEncVendor(enc, key, "hpe", rfEncPassDell2)) // 벤더 갱신
	m, _, err := loadRFEnc(enc, key)
	must(t, err)
	if m["host:srv_01"] != hostAdmPass || m["hpe"] != rfEncPassDell2 {
		t.Errorf("rf.enc 항목 %d개, host 일치 %t", len(m), m["host:srv_01"] == hostAdmPass)
	}
	b, _ := os.ReadFile(enc)
	if strings.Contains(string(b), hostAdmPass) {
		t.Error("rf.enc 에 평문")
	}
	checkPerm600(t, enc)
	must(t, os.WriteFile(conf, []byte("hpe_user=hpeadm\nhost:SRV_01_user="+hostAdmUser+"\n"), 0o600))
	fb, warns, err := loadRFConfEnc(conf, enc, key)
	must(t, err)
	if len(warns) != 0 {
		t.Errorf("경고 %v", warns)
	}
	if u, p, ok := fb.forTarget(Target{Input: "srv_01"}).lookup("hpe"); !ok || u != hostAdmUser || p != hostAdmPass {
		t.Errorf("서버별 계정 %q", u)
	}
	for _, bad := range []string{"host:", "host:a b", "host:a/b"} {
		if err := saveRFEncVendor(enc, key, bad, "x"); err == nil {
			t.Errorf("%q 가 거부되지 않음", bad)
		}
	}
	// 깨진 host 항목의 안내는 rf-host 로
	if _, err := parseRFEnc("host:srv_01=!!!\n", "rf.enc"); err == nil || !strings.Contains(err.Error(), "rf-host srv_01") {
		t.Errorf("깨진 항목 안내 = %v", err)
	}
}

// 벤더 계정(rf.conf hpe_user)이 안 되는 서버(공장 기본값)도 서버별 계정을 적으면 그 서버만 그 계정으로 만든다.
// 같은 벤더의 다른 서버는 벤더 계정으로 만들고, 서버별 계정을 지우면 다시 벤더 계정을 쓴다.
func TestCreateWithHostAdmin(t *testing.T) {
	sFresh := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot, o.Accounts = hostAdmUser, hostAdmPass, true, &mockbmc.AccountOptions{}
	})
	sVendor := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{})
	tf, tv := acctTarget(t, sFresh), acctTarget(t, sVendor)

	// 1) 처음(자동): 벤더 계정만 — 공장 기본값 서버는 로그인 실패, 벤더 서버는 생성 대상
	env := acctEnvFor(t, "hpe")
	if h := env.probeCreateAll(tf)[0]; h.Status != StatusAuthFail {
		t.Fatalf("벤더 계정만이면 공장 기본값 서버는 AUTH_FAIL: %s %s", h.Status, h.Detail)
	}
	hv := env.probeCreateAll(tv)
	if hv[0].Status != acctNeedCreate {
		t.Fatalf("벤더 서버 %s", hv[0].Status)
	}
	env.createGroup(hv)
	if hv[0].Status != acctCreated {
		t.Fatalf("벤더 서버 생성 %s (%s)", hv[0].Status, hv[0].Detail)
	}

	// 2) 나중(수동): rf.conf 에 그 서버만 host:<호스트>_user
	env.fb = fbCreds(t, hostAdminConf(tf.Input))
	hs := env.probeCreateAll(tf)
	if hs[0].Status != acctNeedCreate || hs[0].Vendor == "" {
		t.Fatalf("서버별 계정으로 점검 %s %q (%s)", hs[0].Status, hs[0].Vendor, hs[0].Detail)
	}
	env.createGroup(hs)
	if hs[0].Status != acctCreated {
		t.Fatalf("서버별 계정으로 생성 %s (%s)", hs[0].Status, hs[0].Detail)
	}
	if a, ok := findMockAcct(sFresh, testUser); !ok || a.Password != testPass {
		t.Errorf("공장 기본값 서버에 1순위 계정이 없음 %+v", sFresh.Accounts())
	}
	// 벤더 서버는 서버별 계정과 무관 (이미 있음)
	if h := env.probeCreateAll(tv)[0]; h.Status != acctPrimaryOK {
		t.Errorf("벤더 서버 재점검 %s", h.Status)
	}
	// 3) 서버별 계정이 틀리면 그 서버만 실패 — 벤더 계정으로 바꿔 시도하지 않음 (잠금 방지: 시도 1회)
	sOther := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{}) // 벤더 계정으로는 되는 서버
	to := acctTarget(t, sOther)
	env.fb = fbCreds(t, fbConf("hpe")+"host:"+to.Input+"_user=wrong\nhost:"+to.Input+"_pass=wrong-pw\n")
	before := sessCount(sOther)
	h := env.probeCreateAll(to)[0]
	if h.Status != StatusAuthFail || !strings.Contains(h.Detail, "서버별 계정") {
		t.Errorf("틀린 서버별 계정 %s %q", h.Status, h.Detail)
	}
	if d := sessCount(sOther) - before; d != 2 { // 1순위 1회 + 서버별 계정 1회
		t.Errorf("로그인 시도 %d회 (기대 2)", d)
	}
}

// -from 은 mgmt_account.log 도 받는다: 요약·들여 쓴 줄은 건너뛰고 날짜·시각 다음 열(호스트)을 쓴다.
// 생성용(withMuted=false)은 #muted 줄을 빼고 그 수를 돌려준다.
func TestReadFromListLogAndMuted(t *testing.T) {
	dir := t.TempDir()
	logp := filepath.Join(dir, "mgmt_account.log")
	logText := "=== 2026-12-19 01:03:23 ~ 01:03:26  예정 3 / 완료 3 / 정상 외 3 / 미완료 0\n" +
		"    부하: CPU 평균 0.0% 최대 0.0% · 메모리 평균 10MB 최대 11MB · 동시 1~1\n" +
		"    차단에 걸린 호스트: hostZ — 로그인실패로 기록\n" +
		"2026-12-19 01:03:23  srv01-m  10.0.0.1  user1없음    user1(mgmt1) 없음\n" +
		"2026-12-19 01:03:24  srv02  -  통신불가    연결 거부\n" +
		"=== 2026-12-20 00:00:01  실행 안 함: 다른 cron 이 실행 중\n" +
		"2026-12-20 00:00:05  SRV01-M  10.0.0.1  user1없음    user1(mgmt1) 없음\n" + // 다음 날 같은 호스트 (중복)
		"2026-12-20 00:00:06  -  -  확인불가    이름 없음\n"
	must(t, os.WriteFile(logp, []byte(logText), 0o600))
	got, err := readFromList(logp)
	must(t, err)
	if strings.Join(got, ",") != "srv01-m,srv02" {
		t.Errorf("log 대상 %v", got)
	}
	todo := filepath.Join(dir, "todo.txt")
	must(t, os.WriteFile(todo, []byte("# 조치 필요\nsrv01\t10.0.0.1\tuser1없음\tx\n#muted\tsrv02\t-\t통신불가\tx\n#muted srv03\n"), 0o600))
	all, err := readFromList(todo)
	must(t, err)
	if strings.Join(all, ",") != "srv01,srv02,srv03" {
		t.Errorf("확인용(제안 중지 포함) %v", all)
	}
	fl, err := readFromListOpt(todo, false)
	must(t, err)
	if strings.Join(fl.Hosts, ",") != "srv01" || fl.Muted != 2 {
		t.Errorf("생성용 %v muted %d", fl.Hosts, fl.Muted)
	}
	onlyMuted := filepath.Join(dir, "muted.txt")
	must(t, os.WriteFile(onlyMuted, []byte("#muted\tsrv02\t-\t통신불가\tx\n"), 0o600))
	if _, err := readFromListOpt(onlyMuted, false); err == nil || !strings.Contains(err.Error(), "#muted 1줄") {
		t.Errorf("제안 중지만 있으면 오류 = %v", err)
	}
	// 날짜처럼 보여도 시각 열이 없으면 호스트로 본다 (호스트 이름이 날짜 모양일 리는 없지만 형식은 첫 열 규칙)
	odd := filepath.Join(dir, "odd.txt")
	must(t, os.WriteFile(odd, []byte("2026-12-19\n"), 0o600))
	if got, _ := readFromList(odd); len(got) != 1 {
		t.Errorf("odd %v", got)
	}
}

// create -from: 기록상 rf.conf 관리자로도 안 되던 서버(todo 의 로그인실패 "2순위 계정도")가 목록 앞에 몰려 있어도
// 차단기(auth_fail_stop)가 멈추지 않고 뒤의 생성 대상까지 확인한다. 서버별 계정을 적은 서버는 미루지 않는다.
func TestCreateFromTodoAdminFailDeferred(t *testing.T) {
	fresh := func() *mockbmc.Server {
		return startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
			o.User, o.Pass, o.OpenServiceRoot, o.Accounts = hostAdmUser, hostAdmPass, true, &mockbmc.AccountOptions{}
		})
	}
	f1, f2, f3, f4 := fresh(), fresh(), fresh(), fresh()
	n1, n2 := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{}), acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{})
	rc := checkRCFor(t, 1, "", f1.URL(), f2.URL(), f3.URL(), f4.URL(), n1.URL(), n2.URL())
	rc.Conf.AuthFailStop = 3
	ins := []string{}
	for _, tg := range rc.Targets {
		ins = append(ins, tg.Input)
	}
	in := func(i int) string { return ins[i] } // runAccountCreate 가 rc.Targets 순서를 바꾸므로 미리 복사
	todo := filepath.Join(t.TempDir(), "mgmt_account_todo.txt")
	var b strings.Builder
	b.WriteString("# 조치 필요 (auth_info fix)\n")
	for i := 0; i < 4; i++ {
		b.WriteString(in(i) + "\t127.0.0.1\t로그인실패\tuser1(mgmt1) 로그인 거부 (2순위 계정도 안 됨/없음): 1순위 계정 인증 실패, 2순위 계정도 실패 (HPE)\n")
	}
	b.WriteString(in(4) + "\t127.0.0.1\tuser1없음\tuser1(mgmt1) 없음 — 2순위(rf.conf)로만 접속\n")
	b.WriteString(in(5) + "\t127.0.0.1\tuser1없음\tuser1(mgmt1) 없음 — 2순위(rf.conf)로만 접속\n")
	must(t, os.WriteFile(todo, []byte(b.String()), 0o600))
	fl, err := readFromListOpt(todo, false)
	must(t, err)
	if len(fl.Hosts) != 6 || !fl.AdminFail[normalizeAcctKey(in(0))] || fl.AdminFail[normalizeAcctKey(in(4))] {
		t.Fatalf("읽기 %v %v", fl.Hosts, fl.AdminFail)
	}
	// f4 는 서버별 계정을 적어 둠 → 미루지 않고 평소처럼 센다
	rc.Fallback = fbCreds(t, hostAdminConf(in(3)))
	env := &acctEnv{conf: rc.Conf, password: testPass, fb: rc.Fallback, dryRun: true, gap: -1, asked: map[string]string{}}
	af := &accountFlags{listMax: 20, from: todo, adminFail: fl.AdminFail}
	dir := t.TempDir()
	must(t, runAccountCreate(rc, env, af, dir, 4, painter{}))
	order := []string{}
	for _, tg := range rc.Targets {
		order = append(order, tg.Input)
	}
	if strings.Join(order, ",") != strings.Join([]string{in(3), in(4), in(5), in(0), in(1), in(2)}, ",") {
		t.Errorf("순서 %v", order)
	}
	res, err := os.ReadFile(filepath.Join(dir, "account_result.tsv"))
	must(t, err)
	if strings.Contains(string(res), StatusSkippedAuthStop) {
		t.Fatalf("차단기가 멈춤:\n%s", res)
	}
	if strings.Count(string(res), StatusAuthFail) < 3 {
		t.Errorf("공장 기본값 3대는 AUTH_FAIL 이어야 함:\n%s", res)
	}
	// 기록이 없거나(일반 create) 서버별 계정이 없는 관리자 실패가 앞에 3대면 예전처럼 멈춘다 (공통 계정 보호)
	rc2 := checkRCFor(t, 1, "", f1.URL(), f2.URL(), f3.URL(), n1.URL())
	rc2.Conf.AuthFailStop = 3
	env2 := &acctEnv{conf: rc2.Conf, password: testPass, fb: fbCreds(t, fbConf("hpe")), dryRun: true, gap: -1, asked: map[string]string{}}
	dir2 := t.TempDir()
	must(t, runAccountCreate(rc2, env2, &accountFlags{listMax: 20}, dir2, 4, painter{}))
	res2, _ := os.ReadFile(filepath.Join(dir2, "account_result.tsv"))
	if !strings.Contains(string(res2), StatusSkippedAuthStop) {
		t.Errorf("기록 없이 관리자 실패 3대가 앞이면 멈춰야 함:\n%s", res2)
	}
}

// 서버별 계정 비밀번호를 아직 저장하지 않았으면 경고 한 줄만 남기고 나머지(벤더 계정·다른 서버)는 그대로 쓴다.
func TestLoadRFConfHostNoPassWarn(t *testing.T) {
	dir := t.TempDir()
	enc, key, conf := filepath.Join(dir, "rf.enc"), filepath.Join(dir, "key.bin"), filepath.Join(dir, "rf.conf")
	must(t, saveRFEncVendor(enc, key, "hpe", rfEncPassHPE))
	must(t, saveRFEncVendor(enc, key, "host:srv1", hostAdmPass))
	must(t, os.WriteFile(conf, []byte("hpe_user=hpeadm\nhost:srv1_user=a1\nhost:srv2_user=a2\n"), 0o600))
	fb, warns, err := loadRFConfEnc(conf, enc, key)
	must(t, err)
	if len(warns) != 1 || !strings.Contains(warns[0], "srv2") || !strings.Contains(warns[0], "rf-host") || strings.Contains(warns[0], "srv1") {
		t.Errorf("경고 %q", warns)
	}
	if !fb.forTarget(Target{Input: "srv1"}).hostSet() || fb.forTarget(Target{Input: "srv2"}).hostSet() {
		t.Error("srv1 만 서버별 계정")
	}
	assertNoRFSecrets(t, "경고", strings.Join(warns, "\n"))
	if strings.Contains(strings.Join(warns, ""), hostAdmPass) {
		t.Error("경고에 비밀번호")
	}
}

// fix 의 user1 비밀번호 재설정도 서버별 계정을 쓴다 (벤더 관리자로는 안 되는 서버).
func TestFixResetUser1WithHostAdmin(t *testing.T) {
	s := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot = hostAdmUser, hostAdmPass, true
		o.Accounts = &mockbmc.AccountOptions{Slots: []mockbmc.Account{
			{UserName: testUser, Password: "different", RoleID: "Administrator", Enabled: true}}}
	})
	tg := acctTarget(t, s)
	env := acctEnvFor(t, "hpe")
	h := newAcctHost(tg, "reset1")
	env.resetUser1Pass(h)
	if h.Status == acctPassReset {
		t.Fatal("벤더 관리자로는 재설정되면 안 됨")
	}
	env.fb = fbCreds(t, hostAdminConf(tg.Input))
	h = newAcctHost(tg, "reset1")
	env.resetUser1Pass(h)
	if h.Status != acctPassReset {
		t.Fatalf("서버별 계정으로 재설정 %s (%s)", h.Status, h.Detail)
	}
	if a, _ := findMockAcct(s, testUser); a.Password != testPass {
		t.Error("user1 비밀번호가 바뀌지 않음")
	}
}

// cron 은 준비 단계 경고(rf.conf)를 로그에 남긴다 (출력은 버려지므로).
func TestCronLogsPrepareWarns(t *testing.T) {
	dir := t.TempDir()
	ts := cronTargets(2)
	rc := cronRC(ts)
	clk := newCronClock(cronAt(19, 0, 0, 1))
	probe := func(tg Target) []*acctHost { return cronGroup(tg, acctResOK) }
	_, err := runAccountCron(rc, nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{}),
		Warns: []string{"2순위 계정 파일 rf.conf: 서버별 계정 비밀번호가 없어 그 서버는 벤더 계정으로 시도합니다 (srv9)"}})
	must(t, err)
	b, err := os.ReadFile(filepath.Join(dir, acctLogName))
	must(t, err)
	if !strings.Contains(string(b), "    경고: 2순위 계정 파일 rf.conf: 서버별 계정 비밀번호가 없어") {
		t.Errorf("로그:\n%s", b)
	}
}

// 첫 실행에 새 랙 60대(계정 없음·관리자 다름)가 300대 목록 맨 앞에 있어도 하룻밤에 모두 확인한다.
func TestCronFirstRunBigNewRackFront(t *testing.T) {
	dir := t.TempDir()
	ts := cronTargets(300)
	fresh := map[string]bool{}
	for _, x := range ts[:60] {
		fresh[x.Input] = true
	}
	var n int64
	probe := func(tg Target) []*acctHost {
		atomic.AddInt64(&n, 1)
		if fresh[tg.Input] {
			return authFailGroup(tg)
		}
		return cronGroup(tg, acctResOK)
	}
	rc := cronRC(ts)
	rc.Conf.AuthFailStop = 3
	clk := newCronClock(cronAt(19, 0, 0, 1))
	sum, err := runAccountCron(rc, nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{})})
	must(t, err)
	if sum.Stop != "" || sum.Done != 300 || sum.Abnormal != 60 || n != 300 {
		t.Fatalf("stop %q done %d abnormal %d probe %d", sum.Stop, sum.Done, sum.Abnormal, n)
	}
	todo := readFileT(t, filepath.Join(dir, acctTodoName))
	if c := strings.Count(todo, "\t로그인실패\t"); c != 60 {
		t.Errorf("todo 로그인실패 %d줄", c)
	}
}

// user.txt 로 만들 때는 cron 상태 파일의 "rf.conf 관리자로도 안 됨" 기록을 쓴다.
func TestStateAdminFail(t *testing.T) {
	dir := t.TempDir()
	m := map[string]*acctState{
		"a": {Host: "a", Checked: "2026-12-19", Result: acctResLogin, Detail: "user1(mgmt1) 로그인 거부 (2순위 계정도 안 됨/없음): x"},
		"b": {Host: "b", Checked: "2026-12-19", Result: acctResLogin, Detail: "user2(mgmt2) 로그인 거부 (비밀번호 다름·잠금 등)"},
		"c": {Host: "c", Checked: "2026-12-19", Result: acctResOK},
	}
	must(t, saveAcctState(acctStatePath(dir), m))
	got := stateAdminFail(dir)
	if len(got) != 1 || !got["a"] {
		t.Errorf("stateAdminFail %v", got)
	}
	if stateAdminFail(t.TempDir()) != nil && len(stateAdminFail(t.TempDir())) != 0 {
		t.Error("상태 파일이 없으면 비어야 함")
	}
}

// 생성 POST 가 거부·끊기면 REJECTED 로 남는다 (예전: 점검 상태 NEED_CREATE 그대로 남아 실패로 세지 않음).
func TestCreatePostFailMarkedRejected(t *testing.T) {
	for name, f := range map[string]mockbmc.Fault{"500": {Status: 500}, "drop": {Drop: true}} {
		s := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
			o.User, o.Pass, o.OpenServiceRoot, o.Accounts = fbUser, fbPass, true, &mockbmc.AccountOptions{}
			o.Fail = map[string]mockbmc.Fault{"POST /redfish/v1/AccountService/Accounts": f}
		})
		env := acctEnvFor(t, "hpe")
		hs := env.probeCreateAll(acctTarget(t, s))
		if hs[0].Status != acctNeedCreate {
			t.Fatalf("%s: 점검 %s", name, hs[0].Status)
		}
		env.createGroup(hs)
		if hs[0].Status != acctRejected || !isAcctFailure(hs[0].Status) {
			t.Errorf("%s: 상태 %s (%s)", name, hs[0].Status, hs[0].Detail)
		}
		if name == "drop" && !strings.Contains(hs[0].Detail, "만들어졌을 수 있음") {
			t.Errorf("drop 안내 %q", hs[0].Detail)
		}
	}
}

// BIOS 점검(check)도 서버별 계정으로 접속한다: 벤더 계정이 안 되는 서버도 점검되고, 다른 서버는 벤더 계정 그대로.
func TestCheckUsesHostAdmin(t *testing.T) {
	s := startMockTree(t, "dell-r660", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot = hostAdmUser, hostAdmPass, true
	})
	v := startFB(t, "dell-r660", true)
	rc := checkRCFor(t, 1, "", s.URL(), v.URL())
	rc.Conf.AuthFailStop = 0
	host := rc.Targets[0].Input
	rc.Fallback = fbCreds(t, fbConf("dell")+"host:"+host+"_user="+hostAdmUser+"\nhost:"+host+"_pass="+hostAdmPass+"\n")
	run := runCheckT(t, rc, "")
	for i, h := range run.Hosts {
		if h.Status != "" || h.CredSource != credFallback || len(h.Items) == 0 {
			t.Errorf("%d: Status=%q Detail=%q CredSource=%q 항목 %d", i, h.Status, h.Detail, h.CredSource, len(h.Items))
		}
	}
	rep := reportText(run)
	if strings.Contains(rep, hostAdmPass) || strings.Contains(rep, fbPass) {
		t.Error("보고서에 비밀번호")
	}
}
