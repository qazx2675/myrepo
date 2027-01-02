package split

import (
	"errors"
	"os"
	"os/signal"
	"os/user"
	"runtime/debug"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"gosh/internal/recent"
	"gosh/internal/shell"
	"gosh/internal/vt"
	"gosh/internal/xclip"
)

// Config 는 gosh -split 의 설정이다.
type Config struct {
	Exe    string   // 칸마다 띄울 gosh
	Args   []string // 칸의 gosh 에 넘길 옵션
	Hist   string   // 명령 기록 파일 (작업 기록 폴더를 정한다)
	Resume bool     // 지난번 배치와 화면으로 시작
	Panes  int      // 처음에 띄울 칸 수 (0 = 4)
}

const (
	listW     = 28
	listMin   = 110 // 창이 이보다 좁으면 목록을 저절로 숨긴다
	copyHint  = 130 // 창이 이보다 좁으면 복사 안내를 띄우지 않는다
	frameGap  = 33 * time.Millisecond
	typingGap = 8 * time.Millisecond
)

// App 은 나눈 화면 하나다. 아래 값은 모두 메인 루프만 만진다.
type App struct {
	fseq int64 // 찾기 번호: 바뀌면 뒤에서 찾던 것이 그만둔다

	cfg   Config
	tty   *os.File
	ttyFd int
	old   *unix.Termios
	pid   int
	host  string
	who   string
	disp  string

	rows, cols int
	fr         *vt.Frame
	panes      map[int]*pane
	tree       *Node
	cn         int // 지금 칸 번호
	order      []int
	list       bool
	zoom       bool // 사용자가 크게 봄
	rects      map[int]Rect
	edges      []Edge
	hits       []hit
	area       Rect // 칸들이 놓이는 자리
	single     bool // 창이 작아 지금 칸만 보인다

	ui        string // "" · menu · size · ask · quit · name · lay · savelay · user · find · view · help · pop
	askN      int
	sel       int
	f1, f2    field
	fsel      int
	lays      []Layout
	mouseMode string  // "" gosh 가 쓴다 · pass 안의 프로그램에도 넘긴다 · none 터미널에 맡긴다 (F8 m)
	mk        *picked // 칸 안에서 고른 글
	clicks    int     // 같은 자리를 잇달아 누른 수
	clickAt   time.Time
	clickX    int
	clickY    int
	passed    bool        // 누른 것을 안의 프로그램에 넘겼다 (놓는 것도 넘긴다)
	clip      *xclip.Clip // X 의 복사 자리. DISPLAY 가 없으면 nil
	kept      string      // 마지막으로 복사한 글
	ch        *chosen     // 고른 자리. 엔터를 치고 출력이 이어져도 남는다
	hovX      int         // 고른 뒤의 마우스 자리
	hovY      int
	hovShift  bool
	typedAt   time.Time // 지금 칸에 글자를 친 때
	shiftAt   time.Time // Shift 를 누른 채 이 자리에 멈춘 때
	popX      int
	popY      int
	popHit    int
	drag      []*Node // 끄는 경계들 (만나는 곳을 잡으면 둘 이상)
	find      finder
	top       int // 스크롤되는 상자의 첫 줄

	ev      chan event
	in      chan []byte
	jobs    chan func()
	drawn   chan struct{}
	outc    chan []byte
	writing bool
	dirty   bool
	sizeAt  time.Time // 칸 크기를 맞출 때
	drawAt  time.Time
	keyAt   time.Time
	blinkAt time.Time
	blink   bool
	msg     string
	msgAt   time.Time
	hold    []byte // 아직 다 오지 않은 키
	holdAt  time.Time
	modes   modes
	split   string // 나누기 키의 바이트
	keyName string
	quit    bool
	code    int

	dir, user string
	rec       *recent.Writer
	out       *outLog
	tail      recent.Tail
	wins      map[int]*win
	looking   bool
	lookAt    time.Time
	above     map[int]bool // 이 프로그램을 띄운 프로세스들. 같은 창이므로 "다른 창" 에서 뺀다
	seeking   bool         // 다른 창에 표시를 부탁하고 기다리는 중
	pointed   int          // 마지막으로 누른 다른 창
	pointAt   time.Time
	here      shell.Here // 다른 창이 이 창을 찾는 중
}

