package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ldap-automation/internal/config"
	"ldap-automation/internal/tui"
)

// previewFlags 는 -preview-infra 와 함께 쓸 수 있는 옵션입니다. 접속 옵션과 -root 는 화면의 i/I(표준본 불러오기)가 씁니다.
var previewFlags = map[string]bool{"preview-infra": true, "config": true, "mask-secret": true,
	"gossh": true, "u": true, "p": true, "i": true, "P": true, "c": true, "t": true, "root": true}

// checkPreviewFlags 는 -preview-infra 의 옵션을 확인합니다. set 은 명령줄에 준 옵션 이름입니다.
func checkPreviewFlags(infra string, set []string) error {
	on := false
	for _, name := range set {
		if name == "preview-infra" {
			on = true
		}
	}
	if !on {
		return nil
	}
	if infra == "" {
		return fmt.Errorf("-preview-infra 에는 인프라 이름이 필요합니다")
	}
	for _, name := range set {
		if !previewFlags[name] {
			return fmt.Errorf("-preview-infra 에는 -config, -mask-secret, -root 와 접속 옵션(-gossh -u -p -i -P -c -t)만 함께 쓸 수 있습니다: -%s", name)
		}
	}
	return nil
}

// checkMaskFlag 는 -mask-secret 을 -manual-input 과 -preview-infra 가 아닌 곳에 쓰지 못하게 합니다.
// -preview-infra 는 checkPreviewFlags 를 지난 뒤 바로 실행되므로 여기서는 -manual-input 만 봅니다.
func checkMaskFlag(manual bool, set []string) error {
	for _, name := range set {
		if name == "mask-secret" && !manual {
			return fmt.Errorf("-mask-secret 은 -manual-input 또는 -preview-infra 와 함께만 쓸 수 있습니다")
		}
	}
	return nil
}

// newPreviewModel 은 저장된 인프라의 미리보기 화면을 만듭니다. 실패하면 종료 코드와 오류를 돌려줍니다.
// 설정 파일을 읽지 못하면 1, 없는 인프라이면 2 입니다.
func newPreviewModel(confPath, infra string, mask bool) (*tui.Model, int, error) {
	conf, err := filepath.Abs(confPath)
	if err != nil {
		return nil, exitError, err
	}
	cfg, err := config.Load(conf)
	if err != nil {
		return nil, exitError, fmt.Errorf("설정 파일: %w", err)
	}
	if _, ok := cfg.Infras[infra]; !ok {
		return nil, 2, fmt.Errorf("인프라 %q 가 설정에 없습니다. 정의된 인프라: %s", infra, strings.Join(cfg.InfraNames(), ", "))
	}
	m, err := tui.NewPreview(cfg, filepath.Dir(conf), infra, mask)
	if err != nil {
		return nil, exitError, err
	}
	m.SetTemplateEdit(tui.TemplateEdit{ConfigPath: conf})
	return m, 0, nil
}

// runPreview 는 -preview-infra 입니다. 미리보기 화면을 Esc 를 누를 때까지 보여 주고 종료 코드를 돌려줍니다.
// imp 는 화면의 i/I(표준본 불러오기)가 노드에 접속할 때 쓰는 옵션입니다(-mask-secret 이면 쓰지 않음).
func runPreview(confPath, infra string, mask bool, imp importOpts) int {
	m, code, err := newPreviewModel(confPath, infra, mask)
	if err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		return code
	}
	if !mask {
		if conf, err := filepath.Abs(confPath); err == nil {
			m.SetImport(tuiImport(filepath.Dir(conf), imp))
		}
	}
	tty, err := tui.Open()
	if err != nil {
		fmt.Fprintf(os.Stderr, "오류: 미리보기에는 터미널이 필요합니다 (ssh 로 실행하면 ssh -t 를 쓰십시오): %v\n", err)
		return exitError
	}
	defer tty.Close()
	if _, err := tui.Run(tty, m, nil, os.Getenv("NO_COLOR") == ""); err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		return exitError
	}
	return 0
}
