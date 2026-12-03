package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ldap-automation/internal/config"
)

func cccInfra() config.Infra {
	return config.Infra{
		Name:   "ccc1",
		Kind:   config.KindCCC,
		DNS:    []string{"10.10.3.10", "10.10.3.11"},
		NTP:    []string{"10.20.3.10"},
		URI:    map[string]string{"uri1": "ldap://a/", "uri2": "ldap://b/", "uri3": "NONE"},
		BindDN: "uid=ccc12_search,ou=user,dc=e",
		BindPW: "pw_ccc12",
		Sites: map[string]config.Site{
			"MR": {Name: "MR", URIOrder: []string{"uri2", "uri1", "uri3"}},
		},
	}
}

func makeNodeRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	base := map[string]string{
		"etc/redhat-release":     "Rocky Linux release 8.10\n",
		"etc/openldap/ldap.conf": "BASE dc=e\nURI ldap://old/\n",
		"etc/autofs.conf":        "[ autofs ]\nldap_uri = \"ldap://old/\"\n",
		"etc/sssd/sssd.conf":     "[sssd]\ndomains = e\n\n[domain/e]\nldap_uri = ldap://old/\n",
		"etc/resolv.conf":        "search e\nnameserver 8.8.8.8\n",
		"etc/chrony.conf":        "pool 2.pool.ntp.org iburst\n",
	}
	for k, v := range files {
		base[k] = v
	}
	for rel, text := range base {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o644)
		if rel == "etc/sssd/sssd.conf" {
			mode = 0o600
		}
		if err := os.WriteFile(p, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// CCC 스크립트에는 IS_CCC='1' 과 CCC 전용 auto.appl/auto.master 처리가 들어가고,
// 일반 스크립트에는 IS_CCC='0' 과 auto.master 추가 함수가 들어가야 합니다.
func TestApplyScriptCCCAndAutoMasterContent(t *testing.T) {
	in := cccInfra()
	s, err := ApplyScriptMode(in, config.S4Rule{}, "MR", false, ApplInplace, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"IS_CCC='1'",
		"URI_LINE='ldap://b/ ldap://a/'",
		"BINDDN='uid=ccc12_search,ou=user,dc=e'",
		"BINDPW='pw_ccc12'",
		"RESTART='1'",
		"remove_auto_appl_ccc",
		"remove_auto_master_appl",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("CCC 스크립트에 %q 가 없습니다", want)
		}
	}
	if strings.Contains(s, "MV_APPL_B64='") {
		t.Error("CCC 스크립트에 MV_APPL_B64 가 들어가면 안 됩니다")
	}
	if _, err := ApplyScriptMode(in, config.S4Rule{}, "MR", false, ApplMove, false); err == nil {
		t.Error("CCC 인프라에서 ApplMove 가 허용되었습니다")
	}

	// 공통 /etc/auto.appl 양식이 있어도 CCC 는 렌더링하지 않고 건너뛰어야 합니다.
	in.Templates = map[string]config.Template{
		"/etc/auto.appl":   {Path: "/etc/auto.appl", Body: "/appl\t-ro\t{storage}:{mountpoint}\n", File: "c.conf", Line: 1},
		"/etc/resolv.conf": {Path: "/etc/resolv.conf", Body: "nameserver {dns1}\n", File: "c.conf", Line: 5},
	}
	files, err := RenderTemplates(in, "MR")
	if err != nil {
		t.Fatalf("CCC RenderTemplates 실패: %v", err)
	}
	if len(files) != 1 || files[0].Path != "/etc/resolv.conf" {
		t.Errorf("CCC 는 /etc/auto.appl 양식을 건너뛰어야 합니다: %+v", files)
	}
	sTmpl, err := ApplyScriptMode(in, config.S4Rule{}, "MR", false, ApplInplace, false)
	if err != nil {
		t.Fatalf("CCC ApplyScriptMode(양식 포함) 실패: %v", err)
	}
	if !strings.Contains(sTmpl, "TEMPLATE_FILES='/etc/resolv.conf'") {
		t.Errorf("CCC TEMPLATE_FILES 에 /etc/resolv.conf 만 있어야 합니다")
	}

	// 일반 인프라는 IS_CCC='0' 이고 auto.master 추가 코드가 들어 있어야 합니다.
	norm, err := ApplyScript(infra(), config.S4Rule{}, "a1", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"IS_CCC='0'",
		"ensure_auto_master_appl",
		"/- /etc/auto.appl",
	} {
		if !strings.Contains(norm, want) {
			t.Errorf("일반 스크립트에 %q 가 없습니다", want)
		}
	}
}

