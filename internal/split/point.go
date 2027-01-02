package split

import (
	"os"
	"strconv"
	"strings"
	"time"

	"gosh/internal/sess"
	"gosh/internal/shell"
	"gosh/internal/xclip"
)

// 왼쪽 목록의 "다른 창" 을 누르면 그 창이 어디 있는지 보여 준다. 부탁을 주고받는 법은 internal/sess/find.go,
// 그 창에 하는 표시는 internal/shell/here.go 에 있다.

// point 는 다른 창 v 에 표시를 부탁하고 결과를 안내 줄에 적는다. 기다리는 일은 뒤에서 한다.
func (a *App) point(v *win) {
	a.ui = ""
	if a.seeking {
		return
	}
	a.seeking = true
	a.say("그 창을 찾고 있습니다", 3*time.Second)
	disp, auth := "", []string(nil)
	if a.clip != nil {
		disp, auth = a.clip.Display, a.clip.Auth
	}
	pid, last := v.pid, 0
	if time.Since(a.pointAt) < 10*time.Second && a.pointed != pid {
		last = a.pointed
	}
	a.pointed, a.pointAt = pid, time.Now()
	go func() {
		if last != 0 && sess.Mine(last) && sess.Ask(last, sess.FindEnd) { // 앞서 누른 창의 표시를 먼저 거둔다
			time.Sleep(50 * time.Millisecond)
		}
		m := seek(pid, disp, auth)
		a.do(func() {
			a.seeking = false
			a.say(m, 10*time.Second)
		})
	}()
}

// seek 은 그 창에 표시를 부탁하고 사람이 읽을 결과를 돌려준다.
func seek(pid int, disp string, auth []string) string {
	if !sess.Mine(pid) {
		return "그 창은 이미 닫혔습니다"
	}
	m, known := sess.Look(pid)
	if known && !(sess.Session{Caps: m.Caps}).HasCap(sess.CapFind) {
		return where(pid, disp, auth) + "그 창의 gosh " + m.Version + " 은 표시를 못 합니다. 그 창을 새로 열면 됩니다" + tty(pid)
	}
	if !sess.Ask(pid, sess.FindOn) {
		return where(pid, disp, auth) + "그 창이 답하지 않습니다. 예전 gosh 이거나 멈춰 있습니다" + tty(pid)
	}
	s, ok := find(pid, disp, auth, shell.HereTitles)
	if far(s, ok) && sess.Ask(pid, sess.FindLong) {
		return place(s, ok) + "10초 동안 그 창이 깜빡이고, 제목과 탭 이름이 " + shell.HereTitles[0] + " 으로 바뀝니다"
	}
	return place(s, ok) + "그 창이 깜빡이고, 제목과 탭 이름이 10초 동안 " + shell.HereTitles[0] + " 으로 바뀝니다"
}

// find 는 X 화면에서 그 창이 있는 자리를 알아낸다. Wayland 화면의 터미널은 X 에 보이지 않아 알 수 없다.
func find(pid int, disp string, auth []string, titles []string) (xclip.Spot, bool) {
	if disp == "" {
		return xclip.Spot{}, false
	}
	s, err := xclip.Where(disp, auth, titles, windowID(pid), parents(pid), parents(os.Getpid()))
	return s, err == nil
}

// where 는 표시를 못 하는 창의 자리를 글로 적는다.
func where(pid int, disp string, auth []string) string {
	return place(find(pid, disp, auth, nil))
}

// far 는 그 창이 지금 보이지 않거나 어디 있는지 모르는지이다. 찾아갈 때까지 깜빡이고 있어야 한다.
func far(s xclip.Spot, ok bool) bool {
	return !ok || s.Same || s.Hidden || s.Min || s.Desk < 0 || s.Desk != s.Now
}

// place 는 X 에서 알아낸 자리를 글로 적는다.
func place(s xclip.Spot, ok bool) string {
	t := ""
	switch {
	case !ok:
		return ""
	case s.Same:
		return "이 창의 다른 탭입니다. "
	case s.Desk >= 0 && s.Now >= 0 && s.Desk != s.Now:
		t = "작업 공간 " + itoa(s.Desk+1) + "번에 있습니다(지금 " + itoa(s.Now+1) + "번). "
	}
	if s.Hidden {
		t += "그 창의 다른 탭에 가려져 있습니다. "
	}
	return t
}

// windowID 는 그 프로세스를 띄운 터미널이 알려 준 X 창 번호다 (알려 주지 않는 터미널도 많다).
func windowID(pid int) uint32 {
	b, _ := os.ReadFile("/proc/" + itoa(pid) + "/environ")
	for _, v := range strings.Split(string(b), "\x00") {
		if strings.HasPrefix(v, "WINDOWID=") {
			n, _ := strconv.ParseUint(v[len("WINDOWID="):], 10, 32)
			return uint32(n)
		}
	}
	return 0
}

// tty 는 안내에 덧붙일 터미널 이름이다.
func tty(pid int) string {
	t, err := os.Readlink("/proc/" + itoa(pid) + "/fd/0")
	if err != nil || !strings.HasPrefix(t, "/dev/pts/") {
		return ""
	}
	return " (" + strings.TrimPrefix(t, "/dev/") + ")"
}

// ---------------- 이 창이 찾는 창일 때 ----------------

// asked 는 다른 창이 이 창을 찾으면 표시를 시작한다.
func (a *App) asked() {
	req, ok := sess.Asked()
	switch {
	case ok && req == sess.FindOn:
		a.here.Start()
		a.say(shell.HereMsg, 10*time.Second)
	case ok && req == sess.FindLong:
		a.here.Long()
	case ok:
		a.hereEnd()
	}
}

// hereTick 은 표시를 한 걸음 나아가게 한다. 화면을 내보내는 중이면 끝난 다음에 한다.
func (a *App) hereTick(now time.Time) {
	if a.here.On() && !a.writing {
		if b := a.here.Step(now, ""); b != "" {
			a.raw(b)
		}
	}
}

// hereEnd 는 이 창에서 무엇이든 하면 표시를 그만둔다.
func (a *App) hereEnd() {
	if a.here.On() {
		a.here.End()
		if a.msg == shell.HereMsg {
			a.msgAt = time.Now()
		}
	}
}

// parents 는 pid 를 띄운 프로세스들이다 (셸과 터미널 프로그램까지).
func parents(pid int) map[int]bool {
	m := map[int]bool{}
	for i := 0; pid > 1 && i < 40; i++ {
		b, err := os.ReadFile("/proc/" + itoa(pid) + "/stat")
		if err != nil {
			break
		}
		f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))
		if len(f) < 2 {
			break
		}
		if pid, _ = strconv.Atoi(f[1]); pid > 1 {
			m[pid] = true
		}
	}
	return m
}
