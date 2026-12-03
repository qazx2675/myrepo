package main

import (
	"io"
	"os"
	"strings"
	"testing"

	"ldap-automation/internal/config"
	"ldap-automation/internal/render"
)

const testCCCConf = `
site.MR.uri_order    = uri2,uri1,uri3
site.DSR-B.uri_order = uri1,uri2,uri3

infra.n1.dns    = 10.0.1.1
infra.n1.ntp    = 10.0.2.1
infra.n1.uri1   = ldap://10.0.0.1/
infra.n1.uri2   = ldap://10.0.0.2/
infra.n1.uri3   = NONE
infra.n1.binddn = uid=svc,ou=user,dc=e
infra.n1.bindpw = normal_pw
infra.n1.site.MR.storage    = st-mr
infra.n1.site.MR.mountpoint = /appl_mr

infra.ccc1.kind   = ccc
infra.ccc1.dns    = 10.10.3.10
infra.ccc1.ntp    = 10.20.3.10
infra.ccc1.uri1   = ldap://10.10.3.20/
infra.ccc1.uri2   = ldap://10.10.3.21/
infra.ccc1.uri3   = NONE
infra.ccc1.binddn = uid=ccc{N}_search,ou=user,dc=e
infra.ccc1.bindpw = 21_Ccc{N}
`

func TestResolveCCC(t *testing.T) {
	d := t.TempDir()
	c, err := config.Load(writeFile(t, d, "c.conf", testCCCConf))
	if err != nil {
		t.Fatal(err)
	}
	ccc := c.Infras["ccc1"]
	norm := c.Infras["n1"]

	// CCC 인프라에 -ccc-num 이 없으면 오류
	if _, err := resolveCCC(ccc, "", "inplace"); err == nil || !strings.Contains(err.Error(), "-ccc-num") {
		t.Errorf("CCC 에 -ccc-num 누락인데 오류가 다릅니다: %v", err)
	}

	// CCC 인프라에 잘못된 형식의 -ccc-num 이면 오류
	for _, bad := range []string{"abc", "1234", "-1", "1a", " 1"} {
		if _, err := resolveCCC(ccc, bad, "inplace"); err == nil {
			t.Errorf("잘못된 -ccc-num %q 가 통과했습니다", bad)
		}
	}

	// CCC 인프라에 -appl-mode move 는 오류
	if _, err := resolveCCC(ccc, "12", "move"); err == nil || !strings.Contains(err.Error(), "move") {
		t.Errorf("CCC 에 -appl-mode move 가 통과했습니다: %v", err)
	}

	// CCC 인프라에 1, 007 은 입력값 그대로 치환
	for _, tc := range []struct {
		num, dn, pw string
	}{
		{"1", "uid=ccc1_search,ou=user,dc=e", "21_Ccc1"},
		{"007", "uid=ccc007_search,ou=user,dc=e", "21_Ccc007"},
	} {
		got, err := resolveCCC(ccc, tc.num, "inplace")
		if err != nil {
			t.Fatalf("num=%s: %v", tc.num, err)
		}
		if got.BindDN != tc.dn || got.BindPW != tc.pw || !got.IsCCC() {
			t.Errorf("num=%s: got=(%q, %q, ccc=%v), want=(%q, %q, true)",
				tc.num, got.BindDN, got.BindPW, got.IsCCC(), tc.dn, tc.pw)
		}
	}

	// 일반 인프라에 -ccc-num 이 오면 오류
	if _, err := resolveCCC(norm, "12", "inplace"); err == nil || !strings.Contains(err.Error(), "-ccc-num") {
		t.Errorf("일반 인프라에 -ccc-num 이 통과했습니다: %v", err)
	}
	if _, err := resolveCCC(norm, "abc", "inplace"); err == nil {
		t.Error("일반 인프라에 잘못된 -ccc-num 이 통과했습니다")
	}

	// 일반 인프라에 -ccc-num 이 비어 있으면 통과
	if got, err := resolveCCC(norm, "", "inplace"); err != nil || got.BindDN != norm.BindDN {
		t.Errorf("일반 인프라 정상 통과 실패: %v %+v", err, got)
	}
}

func TestOptsValidateCCC(t *testing.T) {
	if err := (opts{rbMode: render.RollbackLatest, cccNum: "12"}).validate(); err == nil || !strings.Contains(err.Error(), "-ccc-num") {
		t.Errorf("롤백과 -ccc-num 조합이 통과했습니다: %v", err)
	}
	if err := (opts{applMode: "inplace", restart: true, cccNum: "12"}).validate(); err != nil {
		t.Errorf("정상 CCC 옵션이 실패했습니다: %v", err)
	}
}

func TestRunCCCValidationAndPrintScript(t *testing.T) {
	d := t.TempDir()
	conf := writeFile(t, d, "c.conf", testCCCConf)

	// CCC + -ccc-num 누락 -> 노드 건드리기 전에 오류
	if err := run(opts{confPath: conf, infraName: "ccc1", printScript: true, onlySite: "MR"}); err == nil {
		t.Error("CCC 에서 -ccc-num 누락이 통과했습니다")
	}
	// CCC + -ccc-num 형식 오류 -> 오류
	if err := run(opts{confPath: conf, infraName: "ccc1", cccNum: "9999", printScript: true, onlySite: "MR"}); err == nil {
		t.Error("CCC 에서 4자리 -ccc-num 이 통과했습니다")
	}
	// 일반 인프라 + -ccc-num -> 오류
	if err := run(opts{confPath: conf, infraName: "n1", cccNum: "12", printScript: true, onlySite: "MR"}); err == nil {
		t.Error("일반 인프라에서 -ccc-num 이 통과했습니다")
	}
	// CCC + -check + -appl-file root -> /appl 미사용이라 오류
	if err := run(opts{confPath: conf, infraName: "ccc1", cccNum: "12", check: true, checkScript: "/x", applFile: "root"}); err == nil || !strings.Contains(err.Error(), "root") {
		t.Errorf("CCC -check -appl-file root 오류가 다릅니다: %v", err)
	}
	// CCC + -check + -appl-file etc -> CCC 체크 가드가 해제되어 -assets 단계까지 진행
	if err := run(opts{confPath: conf, assetPath: "/nonexistent/assets", infraName: "ccc1", cccNum: "12", check: true, checkScript: "/x", applFile: "etc"}); err == nil || !strings.Contains(err.Error(), "자산현황") {
		t.Errorf("CCC -check 가 자산현황 읽기 단계로 진행하지 않았습니다: %v", err)
	}

	// CCC + 올바른 -ccc-num + -print-script -> 치환된 스크립트 출력
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdout
	os.Stdout = w
	runErr := run(opts{
		confPath:    conf,
		infraName:   "ccc1",
		cccNum:      "007",
		onlySite:    "MR",
		applMode:    "inplace",
		restart:     true,
		printScript: true,
	})
	os.Stdout = saved
	w.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if runErr != nil {
		t.Fatalf("CCC -print-script 실패: %v", runErr)
	}
	script := string(b)
	for _, want := range []string{
		"IS_CCC='1'",
		"URI_LINE='ldap://10.10.3.21/ ldap://10.10.3.20/'",
		"BINDDN='uid=ccc007_search,ou=user,dc=e'",
		"BINDPW='21_Ccc007'",
		"RESTART='1'",
		"remove_auto_appl_ccc",
		"remove_auto_master_appl",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("CCC -print-script 출력에 %q 가 없습니다", want)
		}
	}
}
