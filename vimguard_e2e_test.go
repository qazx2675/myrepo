package main

// vimguard_e2e_test.go — vim 출력을 파이프·파일로 보내는 줄을 막고, 터미널이 계속 쓰이는지 확인한다.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeVim 은 진짜 vim 대신 글자만 찍는다 (막지 못해도 시험이 멈추지 않게).
func fakeVim(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "vim"), []byte("#!/bin/sh\necho FAKE-VIM-RAN\n"), 0755)
	return "PATH=" + dir + ":" + os.Getenv("PATH")
}

func TestE2EVimGuard(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "data.txt")
	os.WriteFile(f, []byte("needle-found\n"), 0644)
	p := startGosh(t, 24, 160, fakeVim(t))
	ask := func() int {
		t.Helper()
		m := p.mark()
		p.send("vim " + f + " | grep needle\r")
		if !p.waitFor2(m, "'grep needle "+f+"' 로 할까요? [y/N]", 3*time.Second) {
			t.Fatalf("묻지 않음: %s", p.since(m))
		}
		p.pump(300 * time.Millisecond)
		if s := p.since(m); strings.Contains(s, "FAKE-VIM-RAN") || strings.Contains(s, "needle-found") {
			t.Fatalf("답하기 전에 실행됨: %s", s)
		}
		return m
	}
	// y 가 아니면 아무것도 실행하지 않고 입력 줄도 비어 있다
	for _, no := range []string{"\r", "n\r", "x\r", "yy\r", "\x1b", "\x03"} {
		m := ask()
		p.send(no)
		if !p.waitFor2(m, "[GUARD] 취소했습니다", 3*time.Second) {
			t.Fatalf("%q 가 취소되지 않음: %s", no, p.since(m))
		}
		p.pump(300 * time.Millisecond)
		if strings.Contains(p.since(m), "needle-found") {
			t.Fatalf("%q 에 실행됨: %s", no, p.since(m))
		}
		p.run("echo still-ok", "still-ok\r\n")
	}
	hist := func() string {
		b, err := os.ReadFile(filepath.Join(p.cmd.Dir, "hist"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// 기록에는 친 줄만 남고, 거절한 제안은 남지 않는다
	if h := hist(); !strings.Contains(h, "vim "+f+" | grep needle") || strings.Contains(h, "grep needle "+f) {
		t.Fatalf("거절 뒤 기록: %s", h)
	}
	ask()
	p.run("y", "needle-found\r\n")
	p.run("echo still-ok", "still-ok\r\n")
	if !strings.Contains(hist(), "grep needle "+f) {
		t.Fatalf("실행한 제안이 기록에 없음: %s", hist())
	}
	ask()
	p.run("ㅛ", "needle-found\r\n") // 한글 자판의 y
	// 제안이 없는 꼴은 예전처럼 친 줄이 입력에 남는다
	m := p.mark()
	p.send("vim " + f + " > " + filepath.Join(d, "out") + "\r")
	if !p.waitFor2(m, "[GUARD]", 3*time.Second) {
		t.Fatalf("리다이렉션이 막히지 않음: %s", p.since(m))
	}
	p.pump(200 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(d, "out")); err == nil {
		t.Fatal("막은 줄이 실행됨 (out 파일이 생김)")
	}
	m = p.mark()
	p.send("\r")
	if !p.waitFor2(m, "[GUARD]", 3*time.Second) {
		t.Fatalf("친 줄이 입력에 남지 않음: %s", p.since(m))
	}
	p.pump(200 * time.Millisecond)
	p.send("\x15")
	p.run("echo still-ok", "still-ok\r\n")
}

// 여러 줄 붙여넣기 중에 막히면 남은 줄은 버린다
func TestE2EVimGuardPaste(t *testing.T) {
	p := startGosh(t, 24, 120, fakeVim(t))
	m := p.mark()
	p.send("\x1b[200~echo safe-1\nvim f | grep x\necho after-2\necho tail-3\x1b[201~")
	if !p.waitFor2(m, "붙여넣었습니다", 2*time.Second) {
		t.Fatalf("붙여넣기 확인이 없음: %s", p.since(m))
	}
	p.send("y")
	if !p.waitFor2(m, "붙여넣은 나머지 2줄", 4*time.Second) {
		t.Fatalf("남은 줄을 버렸다는 안내가 없음: %s", p.since(m))
	}
	p.pump(500 * time.Millisecond)
	if strings.Contains(p.since(m), "\nafter-2\r\n") || strings.Contains(p.since(m), "FAKE-VIM-RAN") {
		t.Fatalf("막은 뒤 실행됨: %s", p.since(m))
	}
	if !p.waitFor2(m, "'grep x f' 로 할까요? [y/N]", 3*time.Second) {
		t.Fatalf("묻지 않음: %s", p.since(m))
	}
	p.send("\r") // 기본은 아니오
	out := p.run("echo still-ok", "still-ok\r\n")
	if strings.Contains(out, "tail-3") {
		t.Fatalf("붙여넣기 마지막 조각이 남음: %s", out)
	}
}

func TestE2EVimGuardOff(t *testing.T) {
	p := startGosh(t, 24, 100, fakeVim(t), "GOSH_GUARD=off")
	p.run("vim f | cat", "FAKE-VIM-RAN\r\n")
}
