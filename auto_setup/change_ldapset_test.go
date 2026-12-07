// change_ldapset_test.go - m 메뉴 LDAP 흐름의 ldap_setting 연결 (change_ldapset.go): ldap_setting_dir 없음 안내, 수동 입력 결과 파일
// 수락·거부, 수동 입력 흐름(취소·저장·CCC 저장·일회성·불신), 설정 파일 미리보기, CCC 번호, 자산현황에 없는 서버의 사이트 선택(0600 파일),
// -list-unknown-hosts 출력 파싱, TUI 의 터미널 넘김. 엔진 화면은 c.ext 를 확인한 뒤 afterExt 를 직접 불러 흉내 낸다.
package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const lsOnceSecret = "Z3ta-Once-Secret-55" // 일회성 설정의 bindpw (기존 conf 에 없음)

// ldapSetRig: ldap_setting_dir·실행 가능한 엔진 파일을 갖춘 리그 (엔진 이름은 가짜 세계가 알아보는 ldap-config-engine)
func ldapSetRig(t *testing.T) *chgRig {
	t.Helper()
	r := newChgRig(t)
	r.env.LDAPSettingDir = r.dir
	eng := filepath.Join(r.dir, "ldap-config-engine")
	if err := os.WriteFile(eng, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	r.env.LDAPEngine = eng
	return r
}

func lsConf(r *chgRig) string { return filepath.Join(r.env.ConfDir, "ldap_config.conf") }

func lsAppendConf(t *testing.T, r *chgRig, s string) {
	t.Helper()
	f, err := os.OpenFile(lsConf(r), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(s)
	f.Close()
}

// lsTakeExt: 엔진 화면 요청을 꺼낸다 (없으면 실패)
func lsTakeExt(t *testing.T, c *changeState) *chgExt {
	t.Helper()
	x := c.ext
	if x == nil {
		t.Fatalf("엔진 화면 요청 없음: step=%d msg=%q", c.step, c.msg)
	}
	c.ext = nil
	return x
}

func lsWriteResult(t *testing.T, x *chgExt, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(x.dir, "result"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLDAPSetDirEmptyOnlyMessage(t *testing.T) {
	r := newChgRig(t) // LDAPSettingDir 비어 있음
	for _, k := range []changeKind{kindLDAP, kindBoth} {
		c := newChangeState(r.env, k)
		chgKeys(c, "u1\n")
		out := renderChange(c, 120, 0, false)
		for _, s := range []string{"1 alpha", "2 beta", "3 수동 입력 / 설정 추가", "4 수동 입력 / 일회성 적용", "5 수동 입력 / CCC 설정 추가",
			"6 설정 파일 미리보기", "ldap_setting_dir 설정 필요"} {
			if !strings.Contains(out, s) {
				t.Errorf("%v infra 화면에 %q 없음:\n%s", k, s, out)
			}
		}
		for _, n := range []string{"3", "4", "5", "6"} {
			chgKeys(c, n+"\n")
			if c.step != csInfra || c.ext != nil || c.msg != ldapSetDirMsg || c.tmpDir != "" {
				t.Errorf("%v %s: step=%d ext=%v msg=%q tmp=%q", k, n, c.step, c.ext != nil, c.msg, c.tmpDir)
			}
		}
		chgKeys(c, "7\n")
		if c.step != csInfra || !strings.Contains(c.msg, "목록의 번호") {
			t.Errorf("범위 밖: %q", c.msg)
		}
		chgKeys(c, "1\n") // 인프라 번호는 종전처럼
		if c.infra != "alpha" || c.step != csInput {
			t.Errorf("infra 선택: %q %d", c.infra, c.step)
		}
	}
	if !strings.Contains(ldapSetDirMsg, "ldap_setting_dir 을 설정하세요") {
		t.Error("안내 문구")
	}
}

func TestLDAPSetManualResultParse(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "result")
	good := "status=saved\ninfra=new_1\nconfig=/x/ldap_config.conf\nkind=full\n"
	cases := []struct {
		name, body, want string
		ok               bool
	}{
		{"정상", good, "full", true},
		{"순서가 달라도 키마다 한 번", "kind=once\nstatus=once\ninfra=a\nconfig=/x/o\n", "once", true},
		{"요청과 다른 종류", good, "ccc", false},
		{"다섯 줄", good + "extra=1\n", "full", false},
		{"세 줄", "status=saved\ninfra=a\nkind=full\n", "full", false},
		{"모르는 키", "status=saved\ninfra=a\nconfig=/x\nmode=full\n", "full", false},
		{"키 중복", "status=saved\nstatus=once\ninfra=a\nkind=full\n", "full", false},
		{"= 없는 줄", "status=saved\ninfra=a\nconfig\nkind=full\n", "full", false},
		{"알 수 없는 kind", "status=saved\ninfra=a\nconfig=/x\nkind=zzz\n", "zzz", false},
		{"빈 파일", "", "full", false},
		{"마지막 줄바꿈 없음", strings.TrimSuffix(good, "\n"), "full", false},
		{"빈 줄 추가", good + "\n", "full", false},
	}
	for _, c := range cases {
		os.Remove(p)
		os.WriteFile(p, []byte(c.body), 0600)
		r, ok := readManualResult(p, c.want)
		if ok != c.ok {
			t.Errorf("%s: ok=%v 기대 %v (%+v)", c.name, ok, c.ok, r)
		}
	}
	os.Remove(p)
	if _, ok := readManualResult(p, "full"); ok {
		t.Error("파일 없음은 불신")
	}
	real := filepath.Join(d, "real")
	os.WriteFile(real, []byte(good), 0600)
	if err := os.Symlink(real, p); err == nil {
		if _, ok := readManualResult(p, "full"); ok {
			t.Error("심볼릭 링크는 불신")
		}
	}
}

func TestLDAPSetManualFlow(t *testing.T) {
	r := ldapSetRig(t)
	conf := lsConf(r)
	c := newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n3\n")
	x := lsTakeExt(t, c)
	want := []string{"-manual-input", "-manual-kind", "full", "-config", conf, "-manual-out", filepath.Join(x.dir, "result"), "-mask-secret"}
	want = append(want, c.ldapGosshArgs()...)
	if x.name != r.env.LDAPEngine || strings.Join(x.args, " ") != strings.Join(want, " ") {
		t.Fatalf("수동 입력 호출: %s %v", x.name, x.args)
	}
	if fi, err := os.Stat(x.dir); err != nil || fi.Mode().Perm() != 0700 || !strings.HasPrefix(x.dir, c.tmpDir) {
		t.Fatalf("결과 폴더 0700: %v %v", fi, err)
	}

	// 취소 — 그 사이 공통 양식 저장으로 conf 가 바뀌었을 수 있으니 목록·CCC 표시를 다시 읽는다
	lsAppendConf(t, r, "infra.gamma.kind = ccc\ninfra.gamma.binddn = uid=ccc{N}_search,ou=people\ninfra.gamma.bindpw = Gm-{N}-pw\n")
	lsWriteResult(t, x, "status=cancelled\ninfra=\nconfig=\nkind=full\n")
	c.afterExt(x, 11, nil, "")
	if c.step != csInfra || !strings.Contains(c.msg, "취소") || !hasName(c.infras, "gamma") || !c.cccInfras["gamma"] {
		t.Fatalf("취소 후: step=%d msg=%q infras=%v ccc=%v", c.step, c.msg, c.infras, c.cccInfras)
	}
	if _, err := os.Stat(x.dir); err == nil {
		t.Error("취소한 수동 입력 폴더가 남음")
	}
	if !strings.Contains(renderChange(c, 120, 0, false), "3 gamma (CCC)") {
		t.Error("CCC 표시")
	}

	// 저장(full) — infra 3개 뒤 4 = 설정 추가
	chgKeys(c, "4\n")
	x = lsTakeExt(t, c)
	lsWriteResult(t, x, "status=saved\ninfra=beta\nconfig="+conf+"\nkind=full\n")
	c.afterExt(x, 0, nil, "")
	if c.infra != "beta" || c.step != csInput || c.manual != "full" || c.once || c.onceConf != "" {
		t.Fatalf("저장 후: infra=%q step=%d manual=%q", c.infra, c.step, c.manual)
	}
	chgKeys(c, "\x1b")

	// CCC 저장 → 번호 입력
	c = newChangeState(r.env, kindBoth)
	chgKeys(c, "u1\n6\n")
	x = lsTakeExt(t, c)
	if argAfter(x.args, "-manual-kind") != "ccc" {
		t.Fatalf("ccc 종류: %v", x.args)
	}
	lsWriteResult(t, x, "status=saved\ninfra=gamma\nconfig="+conf+"\nkind=ccc\n")
	c.afterExt(x, 0, nil, "")
	if c.step != csCCC || c.infra != "gamma" {
		t.Fatalf("CCC 저장 후 번호 입력: step=%d infra=%q", c.step, c.infra)
	}
	chgKeys(c, "12\n")
	if c.cccNum != "12" || c.step != csInput {
		t.Errorf("CCC 번호: %q %d", c.cccNum, c.step)
	}
	chgKeys(c, "\x1b")

	// 저장했다는데 목록에 없는 infra → 중단
	c = newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n4\n")
	x = lsTakeExt(t, c)
	lsWriteResult(t, x, "status=saved\ninfra=nowhere\nconfig="+conf+"\nkind=full\n")
	c.afterExt(x, 0, nil, "")
	if c.step != csFatal || !strings.Contains(c.fatal, "찾을 수 없어 중단") {
		t.Errorf("목록에 없는 infra: %d %q", c.step, c.fatal)
	}
	if chgKeys(c, "\x1b"); c.tmpDir != "" {
		t.Error("닫으면 임시 폴더 삭제")
	}

	// 불신 조합: 종료 코드와 status 불일치·config 경로 다름·kind 불일치·결과 파일 없음
	for i, cs := range []struct {
		rc   int
		body string
	}{
		{0, "status=once\ninfra=beta\nconfig=" + conf + "\nkind=full\n"},
		{0, "status=saved\ninfra=beta\nconfig=/other/ldap_config.conf\nkind=full\n"},
		{10, "status=once\ninfra=beta\nconfig=" + conf + "\nkind=full\n"},
		{0, "status=saved\ninfra=beta\nconfig=" + conf + "\nkind=ccc\n"},
		{0, "status=saved\ninfra=bad name\nconfig=" + conf + "\nkind=full\n"},
		{1, ""},
	} {
		c = newChangeState(r.env, kindLDAP)
		chgKeys(c, "u1\n4\n")
		x = lsTakeExt(t, c)
		if cs.body != "" {
			lsWriteResult(t, x, cs.body)
		}
		c.afterExt(x, cs.rc, nil, "오류: 지금 설정 파일에 문제가 있어 bindpw=leak1 시작하지 않습니다\n")
		if c.step != csFatal || !strings.Contains(c.fatal, "믿을 수 없어 중단") || strings.Contains(c.fatal, "leak1") {
			t.Errorf("불신 %d: step=%d %q", i, c.step, c.fatal)
		}
		if chgKeys(c, "\x1b"); c.tmpDir != "" {
			t.Errorf("불신 %d: 닫으면 임시 폴더 삭제", i)
		}
	}
}

// 일회성 적용(once): 이번 실행에만 그 설정으로 dry-run·적용, 사이트 선택 건너뜀, bindpw 가림, 끝나면 삭제
func TestLDAPSetManualOnceFlat(t *testing.T) {
	r := ldapSetRig(t)
	r.w.unknown["h9"] = true
	c := newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n4\n")
	x := lsTakeExt(t, c)
	if argAfter(x.args, "-manual-kind") != "once" {
		t.Fatalf("once: %v", x.args)
	}
	once := filepath.Join(x.dir, ldapOnceConfName)
	os.WriteFile(once, []byte("infra.zeta.dns=1.1.1.1\ninfra.zeta.binddn=uid=z\ninfra.zeta.bindpw="+lsOnceSecret+"\ninfra.zeta.uri1=ldap://z/\n"), 0600)
	lsWriteResult(t, x, "status=once\ninfra=zeta\nconfig="+once+"\nkind=once\n")
	c.afterExt(x, 10, nil, "")
	if c.step != csInput || c.onceConf != once || !c.onceFlat || !c.once || c.infra != "zeta" {
		t.Fatalf("일회성: step=%d once=%q flat=%v infra=%q msg=%q", c.step, c.onceConf, c.onceFlat, c.infra, c.msg)
	}
	if strings.Contains(c.mask.apply("x "+lsOnceSecret+" y"), lsOnceSecret) {
		t.Error("일회성 bindpw 가 마스크에 없음")
	}
	chgKeys(c, "h1 h9\x04")
	chgWait(t, c)
	if len(r.w.unkCalls) != 0 {
		t.Error("일회성 적용은 자산현황 확인(사이트 선택)을 건너뜀")
	}
	dry := r.w.callsOf("ldapDry")
	if c.step != csPreview || len(dry) != 1 || argAfter(dry[0].args, "-config") != once || !hasArg(dry[0].args, "-no-restart") {
		t.Fatalf("dry-run 은 일회성 설정으로: step=%d %v", c.step, dry)
	}
	out := renderChange(c, 120, 0, false)
	if !strings.Contains(out, "이번만 사용합니다 (일회성 적용)") || strings.Contains(out, lsOnceSecret) {
		t.Errorf("미리보기:\n%s", out)
	}
	chgKeys(c, "yes\n")
	chgWait(t, c)
	ap := r.w.callsOf("ldap")
	if c.step != csResult || len(ap) != 1 || argAfter(ap[0].args, "-config") != once || argAfter(ap[0].args, "-infra") != "zeta" {
		t.Fatalf("적용도 일회성 설정으로: %d %v", c.step, ap)
	}
	if _, err := os.Stat(once); err == nil || c.tmpDir != "" {
		t.Error("실행이 끝나면 일회성 설정 삭제")
	}
	rec := readChgRecord(t, c.recPath)
	b, _ := os.ReadFile(c.recPath)
	if rec.Manual != "once" || !rec.Once || strings.Contains(string(b), lsOnceSecret) {
		t.Errorf("기록: %+v", rec)
	}
	if fi, _ := os.Stat(c.recPath); fi.Mode().Perm() != 0600 {
		t.Error("기록 0600")
	}

	// 설정 추가 화면의 '이번만 사용'(kind full, status once)은 사이트 선택을 한다
	c = newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n3\n")
	x = lsTakeExt(t, c)
	once = filepath.Join(x.dir, ldapOnceConfName)
	os.WriteFile(once, []byte("infra.zeta.dns=1.1.1.1\ninfra.zeta.bindpw="+lsOnceSecret+"\ninfra.zeta.site.a1.storage=s\n"), 0600)
	lsWriteResult(t, x, "status=once\ninfra=zeta\nconfig="+once+"\nkind=full\n")
	c.afterExt(x, 10, nil, "")
	if c.step != csInput || c.onceFlat || !c.once {
		t.Fatalf("이번만 사용: %d %v", c.step, c.onceFlat)
	}
	chgKeys(c, "h1 h9\x04")
	if c.step != csSite || len(r.w.unkCalls) != 1 || argAfter(r.w.unkCalls[0].args, "-config") != once {
		t.Fatalf("사이트 선택: step=%d calls=%d", c.step, len(r.w.unkCalls))
	}
	if !chgKeys(c, "\x1b\x1b") || c.tmpDir != "" {
		t.Error("Esc → 입력 → Esc 닫기, 임시 폴더 삭제")
	}
	if _, err := os.Stat(once); err == nil {
		t.Error("닫으면 일회성 설정 삭제")
	}

	// 일회성 설정 파일이 0600 이 아니면 불신
	c = newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n3\n")
	x = lsTakeExt(t, c)
	once = filepath.Join(x.dir, ldapOnceConfName)
	os.WriteFile(once, []byte("infra.zeta.dns=1.1.1.1\n"), 0644)
	os.Chmod(once, 0644)
	lsWriteResult(t, x, "status=once\ninfra=zeta\nconfig="+once+"\nkind=full\n")
	c.afterExt(x, 10, nil, "")
	if c.step != csFatal {
		t.Errorf("0644 일회성 설정: %d", c.step)
	}
	chgKeys(c, "\x1b")
}

func TestLDAPSetPreviewPick(t *testing.T) {
	r := ldapSetRig(t)
	c := newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n6\n")
	if c.step != csPvPick || c.ext != nil {
		t.Fatalf("미리보기 인프라 고르기: %d", c.step)
	}
	if out := renderChange(c, 120, 0, false); !strings.Contains(out, "미리볼 인프라") || !strings.Contains(out, "2 beta") {
		t.Errorf("화면:\n%s", out)
	}
	chgKeys(c, "9\n")
	if c.step != csPvPick || !strings.Contains(c.msg, "1~2") {
		t.Errorf("범위 밖: %q", c.msg)
	}
	chgKeys(c, "\n")
	if c.step != csInfra {
		t.Error("빈 Enter 는 인프라 선택으로")
	}
	chgKeys(c, "6\n\x1b")
	if c.step != csInfra {
		t.Error("Esc 는 인프라 선택으로 (흐름은 닫지 않음)")
	}
	chgKeys(c, "6\n2\n")
	x := lsTakeExt(t, c)
	if strings.Join(x.args, " ") != "-preview-infra beta -config "+lsConf(r)+" -mask-secret"+lsGossh(r.env) {
		t.Fatalf("미리보기 호출: %v", x.args)
	}
	c.afterExt(x, 2, nil, "")
	if c.step != csInfra || !strings.Contains(c.msg, "그런 인프라가 없습니다") {
		t.Errorf("종료 2: %q", c.msg)
	}
	chgKeys(c, "6\n1\n")
	x = lsTakeExt(t, c)
	c.afterExt(x, 1, nil, "오류: 설정 파일 bindpw="+chgSecret+" 오류\n")
	if c.step != csInfra || !strings.Contains(c.msg, "종료 코드 1") || strings.Contains(c.msg, chgSecret) {
		t.Errorf("종료 1: %q", c.msg)
	}
	chgKeys(c, "6\n1\n")
	x = lsTakeExt(t, c)
	c.afterExt(x, 0, nil, "")
	if c.step != csInfra || c.msg != "" {
		t.Errorf("정상 종료: %q", c.msg)
	}

	// 엔진 실행 파일이 없거나 실행 불가면 터미널을 넘기지 않고 안내
	r.env.LDAPEngine = filepath.Join(r.dir, "none", "ldap-config-engine_os8")
	chgKeys(c, "3\n")
	if c.ext != nil || !strings.Contains(c.msg, "LDAP 엔진이 없습니다") {
		t.Errorf("엔진 없음: %q", c.msg)
	}
	noexec := filepath.Join(r.dir, "noexec")
	os.WriteFile(noexec, []byte("x"), 0644)
	r.env.LDAPEngine = noexec
	chgKeys(c, "6\n")
	if c.ext != nil || c.step != csInfra || !strings.Contains(c.msg, "실행할 수 없습니다") {
		t.Errorf("실행 권한 없음: %q", c.msg)
	}
}

func TestLDAPSetCCCNum(t *testing.T) {
	for s, ok := range map[string]bool{"1": true, "12": true, "007": true, "999": true, "": false, "1234": false, "a1": false, "-1": false, " 1": false, "1.0": false} {
		if validCCCNum(s) != ok {
			t.Errorf("validCCCNum(%q) != %v", s, ok)
		}
	}
	r := newChgRig(t)
	lsAppendConf(t, r, "infra.gamma.kind = ccc\ninfra.gamma.binddn = uid=ccc{N}_search,ou=people\ninfra.gamma.bindpw = Gm-{N}-pw\n"+
		"@template /etc/sssd/sssd.conf\ninfra.beta.kind = ccc\n@end\n")
	if ldapInfraValue(lsConf(r), "beta", "kind") != "" || ldapInfraValue(lsConf(r), "gamma", "kind") != "ccc" {
		t.Error("@template 블록 안은 읽지 않음")
	}
	c := newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n")
	if !c.cccInfras["gamma"] || c.cccInfras["beta"] {
		t.Errorf("CCC 판정: %v", c.cccInfras)
	}
	chgKeys(c, "3\n")
	if c.step != csCCC {
		t.Fatalf("CCC 인프라 → 번호 입력: %d", c.step)
	}
	if out := renderChange(c, 120, 0, false); !strings.Contains(out, "CCC 번호 >") || !strings.Contains(out, "ccc1_search") {
		t.Errorf("CCC 화면:\n%s", out)
	}
	for _, bad := range []string{"1234", "a", "", "1 2"} {
		chgKeys(c, bad+"\n")
		if c.step != csCCC || !strings.Contains(c.msg, "1~3자리") {
			t.Errorf("%q: %d %q", bad, c.step, c.msg)
		}
	}
	chgKeys(c, "07\n")
	if c.cccNum != "07" || c.step != csInput {
		t.Fatalf("번호 그대로: %q %d", c.cccNum, c.step)
	}
	chgKeys(c, "h1\x04")
	chgWait(t, c)
	if n := len(r.w.unkCalls); n != 1 || argAfter(r.w.unkCalls[0].args, "-ccc-num") != "07" {
		t.Errorf("자산현황 확인에 -ccc-num: %d", n)
	}
	dry := r.w.callsOf("ldapDry")
	if len(dry) != 1 || argAfter(dry[0].args, "-ccc-num") != "07" {
		t.Fatalf("dry-run 에 -ccc-num: %v", dry)
	}
	if out := renderChange(c, 120, 0, false); !strings.Contains(out, "CCC 번호 07 (binddn 계정 ccc07_search)") {
		t.Errorf("미리보기:\n%s", out)
	}
	chgKeys(c, "yes\n")
	chgWait(t, c)
	if ap := r.w.callsOf("ldap"); len(ap) != 1 || argAfter(ap[0].args, "-ccc-num") != "07" {
		t.Errorf("적용에 -ccc-num: %v", ap)
	}
	if rec := readChgRecord(t, c.recPath); rec.CCCNum != "07" {
		t.Errorf("기록 ccc_num: %+v", rec)
	}
	// CCC 가 아닌 인프라는 번호를 묻지 않는다 / Esc 는 닫기
	c = newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n1\n")
	if c.step != csInput || c.cccNum != "" {
		t.Errorf("일반 인프라: %d", c.step)
	}
	c = newChangeState(r.env, kindLDAP)
	if chgKeys(c, "u1\n3\n"); !chgKeys(c, "\x1b") {
		t.Error("CCC 번호에서 Esc 는 닫기")
	}
}

func TestLDAPSetParseUnknownHosts(t *testing.T) {
	out := "경고: 무시되는 줄\r\nUNKNOWN|h8\r\nUNKNOWN|bad host\nUNKNOWN|h8\nUNKNOWN|h9.ev01\nSITES|MR, DSR-B,,bad site\nDEFAULT_SITE|DSR-B\n"
	unk, sites, def := parseUnknownHosts(out)
	if strings.Join(unk, ",") != "h8,h9.ev01" || strings.Join(sites, ",") != "MR,DSR-B" || def != "DSR-B" {
		t.Errorf("파싱: %v %v %q", unk, sites, def)
	}
	if _, _, def := parseUnknownHosts("SITES|MR\nDEFAULT_SITE|HPC\n"); def != "" {
		t.Error("목록에 없는 기본 사이트는 버림")
	}
	if unk, sites, def := parseUnknownHosts("SITES|\nDEFAULT_SITE|\n"); len(unk)+len(sites) != 0 || def != "" {
		t.Error("빈 출력")
	}
	a := ldapUnknownArgs("/c", "/a", "alpha", "/h", "")
	if strings.Join(a, " ") != "-config /c -assets /a -infra alpha -host-file /h -list-unknown-hosts" {
		t.Errorf("인자: %v", a)
	}
	if a := ldapUnknownArgs("/c", "/a", "g", "/h", "3"); argAfter(a, "-ccc-num") != "3" || hasArg(a, "-no-restart") || hasArg(a, "-dry-run") {
		t.Errorf("인자(ccc): %v", a)
	}
}

func TestLDAPSetUnknownSites(t *testing.T) {
	r := newChgRig(t)
	r.w.unknown["h8"], r.w.unknown["h9"] = true, true
	r.w.defSite = "a1"
	c := newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n1\nh1 h8 h9\x04")
	if c.step != csSite || c.unk == nil || c.unk.mode != 0 {
		t.Fatalf("사이트 선택: step=%d msg=%q fatal=%q", c.step, c.msg, c.fatal)
	}
	if len(r.w.unkCalls) != 1 || len(r.w.calls) != 0 {
		t.Fatalf("조회 1회, 노드 호출 0회: %d %d", len(r.w.unkCalls), len(r.w.calls))
	}
	uc := r.w.unkCalls[0]
	if argAfter(uc.args, "-config") != lsConf(r) || argAfter(uc.args, "-assets") != filepath.Join(r.env.ConfDir, "assets.txt") ||
		argAfter(uc.args, "-infra") != "alpha" || hasArg(uc.args, "-no-restart") || uc.files[argAfter(uc.args, "-host-file")] != "h1\nh8\nh9\n" {
		t.Errorf("조회 인자: %v %v", uc.args, uc.files)
	}
	if _, err := os.Stat(argAfter(uc.args, "-host-file")); err == nil {
		t.Error("조회용 호스트 파일은 바로 삭제")
	}
	out := renderChange(c, 120, 0, false)
	for _, s := range []string{"자산현황에 없는 서버 2대: h8, h9", "1 모두 같은 사이트", "2 서버마다 고르기", "assets.txt 는 바꾸지 않음"} {
		if !strings.Contains(out, s) {
			t.Errorf("화면에 %q 없음:\n%s", s, out)
		}
	}
	chgKeys(c, "3\n")
	if !strings.Contains(c.msg, "1 또는 2") {
		t.Errorf("모드 오류: %q", c.msg)
	}
	chgKeys(c, "2\n")
	if out := renderChange(c, 120, 0, false); !strings.Contains(out, "[1/2] h8 사이트 선택 (번호, Enter=a1)") || !strings.Contains(out, "1 a1 (기본값)") {
		t.Errorf("서버마다:\n%s", out)
	}
	chgKeys(c, "5\n")
	if !strings.Contains(c.msg, "1~2") || len(c.unk.picks) != 0 {
		t.Errorf("범위 밖: %q", c.msg)
	}
	r.w.gate = make(chan struct{}) // dry-run 을 붙잡아 사이트 파일을 확인
	chgKeys(c, "\n2\n")
	if c.step != csDry {
		t.Fatalf("사이트를 다 고르면 dry-run: %d %q", c.step, c.msg)
	}
	sf := c.siteFile
	fi, err := os.Stat(sf)
	b, _ := os.ReadFile(sf)
	if err != nil || fi.Mode().Perm() != 0600 || string(b) != "h8 a1\nh9 a2\n" {
		t.Fatalf("사이트 파일 0600: %v %v %q", fi, err, b)
	}
	close(r.w.gate) // 닫힌 채로 둔다 (nil 로 되돌리면 실행 중인 엔진 흉내와 경쟁)
	chgWait(t, c)
	dry := r.w.callsOf("ldapDry")
	if len(dry) != 1 || argAfter(dry[0].args, "-site-file") != sf {
		t.Fatalf("dry-run 에 -site-file: %v", dry)
	}
	if out := renderChange(c, 120, 0, false); !strings.Contains(out, "자산현황에 없어 이번에 고른 사이트: h8=a1, h9=a2") {
		t.Errorf("미리보기:\n%s", out)
	}
	chgKeys(c, "yes\n")
	chgWait(t, c)
	if ap := r.w.callsOf("ldap"); len(ap) != 1 || argAfter(ap[0].args, "-site-file") != sf {
		t.Fatalf("적용에 -site-file: %v", ap)
	}
	if _, err := os.Stat(sf); err == nil || c.tmpDir != "" {
		t.Error("실행이 끝나면 사이트 파일 삭제")
	}
	rec := readChgRecord(t, c.recPath)
	sites := map[string]string{}
	for _, h := range rec.Hosts {
		sites[h.Host] = h.Site
	}
	if rec.PickedSites != "h8=a1, h9=a2" || sites["h9"] != "a2" || sites["h1"] != "a1" {
		t.Errorf("기록: %q %v", rec.PickedSites, sites)
	}
	if b, _ := os.ReadFile(filepath.Join(r.env.ConfDir, "assets.txt")); string(b) != "h1\ta1\nh2\ta1\nh3\ta2\nbm9\ta3\n" {
		t.Error("assets.txt 는 바꾸지 않음")
	}

	// 모두 같은 사이트 / Esc 는 입력으로 (입력 유지)
	c = newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n1\nh1 h8 h9\x04")
	chgKeys(c, "\x1b")
	if c.step != csInput || string(c.in) != "h1 h8 h9" || c.unk != nil {
		t.Errorf("Esc: step=%d in=%q", c.step, string(c.in))
	}
	r.w.gate = make(chan struct{})
	chgKeys(c, "\x041\n2\n")
	if b, _ := os.ReadFile(c.siteFile); string(b) != "h8 a2\nh9 a2\n" {
		t.Errorf("모두 같은 사이트: %q", b)
	}
	close(r.w.gate)
	chgWait(t, c)
	chgKeys(c, "\x1b")

	// 1대 + 기본 사이트 없음: 바로 사이트 선택, 빈 Enter 는 안내
	r.w.unknown = map[string]bool{"h9": true}
	r.w.defSite = ""
	c = newChangeState(r.env, kindBoth)
	chgKeys(c, "u1\n1\nh1 10.1.1.5\nh9 10.1.1.9\n\x04")
	if c.step != csSite || c.unk.mode != 1 || !strings.Contains(renderChange(c, 120, 0, false), "h9 사이트 선택 (번호)") {
		t.Fatalf("IP+LDAP 1대: %d", c.step)
	}
	chgKeys(c, "\n")
	if !strings.Contains(c.msg, "기본 사이트가 없습니다") {
		t.Errorf("빈 Enter: %q", c.msg)
	}
	chgKeys(c, "1\n")
	chgWait(t, c)
	if c.step != csPreview || c.sitePicks["h9"] != "a1" {
		t.Errorf("IP+LDAP 사이트: %d %v", c.step, c.sitePicks)
	}
	chgKeys(c, "\x1b")

	// 조회 실패·사이트 없음 → 중단 (노드 호출 없음)
	r.w.calls = nil
	r.w.unkRC = 1
	c = newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n1\nh9\x04")
	if c.step != csFatal || !strings.Contains(c.fatal, "확인하지 못했습니다") {
		t.Errorf("조회 실패: %d %q", c.step, c.fatal)
	}
	r.w.unkRC, r.w.sites = 0, ""
	c = newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n1\nh9\x04")
	if c.step != csFatal || !strings.Contains(c.fatal, "선택할 수 있는 사이트가 없습니다") || len(r.w.calls) != 0 {
		t.Errorf("사이트 없음: %d %q", c.step, c.fatal)
	}
	// 자산현황에 다 있으면 바로 dry-run
	r.w.unknown = map[string]bool{}
	c = newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n1\nh1\x04")
	if c.step != csDry || c.siteFile != "" {
		t.Errorf("모두 자산현황에 있음: %d", c.step)
	}
	chgWait(t, c)
}

// TUI: 수동 입력은 터미널을 넘겨(workOutside) 엔진을 실행하고, 돌아와 결과를 반영한다
func TestLDAPSetTUIHandover(t *testing.T) {
	h := chgTUISetup(t, false, true, false)
	ls := filepath.Join(h.dir, "ls")
	os.MkdirAll(filepath.Join(ls, "bin"), 0700)
	os.MkdirAll(filepath.Join(ls, "conf"), 0700)
	eng := filepath.Join(ls, "bin", ldapSettingEngineName)
	os.WriteFile(eng, []byte("#!/bin/sh\nexit 0\n"), 0755)
	b, _ := os.ReadFile(filepath.Join(h.dir, "conf", "ldap_config.conf"))
	os.WriteFile(filepath.Join(ls, "conf", "ldap_config.conf"), b, 0600)
	oldDir, oldRun := ldap_setting_dir, changeTermRun
	t.Cleanup(func() { ldap_setting_dir, changeTermRun = oldDir, oldRun })
	ldap_setting_dir = ls
	var got []string
	changeTermRun = func(name string, args []string, errOut io.Writer) (int, error) {
		got = append([]string{name}, args...)
		os.WriteFile(argAfter(args, "-manual-out"), []byte("status=cancelled\ninfra=\nconfig=\nkind=full\n"), 0600)
		io.WriteString(errOut, "")
		return 11, nil
	}
	h.keys("m2")
	h.keys("user1\n")
	if f := h.frame(); !strings.Contains(f, "3 수동 입력 / 설정 추가") || strings.Contains(f, "ldap_setting_dir 설정 필요") {
		t.Fatalf("infra 화면:\n%s", f)
	}
	h.keys("3\n")
	if len(got) == 0 || got[0] != eng || argAfter(got[1:], "-config") != filepath.Join(ls, "conf", "ldap_config.conf") || !hasArg(got, "-mask-secret") {
		t.Fatalf("엔진 호출: %v", got)
	}
	if h.st.chg == nil || h.st.chg.step != csInfra || !strings.Contains(h.frame(), "수동 입력을 취소했습니다") {
		t.Errorf("돌아온 화면:\n%s", h.frame())
	}
	h.keys("\x1b")
	if h.st.chg != nil {
		t.Error("Esc 닫기")
	}
}

// ---- ldap_setting_dir: 엔진·설정·자산현황 경로가 모든 엔진 호출에 들어가고, 비우면 종전 그대로 ----

// ldapSetDirRig: conf ldap_setting_dir 이 가리키는 폴더(<dir>/conf, <dir>/bin)를 만들고 newChangeEnv 가 정한 경로를 리그에 넣는다.
// 리그의 ConfDir 에 있던 ldap_config.conf·assets.txt 는 지워서, 옛 경로를 읽으면 바로 드러나게 한다.
func ldapSetDirRig(t *testing.T) (r *chgRig, ld string) {
	t.Helper()
	saveChangeState(t)
	r = newChgRig(t)
	ld = filepath.Join(r.dir, "ldap_setting")
	for _, d := range []string{"conf", "bin"} {
		if err := os.MkdirAll(filepath.Join(ld, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"ldap_config.conf", "assets.txt"} {
		b, err := os.ReadFile(filepath.Join(r.env.ConfDir, n))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ld, "conf", n), b, 0600); err != nil {
			t.Fatal(err)
		}
		os.Remove(filepath.Join(r.env.ConfDir, n))
	}
	if err := os.WriteFile(filepath.Join(ld, "bin", ldapSettingEngineName), []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	ldap_setting_dir = ld
	ne := newChangeEnv(nil, nil)
	r.env.LDAPSettingDir, r.env.LDAPConf, r.env.LDAPAssets, r.env.LDAPEngine = ne.LDAPSettingDir, ne.LDAPConf, ne.LDAPAssets, ne.LDAPEngine
	return r, ld
}

// lsRunFlow: LDAP 변경(사이트 선택 포함) → 원복을 돌려 -list-unknown-hosts·dry-run·적용·원복 호출의 엔진·설정·자산현황 경로를 점검한다
func lsRunFlow(t *testing.T, r *chgRig, eng, conf, assets string) {
	t.Helper()
	r.w.unknown["h9"] = true
	chk := func(what, name string, args []string) {
		t.Helper()
		if name != eng || argAfter(args, "-config") != conf || argAfter(args, "-assets") != assets {
			t.Errorf("%s: 엔진=%s -config=%s -assets=%s (기대 %s %s %s)", what, name, argAfter(args, "-config"), argAfter(args, "-assets"), eng, conf, assets)
		}
		if hasArg(args, "-no-restart") == (what == "list-unknown") { // 조회에는 -no-restart 를 붙이지 않고(엔진이 거부), 나머지는 항상 붙인다
			t.Errorf("%s: -no-restart 여부가 틀림: %v", what, args)
		}
	}
	c := newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n1\nh1 h9\x04")
	if c.step != csSite {
		t.Fatalf("사이트 선택 단계가 아님: step=%d msg=%q", c.step, c.msg)
	}
	chgKeys(c, "2\n") // 한 대 → 그 서버의 사이트로 2번(a2)
	chgWait(t, c)
	if c.step != csPreview {
		t.Fatalf("미리보기가 아님: step=%d msg=%q", c.step, c.msg)
	}
	chgKeys(c, "yes\n")
	chgWait(t, c)
	if c.step != csResult {
		t.Fatalf("결과가 아님: step=%d msg=%q", c.step, c.msg)
	}
	unk, dry, ap := r.w.unkCalls, r.w.callsOf("ldapDry"), r.w.callsOf("ldap")
	if len(unk) != 1 || len(dry) != 1 || len(ap) != 1 {
		t.Fatalf("호출 수: list-unknown=%d dry=%d apply=%d", len(unk), len(dry), len(ap))
	}
	chk("list-unknown", unk[0].name, unk[0].args)
	chk("dry-run", dry[0].name, dry[0].args)
	chk("apply", ap[0].name, ap[0].args)
	for _, cl := range []chgCall{dry[0], ap[0]} {
		sf := argAfter(cl.args, "-site-file")
		if filepath.Base(sf) != "picked_sites.txt" || cl.files[sf] != "h9 a2\n" {
			t.Errorf("-site-file: %q 내용 %q", sf, cl.files[sf])
		}
		if _, err := os.Stat(sf); err == nil {
			t.Errorf("끝났는데 사이트 파일이 남음: %s", sf)
		}
	}
	if res := chgRes(c); res["h9"] == nil || res["h9"].LDAPResult != rsOK || res["h1"] == nil || res["h1"].LDAPResult != rsOK {
		t.Errorf("결과: %+v", res)
	}
	if rec := readChgRecord(t, c.recPath); rec.PickedSites != "h9=a2" {
		t.Errorf("기록 picked_sites: %q", rec.PickedSites)
	}

	c = newChangeState(r.env, kindRollback)
	chgKeys(c, "2u1\n\x04yes\n")
	chgWait(t, c)
	rb := r.w.callsOf("ldapRb")
	if len(rb) != 1 {
		t.Fatalf("원복 호출 수: %d (step=%d msg=%q)", len(rb), c.step, c.msg)
	}
	chk("rollback", rb[0].name, rb[0].args)
	if hasArg(rb[0].args, "-site-file") {
		t.Errorf("원복에는 -site-file 을 쓰지 않음 (엔진이 거부): %v", rb[0].args)
	}
}

func TestLDAPSetDirArgv(t *testing.T) {
	r, ld := ldapSetDirRig(t)
	eng, conf, assets := filepath.Join(ld, "bin", ldapSettingEngineName), filepath.Join(ld, "conf", "ldap_config.conf"), filepath.Join(ld, "conf", "assets.txt")
	lsRunFlow(t, r, eng, conf, assets)

	// 수동 입력·미리보기도 같은 엔진·설정
	c := newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n3\n")
	x := lsTakeExt(t, c)
	if x.name != eng || argAfter(x.args, "-config") != conf || !hasArg(x.args, "-mask-secret") {
		t.Errorf("수동 입력 호출: %s %v", x.name, x.args)
	}
	lsWriteResult(t, x, "status=cancelled\ninfra=\nconfig=\nkind=full\n")
	c.afterExt(x, 11, nil, "")
	chgKeys(c, "6\n1\n")
	x = lsTakeExt(t, c)
	if x.name != eng || strings.Join(x.args, " ") != "-preview-infra alpha -config "+conf+" -mask-secret"+lsGossh(r.env) {
		t.Errorf("미리보기 호출: %s %v", x.name, x.args)
	}
	c.afterExt(x, 0, nil, "")
	if chgKeys(c, "\x1b"); c.tmpDir != "" {
		t.Error("닫으면 임시 폴더 삭제")
	}
}

// ldap_setting_dir 을 비우면 종전 경로(ConfDir 아래 conf·assets, LDAPEngine) 그대로
func TestLDAPSetDirEmptyKeepsArgv(t *testing.T) {
	r := newChgRig(t)
	lsRunFlow(t, r, r.env.LDAPEngine, filepath.Join(r.env.ConfDir, "ldap_config.conf"), filepath.Join(r.env.ConfDir, "assets.txt"))
}

// 일회성 설정: dry-run·적용에는 일회성 conf(자산현황은 ldap_setting_dir 것), 끝나면 임시 폴더 삭제, 비밀값은 화면·기록·로그 어디에도 없음
func TestLDAPSetDirOnceSecretNowhere(t *testing.T) {
	r, ld := ldapSetDirRig(t)
	eng, assets := filepath.Join(ld, "bin", ldapSettingEngineName), filepath.Join(ld, "conf", "assets.txt")
	var screens []string
	snap := func(c *changeState) { screens = append(screens, renderChange(c, 120, 0, false)) }
	c := newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n4\n")
	x := lsTakeExt(t, c)
	once := filepath.Join(x.dir, ldapOnceConfName)
	os.WriteFile(once, []byte("infra.zeta.dns=1.1.1.1\ninfra.zeta.binddn=uid=z\ninfra.zeta.bindpw="+lsOnceSecret+"\ninfra.zeta.uri1=ldap://z/\n"), 0600)
	lsWriteResult(t, x, "status=once\ninfra=zeta\nconfig="+once+"\nkind=once\n")
	c.afterExt(x, 10, nil, "")
	snap(c)
	chgKeys(c, "h1\x04")
	chgWait(t, c)
	snap(c)
	chgKeys(c, "yes\n")
	chgWait(t, c)
	snap(c)
	dry, ap := r.w.callsOf("ldapDry"), r.w.callsOf("ldap")
	if len(dry) != 1 || len(ap) != 1 {
		t.Fatalf("호출 수: dry=%d apply=%d step=%d msg=%q", len(dry), len(ap), c.step, c.msg)
	}
	for _, cl := range []chgCall{dry[0], ap[0]} {
		if cl.name != eng || argAfter(cl.args, "-config") != once || argAfter(cl.args, "-assets") != assets || !hasArg(cl.args, "-no-restart") {
			t.Errorf("일회성 호출: %s %v", cl.name, cl.args)
		}
	}
	if _, err := os.Stat(x.dir); err == nil || c.tmpDir != "" {
		t.Error("끝나면 일회성 설정 폴더 삭제")
	}
	// 엔진이 비밀값이 든 오류를 내도 화면에는 가려서 (공통 설정 bindpw 도 마찬가지)
	c = newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n6\n1\n")
	x = lsTakeExt(t, c)
	c.afterExt(x, 1, nil, "오류: bindpw="+chgSecret+"\n")
	snap(c)
	chgKeys(c, "\x1b")
	hay := append([]string{strings.Join(r.logs, "\n")}, screens...)
	filepath.Walk(r.env.StateDir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			b, _ := os.ReadFile(p)
			hay = append(hay, string(b))
		}
		return nil
	})
	for i, h := range hay {
		for _, s := range []string{lsOnceSecret, chgSecret, chgSecret2} {
			if strings.Contains(h, s) {
				t.Errorf("비밀값 %q 노출 (%d번째):\n%s", s, i, h)
			}
		}
	}
}

// IP+LDAP(kindBoth): 사이트 선택·CCC 번호가 LDAP 호출에만 들어가고 IP 엔진 호출은 그대로
func TestLDAPSetDirBothSiteCCC(t *testing.T) {
	r, ld := ldapSetDirRig(t)
	conf := filepath.Join(ld, "conf", "ldap_config.conf")
	f, err := os.OpenFile(conf, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("infra.gamma.kind = ccc\ninfra.gamma.binddn = uid=ccc{N}_search,ou=people\ninfra.gamma.bindpw = Gm-{N}-pw\ninfra.gamma.dns=1.1.1.1\n" +
		"infra.gamma.site.a1.storage=st1\ninfra.gamma.site.a1.mountpoint=/m\ninfra.gamma.site.a1.uri_order=uri1\n")
	f.Close()
	r.w.unknown["h9"] = true
	c := newChangeState(r.env, kindBoth)
	chgKeys(c, "u1\n3\n")
	if c.step != csCCC {
		t.Fatalf("CCC 번호 단계가 아님: %d %q", c.step, c.msg)
	}
	chgKeys(c, "5\nh1 10.9.9.1\nh9 10.9.9.9\n\x04")
	if c.step != csSite {
		t.Fatalf("사이트 선택 단계가 아님: %d %q", c.step, c.msg)
	}
	chgKeys(c, "1\n")
	chgWait(t, c)
	if c.step != csPreview {
		t.Fatalf("미리보기가 아님: %d %q", c.step, c.msg)
	}
	chgKeys(c, "yes\n")
	chgWait(t, c)
	if c.step != csResult {
		t.Fatalf("결과가 아님: %d %q", c.step, c.msg)
	}
	unk, dry, ap, ip := r.w.unkCalls, r.w.callsOf("ldapDry"), r.w.callsOf("ldap"), r.w.callsOf("ip")
	if len(unk) != 1 || len(dry) != 1 || len(ap) != 1 || len(ip) != 1 {
		t.Fatalf("호출 수: unk=%d dry=%d ap=%d ip=%d", len(unk), len(dry), len(ap), len(ip))
	}
	if argAfter(unk[0].args, "-ccc-num") != "5" {
		t.Errorf("list-unknown 에 -ccc-num: %v", unk[0].args)
	}
	for _, cl := range []chgCall{dry[0], ap[0]} {
		sf := argAfter(cl.args, "-site-file")
		if argAfter(cl.args, "-ccc-num") != "5" || argAfter(cl.args, "-infra") != "gamma" || cl.files[sf] != "h9 a1\n" || argAfter(cl.args, "-config") != conf {
			t.Errorf("LDAP 호출: %v 사이트 파일 %q", cl.args, cl.files[sf])
		}
	}
	if hasArg(ip[0].args, "-site-file") || hasArg(ip[0].args, "-ccc-num") || hasArg(ip[0].args, "-config") && argAfter(ip[0].args, "-config") == conf {
		t.Errorf("IP 엔진 호출에 LDAP 인자가 섞임: %v", ip[0].args)
	}
	rec := readChgRecord(t, c.recPath)
	if rec.CCCNum != "5" || rec.PickedSites != "h9=a1" || rec.Kind != "both" {
		t.Errorf("기록: %+v", rec)
	}
}

// CCC 인프라의 실제 bindpw (설정의 {N} 을 번호로 바꾼 값 — 엔진 WithCCCNumber 와 같은 치환)도 화면·기록에서 가린다
func TestLDAPSetCCCSecretMasked(t *testing.T) {
	const real = "21_Ccc12"
	r := newChgRig(t)
	lsAppendConf(t, r, "infra.gamma.kind = ccc\ninfra.gamma.binddn = uid=ccc{N}_search,ou=people\ninfra.gamma.bindpw = 21_Ccc{N}\n")
	inner := r.env.Exec
	r.env.Exec = func(cm changeCmd, cancel <-chan struct{}, onLine func(string)) changeOut {
		o := inner(cm, cancel, onLine)
		if !hasArg(cm.Args, "-list-unknown-hosts") { // 엔진이 실제 bindpw 를 키 패턴 없이 내는 경우 (진행 줄·FAIL 사유)
			l := "  bind 확인 " + real + " (ccc12_search)"
			if onLine != nil {
				onLine(l)
			}
			o.Stdout = strings.Replace(o.Stdout, "도메인 섹션이 없습니다", "도메인 섹션이 없습니다 (bind "+real+")", 1) + l + "\n"
		}
		return o
	}
	var screens []string
	c := newChangeState(r.env, kindLDAP)
	chgKeys(c, "u1\n3\n12\nh1\x04")
	if c.cccNum != "12" || !c.flushKeys {
		t.Fatalf("CCC 번호·자산현황 확인 뒤 키 버리기 표시: %q %v step=%d msg=%q", c.cccNum, c.flushKeys, c.step, c.msg)
	}
	chgWait(t, c)
	screens = append(screens, renderChange(c, 120, 0, false))
	r.w.ldap["h1"] = "FAIL" // 적용에서만 실패 → FAIL 사유가 결과 화면·기록에 남음
	chgKeys(c, "yes\n")
	chgWait(t, c)
	screens = append(screens, renderChange(c, 120, 0, false))
	if len(r.w.callsOf("ldap")) != 1 {
		t.Fatalf("적용 호출 없음: step=%d msg=%q", c.step, c.msg)
	}
	hay := append([]string{strings.Join(r.logs, "\n")}, screens...)
	filepath.Walk(r.env.StateDir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			b, _ := os.ReadFile(p)
			hay = append(hay, string(b))
		}
		return nil
	})
	all := strings.Join(hay, "\n")
	if strings.Contains(all, real) {
		t.Errorf("CCC 실제 bindpw %q 노출:\n%s", real, all)
	}
	if !strings.Contains(all, "(bind ****)") {
		t.Errorf("가린 줄이 화면·기록에 없음 (검사 무효):\n%s", all)
	}
}

// lsGossh: 엔진 화면 호출 끝에 붙는 -gossh 인자 (env.Gossh 가 비면 없음)
func lsGossh(env *changeEnv) string {
	if env.Gossh == "" {
		return ""
	}
	return " -gossh " + env.Gossh
}
