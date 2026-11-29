package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	colorReset  = "\033[0m"
	colorRed    = "\033[31m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorCyanB  = "\033[1;36m"
)

var stdinReader = bufio.NewReader(os.Stdin)

var (
	colorEnabled    bool
	colorOutEnabled bool
)

func colorize(color, s string) string {
	if !colorEnabled {
		return s
	}
	return color + s + colorReset
}

func colorizeOut(color, s string) string {
	if !colorOutEnabled {
		return s
	}
	return color + s + colorReset
}

func promptLine(msg string) string {
	fmt.Fprint(os.Stderr, msg)
	s, _ := stdinReader.ReadString('\n')
	return strings.TrimSpace(s)
}

type pendingWrite struct {
	w *os.File
	s string
}

var (
	outMu         sync.Mutex
	progressOn    bool
	progressText  string
	progressDrawn string
	stdoutTTY     bool
	stderrTTY     bool

	monitorOn  bool
	listActive bool
	pendingOut []pendingWrite
)

func isTTYFile(w *os.File) bool {
	if w == os.Stdout {
		return stdoutTTY
	}
	if w == os.Stderr {
		return stderrTTY
	}
	return false
}

func isCharDevice(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func isWideRune(r rune) bool {
	return (r >= 0x1100 && r <= 0x115F) || (r >= 0x2E80 && r <= 0xA4CF) ||
		(r >= 0xAC00 && r <= 0xD7A3) || (r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE30 && r <= 0xFE4F) || (r >= 0xFF00 && r <= 0xFF60) || (r >= 0xFFE0 && r <= 0xFFE6)
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		if isWideRune(r) {
			w += 2
		} else {
			w++
		}
	}
	return w
}

func fitWidth(s string, cols int) string {
	if cols <= 1 {
		return s
	}
	limit := cols - 1
	w := 0
	for i, r := range s {
		rw := 1
		if isWideRune(r) {
			rw = 2
		}
		if w+rw > limit {
			return s[:i]
		}
		w += rw
	}
	return s
}

func padRight(s string, width int) string {
	if d := width - displayWidth(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func progressLineLocked() string {
	cols, _ := terminalSize(int(os.Stderr.Fd()))
	return fitWidth(progressText, cols)
}

func drawProgressLocked(force bool) {
	line := progressLineLocked()
	if !force && line == progressDrawn {
		return
	}
	fmt.Fprint(os.Stderr, "\r"+line+"\033[K")
	progressDrawn = line
}

func emit(w *os.File, s string) {
	outMu.Lock()
	defer outMu.Unlock()
	emitLocked(w, s)
}

func emitLocked(w *os.File, s string) {
	if listActive && isTTYFile(w) {
		pendingOut = append(pendingOut, pendingWrite{w, s})
		return
	}
	if progressOn && !listActive && isTTYFile(w) {
		body := strings.ReplaceAll(strings.TrimSuffix(s, "\n"), "\n", "\033[K\n")
		line := progressLineLocked()
		fmt.Fprint(w, "\r"+body+"\033[K\n"+line+"\033[K")
		progressDrawn = line
		return
	}
	fmt.Fprint(w, s)
}

const hangThreshold = 60 * time.Second

type hostTiming struct {
	start, end time.Time
}

var (
	timingMu     sync.Mutex
	hostTimes    = map[string]*hostTiming{}
	monitorStart time.Time
)

type hangRow struct {
	host    string
	elapsed time.Duration
	done    bool
}

func collectHangRows() (rows []hangRow, running int) {
	now := time.Now()
	timingMu.Lock()
	for h, t := range hostTimes {
		if t.end.IsZero() {
			if d := now.Sub(t.start); d >= hangThreshold {
				rows = append(rows, hangRow{h, d, false})
				running++
			}
		} else if d := t.end.Sub(t.start); d >= hangThreshold {
			rows = append(rows, hangRow{h, d, true})
		}
	}
	timingMu.Unlock()
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].done != rows[j].done {
			return !rows[i].done
		}
		if rows[i].elapsed != rows[j].elapsed {
			return rows[i].elapsed > rows[j].elapsed
		}
		return rows[i].host < rows[j].host
	})
	return rows, running
}

func countHangRunning() int {
	now := time.Now()
	n := 0
	timingMu.Lock()
	for _, t := range hostTimes {
		if t.end.IsZero() && now.Sub(t.start) >= hangThreshold {
			n++
		}
	}
	timingMu.Unlock()
	return n
}

func fmtDuration(d time.Duration) string {
	d = d.Round(time.Second)
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	d -= m * time.Minute
	return fmt.Sprintf("%02d:%02d:%02d", h, m, d/time.Second)
}