// modes 는 바깥 터미널에 켜 둔 모드다. 지금 칸의 것을 따라간다.
type modes struct {
	hide, app, pad, paste bool
	mouse, shape          int
	x, y                  int
}

type hit struct {
	r  Rect
	do func()
}

// Run 은 나눈 화면을 띄우고 모든 터미널이 끝나면 돌아온다.
func Run(cfg Config) (code int, err error) {
	if !shell.IsTerminal(0) || !shell.IsTerminal(1) {
		return 1, errors.New("gosh -split 은 터미널에서만 실행할 수 있습니다")
	}
	debug.SetGCPercent(50) // 화면 기억이 대부분이라 조금 더 자주 치우고 메모리를 아낀다
	a := &App{cfg: cfg, pid: os.Getpid(), panes: map[int]*pane{}, list: true, wins: map[int]*win{},
		ev: make(chan event), in: make(chan []byte), jobs: make(chan func(), 16), drawn: make(chan struct{}, 1), outc: make(chan []byte, 1)}
	a.host, _ = os.Hostname()
	if i := strings.IndexByte(a.host, '.'); i > 0 {
		a.host = a.host[:i]
	}
	if a.who = os.Getenv("USER"); a.who == "" {
		if u, err := user.Current(); err == nil {
			a.who = u.Username
		}
	}
	a.disp, a.above = recent.Screen(), parents(os.Getpid())
	if d, auth := display(); d != "" {
		a.clip = &xclip.Clip{Display: d, Auth: auth}
	}
	a.split, a.keyName = splitKey(os.Getenv("GOSH_SPLIT_KEY"))
	if a.tty, err = os.OpenFile("/dev/tty", os.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0); err != nil {
		return 1, err
	}
	a.ttyFd = shell.RawFd(a.tty)
	if a.rows, a.cols, err = shell.Winsize(a.ttyFd); err != nil || a.rows < 1 || a.cols < 1 {
		a.rows, a.cols = 24, 80
	}
	a.fr = vt.NewFrame(a.rows, a.cols)
	a.dir = recent.Dir(cfg.Hist)
	key := recent.DisplayKey(a.host)
	a.user = recent.UserOf(a.dir, key)
	ask := a.user == "" && key != "" && a.dir != "" && os.Getuid() == 0
	a.openLogs()
	if err = a.start(); err != nil {
		return 1, err
	}
	if a.old, err = shell.MakeRaw(a.ttyFd); err != nil {
		a.killAll()
		return 1, err
	}
	defer func() {
		r := recover()
		a.leave()
		if r != nil {
			panic(r)
		}
	}()
	// 다른 화면에서 그린다: 끝내면 원래 화면이 그대로 돌아온다. 1007 은 휠을 방향키로 받는 모드다
	a.raw("\x1b[?1049h\x1b[?1007s\x1b[?1007h\x1b[0m\x1b[2J")
	a.modes = modes{x: -1}
	go a.painter()
	go a.reader()
	if ask {
		a.open("user")
	}
	a.loop()
	if a.kept != "" && a.clip != nil { // 끝낸 뒤에도 복사한 글이 남게 데스크톱에 맡긴다
		end := make(chan struct{})
		go func() { a.clip.Save(); close(end) }()
		select {
		case <-end:
		case <-time.After(time.Second):
		}
	}
	return a.code, nil
}

func (a *App) openLogs() {
	if a.dir != "" {
		a.rec = recent.NewWriter(a.dir, orNone(a.user), a.host)
		a.out = newOutLog(a.userDir(), a.host)
	}
	a.loadLayouts()
	a.mouseMode = a.loadMouse()
}

// orNone 은 이름이 없을 때 기록 폴더 이름이다.
func orNone(u string) string {
	if u == "" {
		return "_"
	}
	return u
}

