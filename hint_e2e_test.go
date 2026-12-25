package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestE2EToolHint: 도구 이름을 다 치면 회색 안내가 나오고, → 로도 입력되지 않으며, Enter 뒤에 남지 않는다.
func TestE2EToolHint(t *testing.T) {
	d := t.TempDir()
	// 인자를 그대로 찍는 가짜 ipinfo (PATH 맨 앞)
	if err := os.WriteFile(filepath.Join(d, "ipinfo"), []byte("#!/bin/sh\necho \"ARGS=[$*]\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, rows := range []int{24, 8} {
		p := startGosh(t, rows, 80, "PATH="+d+":"+os.Getenv("PATH"))
		sc := newScreen(rows, 80)
		fed := 0
		view := func() string {
			p.pump(250 * time.Millisecond)
			sc.feed(p.out.Bytes()[fed:])
			fed = p.out.Len()
			return strings.ReplaceAll(strings.Join(sc.lines(), "\n"), "\x00", "") // 넓은 글자의 둘째 칸
		}
		// 프롬프트를 화면 맨 아래로
		p.run(`seq -f "L%03g" 1 40`, "L040")
		view()

		p.send("ipinfo") // 띄어쓰기 없이
		v := view()
		for _, want := range []string{"ipinfo [호스트... 또는 -w 호스트파일]", "파일의 호스트 전부 조회"} {
			if !strings.Contains(v, want) {
				t.Fatalf("rows=%d: 안내 %q 없음:\n%s", rows, want, v)
			}
		}
		m := p.mark()
		p.send("\x1b[C") // → : 제안 기록이 없으면 아무것도 넣지 않는다
		p.run("", "ARGS=[]")
		if strings.Contains(p.since(m), "ARGS=[[") {
			t.Fatalf("안내가 입력됨: %s", p.since(m))
		}
		v = view()
		if strings.Contains(v, "호스트 전부") || strings.Contains(v, "또는 -w") {
			t.Fatalf("rows=%d: Enter 뒤 안내가 남음:\n%s", rows, v)
		}

		p.run("ipinfo -w hosts.txt", "ARGS=[-w hosts.txt]")
		view()
		p.send("ipinfo")
		v = view()
		for _, want := range []string{"ipinfo -w hosts.txt   → 완성", "파일의 호스트 전부 조회"} {
			if !strings.Contains(v, want) {
				t.Fatalf("rows=%d: 제안 화면에 %q 없음:\n%s", rows, want, v)
			}
		}
		p.send("\x1b[C")
		out := p.run("", "ARGS=[")
		if !strings.Contains(out, "ARGS=[-w hosts.txt]") {
			t.Fatalf("제안만 들어가야 함: %s", out)
		}
		v = view()
		if strings.Contains(v, "호스트 전부") || strings.Contains(v, "→ 완성") {
			t.Fatalf("rows=%d: 제안 실행 뒤 안내가 남음:\n%s", rows, v)
		}

		// Ctrl+C, Tab 목록, 여러 줄 붙여넣기, 크기 변경 뒤에도 남지 않는다
		p.send("gossh")
		view()
		p.send("\x03")
		if v = view(); strings.Contains(v, "경유") || strings.Contains(v, "대상 목록") {
			t.Fatalf("rows=%d: Ctrl+C 뒤 안내가 남음:\n%s", rows, v)
		}
		p.send("gossh")
		view()
		p.send("\x1b[200~ -b\necho x\n\x1b[201~")
		view()
		p.send("n")
		if v = view(); !strings.Contains(v, "취소했습니다") {
			t.Fatalf("붙여넣기 취소 안 됨:\n%s", v)
		}
		p.send("\x15") // 줄 지우기
		if v = view(); strings.Contains(v, "경유") || strings.Contains(v, "대상 목록") {
			t.Fatalf("rows=%d: 붙여넣기 뒤 안내가 남음:\n%s", rows, v)
		}
		p.send("unzi")
		view()
		sc.resize(rows, 60)
		unix.IoctlSetWinsize(int(p.m.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: 60})
		p.pump(500 * time.Millisecond)
		p.send("\x15")
		if v = view(); strings.Contains(v, "목록만 보기") {
			t.Fatalf("rows=%d: 크기 변경 뒤 안내가 남음:\n%s", rows, v)
		}
		// Tab 후보 목록: 예전 안내는 지워지고 새 프롬프트 아래에 한 번만
		for _, n := range []string{"hz-a.tgz", "hz-b.tgz"} {
			os.WriteFile(filepath.Join(p.cmd.Dir, n), nil, 0644)
		}
		p.send("unzi hz-")
		view()
		p.send("\t")
		p.send("\t")
		v = view()
		if !strings.Contains(v, "hz-a.tgz") || !strings.Contains(v, "hz-b.tgz") || strings.Count(v, "목록만 보기") != 1 {
			t.Fatalf("rows=%d: Tab 목록 뒤 화면이 다름:\n%s", rows, v)
		}
		p.send("\x15")
		// 커서가 끝이 아니면 안내가 없고, 돌아오면 다시 보인다
		p.send("ipinfo")
		view()
		p.send("\x1b[D")
		if v = view(); strings.Contains(v, "호스트 전부") || strings.Contains(v, "또는 -w") {
			t.Fatalf("rows=%d: 커서가 중간인데 안내가 보임:\n%s", rows, v)
		}
		p.send("\x1b[C")
		if v = view(); !strings.Contains(v, "호스트 전부") {
			t.Fatalf("rows=%d: 커서가 끝으로 왔는데 안내가 없음:\n%s", rows, v)
		}
		p.send("\x15")
		p.run("echo done-ok", "done-ok")
	}
}

// GOSH_GHOST=off 면 도구 안내도 한 번도 그리지 않는다
func TestE2EToolHintOff(t *testing.T) {
	p := startGosh(t, 24, 80, "GOSH_GHOST=off")
	m := p.mark()
	p.send("ipinfo")
	p.pump(300 * time.Millisecond)
	if got := p.since(m); strings.Contains(got, "호스트파일") {
		t.Errorf("GOSH_GHOST=off 인데 안내가 보임: %q", got)
	}
	p.send("\x03")
}
