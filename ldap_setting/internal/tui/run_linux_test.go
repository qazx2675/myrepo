package tui

import (
	"os"
	"testing"

	"ldap-automation/internal/config"
)

type panicBackend struct{}

func (panicBackend) Save(config.Draft) error         { panic("시험") }
func (panicBackend) Once(config.Draft) error         { panic("시험") }
func (panicBackend) Reload() (*config.Config, error) { panic("시험") }

// TestPanicHelper 는 test_tui.py 가 실제 터미널에서 실행합니다(패닉이 나도 터미널을 되돌리는지 확인).
// go test 로 실행하면 아무것도 하지 않습니다.
func TestPanicHelper(t *testing.T) {
	if os.Getenv("TUI_PANIC_HELPER") != "1" {
		return
	}
	tty, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(t, confText(), "")
	m.step, m.dlg = stepReview, dlgOnce
	_, _ = Run(tty, m, panicBackend{}, true)
}
