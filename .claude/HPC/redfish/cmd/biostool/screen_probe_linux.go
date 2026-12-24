//go:build linux

package main

// screen_probe_linux.go — 이 터미널에서 한글이 나오는지 실행할 때 직접 재어 화면 방식을 정합니다 (screen -probe).
//
// 재는 법: 한글 두 글자(UTF-8 로 6바이트)를 숨김 속성으로 쓰고 커서가 움직인 칸 수를 물어본 뒤(ESC[6n) 바로 지운다.
//
//	4칸 → UTF-8 터미널. 3칸 → 두 바이트 터미널.
//	6칸 → 바이트마다 한 칸. 줄 끝에 두 바이트를 써 보아 함께 넘어가면 두 바이트 터미널(EUC-KR), 나뉘면 한 바이트 터미널(Latin-1).
//	      한 바이트 터미널은 UTF-8 로 바꾸는 신호(ESC%G)를 보내고 다시 재어, 바뀌면 쓰는 동안만 UTF-8 로 쓰고(koterm.Switch) 아니면 로마자.
//
// 글꼴이 없는지는 두 곳에서만 알 수 있다: 같은 화면의 xterm(서로 다른 한글 두 글자의 그림을 비교),
// 이 서버에서 뜬 VTE·Konsole 창(한글 글꼴이 하나도 없음). ssh 너머의 터미널은 알 수 없으므로 UTF-8 로 본다.
//
// 답이 없으면 1초 뒤 그만두고 셸의 자동 판단(로케일)에 맡긴다. 같은 창에서는 다시 재지 않는다.

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"biostool/internal/koterm"
	"biostool/internal/xwin"
)

const (
	probeText = "걱걱" // EA B1 B1 두 번: 어느 두 바이트로 끊어도 EUC-KR 글자이고, 제어 문자로 읽힐 바이트(80~9F)가 없다
	probeWait = time.Second
	vtUTF8On  = "\x1b%G"
	vtUTF8Off = "\x1b%@"
	vtWipe    = "\r\x1b[K" // 위 신호를 모르는 터미널에 남는 글자(G, @)를 지운다
)

type termProbe struct {
	fd    int
	w     io.Writer
	extra []byte // 재는 동안 사용자가 친 글자
	wait  time.Duration
}

// pos 는 커서 위치를 묻는 ESC[6n 의 답 n개를 읽습니다.
func (p *termProbe) pos(send string, n int) ([][2]int, bool) {
	if _, err := io.WriteString(p.w, send); err != nil {
		return nil, false
	}
	var got [][2]int
	var buf []byte
	end := time.Now().Add(p.wait)
	for len(got) < n {
		left := time.Until(end)
		if left <= 0 {
			p.extra = append(p.extra, buf...)
			return got, false
		}
		var set syscall.FdSet
		set.Bits[p.fd/64] |= 1 << (uint(p.fd) % 64)
		tv := syscall.NsecToTimeval(int64(left))
		if k, err := syscall.Select(p.fd+1, &set, nil, nil, &tv); err == syscall.EINTR {
			continue
		} else if err != nil || k == 0 {
			p.extra = append(p.extra, buf...)
			return got, false
		}
		b := make([]byte, 256)
		k, err := syscall.Read(p.fd, b)
		if k <= 0 {
			if err == syscall.EINTR || err == syscall.EAGAIN {
				continue
			}
			return got, false
		}
		buf = append(buf, b[:k]...)
		for {
			i, j, rc := findCPR(buf)
			if i < 0 {
				break
			}
			got = append(got, rc)
			p.extra = append(p.extra, buf[:i]...)
			buf = buf[j:]
		}
	}
	p.extra = append(p.extra, buf...)
	return got, true
}

