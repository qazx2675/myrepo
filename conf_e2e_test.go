package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// GOSH_GHOST=off 면 hl 로 지정한 도구 안내도 그리지 않는다.
func TestE2EConfHintOff(t *testing.T) {
	p := startGosh(t, 24, 80, "GOSH_GHOST=off")
	if err := os.WriteFile(filepath.Join(p.cmd.Dir, "config_check.sh"), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	p.run("hl config_check.sh", "config_check.sh")
	m := p.mark()
	p.send("bash config_check.sh")
	p.pump(300 * time.Millisecond)
	if got := p.since(m); strings.Contains(got, "옵션 없이") || strings.Contains(got, "-auto-check") {
		t.Errorf("GOSH_GHOST=off 인데 안내가 보임: %q", got)
	}
	p.send("\x03")
	p.run("hl -c", "")
}

// TestE2EConfHint: hl 로 지정한 사내 도구만 안내하고, 치는 동안에는 실행하지 않으며 입력에 넣지 않는다.
// 도구는 전부 가짜 파일이다 (실행되면 ran 파일을 남긴다).
func TestE2EConfHint(t *testing.T) {
	for _, rows := range []int{24, 8} {
		p := startGosh(t, rows, 80)
		dir := p.cmd.Dir
		ran := filepath.Join(dir, "ran")
		body := []byte("#!/bin/sh\necho ran >> " + ran + "\necho \"ARGS=[$*]\"\n")
		for _, n := range []string{"config_check.sh", "auth_info"} {
			if err := os.WriteFile(filepath.Join(dir, n), body, 0755); err != nil {
				t.Fatal(err)
			}
		}
		sc := newScreen(rows, 80)
		fed := 0
		view := func() string {
			p.pump(250 * time.Millisecond)
			sc.feed(p.out.Bytes()[fed:])
			fed = p.out.Len()
			return strings.ReplaceAll(strings.Join(sc.lines(), "\n"), "\x00", "")
		}
		none := func(when, v string) {
			t.Helper()
			for _, s := range []string{"무인 점검", "-auto-check", "계정 생성", "화면(TUI)"} {
				if strings.Contains(v, s) {
					t.Fatalf("rows=%d %s: 안내가 보이면 안 됨:\n%s", rows, when, v)
				}
			}
		}
		p.run(`seq -f "L%03g" 1 40`, "L040") // 프롬프트를 맨 아래로
		view()
		p.send("bash config_check.sh")
		none("hl 지정 전", view())
		p.send("\x15")
		p.run("hl config_check.sh auth_info", "config_check.sh")
		p.run("clear; seq -f \"M%03g\" 1 40", "M040")
		view()

		p.send("bash config_check.sh") // 띄어쓰기 없이
		v := view()
		for _, want := range []string{"bash config_check.sh [-auto-check]", "옵션 없이 실행하면"} {
			if !strings.Contains(v, want) {
				t.Fatalf("rows=%d: %q 없음:\n%s", rows, want, v)
			}
		}
		if rows == 24 && !strings.Contains(v, "-auto-check user 파일") {
			t.Fatalf("옵션 설명 없음:\n%s", v)
		}
		p.send("\x1b[C") // →
		p.send("\t")     // Tab
		view()
		if _, err := os.Stat(ran); err == nil {
			t.Fatalf("rows=%d: 치는 동안 도구가 실행됨", rows)
		}
		p.send("\x03")
		none("Ctrl+C 뒤", view())

		p.send("./auth_info")
		v = view()
		if !strings.Contains(v, "./auth_info ⏎ 화면(TUI)에서 진행") {
			t.Fatalf("rows=%d: 화면 도구 안내 없음:\n%s", rows, v)
		}
		p.send("\x15")
		none("줄 지운 뒤", view())
		if _, err := os.Stat(ran); err == nil {
			t.Fatalf("rows=%d: 안내 중 도구가 실행됨", rows)
		}

		// Enter: 친 그대로만 실행되고 회색 글자는 남지 않는다
		p.send("bash config_check.sh")
		view()
		m := p.mark()
		p.run("", "ARGS=[]")
		if strings.Contains(p.since(m), "ARGS=[[") {
			t.Fatalf("안내가 입력됨: %s", p.since(m))
		}
		none("Enter 뒤", view())

		// 붙여넣기: 안내는 보이되, 지우면 남지 않는다
		p.send("\x1b[200~bash config_check.sh\x1b[201~")
		if v = view(); !strings.Contains(v, "옵션 없이 실행하면") {
			t.Fatalf("rows=%d 붙여넣기 뒤 안내 없음:\n%s", rows, v)
		}
		p.send("\x03")
		none("붙여넣고 Ctrl+C 뒤", view())

		// 창 크기 변경: 안내는 한 벌만 남고, 지우면 남지 않는다
		p.send("bash config_check.sh")
		view()
		for _, sz := range [][2]int{{rows, 60}, {rows + 6, 100}, {rows, 80}} {
			sc.resize(sz[0], sz[1])
			unix.IoctlSetWinsize(int(p.m.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(sz[0]), Col: uint16(sz[1])})
			p.cmd.Process.Signal(syscall.SIGWINCH)
			v = view()
		}
		p.pump(400 * time.Millisecond)
		v = view()
		if n := strings.Count(v, "옵션 없이 실행하면"); n != 1 {
			t.Fatalf("rows=%d 크기 변경 뒤 안내 %d벌:\n%s", rows, n, v)
		}
		p.send("\x15")
		none("크기 변경 뒤 줄 지움", view())

		p.run("hl -d config_check.sh", "config_check.sh")
		p.run("clear", "")
		view()
		p.send("bash config_check.sh")
		none("hl 해제 뒤", view())
		p.send("\x15")
		p.run("echo done-ok", "done-ok")
		p.run("hl -c", "")
	}
}