// start 는 처음 칸들을 띄운다.
func (a *App) start() error {
	if a.cfg.Resume {
		if s := a.loadState(); s != nil {
			return a.restore(s)
		}
		a.say("이 서버에 남은 지난 화면이 없어 새로 시작했습니다", 5*time.Second)
	}
	n := a.cfg.Panes
	if n < 1 {
		n = 4
	}
	n = min(n, maxPanes)
	// 창에 맞는 만큼만 나눈다
	a.cn = 1
	a.tree = leaf(1)
	a.relayout()
	dir, _ := os.Getwd()
	if err := a.add(1, dir); err != nil {
		return err
	}
	if n == 4 && a.area.W/2 >= minW && a.area.H/2 > minH {
		a.tree = builtins()[1].Tree.mapped(func(i int) int { return i + 1 })
		for i := 2; i <= 4; i++ {
			a.relayout()
			if err := a.add(i, dir); err != nil {
				return err
			}
		}
	} else {
		for i := 2; i <= n; i++ {
			p, d := a.widest()
			if p == 0 {
				break
			}
			a.tree = a.tree.splitAt(p, i, d)
			a.relayout()
			if err := a.add(i, dir); err != nil {
				return err
			}
		}
	}
	sort.Ints(a.order)
	a.applySizes()
	return nil
}

func (a *App) restore(s *savedState) error {
	a.tree, a.list, a.cn = s.Tree, s.List, s.Tree.leaves()[0]
	a.relayout()
	for _, i := range s.Panes {
		if err := a.add(i.N, i.Dir); err != nil {
			return err
		}
		p := a.panes[i.N]
		p.name, p.memo = i.Name, i.Memo
		if len(i.Text) > 0 {
			p.scr.Preload(append(i.Text, "\x1b[38;5;245m──── 지난번 화면은 여기까지 (PgUp 으로 봅니다) ────\x1b[0m"))
		}
		if i.N == s.Cur && a.tree.has(s.Cur) {
			a.cn = s.Cur
		}
	}
	sort.Ints(a.order)
	a.applySizes()
	a.say("지난번 배치와 화면을 가져왔습니다. 지난 출력은 PgUp 으로 봅니다", 6*time.Second)
	return nil
}

// add 는 번호 n 터미널을 띄운다.
func (a *App) add(n int, dir string) error {
	r := a.rects[n]
	rows, cols := r.H-1, r.W
	if r.W == 0 || a.single {
		rows, cols = a.area.H-1, a.area.W
	}
	p, err := a.spawn(n, dir, max(rows, 2), max(cols, 10))
	if err != nil {
		return err
	}
	a.panes[n] = p
	a.order = append([]int{n}, without(a.order, n)...)
	return nil
}

func without(l []int, n int) []int {
	var out []int
	for _, v := range l {
		if v != n {
			out = append(out, v)
		}
	}
	return out
}

func (a *App) nums() []int {
	var l []int
	for n := range a.panes {
		l = append(l, n)
	}
	sort.Ints(l)
	return l
}

func (a *App) cur() *pane { return a.panes[a.cn] }

// big 은 지금 칸을 크게 보는 중인지이다.
func (a *App) big() bool {
	p := a.cur()
	return a.zoom || p != nil && p.full && !p.small
}

func (a *App) listOn() bool { return a.list && a.cols >= listMin && !a.big() }

// bars 는 맨 아래 줄 수다. 크게 보든 작게 보든 같게 두어 칸 크기가 흔들리지 않게 한다.
func (a *App) bars() int {
	if a.rows < 12 {
		return 1
	}
	return 2
}

// relayout 은 칸마다 네모를 다시 정한다. 실제 크기는 applySizes 가 맞춘다.
func (a *App) relayout() {
	h := max(a.rows-a.bars(), 1)
	a.edges = nil
	a.rects = map[int]Rect{}
	a.area = Rect{0, 0, a.cols, h}
	if a.list && a.cols >= listMin {
		a.area = Rect{listW, 0, a.cols - listW, h}
	}
	a.single = false
	if a.tree != nil {
		a.tree.place(a.area, a.rects, &a.edges)
		if !fits(a.rects) {
			a.single, a.edges = true, nil
			a.rects = map[int]Rect{a.cn: a.area}
		}
	}
	a.dirty = true
}