// findCPR 은 b 안의 첫 ESC[행;열R 자리입니다. 없으면 i < 0.
func findCPR(b []byte) (i, j int, rc [2]int) {
	for i = bytes.Index(b, []byte("\x1b[")); i >= 0 && i < len(b); {
		var r, c int
		j = i + 2
		num := func() (v, n int) {
			for ; j < len(b) && b[j] >= '0' && b[j] <= '9' && n < 5; j, n = j+1, n+1 {
				v = v*10 + int(b[j]-'0')
			}
			return
		}
		r, n1 := num()
		if n1 > 0 && j < len(b) && b[j] == ';' {
			j++
			var n2 int
			if c, n2 = num(); n2 > 0 && j < len(b) && b[j] == 'R' {
				return i, j + 1, [2]int{r, c}
			}
		}
		k := bytes.Index(b[i+2:], []byte("\x1b["))
		if k < 0 {
			break
		}
		i += 2 + k
	}
	return -1, 0, rc
}

// moved 는 한글 두 글자에 커서가 움직인 칸 수입니다. 자국은 남기지 않습니다.
func (p *termProbe) moved(cols int) (int, bool) {
	r, ok := p.pos("\x1b7\x1b[6n\x1b[8m"+probeText+"\x1b[0m\x1b[6n\x1b8\x1b[K", 2)
	if !ok || r[0][0] != r[1][0] || r[0][1] != 1 {
		return 0, ok // 줄 처음이 아니거나 줄이 넘어갔으면 셀 수 없음
	}
	return r[1][1] - r[0][1], true
}

// doubleByte 는 두 바이트가 한 글자인 터미널인지 봅니다: 줄의 마지막 칸에 두 바이트를 쓰면
// 두 칸짜리 한 글자는 통째로 다음 줄 1~2칸에(커서 3칸), 한 칸짜리 두 글자는 마지막 칸과 다음 줄 1칸에(커서 2칸) 놓인다.
func (p *termProbe) doubleByte(cols int) (yes, ok bool) {
	r, ok := p.pos(fmt.Sprintf("\x1b[%dG\x1b[8m\xb1\xb1\x1b[0m\x1b[6n\r\x1b[K\x1b[A\x1b[K", cols), 1)
	return ok && r[0][1] == 3, ok && (r[0][1] == 3 || r[0][1] == 2)
}

// mode 는 재어 본 화면 방식입니다. 알 수 없으면 "", 답이 없으면 answered 가 false.
func (p *termProbe) mode(cols int, glyph func() bool) (m string, answered bool) {
	n, ok := p.moved(cols)
	if !ok {
		return "", false
	}
	switch n {
	case 4:
		if !glyph() {
			return koterm.ASCII, true
		}
		return koterm.UTF8, true
	case 3: // 여섯 바이트가 세 글자
		return koterm.EUCKR, true
	case 6:
		db, ok := p.doubleByte(cols)
		if !ok {
			return "", true
		}
		if db {
			return koterm.EUCKR, true
		}
		io.WriteString(p.w, vtUTF8On+vtWipe)
		n, ok = p.moved(cols)
		good := ok && n == 4 && glyph()
		io.WriteString(p.w, vtUTF8Off+vtWipe)
		if good {
			return koterm.Switch, true
		}
		return koterm.ASCII, true
	}
	return "", true
}

