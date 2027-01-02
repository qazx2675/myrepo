package split

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gosh/internal/recent"
	"gosh/internal/shell"
	"gosh/internal/width"
)

func itoa(n int) string { return strconv.Itoa(n) }

const (
	outDays  = 7
	outLines = 5000     // 명령 하나에서 남기는 마지막 줄 수
	outBytes = 1 << 20  // 명령 하나에서 남기는 크기
	outFile  = 32 << 20 // 파일 하나의 한도: 넘으면 더 쓰지 않는다
	backText = 500      // -r 로 다시 볼 화면 줄 수
)

// ---------------- 작업 기록 ----------------

func (a *App) logStart(p *pane, g shell.Signal, now time.Time) {
	if g.Cmd == "" || a.rec == nil {
		return
	}
	a.rec.Add(recent.Event{K: "S", T: now.UnixMilli(), ID: g.ID, PID: a.pid, Host: g.Host, Dir: g.Dir, Cmd: g.Cmd, To: g.To, Name: p.name, Disp: a.disp})
}

func (a *App) logEnd(p *pane, g shell.Signal, cmd string, now time.Time) {
	id := p.id
	if g.Via {
		id = p.rid
	}
	if cmd == "" || a.rec == nil || id == "" {
		return
	}
	e := recent.Event{K: "E", T: now.UnixMilli(), ID: id, PID: a.pid, Ms: now.Sub(p.since).Milliseconds()}
	if g.OK {
		c := g.Code
		e.Code = &c
	}
	a.rec.Add(e)
	if p.scr.Alt() || p.to != "" && !g.Via {
		return // ssh 안에서 나온 글은 그 안의 명령마다 따로 남았다
	}
	if l := p.scr.Since(p.outFrom, false); len(l) > 0 {
		a.out.add(outRec{ID: id, T: p.since.UnixMilli(), Host: g.Host, Dir: p.startDir(g), Cmd: cmd, Pane: p.n}, l)
	}
}

func (p *pane) startDir(g shell.Signal) string { return g.Dir }

// outRec 은 명령 하나의 출력 머리다. 파일에는 \x1e 와 이 JSON 한 줄, 그 아래 출력이 온다.
type outRec struct {
	ID   string `json:"id"`
	T    int64  `json:"t"`
	Host string `json:"h"`
	Dir  string `json:"d"`
	Cmd  string `json:"c"`
	Pane int    `json:"n"`
}

type outItem struct {
	r outRec
	l []string
}

// outLog 은 명령의 출력을 뒤에서 파일에 쓴다. 밀리면 버린다.
type outLog struct {
	ch   chan outItem
	done chan struct{}
}

func outOff() bool {
	switch strings.ToLower(os.Getenv("GOSH_SAVE")) {
	case "off", "0", "no", "false":
		return true
	}
	return false
}

func newOutLog(dir, host string) *outLog {
	if dir == "" || outOff() {
		return nil
	}
	o := &outLog{ch: make(chan outItem, 8), done: make(chan struct{})}
	go o.run(dir, host)
	return o
}

func (o *outLog) add(r outRec, l []string) {
	if o == nil {
		return
	}
	if len(l) > outLines {
		l = l[len(l)-outLines:]
	}
	select {
	case o.ch <- outItem{r, l}:
	default:
	}
}

func (o *outLog) close() {
	if o == nil {
		return
	}
	close(o.ch)
	select {
	case <-o.done:
	case <-time.After(500 * time.Millisecond):
	}
}

func (o *outLog) run(dir, host string) {
	defer close(o.done)
	var f *os.File
	size := 0
	for it := range o.ch {
		if f == nil {
			d := recent.UserDir(dir, "out")
			if d == "" {
				continue
			}
			recent.Prune(d, ".out", outDays)
			var err error
			f, err = os.OpenFile(filepath.Join(d, host+"."+time.Now().Format("20060102-150405")+"."+itoa(os.Getpid())+".out"),
				os.O_CREATE|os.O_WRONLY|os.O_APPEND|syscall.O_NOFOLLOW, 0600)
			if err != nil {
				f = nil
				continue
			}
		}
		h, err := json.Marshal(it.r)
		if err != nil || size > outFile {
			continue
		}
		var b bytes.Buffer
		b.WriteByte(0x1e)
		b.Write(h)
		b.WriteByte('\n')
		n := 0
		from := len(it.l)
		for from > 0 && n < outBytes {
			from--
			n += len(it.l[from]) + 1
		}
		for _, l := range it.l[from:] {
			b.WriteString(width.StripANSI(l))
			b.WriteByte('\n')
		}
		w, _ := f.Write(b.Bytes())
		size += w
	}
	if f != nil {
		f.Close()
	}
}