func renderHangListLocked() {
	cols, lines := terminalSize(int(os.Stderr.Fd()))
	if lines <= 0 {
		lines = 24
	}
	rows, running := collectHangRows()

	hostW := displayWidth("호스트명")
	for _, r := range rows {
		if w := displayWidth(r.host); w > hostW {
			hostW = w
		}
	}
	if hostW > 40 {
		hostW = 40
	}

	var b strings.Builder
	b.WriteString("\033[H")
	put := func(s string) { b.WriteString(fitWidth(s, cols) + "\033[K\n") }
	put(fmt.Sprintf("=== 행리스트: %d초 이상 전송 중이거나 완료된 호스트 ===  경과 %s", int(hangThreshold.Seconds()), fmtDuration(time.Since(monitorStart))))
	put(fmt.Sprintf("%s   전송 중 %d대 / 끝남 %d대", progressText, running, len(rows)-running))
	put("")
	if len(rows) == 0 {
		put(fmt.Sprintf("  (%d초 이상 걸린 호스트가 아직 없습니다)", int(hangThreshold.Seconds())))
	} else {
		put("  " + padRight("호스트명", hostW) + "  " + padRight("상태", 6) + "  진행시간")
		maxRows := lines - 6
		if maxRows < 1 {
			maxRows = 1
		}
		shown := rows
		if len(shown) > maxRows {
			shown = shown[:maxRows]
		}
		for _, r := range shown {
			state := "전송중"
			if r.done {
				state = "끝남"
			}
			put("  " + padRight(r.host, hostW) + "  " + padRight(state, 6) + "  " + fmtDuration(r.elapsed))
		}
		if len(rows) > len(shown) {
			put(fmt.Sprintf("  ... 외 %d대 (화면 높이만큼만 표시)", len(rows)-len(shown)))
		}
	}
	b.WriteString(fitWidth("(Enter: 원래 화면으로 돌아가기)", cols) + "\033[K\033[J")
	fmt.Fprint(os.Stderr, b.String())
}

func enterListLocked() {
	listActive = true
	fmt.Fprint(os.Stderr, "\033[?1049h")
	renderHangListLocked()
}

func leaveListLocked() {
	if !listActive {
		return
	}
	fmt.Fprint(os.Stderr, "\033[?1049l")
	listActive = false
	queued := pendingOut
	pendingOut = nil
	for _, p := range queued {
		emitLocked(p.w, p.s)
	}
	if progressOn {
		drawProgressLocked(true)
	}
}

func leaveListIfActive() {
	outMu.Lock()
	leaveListLocked()
	outMu.Unlock()
}

func startMonitorKeys() {
	go func() {
		buf := make([]byte, 1)
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil || n == 0 {
				return
			}
			if buf[0] != '\n' && buf[0] != '\r' {
				continue
			}
			outMu.Lock()
			if !monitorOn {
				outMu.Unlock()
				return
			}
			if listActive {
				leaveListLocked()
			} else {
				enterListLocked()
			}
			outMu.Unlock()
		}
	}()
}

var (
	cbreakRestore func()
	cursorHidden  bool
)

func restoreTerminal() {
	outMu.Lock()
	defer outMu.Unlock()
	monitorOn = false
	if listActive {
		fmt.Fprint(os.Stderr, "\033[?1049l")
		listActive = false
	}
	if cursorHidden {
		fmt.Fprint(os.Stderr, "\033[?25h")
		cursorHidden = false
	}
	if cbreakRestore != nil {
		cbreakRestore()
		cbreakRestore = nil
	}
}

type hostCtl struct {
	ctx      context.Context
	cancelFn context.CancelFunc
	mu       sync.Mutex
	conn     net.Conn
	canceled bool
}

func (c *hostCtl) cancel() {
	c.mu.Lock()
	c.canceled = true
	conn := c.conn
	c.mu.Unlock()
	c.cancelFn()
	if conn != nil {
		conn.Close()
	}
}

func (c *hostCtl) wasCanceled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.canceled
}

func (c *hostCtl) setConn(conn net.Conn) {
	c.mu.Lock()
	c.conn = conn
	canceled := c.canceled
	c.mu.Unlock()
	if canceled {
		conn.Close()
	}
}

var (
	activeMu      sync.Mutex
	activeHosts   = map[string]*hostCtl{}
	abortCh       = make(chan struct{})
	abortOnce     sync.Once
	aborted       int32
	notRunCount   int64
	canceledMu    sync.Mutex
	canceledHosts []string
)

func resetExecState() {
	activeMu.Lock()
	activeHosts = map[string]*hostCtl{}
	activeMu.Unlock()
	timingMu.Lock()
	hostTimes = map[string]*hostTiming{}
	timingMu.Unlock()
	canceledMu.Lock()
	canceledHosts = nil
	canceledMu.Unlock()
	abortCh = make(chan struct{})
	abortOnce = sync.Once{}
	atomic.StoreInt32(&aborted, 0)
	atomic.StoreInt64(&notRunCount, 0)
}