// probeScreen 은 표준입력의 터미널을 재어 방식을 돌려줍니다. 알 수 없으면 "".
func probeScreen() string {
	fd, term := int(os.Stdin.Fd()), os.Getenv("TERM")
	if term == "" || term == "dumb" || term == "linux" || !ttyIsTerminal(fd) || !ttyForeground(fd) {
		return ""
	}
	tmux := os.Getenv("TMUX") != ""
	if tmux && strings.TrimSpace(quickRun("tmux", "display-message", "-p", "#{client_utf8}")) == "0" {
		return koterm.ASCII // 바깥 터미널이 UTF-8 이 아니면 tmux 가 한글을 밑줄로 바꾼다
	}
	seen := newProbeSeen()
	if seen.get("answer") == "no" {
		return ""
	}
	out, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return ""
	}
	defer out.Close()
	cols, _ := tuiTermSize(fd)
	if cols < 12 {
		return ""
	}
	var old syscall.Termios
	if ioctl(uintptr(fd), syscall.TCGETS, unsafe.Pointer(&old)) != nil {
		return ""
	}
	raw := old
	raw.Lflag &^= syscall.ICANON | syscall.ECHO | syscall.ECHONL
	raw.Cc[syscall.VMIN], raw.Cc[syscall.VTIME] = 1, 0
	restore := func() { ioctl(uintptr(fd), syscall.TCSETS, unsafe.Pointer(&old)) }
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGTSTP)
	go func() {
		s := <-sigs
		io.WriteString(out, "\x1b[0m\r\x1b[K")
		restore()
		signal.Reset(s)
		syscall.Kill(os.Getpid(), s.(syscall.Signal))
	}()
	if ioctl(uintptr(fd), syscall.TCSETS, unsafe.Pointer(&raw)) != nil {
		return ""
	}
	var ahead int32
	if ioctl(uintptr(fd), syscall.TIOCINQ, unsafe.Pointer(&ahead)) == nil && ahead > 0 { // 미리 친 글자가 있으면 재지 않는다
		restore()
		return seen.get("mode")
	}
	p := &termProbe{fd: fd, w: out, wait: probeWait}
	local := !tmux && os.Getenv("STY") == ""
	m, answered := p.mode(cols, func() bool {
		if !local {
			return true
		}
		return glyphOK(p, seen)
	})
	restore()
	signal.Stop(sigs)
	for _, c := range p.extra { // 재는 사이에 친 글자는 터미널에 되돌려 준다
		c := c
		if ioctl(uintptr(fd), syscall.TIOCSTI, unsafe.Pointer(&c)) != nil {
			break
		}
	}
	if !answered {
		seen.set("answer", "no")
		return ""
	}
	if m != seen.get("mode") {
		seen.set("mode", m)
	}
	return m
}

func quickRun(name string, args ...string) string {
	c := exec.Command(name, args...)
	t := time.AfterFunc(700*time.Millisecond, func() {
		if c.Process != nil {
			c.Process.Kill()
		}
	})
	defer t.Stop()
	b, _ := c.Output()
	return string(b)
}

// glyphOK 는 이 터미널에 한글 글꼴이 있는지 봅니다. 알 수 없으면 있다고 봅니다.
func glyphOK(p *termProbe, seen *probeSeen) bool {
	if os.Getenv("DISPLAY") == "" {
		return true
	}
	switch localTerminal() {
	case "xterm":
		if v := seen.get("font"); v != "" {
			return v == "yes"
		}
		ok, sure := xtermGlyph(p)
		if sure {
			seen.set("font", map[bool]string{true: "yes", false: "no"}[ok])
		}
		return ok || !sure
	case "vte": // 글꼴을 fontconfig 로만 찾는다
		if _, err := exec.LookPath("fc-list"); err != nil {
			return true
		}
		c := exec.Command("fc-list", ":lang=ko", "family")
		b, err := c.Output()
		return err != nil || len(bytes.TrimSpace(b)) > 0
	}
	return true
}

// localTerminal 은 이 프로그램을 띄운 부모들 가운데 이 서버에서 도는 터미널 창입니다 (ssh 로 들어왔으면 "").
func localTerminal() string {
	for pid, i := os.Getppid(), 0; pid > 1 && i < 30; i++ {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil {
			return ""
		}
		s := string(b)
		l, r := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		if l < 0 || r < l {
			return ""
		}
		switch n := s[l+1 : r]; {
		case strings.HasPrefix(n, "sshd"):
			return ""
		case n == "xterm":
			return "xterm"
		case strings.HasPrefix(n, "gnome-terminal"), strings.HasPrefix(n, "mate-terminal"), strings.HasPrefix(n, "xfce4-terminal"), n == "konsole", n == "lxterminal", n == "tilix":
			return "vte"
		}
		f := strings.Fields(s[r+1:])
		if len(f) < 2 {
			return ""
		}
		pid, _ = strconv.Atoi(f[1])
	}
	return ""
}