// applySizes 는 칸의 터미널 크기를 보이는 크기에 맞춘다.
func (a *App) applySizes() {
	a.sizeAt = time.Time{}
	a.relayout()
	for n, p := range a.panes {
		if n == a.cn && a.big() {
			p.resize(a.rows-a.bars(), a.cols)
			continue
		}
		if r, ok := a.rects[n]; ok {
			p.resize(r.H-1, r.W)
		}
	}
	a.dirty = true
}

func (a *App) sizesSoon(d time.Duration) { a.sizeAt = time.Now().Add(d); a.dirty = true }

func (a *App) say(m string, d time.Duration) {
	a.msg, a.msgAt, a.dirty = m, time.Now().Add(d), true
}

// do 는 뒤에서 한 일의 결과를 메인 루프에서 처리하게 한다.
func (a *App) do(f func()) {
	a.jobs <- f
}

func (a *App) raw(s string) { a.tty.WriteString(s) }

// painter 는 바깥 터미널에 쓴다. 터미널이 느리면 여기서만 기다리고, 그동안의 화면 변화는 한 번에 그린다.
func (a *App) painter() {
	for b := range a.outc {
		for len(b) > 0 {
			n, err := a.tty.Write(b)
			if err != nil {
				break
			}
			b = b[n:]
		}
		a.drawn <- struct{}{}
	}
}

func (a *App) reader() {
	buf := make([]byte, 4096)
	for {
		n, err := a.tty.Read(buf)
		if n > 0 && arrowOnly(buf[:n]) {
			// 휠은 방향키 여러 개로 한꺼번에 온다. 하나만 먼저 읽혔을 수 있어 아주 잠깐 더 기다린다
			a.tty.SetReadDeadline(time.Now().Add(3 * time.Millisecond))
			for n < len(buf) && arrowOnly(buf[:n]) {
				m, e := a.tty.Read(buf[n:])
				if n += m; e != nil {
					break
				}
			}
			a.tty.SetReadDeadline(time.Time{})
		}
		if n > 0 {
			a.in <- append([]byte(nil), buf[:n]...)
		}
		if err != nil {
			close(a.in)
			return
		}
	}
}

func (a *App) loop() {
	sig := make(chan os.Signal, 16)
	signal.Notify(sig, syscall.SIGWINCH, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGCHLD)
	signal.Ignore(syscall.SIGTSTP, syscall.SIGTTOU)
	defer signal.Stop(sig)
	t := time.NewTimer(0)
	defer t.Stop()
	in := a.in
	a.dirty = true
	for !a.quit {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(a.next(time.Now()))
		select {
		case b, ok := <-in:
			if !ok {
				a.saveState()
				a.killAll()
				return
			}
			a.keyAt = time.Now()
			if shell.Touched(b) {
				a.hereEnd()
			}
			a.input(b)
		case e := <-a.ev:
			if e.b == nil {
				a.gone(e.p)
				break
			}
			if a.panes[e.p.n] != e.p {
				break // 방금 닫은 터미널의 마지막 조각
			}
			e.p.scr.Write(e.b)
			e.p.ack <- struct{}{}
			e.p.watch(time.Now())
			a.afterOutput(e.p)
		case <-a.drawn:
			a.writing = false
		case f := <-a.jobs:
			f()
		case s := <-sig:
			switch s {
			case syscall.SIGWINCH:
				a.asked()
				if r, c, err := shell.Winsize(a.ttyFd); err == nil && r > 0 && c > 0 && (r != a.rows || c != a.cols) {
					a.rows, a.cols = r, c
					a.fr = vt.NewFrame(r, c)
					a.relayout()
					a.sizesSoon(60 * time.Millisecond)
				}
			case syscall.SIGCHLD:
				a.reap()
			case syscall.SIGHUP, syscall.SIGTERM:
				a.saveState()
				a.killAll()
				a.code = 129
				return
			}
		case <-t.C:
		}
		a.tick(time.Now())
	}
	a.saveState()
	a.killAll()
}

func (a *App) afterOutput(p *pane) {
	if p.scroll > 0 {
		// 올려 보는 동안 새 출력이 와도 보던 자리를 지킨다
		if d := p.scr.Pushed() - p.pushed; d > 0 {
			p.scroll += d
		}
		p.pushed = p.scr.Pushed()
	}
	if p.scr.Bell {
		p.scr.Bell = false
		if !a.writing {
			a.raw("\a")
		}
	}
	a.dirty = true
}