// outHit 은 출력에서 찾은 명령 하나다.
type outHit struct {
	outRec
	Lines []string // 맞은 줄 앞쪽 몇 개
	N     int      // 맞은 줄 수
	file  string
	off   int64
}

// searchOut 은 출력에서 q 를 찾는다 (최근 것부터, 대소문자 무시). stop 이 참이 되면 그만둔다.
func searchOut(dir, q string, ids map[string]bool, max int, stop func() bool) []outHit {
	fs, _ := filepath.Glob(filepath.Join(dir, "out", "*.out"))
	sort.Slice(fs, func(i, j int) bool { return outStamp(fs[i]) > outStamp(fs[j]) })
	low := []byte(strings.ToLower(q))
	var out []outHit
	for _, f := range fs {
		if stop() || len(out) >= max {
			break
		}
		out = append(out, searchFile(f, low, ids, stop)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T > out[j].T })
	if len(out) > max {
		out = out[:max]
	}
	return out
}

func outStamp(f string) string {
	p := strings.Split(filepath.Base(f), ".")
	if len(p) < 4 {
		return ""
	}
	return p[len(p)-3]
}

func searchFile(f string, low []byte, ids map[string]bool, stop func() bool) []outHit {
	fd, err := os.Open(f)
	if err != nil {
		return nil
	}
	defer fd.Close()
	rd := bufio.NewReaderSize(fd, 64<<10)
	var out []outHit
	var h *outHit
	var off int64
	flush := func() {
		if h != nil && h.N > 0 {
			out = append(out, *h)
		}
		h = nil
	}
	for n := 0; ; n++ {
		at := off
		l, more, err := rd.ReadLine()
		off += int64(len(l)) + 1
		if err != nil {
			break
		}
		if n%4096 == 0 && stop() {
			return nil
		}
		if len(l) > 0 && l[0] == 0x1e {
			flush()
			var r outRec
			if json.Unmarshal(l[1:], &r) == nil && (ids == nil || ids[r.ID]) {
				h = &outHit{outRec: r, file: f, off: at}
			}
		} else if h != nil && bytes.Contains(bytes.ToLower(l), low) {
			h.N++
			if len(h.Lines) < 2 {
				h.Lines = append(h.Lines, string(l))
			}
		}
		for more && err == nil { // 아주 긴 줄의 나머지
			l, more, err = rd.ReadLine()
			off += int64(len(l))
		}
	}
	flush()
	return out
}

// readOut 은 출력 하나를 모두 읽는다.
func readOut(h outHit) []string {
	fd, err := os.Open(h.file)
	if err != nil {
		return nil
	}
	defer fd.Close()
	if _, err := fd.Seek(h.off, io.SeekStart); err != nil {
		return nil
	}
	sc := bufio.NewScanner(fd)
	sc.Buffer(make([]byte, 64<<10), 2<<20)
	var out []string
	for i := 0; sc.Scan(); i++ {
		if i == 0 {
			continue
		}
		if l := sc.Text(); strings.HasPrefix(l, "\x1e") {
			break
		} else {
			out = append(out, l)
		}
	}
	return out
}

// ---------------- 저장한 배치·마지막 상태 ----------------

func (a *App) userDir() string { return recent.UserDir(a.dir, a.user) }

func (a *App) loadLayouts() {
	a.lays = nil
	d := a.userDir()
	if d == "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(d, "layouts.json"))
	if err != nil {
		return
	}
	var l []Layout
	if json.Unmarshal(b, &l) != nil {
		return
	}
	for _, v := range l {
		if v.Tree.valid(0) && len(v.Tree.leaves()) <= maxPanes && len(a.lays) < 5 {
			a.lays = append(a.lays, v)
		}
	}
}

func (a *App) saveLayouts() error {
	d := a.userDir()
	if d == "" {
		return os.ErrPermission
	}
	b, err := json.MarshalIndent(a.lays, "", " ")
	if err != nil {
		return err
	}
	return recent.WriteFile(filepath.Join(d, "layouts.json"), b)
}

// 마우스를 어떻게 쓸지(F8 m)는 사용자 이름마다 기억한다. 1.35.1 의 on·off 는 뜻이 달라 쓰지 않는다.
func (a *App) loadMouse() string {
	if d := a.userDir(); d != "" {
		b, _ := os.ReadFile(filepath.Join(d, "mouse"))
		if v := strings.TrimSpace(string(b)); v == "pass" || v == "none" {
			return v
		}
	}
	return ""
}

