package render

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"ldap-automation/internal/config"
)

// checkExpectFlag 는 기대값 지정 모드를 켜는 변수입니다. 이 이름이 없는 ldap_check.sh 는 예전 파일입니다.
const (
	checkExpectFlag = "LDAP_CHECK_EXPECT"
	checkCCCFlag    = "EX_IS_CCC"
)

// MountMode 는 체크에서 /appl 마운트를 어떻게 판정하는지입니다(ldap_check.sh 의 EX_MOUNT_MODE).
type MountMode string

const (
	MountStrict MountMode = "strict" // 다르면 FAIL
	MountSoft   MountMode = "soft"   // 재시작도 이동도 하지 않은 적용 직후: 다르면 WARN
	MountHold   MountMode = "hold"   // /root 로 이동한 상태: df 를 실행하지 않고 보류
	MountSkip   MountMode = "skip"   // CCC 인프라: /appl 미사용이므로 df 를 실행하지 않음
)

// CheckScript 는 (인프라, 사이트) 하나의 기대값을 checkSh(ldap_check.sh 내용) 앞에 붙인 체크 스크립트를 만듭니다.
// 이 묶음의 기대값만 들어갑니다. 양식 파일은 노드에 들어갈 내용 전체의 SHA-256 으로 비교합니다.
// DNS/NTP 는 ApplyScript 와 같이 in 의 값을 씁니다. applPath 는 비교할 auto.appl 입니다.
func CheckScript(checkSh string, in config.Infra, s4 config.S4Rule, site, applPath string, mount MountMode) (string, error) {
	if !strings.Contains(checkSh, checkExpectFlag) {
		return "", fmt.Errorf("기대값 지정 체크를 지원하지 않는 예전 ldap_check.sh 입니다")
	}
	if in.IsCCC() && !strings.Contains(checkSh, checkCCCFlag) {
		return "", fmt.Errorf("CCC 체크를 지원하지 않는 예전 ldap_check.sh 입니다")
	}
	v, err := ValuesFor(in, site)
	if err != nil {
		return "", err
	}
	files, err := RenderTemplates(in, site)
	if err != nil {
		return "", err
	}
	var sums []string
	for _, f := range files {
		sums = append(sums, fmt.Sprintf("%s %x", f.Path, sha256.Sum256([]byte(f.Content))))
	}

	var b strings.Builder
	b.WriteString("#!/bin/bash\n# ldap-config-engine 이 자동 생성한 체크 스크립트입니다. 노드의 파일을 바꾸지 않습니다.\n")
	for _, kv := range [][2]string{
		{checkExpectFlag, "1"},
		{"EX_URI_LINE", strings.Join(v.URIs, " ")},
		{"EX_BINDDN", v.BindDN},
		{"EX_BINDPW", v.BindPW},
		{"EX_DNS", strings.Join(v.DNS, "\n")},
		{"EX_NTP", strings.Join(v.NTP, "\n")},
		{"EX_STORAGE", v.Storage},
		{"EX_MOUNT", v.Mountpoint},
		{"EX_WAPPL", v.WapplMount},
		{"EX_SHA", strings.Join(sums, "\n")},
		{"EX_APPL", applPath},
		{checkCCCFlag, boolVar(in.IsCCC())},
		{"EX_MOUNT_MODE", string(mount)},
		{"EX_S4_ENABLED", fmt.Sprint(s4.Enabled)},
		{"EX_S4_PREFIX", s4.Prefix},
		{"EX_S4_SERVICES", strings.Join(s4.Services, ",")},
	} {
		writeVar(&b, kv[0], kv[1])
	}
	b.WriteString("\n")
	b.WriteString(checkSh)
	return b.String(), nil
}