// next 는 다음에 깨어날 때까지의 시간이다. 할 일이 없으면 오래 잔다 (쉴 때 CPU 를 쓰지 않는다).
func (a *App) next(now time.Time) time.Duration {
	d := time.Hour
	at := func(t time.Time) {
		if !t.IsZero() {
			if v := t.Sub(now); v < d {
				d = v
			}
		}
	}
	if a.dirty && !a.writing {
		at(a.drawAt.Add(a.gap(now)))
	}
	at(a.sizeAt)
	if !a.writing {
		at(a.here.At())
	}
	if a.msg != "" {
		at(a.msgAt)
	}
	if len(a.hold) > 0 {
		at(a.holdAt)
	}
	run := false
	for _, p := range a.panes {
		if !p.altOff.IsZero() {
			at(p.altOff.Add(300 * time.Millisecond))
		}
		if p.dead {
			at(p.deadAt.Add(200 * time.Millisecond))
		}
		run = run || p.st == stRun
	}
	if run {
		at(a.blinkAt.Add(time.Second))
	}
	if a.listOn() && a.dir != "" && !a.looking {
		at(a.lookAt.Add(10 * time.Second))
	}
	at(now.Truncate(time.Minute).Add(time.Minute)) // 시계
	at(a.find.at)
	if a.mk != nil && a.mk.hold && a.mk.out != 0 {
		at(a.mk.at)
	}
	if !a.shiftAt.IsZero() {
		at(a.shiftAt.Add(shiftRest))
	}
	if d < 0 {
		d = 0
	}
	return d
}

func (a *App) gap(now time.Time) time.Duration {
	if now.Sub(a.keyAt) < 150*time.Millisecond {
		return typingGap // 치는 동안은 바로 보인다
	}
	return frameGap
}

func (a *App) tick(now time.Time) {
	if len(a.hold) > 0 && !now.Before(a.holdAt) {
		b := a.hold
		a.hold = nil
		a.feed(b)
	}
	for _, p := range a.panes {
		if !p.altOff.IsZero() && now.Sub(p.altOff) >= 300*time.Millisecond {
			p.full, p.small, p.altOff = false, false, time.Time{}
		}
		if p.dead && now.Sub(p.deadAt) >= 200*time.Millisecond {
			a.gone(p)
		}
	}
	if a.quit {
		return
	}
	if p := a.cur(); p != nil {
		r, c := a.rows-a.bars(), a.cols
		if !a.big() {
			if q, ok := a.rects[a.cn]; ok {
				r, c = q.H-1, q.W
			}
		}
		if a.sizeAt.IsZero() && a.drag == nil && (p.rows != r || p.col != c) {
			a.applySizes()
		}
	}
	if !a.sizeAt.IsZero() && !now.Before(a.sizeAt) {
		a.applySizes()
	}
	if a.msg != "" && !now.Before(a.msgAt) {
		a.msg, a.dirty = "", true
	}
	if now.Sub(a.blinkAt) >= time.Second {
		for _, p := range a.panes {
			if p.st == stRun {
				a.blink, a.blinkAt, a.dirty = !a.blink, now, true
				break
			}
		}
	}
	if now.Minute() != a.drawAt.Minute() && now.Sub(a.drawAt) > time.Second {
		a.dirty = true
	}
	a.hereTick(now)
	a.look(now)
	a.findTick(now)
	a.pickTick(now)
	a.hoverTick(now)
	if a.dirty && !a.writing && now.Sub(a.drawAt) >= a.gap(now) {
		a.draw(now)
	}
}

// wake 는 깜빡임을 바로 시작한다.
func (a *App) wake() { a.blink, a.blinkAt = true, time.Now() }

// ---------------- 끝내기 ----------------

func (a *App) reap() {
	for _, p := range a.panes {
		var ws syscall.WaitStatus
		if r, err := syscall.Wait4(p.pid, &ws, syscall.WNOHANG, nil); r == p.pid || err == syscall.ECHILD {
			if !p.dead {
				p.dead, p.deadAt = true, time.Now()
			}
		}
	}
}

