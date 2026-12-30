// gosh -doctor: 세션·자원·설치 점검 대시보드. 여기서는 읽기만 하고, 교체(U)·강제 종료(F)는 doctor_act.go 에 있다.
package main

import (
	"gosh/internal/rundir"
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
	"unicode/utf8"

	"gosh/internal/home"
	"gosh/internal/sess"
	"gosh/internal/term"
	"gosh/internal/width"
)

const (
	docYellow  = "\x1b[33m"
	docBold    = "\x1b[1m"
	docDim     = "\x1b[2m"
	docUnknown = "1.19.0 이하" // 표지를 남기지 않는 예전 세션
)

// docLine 은 화면 한 줄이다. 색은 줄 전체에만 넣어 폭 계산이 어긋나지 않게 한다.
type docLine struct{ s, color string }

type doctor struct {
	home, shell string
	shellVer    *string // 하위 셸 버전 (한 번만 묻는다)

	snap   sess.Snapshot
	bundle sess.Bundle
	at     time.Time

	act  docRun         // U·F 화면의 진행 상태
	last []sess.Session // 화면을 닫은 뒤 마지막으로 종료할 자기 세션
}

// doctorOpts: GOSH_DOCTOR_PIDS 는 시험용 — 그 PID 의 세션만 본다.
func (d *doctor) opts(sample time.Duration) sess.Opts {
	self, _ := os.Executable()
	o := sess.Opts{ProcRoot: "/proc", DevRoot: "/dev", TmpDirs: []string{os.TempDir(), "/tmp"},
		Home: d.home, Version: Version, SelfExe: self, Self: os.Getpid(), Viewer: os.Getuid(), Sample: sample}
	if p := rundir.Path(d.home); p != "" {
		o.TmpDirs = append(o.TmpDirs, p)
	}
	if v := os.Getenv("GOSH_DOCTOR_PIDS"); v != "" {
		o.Only, o.TmpDirs = map[int]bool{}, []string{os.TempDir()}
		for _, f := range strings.Split(v, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
				o.Only[n] = true
			}
		}
	}
	return o
}

func (d *doctor) refresh(sample time.Duration) {
	d.snap = sess.Collect(d.opts(sample))
	d.bundle = sess.CheckBundle(d.home)
	d.at = time.Now()
}

func doctorMain(h, sh string, lineOnly bool) int {
	d := &doctor{home: h, shell: sh}
	if lineOnly {
		d.refresh(0)
		fmt.Println(d.summary())
		return 0
	}
	tty := isTTY(os.Stdout)
	if tty && isTTY(os.Stdin) {
		if code, ok := d.interactive(); ok {
			d.stopSelf()
			return code
		}
	}
	d.refresh(200 * time.Millisecond)
	paint := tty && os.Getenv("NO_COLOR") == ""
	for _, l := range d.dashboard(80) {
		if paint && l.color != "" {
			fmt.Println(l.color + l.s + "\x1b[0m")
		} else {
			fmt.Println(l.s)
		}
	}
	return 0
}

// ---------------- 그리기 ----------------

func docHost() string {
	h, _ := os.Hostname()
	if i := strings.IndexByte(h, '.'); i > 0 {
		h = h[:i]
	}
	return strings.Join(strings.Fields(sess.Clean(h)), "_")
}

// summary 는 -line 과 L 화면의 한 줄이다 (색 없음, 값에 공백 없음).
func (d *doctor) summary() string {
	s := d.snap
	host := docHost()
	if host == "" {
		host = "-"
	}
	return fmt.Sprintf("%s sessions=%d users=%d procs=%d mem_mb=%d old=%d stale_tmp=%d orphan=%d bundle=%s",
		host, len(s.Sessions), s.Users, s.Procs, (s.Mem+1<<19)>>20, s.Old, s.TmpFiles, len(s.Orphans),
		strings.Join(strings.Fields(d.bundle.Summary()), "_"))
}

// pad 는 표시 폭 w 에 맞춰 자르거나 채운다.
func pad(s string, w int) string {
	s = width.Truncate(s, w)
	return s + strings.Repeat(" ", w-width.String(s))
}