// xtermGlyph 는 서로 다른 한글을 같은 자리에 차례로 쓰고 창의 그림을 비교합니다. 그림이 같으면(빈 네모 등) 글꼴이 없는 것입니다.
// sure 가 false 면 창을 읽을 수 없어 모르는 것입니다.
func xtermGlyph(p *termProbe) (ok, sure bool) {
	id, err := strconv.ParseUint(os.Getenv("WINDOWID"), 10, 32)
	if err != nil {
		return false, false
	}
	x, err := xwin.Dial(os.Getenv("DISPLAY"))
	if err != nil {
		return false, false
	}
	defer x.Close()
	draw := func(s string) bool {
		_, ok := p.pos("\r"+s+"\x1b[6n", 1)
		return ok
	}
	io.WriteString(p.w, "\x1b7\x1b[?25l")
	defer io.WriteString(p.w, "\x1b8\x1b[K\x1b[?25h")
	// changed 는 그림이 prev 와 달라질 때까지 잠깐 기다립니다.
	changed := func(prev []byte, wait time.Duration) ([]byte, bool, bool) {
		for end := time.Now().Add(wait); ; time.Sleep(8 * time.Millisecond) {
			img, err := x.Image(uint32(id))
			if err != nil {
				return nil, false, false
			}
			if !bytes.Equal(img, prev) {
				return img, true, true
			}
			if time.Now().After(end) {
				return img, false, true
			}
		}
	}
	if !draw("MMMMMMMM") {
		return false, false
	}
	time.Sleep(15 * time.Millisecond)
	m, err := x.Image(uint32(id))
	if err != nil {
		return false, false
	}
	// 영문 두 줄이 서로 달라야 창을 제대로 읽고 있는 것이다 (가려졌거나 최소화된 창이면 모름)
	if !draw("iiiiiiii") {
		return false, false
	}
	a, diff, good := changed(m, 200*time.Millisecond)
	if !good || !diff {
		return false, false
	}
	if !draw("각각각각") {
		return false, false
	}
	b, diff, good := changed(a, 200*time.Millisecond)
	if !good || !diff {
		return false, false
	}
	time.Sleep(15 * time.Millisecond)
	if b, err = x.Image(uint32(id)); err != nil || !draw("흙흙흙흙") {
		return false, false
	}
	_, diff, good = changed(b, 120*time.Millisecond)
	return diff, good
}

// probeSeen 은 이 창(로그인 세션)에서 이미 잰 것을 적어 둡니다: 답이 없는 터미널을 실행할 때마다 1초씩 기다리거나, 글꼴 확인을 되풀이하지 않게.
type probeSeen struct{ file, key string }

func newProbeSeen() *probeSeen {
	f := screenFile()
	sid, _, e := syscall.Syscall(syscall.SYS_GETSID, 0, 0, 0)
	if f == "" || e != 0 {
		return &probeSeen{}
	}
	start := "0"
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", sid)); err == nil {
		if f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:])); len(f) > 19 {
			start = f[19]
		}
	}
	h, _ := os.Hostname()
	return &probeSeen{file: filepath.Join(filepath.Dir(f), "seen"), key: fmt.Sprintf("%s:%d:%s:%s", h, sid, start, os.Getenv("TERM"))}
}

func (s *probeSeen) lines() []string {
	if s.file == "" {
		return nil
	}
	b, _ := os.ReadFile(s.file)
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func (s *probeSeen) get(k string) (v string) {
	for _, l := range s.lines() {
		if strings.HasPrefix(l, s.key+" "+k+"=") {
			v = l[len(s.key)+len(k)+2:]
		}
	}
	return v
}

func (s *probeSeen) set(k, v string) {
	if s.file == "" {
		return
	}
	keep := []string{}
	for _, l := range s.lines() {
		if l != "" && !strings.HasPrefix(l, s.key+" "+k+"=") {
			keep = append(keep, l)
		}
	}
	keep = append(keep, s.key+" "+k+"="+v)
	if len(keep) > 40 {
		keep = keep[len(keep)-40:]
	}
	if os.MkdirAll(filepath.Dir(s.file), 0o700) == nil {
		writeFileAtomic(s.file, []byte(strings.Join(keep, "\n")+"\n"), 0o600)
	}
}
