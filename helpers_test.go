package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func confFrom(t *testing.T, text string) *Conf {
	t.Helper()
	t.Setenv("HOME", "/home/u")
	c, err := LoadConf(writeTemp(t, "dir.conf", text))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func recFrom(t *testing.T, text string, c *Conf) *Rec {
	t.Helper()
	return LoadRec(writeTemp(t, "recommend.conf", text), c)
}

// ---- TUI test helpers (shared by tui_test.go (linux), mouse_test.go and screen_test.go) ----

const tuiConf = `[HPC]
/appl/tools/OS_config_check | os 체크 스크립트
/appl/tools/pm_monitor | OS 설치 모니터링
  두 번째 설명 줄
[툴사용법/공통]
gossh | gossh -w a "uptime"
메모 | 추천 없는 일반 항목
[한글/도구]
/appl/한글경로/설치도구 | 한글 이름 경로
`

const tuiRec = `[gossh]
Q 여러 서버에 같은 명령을 실행하려면?
A gossh -w a "uptime"
D -w 는 호스트 파일
Q 파일을 복사하려면?
A gossh -w a -c /tmp/x /tmp/
A echo done
[pm_monitor]
Q 설치 모니터링 시작?
A install_mn -r
[설치도구]
Q 한글 툴 작업?
A run-it
[foo]
Q unlinked task
A echo foo
`

func newTestApp(t *testing.T, conf, rec string) *App {
	t.Helper()
	c := confFrom(t, conf)
	var r *Rec
	if rec != "" {
		r = recFrom(t, rec, c)
	} else {
		r = LoadRec(filepath.Join(t.TempDir(), "none.conf"), c)
	}
	return &App{Conf: c, Rec: r, CdFile: filepath.Join(t.TempDir(), "mn_cd"), Out: &bytes.Buffer{}}
}

func testTUI(t *testing.T, w, h int) *tui {
	t.Helper()
	u := newTUI(newTestApp(t, tuiConf, tuiRec), w, h)
	u.frame()
	return u
}

// send applies events like the loop does (one frame after each) and returns true when the TUI stopped.
func send(u *tui, evs ...Event) bool {
	for _, ev := range evs {
		if u.apply(ev) {
			return true
		}
		u.frame()
	}
	return false
}

func key(k evKind) Event { return Event{Kind: k} }
func ru(r rune) Event    { return Event{Kind: evRune, R: r} }

// TestMain runs the tests without the built-in catalogue, so each test sees only
// the recommend.conf text it writes. Tests of the catalogue call useBuiltin.
func TestMain(m *testing.M) {
	builtinRec = ""
	os.Exit(m.Run())
}

// useBuiltin turns the built-in catalogue on for one test.
func useBuiltin(t *testing.T) {
	t.Helper()
	builtinRec = defaultRec
	t.Cleanup(func() { builtinRec = "" })
}