func rule(head, fill string, w int) docLine {
	if n := w - width.String(head); n > 0 {
		head += strings.Repeat(fill, n/width.String(fill))
	}
	return docLine{head, docBold}
}

func shortDur(d time.Duration) string {
	switch {
	case d < 0:
		return "-"
	case d < time.Hour:
		return fmt.Sprintf("%d분", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d시간", int(d.Hours()))
	}
	return fmt.Sprintf("%d일", int(d.Hours())/24)
}

func longDur(d time.Duration) string {
	h, m := int(d.Hours()), int(d.Minutes())%60
	switch {
	case d <= 0:
		return "-"
	case h == 0:
		return fmt.Sprintf("%d분", m)
	case h < 24:
		return fmt.Sprintf("%d시간%d분", h, m)
	case h < 240:
		return fmt.Sprintf("%d일 %d시간", h/24, h%24)
	}
	return fmt.Sprintf("%d일", h/24)
}

func sizeText(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// verWidth 는 버전 칸의 폭이다. 가장 긴 값 "1.19.0 이하*" 가 잘리지 않아야 한다.
const verWidth = 12

func verText(s sess.Session) string {
	v := s.Version
	if v == "" {
		v = docUnknown
		if s.Unsure {
			v = "확인 못 함"
		}
	}
	if s.Replaced {
		v = v + "*"
	}
	return v
}

func runText(s sess.Session) string {
	if s.Running == "" {
		return "(대기)"
	}
	return s.Running
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func row(c ...string) string {
	w := []int{7, 8, 7, verWidth, 10, 5, 6, 4, 5}
	var b strings.Builder
	for i, n := range w {
		b.WriteString(pad(c[i], n) + " ")
	}
	b.WriteString(c[len(w)])
	return b.String()
}

func (d *doctor) dashboard(w int) []docLine {
	s := d.snap
	out := []docLine{
		rule(fmt.Sprintf("━━ gosh %s 대시보드 · %s · %s ", Version, docHost(), d.at.Format("15:04:05")), "━", w),
		{fmt.Sprintf(" 세션 %d   사용자 %d   프로세스 %d   메모리 %d MB   CPU %.1f%%   옛 버전 %d",
			len(s.Sessions), s.Users, s.Procs, (s.Mem+1<<19)>>20, s.CPU, s.Old), ""},
		rule("── 세션 ", "─", w),
	}
	if len(s.Sessions) == 0 {
		out = append(out, docLine{" 실행 중인 gosh 세션이 없습니다", docDim})
	} else {
		out = append(out, docLine{width.Truncate(row("PID", "사용자", "터미널", "버전", "켜진 시간", "CPU", "메모리", "개수", "유휴", "실행"), w), docDim})
	}
	replaced, other := false, false
	for _, x := range s.Sessions {
		pid := strconv.Itoa(x.PID)
		if x.OtherHome {
			pid, other = pid+"†", true
		}
		color := ""
		if x.Old {
			color = docYellow
		}
		replaced = replaced || x.Replaced
		out = append(out, docLine{width.Truncate(row(pid, orDash(x.User), orDash(x.TTY), verText(x), longDur(x.Uptime),
			fmt.Sprintf("%.1f%%", x.CPU), fmt.Sprintf("%dMB", (x.Mem+1<<19)>>20), strconv.Itoa(x.Procs), shortDur(x.Idle), runText(x)), w), color})
	}
	if replaced {
		out = append(out, docLine{" * = 파일이 바뀐 뒤 아직 예전 것으로 실행 중 → U 키에서 확인", docDim})
	}
	if other {
		out = append(out, docLine{" † = 다른 GOSH_HOME 의 gosh (옛 버전 수·교체·종료 대상에서 뺌)", docDim})
	}
	if os.Getuid() != 0 {
		out = append(out, docLine{" 자기 세션만 보입니다 (모든 사용자는 root)", docDim})
	}

	out = append(out, rule("── 정리할 것 ", "─", w))
	tmp := "없음"
	if s.TmpFiles > 0 {
		tmp = fmt.Sprintf("%d개 · %s   (끝난 gosh 의 것)", s.TmpFiles, sizeText(s.TmpBytes))
	}
	orphan := "없음"
	if n := len(s.Orphans); n > 0 {
		var p []string
		for _, pid := range s.Orphans {
			p = append(p, strconv.Itoa(pid))
		}
		orphan = fmt.Sprintf("%d개 (PID %s)", n, strings.Join(p, " "))
	}
	out = append(out, docLine{" 남은 임시 파일      " + tmp, ""}, docLine{width.Truncate(" 남겨진 하위 셸      "+orphan, w), ""},
		rule("── 설치 점검 ", "─", w))
	out = append(out, d.bundleLines()...)
	out = append(out, d.historyLine())
	return append(out, d.details()...)
}

func (d *doctor) bundleLines() []docLine {
	b := d.bundle
	if b.Total == 0 {
		return []docLine{{" 묶음 도구           기준 파일(SHA256SUMS) 없음 — install.sh 를 다시 실행", docDim}}
	}
	head := fmt.Sprintf(" 묶음 도구 %d개       ", b.Total)
	var out []docLine
	for _, x := range []struct {
		what  string
		names []string
	}{{"설치 때와 다름: ", b.Changed}, {"없음: ", b.Missing}, {"읽을 수 없음 (-): ", b.Unread}} {
		if len(x.names) > 0 {
			out = append(out, docLine{head + x.what + strings.Join(x.names, " "), docYellow})
		}
	}
	if len(out) == 0 {
		out = []docLine{{head + "설치 때와 같음", ""}}
	}
	return out
}

func (d *doctor) historyLine() docLine {
	size, sec, err := sess.ReadTime(home.HistoryPath(d.home))
	if err != nil {
		return docLine{" 기록 파일           -", ""}
	}
	state, color := "정상", ""
	if sec > 0.5 || size > 50<<20 {
		state, color = "확인", docYellow
	}
	return docLine{fmt.Sprintf(" 기록 파일           %s · 읽기 %.0f ms   %s", sizeText(size), sec*1000, state), color}
}

// shellVersion 은 하위 셸(csh/tcsh)에게 버전을 묻는다. 이 점검에서 다른 프로그램을 실행하는 유일한 곳이다.
func (d *doctor) shellVersion() string {
	if d.shellVer == nil {
		v := ""
		if d.shell != "" {
			if out, err := exec.Command(d.shell, "-f", "-c", "echo $version").Output(); err == nil {
				if f := strings.Fields(string(out)); len(f) >= 2 {
					v = sess.Clean(f[0] + " " + f[1])
				}
			}
		}
		d.shellVer = &v
	}
	return *d.shellVer
}

// details 는 설치·환경의 항목별 점검이다.
func (d *doctor) details() []docLine {
	var out []docLine
	add := func(warn bool, format string, a ...interface{}) {
		l := docLine{s: sess.Clean(fmt.Sprintf(format, a...))}
		if warn {
			l.color = docYellow
		}
		out = append(out, l)
	}
	h, sh := d.home, d.shell
	add(false, "  GOSH_HOME   : %s", h)
	for _, n := range []string{"gosh.csh", "vimrc"} {
		b, err := os.ReadFile(filepath.Join(h, "etc", n))
		switch {
		case err != nil:
			add(true, "  %-12s: 확인 (없음 — 바이너리에 든 기본 설정으로 동작)", "etc/"+n)
		case bytes.ContainsRune(b, '\r'):
			add(true, "  %-12s: 확인 (Windows 줄바꿈(CR) 포함 — gosh 가 고쳐서 쓰지만, install.sh 를 다시 실행하면 파일도 고쳐집니다)", "etc/"+n)
		default:
			add(false, "  %-12s: 정상", "etc/"+n)
		}
	}
	if sh == "" {
		add(true, "  하위 셸     : 확인 (csh/tcsh 가 없습니다 — tcsh 를 설치하거나 -shell 로 지정)")
	} else {
		add(false, "  하위 셸     : %s %s 정상", sh, d.shellVersion())
	}
	if ls := os.Getenv("SHELL"); ls != "" && !isCsh(ls) {
		add(false, "  로그인 셸   : %s — gosh 는 여기서 실행해도 하위 셸로 %s 를 띄웁니다", ls, sh)
	}
	hp := home.HistoryPath(h)
	if hp == "" {
		hp = "쓸 수 있는 곳이 없음 (기록을 남기지 않음)"
	}
	add(false, "  기록 파일   : %s", hp)
	if home.OnNetworkFS(h) {
		add(false, "  설치 위치   : 네트워크 파일시스템(NFS 등) — 기록은 서버마다 따로, 실행 파일 교체는 다른 서버 실행 중에도 안전")
	}
	for _, t := range []string{"ipinfo", "unzi", "hl", "gossh", "goscp", "mn", "mnc", "fastfind"} {
		_, e1 := os.Stat(filepath.Join(h, "bin", t))
		sys := ""
		for _, dir := range strings.Split(os.Getenv("PATH"), ":") {
			if dir == filepath.Join(h, "bin") {
				continue
			}
			if fi, err := os.Stat(filepath.Join(dir, t)); err == nil && !fi.IsDir() {
				sys = filepath.Join(dir, t)
				break
			}
		}
		where := "번들 없음"
		if e1 == nil {
			where = "번들 있음"
		}
		if sys != "" {
			where += ", 시스템 설치본 우선: " + sys
		}
		add(false, "  %-12s: %s", t, where)
	}
	var ime []string
	for _, k := range []string{"GTK_IM_MODULE", "QT_IM_MODULE", "XMODIFIERS"} {
		if v := os.Getenv(k); v != "" {
			ime = append(ime, k+"="+v)
		}
	}
	if len(ime) == 0 {
		add(false, "  입력기      : 환경변수 없음 → gosh 두벌식(Ctrl+Space / F9) 사용")
	} else {
		add(false, "  입력기      : %s → Ctrl+Space 가 시스템 입력기와 겹치면 F9 사용", strings.Join(ime, " "))
	}
	add(false, "  터미널      : TERM=%s, 표준입력 터미널=%v", os.Getenv("TERM"), isTTY(os.Stdin))
	if os.Getenv("GOSH_ACTIVE") == "1" {
		add(false, "  현재        : gosh 세션 안")
	}
	return out
}

// ---------------- 화면 ----------------

// docKeys 는 읽은 바이트를 동작으로 바꾼다. 두벌식 자모(ㅣㅕㄹㄱㅂ)는 같은 자리 영문 키와 같다.
func docKeys(b []byte) (keys []string) {
	letters := map[rune]string{'l': "l", 'ㅣ': "l", 'u': "u", 'ㅕ': "u", 'f': "f", 'ㄹ': "f",
		'r': "r", 'ㄱ': "r", 'ㄲ': "r", 'q': "q", 'ㅂ': "q", 'ㅃ': "q", '\x03': "q", '\x04': "q"}
	seqs := map[string]string{"A": "up", "B": "down", "5~": "pgup", "6~": "pgdn"}
	for len(b) > 0 {
		if b[0] == 0x1b {
			if len(b) > 1 && (b[1] == '[' || b[1] == 'O') {
				i := 2
				for i < len(b) && (b[i] < 0x40 || b[i] > 0x7e) {
					i++
				}
				if i < len(b) {
					if k := seqs[string(b[2:i+1])]; k != "" {
						keys = append(keys, k)
					}
					i++
				}
				b = b[i:]
				continue
			}
			keys, b = append(keys, "esc"), b[1:]
			continue
		}
		r, n := utf8.DecodeRune(b)
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if k := letters[r]; k != "" {
			keys = append(keys, k)
		}
		b = b[n:]
	}
	return keys
}

func (d *doctor) view(v byte, w int) (body []docLine, foot []string) {
	back := []string{"[Esc] 대시보드로   [Q] 나가기"}
	switch v {
	case 'l':
		return []docLine{rule("━━ 한 줄 요약 ", "━", w), {d.summary(), ""}, {"", ""},
			{" 드래그해 복사합니다. 여러 서버는 gossh 로: gosh -doctor -line", docDim}}, back
	case 'u', 'f':
		return d.actionView(v, w)
	}
	return d.dashboard(w), []string{"[L] 한 줄 요약   [U] 새 버전으로 교체   [F] 옛 세션 강제 종료", "[R] 새로고침   [Q] 나가기   [↑↓] 넘겨 보기"}
}

// wrap 은 긴 줄을 화면 폭에 맞춰 나눈다 (좁은 화면에서도 내용이 잘리지 않게).
func wrap(lines []docLine, w int) (out []docLine) {
	for _, l := range lines {
		for width.String(l.s) > w {
			head := width.Truncate(l.s, w)
			if head == "" {
				break
			}
			out = append(out, docLine{head, l.color})
			l.s = l.s[len(head):]
		}
		out = append(out, l)
	}
	return out
}

func (d *doctor) draw(out io.Writer, v byte, top *int) (page int) {
	rows, cols := term.WinSize(int(os.Stdout.Fd()))
	w := cols - 1 // 마지막 칸에 쓰면 일부 터미널이 줄을 넘긴다
	body, foot := d.view(v, w)
	body = wrap(body, w)
	page = rows - len(foot)
	if page < 1 {
		page, foot = rows, nil
	}
	if *top > len(body)-page {
		*top = len(body) - page
	}
	if *top < 0 {
		*top = 0
	}
	color := os.Getenv("NO_COLOR") == ""
	var b strings.Builder
	b.WriteString("\x1b[H")
	for i := 0; i < page; i++ {
		if j := *top + i; j < len(body) {
			if color && body[j].color != "" {
				b.WriteString(body[j].color + body[j].s + "\x1b[0m")
			} else {
				b.WriteString(body[j].s)
			}
		}
		b.WriteString("\x1b[K")
		if i < page-1 || len(foot) > 0 {
			b.WriteString("\r\n")
		}
	}
	for i, f := range foot {
		b.WriteString(width.Truncate(f, w) + "\x1b[K")
		if i < len(foot)-1 {
			b.WriteString("\r\n")
		}
	}
	io.WriteString(out, b.String())
	return page
}

// interactive 는 화면을 연다. raw 모드로 바꿀 수 없으면 ok=false (한 번 출력으로 넘어간다).
func (d *doctor) interactive() (code int, ok bool) {
	const sample = 200 * time.Millisecond
	fd := int(os.Stdin.Fd())
	old, err := term.MakeRaw(fd)
	if err != nil {
		return 0, false
	}
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGWINCH, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sig)
	defer term.Restore(fd, old)
	io.WriteString(os.Stdout, "\x1b[?1049h\x1b[?25l\x1b[2J")
	defer io.WriteString(os.Stdout, "\x1b[?25h\x1b[?1049l")

	in := make(chan []byte)
	go term.ReadInput(os.Stdin, in)
	d.refresh(sample)
	view, top := byte(0), 0
	for {
		var tick <-chan time.Time
		if view == 'u' && d.pollUpgrade() {
			tick = time.After(300 * time.Millisecond)
		}
		page := d.draw(os.Stdout, view, &top)
		select {
		case <-tick:
		case s := <-sig:
			if s != syscall.SIGWINCH {
				return 0, true
			}
		case b, open := <-in:
			if !open {
				return 0, true
			}
			if view == 'u' || view == 'f' {
				switch d.actionInput(view, b, func() { d.draw(os.Stdout, view, &top) }) {
				case actQuit:
					return 0, true
				case actBack:
					d.refresh(sample)
					view, top = 0, 0
					continue
				case actDone:
					top = 0
					continue
				case actTyped:
					top = 1 << 20 // 입력 줄은 맨 아래에 있다
					continue
				}
			}
		keys:
			for _, k := range docKeys(b) {
				switch k {
				case "q":
					return 0, true
				case "esc":
					view, top = 0, 0
				case "l":
					view, top = 'l', 0
				case "u", "f":
					// 같은 묶음에 뒤따라온 글자는 버린다: 확인 입력은 목록을 본 뒤에 새로 받는다
					d.refresh(sample)
					view, top = k[0], 0
					d.openAction(view)
					break keys
				case "r":
					d.refresh(sample)
				case "up":
					top--
				case "down":
					top++
				case "pgup":
					top -= page
				case "pgdn":
					top += page
				}
			}
		}
	}
}