func registerHost(host string) *hostCtl {
	ctx, cancel := context.WithCancel(context.Background())
	c := &hostCtl{ctx: ctx, cancelFn: cancel}
	activeMu.Lock()
	activeHosts[host] = c
	activeMu.Unlock()
	timingMu.Lock()
	hostTimes[host] = &hostTiming{start: time.Now()}
	timingMu.Unlock()
	return c
}

func unregisterHost(host string, c *hostCtl) {
	timingMu.Lock()
	if t := hostTimes[host]; t != nil {
		t.end = time.Now()
	}
	timingMu.Unlock()
	activeMu.Lock()
	delete(activeHosts, host)
	activeMu.Unlock()
	c.cancelFn()
}

func cancelActiveHosts() int {
	activeMu.Lock()
	defer activeMu.Unlock()
	for _, c := range activeHosts {
		c.cancel()
	}
	return len(activeHosts)
}

func abortAll() {
	abortOnce.Do(func() {
		atomic.StoreInt32(&aborted, 1)
		close(abortCh)
	})
	cancelActiveHosts()
}

func handleCanceled(host string) {
	emit(os.Stderr, colorize(colorYellow, fmt.Sprintf("%s: 사용자 취소", host))+"\n")
	canceledMu.Lock()
	canceledHosts = append(canceledHosts, host)
	canceledMu.Unlock()
}

var interruptOnce sync.Once

func startInterruptHandler() {
	interruptOnce.Do(func() {
		sigCh := make(chan os.Signal, 8)
		signal.Notify(sigCh, os.Interrupt)
		go func() {
			count := 0
			var last time.Time
			for range sigCh {
				now := time.Now()
				if count > 0 && now.Sub(last) > time.Second {
					count = 0
				}
				count++
				last = now
				leaveListIfActive()
				switch {
				case count == 1:
					activeMu.Lock()
					var names []string
					for h := range activeHosts {
						names = append(names, h)
					}
					activeMu.Unlock()
					sort.Strings(names)
					emit(os.Stderr, fmt.Sprintf("\n[Ctrl+C] 진행 중 %d대: %s\n         1초 내 한 번 더: 현재 걸린 호스트 취소 후 계속 / 그 뒤 1초 내 한 번 더: 전체 중단\n", len(names), strings.Join(compressHosts(names), ",")))
				case count == 2:
					n := cancelActiveHosts()
					emit(os.Stderr, fmt.Sprintf("\n[Ctrl+C x2] 현재 진행 중인 %d대를 취소하고 다음 호스트를 계속 진행합니다.\n", n))
				case count == 3:
					emit(os.Stderr, "\n[Ctrl+C x3] 전체 작업을 중단합니다. 지금까지의 결과로 마무리합니다.\n")
					abortAll()
				default:
					restoreTerminal()
					os.Exit(130)
				}
			}
		}()
	})
}

func startTerminalGuard() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		s := <-ch
		restoreTerminal()
		if s == syscall.SIGHUP {
			os.Exit(129)
		}
		os.Exit(143)
	}()
}

func progressLabel(c, total int64) string {
	pct := int64(0)
	if total > 0 {
		pct = c * 100 / total
	}
	text := fmt.Sprintf("진행: %d/%d (%d%%)", c, total, pct)
	if monitorOn {
		text += fmt.Sprintf("  [Enter: 행리스트보기 - %d초 이상 실행 중 %d대]", int(hangThreshold.Seconds()), countHangRunning())
	}
	return text
}

// printBunched는 clush -b와 동일하게 결과 본문이 같은 호스트끼리 묶어 출력한다.
func printBunched(hosts []string, outputs map[string]string) {
	type group struct {
		text  string
		hosts []string
	}
	var groups []*group
	seen := map[string]*group{}

	for _, h := range hosts {
		text, ok := outputs[h]
		if !ok || text == "" {
			continue
		}
		g, exists := seen[text]
		if !exists {
			g = &group{text: text}
			seen[text] = g
			groups = append(groups, g)
		}
		g.hosts = append(g.hosts, h)
	}

	divider := strings.Repeat("-", 20)
	for _, g := range groups {
		fmt.Println(colorizeOut(colorCyanB, divider))
		fmt.Println(colorizeOut(colorCyanB, strings.Join(compressHosts(g.hosts), ",")))
		fmt.Println(colorizeOut(colorCyanB, divider))
		fmt.Println(g.text)
	}
}

func printUnreachableGroup(failedHosts, refusedHosts []string) {
	unreachable := append(append([]string{}, failedHosts...), refusedHosts...)
	if len(unreachable) == 0 {
		return
	}
	divider := strings.Repeat("-", 20)
	fmt.Fprintln(os.Stderr, colorize(colorRed, divider))
	fmt.Fprintln(os.Stderr, colorize(colorRed, strings.Join(compressHosts(unreachable), ",")))
	fmt.Fprintln(os.Stderr, colorize(colorRed, divider))
	fmt.Fprintln(os.Stderr, colorize(colorRed, "접속불가 (Timeout/Refused/인증실패)"))
}