// CCC 노드 실행: /etc/auto.appl 을 .bak.<STAMP> 로 이동, /etc/auto.master 에서 /etc/auto.appl 줄 제거,
// 두 번째 실행은 멱등(NOCHANGE)이어야 합니다.
func TestCCCNodeExecutionAndIdempotency(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 가 없어 건너뜁니다")
	}
	origAppl := "/appl\t-ro,hard,tcp,vers=3\told:/appl_mr\n"
	origMaster := "# auto.master\n/misc /etc/auto.misc\n# /- /etc/auto.appl\n/- /etc/auto.appl\n/-\t/etc/auto.appl\t--timeout=60\n/- /etc/auto.appl.other\n+auto.master\n"
	root := makeNodeRoot(t, map[string]string{
		"etc/auto.appl":   origAppl,
		"etc/auto.master": origMaster,
	})

	s, err := ApplyScriptMode(cccInfra(), config.S4Rule{}, "MR", false, ApplInplace, true)
	if err != nil {
		t.Fatal(err)
	}

	// dry-run: 파일을 바꾸지 않고 예정 로그와 autofs 재시작 예정만 남깁니다.
	dryOut := runApply(t, root, s, "DRYRUN=1")
	for _, want := range []string{
		"APPLY|WOULD-CHANGE|/etc/auto.appl",
		"APPLY|WOULD-CHANGE|/etc/auto.master",
		"APPLY|WOULD-RESTART|autofs",
	} {
		if !strings.Contains(dryOut, want) {
			t.Errorf("dry-run 출력에 %q 가 없습니다:\n%s", want, dryOut)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "etc/auto.appl")); err != nil {
		t.Fatalf("dry-run 에서 /etc/auto.appl 이 사라졌습니다: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "etc/auto.master")); string(got) != origMaster {
		t.Errorf("dry-run 에서 /etc/auto.master 가 바뀌었습니다:\n%s", got)
	}

	// 1차 적용
	out1 := runApply(t, root, s, "DRYRUN=0")
	if !strings.Contains(out1, "|OK|ccc1|MR|") {
		t.Fatalf("1차 적용이 OK 가 아닙니다:\n%s", out1)
	}
	if !strings.Contains(out1, "APPLY|SKIP-RESTART|autofs") {
		t.Errorf("RESTART=1 인데 autofs 재시작(테스트 모드 SKIP-RESTART)이 호출되지 않았습니다:\n%s", out1)
	}
	if _, err := os.Stat(filepath.Join(root, "etc/auto.appl")); !os.IsNotExist(err) {
		t.Errorf("CCC 적용 후 /etc/auto.appl 이 남아 있습니다: %v", err)
	}
	applBaks, _ := filepath.Glob(filepath.Join(root, "etc/auto.appl.bak.*"))
	if len(applBaks) != 1 {
		t.Fatalf("/etc/auto.appl.bak.<STAMP> 가 1개여야 합니다: %v", applBaks)
	}
	if got, _ := os.ReadFile(applBaks[0]); string(got) != origAppl {
		t.Errorf("이동된 auto.appl 백업 내용이 다릅니다: %q", got)
	}
	masterBaks, _ := filepath.Glob(filepath.Join(root, "etc/auto.master.bak.*"))
	if len(masterBaks) != 1 {
		t.Fatalf("/etc/auto.master.bak.<STAMP> 가 1개여야 합니다: %v", masterBaks)
	}
	if got, _ := os.ReadFile(masterBaks[0]); string(got) != origMaster {
		t.Errorf("auto.master 백업 내용이 다릅니다: %q", got)
	}
	wantMaster := "# auto.master\n/misc /etc/auto.misc\n# /- /etc/auto.appl\n/- /etc/auto.appl.other\n+auto.master\n"
	if got, _ := os.ReadFile(filepath.Join(root, "etc/auto.master")); string(got) != wantMaster {
		t.Errorf("auto.master 결과:\n%q\n기대:\n%q", got, wantMaster)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "etc/openldap/ldap.conf")); !strings.Contains(string(got), "binddn uid=ccc12_search,ou=user,dc=e") || !strings.Contains(string(got), "bindpw pw_ccc12") {
		t.Errorf("ldap.conf 에 CCC 값이 반영되지 않았습니다:\n%s", got)
	}

	// 2차 적용: 멱등 (NOCHANGE, 추가 백업 없음)
	out2 := runApply(t, root, s, "DRYRUN=0")
	if !strings.Contains(out2, "|NOCHANGE|ccc1|MR") {
		t.Errorf("2차 적용이 NOCHANGE 가 아닙니다:\n%s", out2)
	}
	if !strings.Contains(out2, "APPLY|SAME|/etc/auto.appl (CCC: 파일 없음, 건너뜀)") {
		t.Errorf("2차 적용 로그에 auto.appl 건너뜀이 없습니다:\n%s", out2)
	}
	if !strings.Contains(out2, "APPLY|SAME|/etc/auto.master (CCC: /etc/auto.appl 항목 없음, 건너뜀)") {
		t.Errorf("2차 적용 로그에 auto.master 건너뜀이 없습니다:\n%s", out2)
	}
	if b, _ := filepath.Glob(filepath.Join(root, "etc/auto.appl.bak.*")); len(b) != 1 {
		t.Errorf("2차 적용에서 auto.appl 백업이 늘었습니다: %v", b)
	}
	if b, _ := filepath.Glob(filepath.Join(root, "etc/auto.master.bak.*")); len(b) != 1 {
		t.Errorf("2차 적용에서 auto.master 백업이 늘었습니다: %v", b)
	}

	// 롤백하면 /etc/auto.appl 과 /etc/auto.master 모두 원본으로 복원되어야 합니다.
	rb, err := RollbackScript(RollbackLatest, "", false)
	if err != nil {
		t.Fatal(err)
	}
	rbOut := runApply(t, root, rb, "DRYRUN=0")
	if !strings.Contains(rbOut, "|OK|") {
		t.Fatalf("롤백 실패:\n%s", rbOut)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "etc/auto.appl")); string(got) != origAppl {
		t.Errorf("롤백 후 /etc/auto.appl 이 원본과 다릅니다: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "etc/auto.master")); string(got) != origMaster {
		t.Errorf("롤백 후 /etc/auto.master 가 원본과 다릅니다: %q", got)
	}
}