// gone 은 끝난 터미널을 치우고 옆 칸이 그 자리를 채우게 한다.
func (a *App) gone(p *pane) {
	if a.panes[p.n] != p {
		return
	}
	if !p.ready && len(a.panes) == 1 {
		a.code = 1
	}
	a.drop(p)
	var ws syscall.WaitStatus
	syscall.Wait4(p.pid, &ws, syscall.WNOHANG, nil)
}

func (a *App) drop(p *pane) {
	n := p.n
	p.dead = true
	p.ptm.Close()
	close(p.sig)
	close(p.gone)
	delete(a.panes, n)
	a.order = without(a.order, n)
	if len(a.panes) == 0 {
		a.quit = true
		return
	}
	a.tree = a.tree.drop(n)
	if a.tree == nil {
		a.tree = leaf(a.order[0])
	}
	if a.cn == n {
		a.zoom = false
		a.cn = a.tree.leaves()[0]
		for _, m := range a.order {
			if a.tree.has(m) {
				a.cn = m
				break
			}
		}
	}
	if a.ui == "ask" && a.askN == n || a.ui == "name" {
		a.ui = ""
	}
	a.applySizes()
}

// kill 은 터미널 하나를 닫는다. 칸의 gosh 가 SIGHUP 을 받고 자기 셸을 정리한다.
func (a *App) kill(n int) {
	if p := a.panes[n]; p != nil {
		syscall.Kill(p.pid, syscall.SIGHUP)
		a.drop(p)
		pid := p.pid
		go reapSoon([]int{pid})
	}
}

func reapSoon(pids []int) {
	for i := 0; i < 250 && len(pids) > 0; i++ {
		var left []int
		for _, pid := range pids {
			var ws syscall.WaitStatus
			if r, err := syscall.Wait4(pid, &ws, syscall.WNOHANG, nil); r != pid && err == nil {
				left = append(left, pid)
			}
		}
		if pids = left; len(pids) > 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	for _, pid := range pids {
		syscall.Kill(pid, syscall.SIGKILL)
	}
}

func (a *App) killAll() {
	var pids []int
	for _, p := range a.panes {
		if p.running {
			a.logEnd(p, shell.Signal{Host: p.host, Dir: p.dir}, p.cmd, time.Now())
		}
		syscall.Kill(p.pid, syscall.SIGHUP)
		pids = append(pids, p.pid)
		p.dead = true
		p.ptm.Close()
	}
	a.panes = map[int]*pane{}
	reapSoon(pids)
	a.out.close()
	a.rec.Close()
}

// leave 는 바깥 터미널을 처음 모습으로 돌린다.
func (a *App) leave() {
	if a.writing {
		select {
		case <-a.drawn:
		case <-time.After(300 * time.Millisecond):
		}
	}
	if a.here.On() {
		a.raw(a.here.Stop(""))
	}
	a.raw("\x1b[0m\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?2004l\x1b[?1l\x1b>\x1b[0 q\x1b[?25h\x1b[?1007r\x1b[?1049l")
	shell.RestoreTerm(a.ttyFd, a.old)
}

// closeMsg 는 닫거나 끝낼 때 묻는 까닭이다.
func (a *App) running() int {
	n := 0
	for _, p := range a.panes {
		if p.busy() {
			n++
		}
	}
	return n
}

// splitKey 는 GOSH_SPLIT_KEY 를 읽는다: f5~f12, ^b 처럼. 기본은 F8.
func splitKey(v string) (string, string) {
	v = strings.ToLower(strings.TrimSpace(v))
	fn := map[string]string{"f5": "15", "f6": "17", "f7": "18", "f8": "19", "f9": "20", "f10": "21", "f11": "23", "f12": "24"}
	if c, ok := fn[v]; ok {
		return "\x1b[" + c + "~", strings.ToUpper(v)
	}
	if len(v) == 2 && v[0] == '^' && v[1] >= 'a' && v[1] <= 'z' && !strings.ContainsRune("cdhijmqsz", rune(v[1])) {
		return string(rune(v[1] - 'a' + 1)), "Ctrl+" + strings.ToUpper(v[1:])
	}
	return "\x1b[19~", "F8"
}
