package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckPreviewFlags(t *testing.T) {
	cases := []struct {
		infra string
		set   []string
		bad   string // 오류에 들어갈 글자. 비면 통과
	}{
		{"", []string{"infra"}, ""},
		{"a", []string{"preview-infra"}, ""},
		{"a", []string{"preview-infra", "config", "mask-secret"}, ""},
		{"", []string{"preview-infra"}, "인프라 이름"},
		{"a", []string{"preview-infra", "dry-run"}, "-dry-run"},
		{"a", []string{"preview-infra", "manual-input"}, "-manual-input"},
		{"a", []string{"preview-infra", "gossh", "p", "root"}, ""}, // 화면의 표준본 불러오기(i/I)에 씀
		{"a", []string{"preview-infra", "base-el8"}, "-base-el8"},
	}
	for i, c := range cases {
		err := checkPreviewFlags(c.infra, c.set)
		if (c.bad == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.bad)) {
			t.Errorf("%d: %v (기대 %q)", i, err, c.bad)
		}
	}
}

func TestCheckMaskFlag(t *testing.T) {
	if err := checkMaskFlag(false, []string{"infra"}); err != nil {
		t.Errorf("-mask-secret 이 없는데 막았습니다: %v", err)
	}
	if err := checkMaskFlag(true, []string{"manual-input", "mask-secret"}); err != nil {
		t.Errorf("-manual-input 과 함께인데 막았습니다: %v", err)
	}
	if err := checkMaskFlag(false, []string{"infra", "mask-secret"}); err == nil || !strings.Contains(err.Error(), "-mask-secret") {
		t.Errorf("다른 모드에서 -mask-secret 을 막지 않았습니다: %v", err)
	}
}

// 설정 파일이 없으면 1, 없는 인프라이면 2 로 끝나고 정의된 인프라를 알려 준다.
func TestNewPreviewModelErrors(t *testing.T) {
	d := t.TempDir()
	if _, code, err := newPreviewModel(filepath.Join(d, "none.conf"), "n1", false); err == nil || code != 1 {
		t.Errorf("설정 파일이 없는데 code=%d err=%v", code, err)
	}
	conf := writeFile(t, d, "ldap_config.conf", testCCCConf)
	_, code, err := newPreviewModel(conf, "zzz", false)
	if err == nil || code != 2 || !strings.Contains(err.Error(), "zzz") || !strings.Contains(err.Error(), "n1") {
		t.Errorf("없는 인프라: code=%d err=%v", code, err)
	}
	m, code, err := newPreviewModel(conf, "n1", true)
	if err != nil || code != 0 || m == nil {
		t.Errorf("있는 인프라: code=%d err=%v", code, err)
	}
}