// CCC 에서 auto.master 가 없거나, auto.appl 줄 하나만 있을 때도 안전하게 동작해야 합니다.
func TestCCCAutoMasterEdgeCases(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 가 없어 건너뜁니다")
	}
	s, err := ApplyScriptMode(cccInfra(), config.S4Rule{}, "MR", false, ApplInplace, false)
	if err != nil {
		t.Fatal(err)
	}

	// auto.appl 도 auto.master 도 없는 노드
	root1 := makeNodeRoot(t, nil)
	out1 := runApply(t, root1, s, "DRYRUN=0")
	if !strings.Contains(out1, "|OK|ccc1|MR|") {
		t.Fatalf("파일 없는 노드 CCC 적용 실패:\n%s", out1)
	}
	if _, err := os.Stat(filepath.Join(root1, "etc/auto.master")); !os.IsNotExist(err) {
		t.Error("없던 /etc/auto.master 를 만들면 안 됩니다")
	}

	// auto.master 에 "/- /etc/auto.appl" 한 줄만 있는 경우 (결과가 빈 파일이어도 정상 제거)
	root2 := makeNodeRoot(t, map[string]string{
		"etc/auto.master": "/- /etc/auto.appl\n",
	})
	out2 := runApply(t, root2, s, "DRYRUN=0")
	if !strings.Contains(out2, "|OK|ccc1|MR|") {
		t.Fatalf("유일한 줄 제거 실패:\n%s", out2)
	}
	if got, _ := os.ReadFile(filepath.Join(root2, "etc/auto.master")); string(got) != "" {
		t.Errorf("유일한 줄 제거 후 내용이 비어야 합니다: %q", got)
	}
	if out2b := runApply(t, root2, s, "DRYRUN=0"); !strings.Contains(out2b, "|NOCHANGE|") {
		t.Errorf("유일한 줄 제거 후 2차 적용은 NOCHANGE 여야 합니다:\n%s", out2b)
	}
}

