package shell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gosh/internal/hl"
	"gosh/internal/width"
)

// 컨플루언스 브랜치(origin/confluence)의 툴 문서 폴더와 그 툴을 실행하는 이름.
// 그 브랜치에 *_docs 폴더가 생기면 여기에 더한다. 안내를 안 띄우면 confDocExcluded 에 이유와 함께 적는다.
var confDocTools = map[string][]string{
	"awx_script_docs":          {"01.AWX_nodeinfo_V2.sh", "02.source_dhcp_pxe.sh"},
	"auto_setup_docs":          {"auto_setup", "os6_truble.sh"},
	"pm_monitor_docs":          {"install_mn", "install_mn.sh", "install_mn_os8"},
	"setup_check_docs":         {"new_setup.sh", "troubleshoot.sh"},
	"gpu_install_docs":         {"gpu_install.sh"},
	"config_check_docs":        {"config_check.sh"},
	"GPU_체크스크립트_docs":          {"check-gpu-power-limit.sh"},
	"ldap_check_docs":          {"ldap_check.sh"},
	"rhel_log_check_docs":      {"health_check.sh"},
	"stress-test_docs":         {"stress_run.sh", "stress-test"},
	"조사_docs":                  {"run_survey.sh", "survey"},
	"ip_change_docs":           {"ip_change.sh", "ip-change-engine_os8", "run_ip_change.sh"},
	"ldap_setting_docs":        {"ldap_change.sh", "add_infra_from_ldapconf.sh"},
	"vCenter_API_IP_자동변경_docs": {"vm-ip-change"},
	"redfish_docs": {"bios.sh", "trs.sh", "trs_cisco.sh", "xml.sh", "bios_export.sh",
		"ucsm_check.sh", "bios_check.sh", "all_bios_check.sh"},
	"auth_info_docs": {"auth_info", "auth_info.sh", "account_create.sh", "account_verify.sh",
		"account_fix_crontab.sh", "encrypt.sh"},
	"V2_docs": {"vm_setup.sh", "passwd_update.sh", "01.vm_setting_check_insert.sh", "vm-param-check",
		"result_cleanup.sh", "vswitch_pgname.sh"},
	"VM_setup_docs": {"affinity_setting", "license_assign", "lpage_setting", "mac_info", "main_conn",
		"numa_preferht_setting", "tag_setting", "vm-param-fix", "vm_create", "vswitch_setting",
		"nic_assign", "pci_passthrough", "power_setting"},
	"dirmap_docs": {"dirmap.sh"},
}

var confDocExcluded = map[string]string{
	"gossh_docs":      "기본 안내(toolHints)가 있음",
	"goscp_docs":      "기본 안내(toolHints)가 있음",
	"toolhub_docs":    "기본 안내(mn·mnc)가 있음",
	"gosh_docs":       "셸 자체",
	"srv_handover_docs": "기본 안내(toolHints)가 있음",
	"OS_환경설정_체크_docs": "문서의 스크립트를 저장소에서 삭제함",
	"gsearch_docs":    "브라우저 확장",
	"postitmemo_docs": "윈도우 앱",
	"tools":           "문서 변환 보조",
}

func TestConfHintsCoverConfluenceTools(t *testing.T) {
	listed := map[string]bool{}
	for doc, names := range confDocTools {
		if confDocExcluded[doc] != "" {
			t.Errorf("%s: 목록과 제외에 모두 있음", doc)
		}
		if len(names) == 0 {
			t.Errorf("%s: 명령이 없음", doc)
		}
		for _, n := range names {
			listed[n] = true
			if h, ok := confHints[n]; !ok || h.usage == "" || (h.first == "" && !h.screen) {
				t.Errorf("%s: %s 안내가 없음", doc, n)
			}
		}
	}
	for n := range confHints {
		if !listed[n] {
			t.Errorf("%s: confDocTools 에 없는 안내", n)
		}
		if _, dup := toolHints[n]; dup {
			t.Errorf("%s: 기본 안내와 이름이 겹침", n)
		}
		switch n {
		case "setup.sh", "build.sh", "install.sh", "update.sh", "test.sh", "setup_guide.sh":
			t.Errorf("%s: 흔한 이름은 넣지 않는다", n)
		}
	}
}

// 80칸에서 어떤 안내 글도 잘리거나 넘치지 않는다.
func TestConfHintsFit80(t *testing.T) {
	const lim = 79
	for name, h := range confHints {
		for _, s := range []string{h.usage, h.note} {
			if width.String("  "+s) > lim {
				t.Errorf("%s: 잘림 (%d): %s", name, width.String("  "+s), s)
			}
		}
		if h.rec != "" && width.String("  권장 "+h.rec) > lim {
			t.Errorf("%s: 권장 줄 잘림", name)
		}
		for _, o := range h.opts {
			if width.String(o.desc) > 20 {
				t.Errorf("%s %s: 설명이 20칸 초과: %s", name, o.name, o.desc)
			}
		}
		for _, cols := range []int{10, 40, 80, 200} {
			for _, line := range []string{name, name + " ", name + " -"} {
				w := strings.Fields(line)
				ls := h.lines(w, strings.HasSuffix(line, " "), cols)
				// 쓰임 + 묻는 것 + 옵션 2줄 + 권장
				if len(ls) > 3+hintMaxRows {
					t.Errorf("%q cols=%d: %d줄", line, cols, len(ls))
				}
				for _, l := range ls {
					if width.String(width.StripANSI(l)) > cols-1 {
						t.Errorf("%q cols=%d 넘침: %q", line, cols, l)
					}
				}
			}
		}
	}
}

