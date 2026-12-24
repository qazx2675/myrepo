package shell

import "testing"

func TestLineTrack(t *testing.T) {
	for _, c := range []struct {
		name, typed, out string
		real, end        bool
		col              int
	}{
		{"안내만", "", "Last login: x\r\r\n\r\n", false, false, 0},
		{"프롬프트", "", "Last login: x\r\n\x1b[1msvr1:~\x1b[0m# ", true, true, 0},
		{"제목줄만", "", "\x1b]0;title\x07\x1b[?2004h", false, false, 0},
		{"미리 친 글자의 에코", "ls\r", "ls\r\n", false, false, 0},
		{"에코가 남음", "ls\x03", "ls^C", false, false, 4},
		{"지운 글자", "ab\x7f", "ab\b \b", false, false, 1},
		{"줄 중간", "", "Last log", true, false, 0},
	} {
		var l lineTrack
		l.typed([]byte(c.typed))
		l.feed([]byte(c.out))
		if l.real != c.real || l.promptEnd() != c.end || l.col != c.col {
			t.Errorf("%s: real=%v end=%v col=%d", c.name, l.real, l.promptEnd(), l.col)
		}
	}
	// 미리 친 명령이 프롬프트에 붙어 바로 실행된 경우도 셸이 뜬 것이다
	var l lineTrack
	l.typed([]byte("x\r"))
	l.feed([]byte("x\r\nsvr1# tail -f log\r\nline\r\n"))
	if !l.ran {
		t.Error("미리 친 명령의 실행을 놓침")
	}
}

func TestShellSpoke(t *testing.T) {
	cmd := "source $GOSH_INIT"
	if shellSpoke([]byte(cmd+"\r\nloading\r\n"), cmd) || !shellSpoke([]byte(cmd+"\r\nEnter name: "), cmd) {
		t.Error("시작 출력 판단이 다름")
	}
}