// 일반 인프라 적용 시 /etc/auto.master 에 "/- /etc/auto.appl" 을 추가하고, 이미 있으면 건드리지 않아야 합니다.
func TestNormalAutoMasterExecutionAndIdempotency(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 가 없어 건너뜁니다")
	}
	s, err := ApplyScriptMode(infra(), config.S4Rule{}, "a1", false, ApplInplace, false)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 주석만 있고 활성 줄이 없는 auto.master (끝 개행 없음) -> 백업 후 한 줄 추가, 2차 실행은 멱등
	orig := "# /- /etc/auto.appl\n/misc /etc/auto.misc"
	root1 := makeNodeRoot(t, map[string]string{
		"etc/auto.master": orig,
	})
	dry := runApply(t, root1, s, "DRYRUN=1")
	if !strings.Contains(dry, "APPLY|WOULD-CHANGE|/etc/auto.master") {
		t.Errorf("dry-run 에 auto.master 변경 예정이 없습니다:\n%s", dry)
	}
	if got, _ := os.ReadFile(filepath.Join(root1, "etc/auto.master")); string(got) != orig {
		t.Errorf("dry-run 이 auto.master 를 바꿨습니다: %q", got)
	}

	out1 := runApply(t, root1, s, "DRYRUN=0")
	if !strings.Contains(out1, "APPLY|CHANGED|/etc/auto.master") {
		t.Errorf("1차 적용에서 auto.master 가 바뀌지 않았습니다:\n%s", out1)
	}
	want := "# /- /etc/auto.appl\n/misc /etc/auto.misc\n/- /etc/auto.appl\n"
	if got, _ := os.ReadFile(filepath.Join(root1, "etc/auto.master")); string(got) != want {
		t.Errorf("auto.master 내용:\n%q\n기대:\n%q", got, want)
	}
	if b, _ := filepath.Glob(filepath.Join(root1, "etc/auto.master.bak.*")); len(b) != 1 {
		t.Errorf("auto.master 백업이 1개여야 합니다: %v", b)
	}
	out1b := runApply(t, root1, s, "DRYRUN=0")
	if !strings.Contains(out1b, "|NOCHANGE|") || !strings.Contains(out1b, "APPLY|SAME|/etc/auto.master") {
		t.Errorf("2차 적용이 멱등(NOCHANGE)이 아닙니다:\n%s", out1b)
	}

	// 2. 이미 활성 줄(옵션 포함)이 있으면 그대로 두고 백업도 만들지 않습니다.
	existing := "/misc /etc/auto.misc\n/-\t/etc/auto.appl\t--timeout=300\n"
	root2 := makeNodeRoot(t, map[string]string{
		"etc/auto.master": existing,
	})
	out2 := runApply(t, root2, s, "DRYRUN=0")
	if !strings.Contains(out2, "APPLY|SAME|/etc/auto.master") {
		t.Errorf("이미 있는데 SAME 이 아닙니다:\n%s", out2)
	}
	if got, _ := os.ReadFile(filepath.Join(root2, "etc/auto.master")); string(got) != existing {
		t.Errorf("이미 있던 auto.master 가 바뀌었습니다: %q", got)
	}
	if b, _ := filepath.Glob(filepath.Join(root2, "etc/auto.master.bak.*")); len(b) != 0 {
		t.Errorf("바뀌지 않았는데 백업이 생겼습니다: %v", b)
	}

	// 3. auto.master 가 없는 노드에는 새로 만들지 않습니다(롤백이 새 파일을 지우지 않기 때문).
	root3 := makeNodeRoot(t, map[string]string{})
	out3 := runApply(t, root3, s, "DRYRUN=0")
	if _, err := os.Stat(filepath.Join(root3, "etc/auto.master")); !os.IsNotExist(err) {
		t.Errorf("없던 /etc/auto.master 를 만들었습니다:\n%s", out3)
	}
}

// CCC 체크 스크립트에는 EX_IS_CCC='1', EX_MOUNT_MODE='skip' 이 들어가야 하고,
// EX_IS_CCC 를 모르는 예전 ldap_check.sh 는 거부해야 합니다.
func TestCheckScriptCCC(t *testing.T) {
	in := cccInfra()
	if _, err := CheckScript("LDAP_CHECK_EXPECT=0\n", in, config.S4Rule{}, "MR", "-", MountSkip); err == nil {
		t.Error("EX_IS_CCC 가 없는 예전 ldap_check.sh 를 거부하지 않았습니다")
	}
	s, err := CheckScript("LDAP_CHECK_EXPECT=0\nEX_IS_CCC=0\n", in, config.S4Rule{}, "MR", "-", MountSkip)
	if err != nil {
		t.Fatalf("CCC CheckScript 실패: %v", err)
	}
	for _, want := range []string{
		"LDAP_CHECK_EXPECT='1'",
		"EX_IS_CCC='1'",
		"EX_MOUNT_MODE='skip'",
		"EX_URI_LINE='ldap://b/ ldap://a/'",
		"EX_BINDDN='uid=ccc12_search,ou=user,dc=e'",
		"EX_BINDPW='pw_ccc12'",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("CCC CheckScript 에 %q 가 없습니다", want)
		}
	}
}