func (a *App) saveMouse() {
	if d := a.userDir(); d != "" {
		recent.WriteFile(filepath.Join(d, "mouse"), []byte(a.mouseMode+"\n"))
	}
}

// saved 는 끝낼 때 남기는 모습이다 (gosh -split -r).
type savedState struct {
	T     int64      `json:"t"`
	Tree  *Node      `json:"tree"`
	Cur   int        `json:"cur"`
	List  bool       `json:"list"`
	Panes []PaneInfo `json:"panes"`
}

func (a *App) saveState() {
	d := a.userDir()
	if d == "" || len(a.panes) == 0 {
		return
	}
	s := savedState{T: time.Now().UnixMilli(), Tree: a.tree, Cur: a.cn, List: a.list}
	for _, n := range a.nums() {
		p := a.panes[n]
		i := PaneInfo{N: n, Name: p.name, Memo: p.memo, Dir: p.dir}
		if !outOff() {
			i.Text = p.scr.Lines(backText)
		}
		s.Panes = append(s.Panes, i)
	}
	b, err := json.Marshal(s)
	if err != nil {
		return
	}
	recent.Prune(d, ".split", 30)
	recent.WriteFile(filepath.Join(d, a.host+"."+itoa(os.Getpid())+".split"), b)
}

// loadState 는 이 서버에서 마지막으로 끝낸 모습을 읽는다. 지금 쓰는 창의 것은 빼고 본다.
func (a *App) loadState() *savedState {
	d := a.userDir()
	if d == "" {
		return nil
	}
	fs, _ := filepath.Glob(filepath.Join(d, a.host+".*.split"))
	var best *savedState
	for _, f := range fs {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var s savedState
		if json.Unmarshal(b, &s) != nil || !s.Tree.valid(0) || len(s.Panes) == 0 || len(s.Panes) > maxPanes {
			continue
		}
		have := map[int]bool{}
		for _, p := range s.Panes {
			have[p.N] = p.N >= 1 && p.N <= maxPanes
		}
		ok := true
		seen := map[int]bool{}
		for _, n := range s.Tree.leaves() {
			ok = ok && have[n] && !seen[n]
			seen[n] = true
		}
		if ok && (best == nil || s.T > best.T) {
			best = &s
		}
	}
	return best
}

// ---------------- 다른 창의 gosh ----------------

// win 은 다른 창에서 도는 gosh 하나다 (작업 기록으로 안다).
type win struct {
	pid  int
	ev   recent.Event
	run  bool
	code int
	last time.Time
}

// look 은 다른 창의 상태를 다시 읽는다. NFS 가 늦어도 화면은 멈추지 않게 뒤에서 읽는다.
func (a *App) look(now time.Time) {
	if a.looking || a.dir == "" || now.Sub(a.lookAt) < 10*time.Second || !a.listOn() {
		return
	}
	a.looking, a.lookAt = true, now
	go func() {
		evs := a.tail.Read(a.dir, a.host)
		alive := map[int]bool{}
		for _, e := range evs {
			if _, ok := alive[e.PID]; !ok && e.PID > 0 {
				alive[e.PID] = goshAlive(e.PID)
			}
		}
		a.do(func() { a.looked(evs, alive) })
	}()
}

func goshAlive(pid int) bool {
	b, err := os.ReadFile("/proc/" + itoa(pid) + "/comm")
	return err == nil && strings.HasPrefix(string(b), "gosh")
}

func (a *App) looked(evs []recent.Event, alive map[int]bool) {
	a.looking = false
	ch := false
	for _, e := range evs {
		if e.PID == a.pid || a.above[e.PID] || !alive[e.PID] {
			continue
		}
		w := a.wins[e.PID]
		if w == nil {
			if e.K != "S" || e.Disp != a.disp || a.disp == "" {
				continue
			}
			w = &win{pid: e.PID}
			a.wins[e.PID] = w
		}
		w.last, ch = time.UnixMilli(e.T), true
		switch e.K {
		case "S":
			w.ev, w.run = e, true
		case "E":
			if e.ID == w.ev.ID {
				w.run, w.code = false, 0
				if e.Code != nil {
					w.code = *e.Code
				}
			}
		}
	}
	for pid := range a.wins {
		if !goshAlive(pid) {
			delete(a.wins, pid)
			ch = true
		}
	}
	if ch {
		a.dirty = true
	}
}