// 테스트용 세션: 셸 pid 가 없으면 shellCwd 는 이 프로세스의 현재 디렉토리다.
func confSession(t *testing.T, es ...hlEntry) (*Session, string) {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{}
	for _, e := range es {
		if e.path != "" && !filepath.IsAbs(e.path) {
			e.path = filepath.Join(cwd, e.path)
		}
		e.kind = hl.KCommand
		s.hlEntries = append(s.hlEntries, e)
	}
	return s, cwd
}

func (s *Session) testInline(line string) string {
	t, w, sp, ok := s.anyHint(line)
	if !ok {
		return ""
	}
	return t.inline(w, sp)
}

func (s *Session) testLines(line string) string {
	t, w, sp, ok := s.anyHint(line)
	if !ok {
		return ""
	}
	return width.StripANSI(strings.Join(t.lines(w, sp, 80), "\n"))
}

func TestConfHintNeedsHL(t *testing.T) {
	none, _ := confSession(t)
	for _, line := range []string{"bash config_check.sh", "./auth_info", "auth_info"} {
		if got := none.testInline(line) + none.testLines(line); got != "" {
			t.Errorf("hl 없이 %q: %q", line, got)
		}
	}
	// 기본 안내는 hl 없이도 그대로
	if none.testInline("gossh") != " [-w 호스트파일]" {
		t.Error("기본 안내가 바뀜")
	}

	s, cwd := confSession(t, hlEntry{path: "config_check.sh"}, hlEntry{path: "sub/bios.sh"}, hlEntry{cmd: "auth_info"})
	for _, c := range []struct {
		line string
		want bool
	}{
		{"bash config_check.sh", true},
		{"sh config_check.sh", true},
		{"/bin/bash config_check.sh", false},
		{"bash -x config_check.sh", true},
		{"bash -o pipefail -x ./config_check.sh", true},
		{"bash -- config_check.sh", true},
		{"./config_check.sh", true},
		{cwd + "/config_check.sh", true},
		{"config_check.sh", true},
		{"bash " + cwd + "/sub/../sub/bios.sh", true},
		{"sub/bios.sh", true},
		{"bash bios.sh", false}, // 다른 폴더의 같은 이름
		{"auth_info", true},
		{"./auth_info", false}, // 명령으로 지정한 것은 이름만 칠 때
		{"bash -c config_check.sh", false},
		{"bash -xc config_check.sh", false},
		{"bash -s config_check.sh", false},
		{"bash", false},
		{"bash -x", false},
		{"bash config_check", false},
		{"bash config_check.sh/", false},
		{"cat config_check.sh", false},
		{"sudo bash config_check.sh", false},
		{"bash config_check.sh | tee a", false},
		{"bash config_check.sh > a", false},
		{`bash config_check.sh "a`, false},
		{"", false},
		{"   ", false},
	} {
		_, _, _, ok := s.anyHint(c.line)
		if ok != c.want {
			t.Errorf("%q: %v, want %v", c.line, ok, c.want)
		}
	}
}

func TestConfHintText(t *testing.T) {
	s, _ := confSession(t, hlEntry{path: "config_check.sh"}, hlEntry{path: "auth_info"},
		hlEntry{path: "install_mn"}, hlEntry{path: "ip_change.sh"}, hlEntry{path: "survey"},
		hlEntry{path: "gpu_install.sh"}, hlEntry{path: "ldap_change.sh"}, hlEntry{path: "run_survey.sh"},
		hlEntry{path: "run_ip_change.sh"})
	for _, c := range []struct{ line, want string }{
		{"bash config_check.sh", " " + confRun},
		{"bash config_check.sh ", confRun},
		{"bash gpu_install.sh", " " + confRun},
		{"bash ip_change.sh", " " + confRun},
		{"bash ldap_change.sh", " " + confRun},
		{"bash run_survey.sh", " " + confRun},
		{"bash run_ip_change.sh", " " + confRun},
		{"bash config_check.sh -auto", " [user 파일]"},
		{"./install_mn", " [호스트파일]"},
		{"./auth_info", " " + hintTUIInline},
		{"./auth_info ", hintTUIInline},
		{"./auth_info verify", ""},
	} {
		if got := s.testInline(c.line); got != c.want {
			t.Errorf("%q: %q, want %q", c.line, got, c.want)
		}
	}
	for _, c := range []struct {
		line      string
		has, none []string
	}{
		{"bash config_check.sh", []string{confDefault, "묻는 것:", "-auto-check user 파일 무인 점검만"}, []string{"권장"}},
		{"./auth_info", []string{confDefault, "create 계정 생성", "권장 create"}, nil},
		{"./auth_info ", []string{"create 계정 생성"}, nil},
		{"./install_mn", []string{"꼭 넣을 값: 호스트파일"}, []string{"기본값"}},
		{"bash ip_change.sh", []string{"권장 -check"}, nil},
		{"bash gpu_install.sh", []string{confDefault, "list파일 다른 목록 지정", "autofs경로 내부 경로 대신 지정"}, []string{"꼭 넣을 값"}},
		{"bash ip_change.sh -roll", []string{"-rollback"}, []string{"-check ", "권장"}},
		{"./survey", []string{"바로 전체 조사"}, []string{"기본값"}},
		{"./survey -h", nil, []string{"조사"}},
	} {
		got := s.testLines(c.line)
		for _, h := range c.has {
			if !strings.Contains(got, h) {
				t.Errorf("%q: %q 없음:\n%s", c.line, h, got)
			}
		}
		for _, h := range c.none {
			if strings.Contains(got, h) {
				t.Errorf("%q: %q 있으면 안 됨:\n%s", c.line, h, got)
			}
		}
	}
}
