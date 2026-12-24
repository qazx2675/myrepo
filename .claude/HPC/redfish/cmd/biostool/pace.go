package main

// pace.go — 실행 중에 동시 실행 수(한꺼번에 접속하는 서버 수)를 바꿉니다. 두 툴이 같이 씁니다.
//
//	[접속·조회] 37/120대 · 정상 30 · 실패 7 · 경과 00:41 · 동시 100/최대 300  (+/- 또는 숫자+Enter 로 변경)
//
// 서버를 여러 대 처리하는 곳은 모두 hostPool 로 자리를 얻고(acquire) 돌려줍니다(release). 수를 줄이면 이미 접속한 서버는 끝까지
// 처리하고 새 서버만 덜 시작합니다. 바꾼 수는 그 실행의 다음 단계에도 그대로 쓰고, bios.conf 는 바꾸지 않습니다.
// 처음 몇 대를 한 대씩 확인하는 단계(계정 잠금 방지)와 cron·-auto 에는 영향이 없습니다.
//
// 열린 파일 수 한도(ulimit -n)가 허용하는 수보다 크게는 올라가지 않고, 올리는 방법을 알려 줍니다 (pace_files.go).
//
// 키는 화면(TUI)에서는 TUI 가 받아 paceKey 로 넘기고, 줄 단위 명령에서는 표준입력이 터미널이고 앞(foreground)에서 돌 때만
// 처리하는 동안 직접 읽습니다 (pace_linux.go). 처리가 끝나면 터미널을 원래대로 돌려놓습니다.

import (
	"fmt"
	"strconv"
	"sync"
)

const paceHelp = "  (+/- 또는 숫자+Enter 로 변경)"

const (
	paceStart = 100 // 처음 동시 실행 수. bios.conf 로는 이보다 낮게만 시작한다 (-j 로 직접 적으면 그 수)
	paceMax   = 300 // 실행 중에 올릴 수 있는 상한 (계정 명령 -j 의 상한과 같음)
)

// paceState 는 이 프로그램의 동시 실행 수입니다 (처리하는 단계는 한 번에 하나).
var pace = struct {
	sync.Mutex
	pool *hostPool
	user int    // 실행 중에 정한 수 (0 = 바꾸지 않음)
	buf  string // 입력 중인 숫자
	keys bool   // 줄 단위 명령에서 키를 받는 중
	tui  bool   // 화면(TUI)이 열려 있음 — 키는 TUI 가 받음
	off  bool   // 키를 받지 않음 (-auto, cron)
	why  string // 더 올라가지 않은 까닭 (진행 줄에 짧게)
	note *fileNote
}{}

// hostPool 은 한 단계의 동시 실행 자리입니다.
type hostPool struct {
	limit, max, running int
	files               int  // 열린 파일 수 한도가 허용하는 최대
	per                 int  // 서버 한 대에 한꺼번에 여는 연결 수
	warm                bool // 처음 몇 대를 한 대씩 확인하는 중
	cond                *sync.Cond
	stopKeys            func()
	prev                *hostPool
}

// newPool 은 n 대를 처리할 자리를 만듭니다. 끝나면 done 을 부릅니다.
func newPool(workers, n int) *hostPool { return newPoolPer(workers, n, connPerHost) }

// newPoolPer 는 서버 한 대에 연결을 per 개까지 여는 단계의 자리입니다.
func newPoolPer(workers, n, per int) *hostPool {
	if workers < 1 {
		workers = 1
	}
	p := &hostPool{limit: workers, max: paceMax, per: per}
	if workers > p.max {
		p.max = workers
	}
	p.files = fileCap(openFiles(), per)
	pace.Lock()
	defer pace.Unlock()
	p.cond = sync.NewCond(&pace.Mutex)
	if pace.user > 0 {
		p.limit = pace.user
	}
	pace.why = ""
	if p.limit > p.files {
		if n > p.files {
			p.limit = p.hold(p.limit, true)
		} else { // 대상이 그보다 적으면 낮춰도 달라지는 것이 없으므로 알리지 않는다
			p.limit = p.files
		}
	}
	p.prev, pace.pool, pace.buf = pace.pool, p, ""
	if n > 1 && !pace.tui && !pace.off && p.prev == nil {
		if p.stopKeys = paceListen(); p.stopKeys != nil {
			pace.keys = true
		}
	}
	return p
}

// acquire 는 자리가 날 때까지 기다립니다.
func (p *hostPool) acquire() {
	pace.Lock()
	for p.running >= p.limit {
		p.cond.Wait()
	}
	p.running++
	pace.Unlock()
}

func (p *hostPool) release() {
	pace.Lock()
	p.running--
	p.cond.Broadcast()
	pace.Unlock()
}

func (p *hostPool) setWarm(on bool) {
	pace.Lock()
	p.warm = on
	pace.Unlock()
}

// done 은 이 단계를 끝내고 터미널을 되돌립니다.
func (p *hostPool) done() {
	pace.Lock()
	pace.pool, pace.buf = p.prev, ""
	stop := p.stopKeys
	p.stopKeys = nil
	if stop != nil {
		pace.keys = false
	}
	pace.Unlock()
	if stop != nil {
		stop()
	}
}

// paceStep 은 + 나 - 를 한 번 눌렀을 때의 새 수입니다 (10 까지 1, 50 까지 5, 그 위는 10 씩).
func paceStep(n int, up bool) int {
	ref := n
	if !up {
		ref--
	}
	s := 10
	if ref < 10 {
		s = 1
	} else if ref < 50 {
		s = 5
	}
	if up {
		return (n/s + 1) * s
	}
	return (n - 1) / s * s
}

const (
	paceEnter = '\r'
	paceEsc   = 0x1b
	paceBack  = 0x7f
)

// paceKey 는 키 하나를 처리합니다. 동시 실행 수에 쓰는 키면 true 입니다 (Enter·Esc·Backspace 는 숫자를 입력하는 중일 때만).
func paceKey(r rune) bool {
	pace.Lock()
	defer pace.Unlock()
	p := pace.pool
	if p == nil {
		return false
	}
	set := func(n int) {
		if n < 1 {
			n = 1
		}
		pace.why = ""
		if n > p.max {
			n, pace.why = p.max, "더 올릴 수 없음"
		}
		if n > p.files {
			n = p.hold(n, false)
		}
		p.limit, pace.user, pace.buf = n, n, ""
		p.cond.Broadcast()
	}
	switch {
	case r == '+' || r == '=':
		set(paceStep(p.limit, true))
	case r == '-' || r == '_':
		set(paceStep(p.limit, false))
	case r >= '0' && r <= '9':
		if len(pace.buf) < 3 && (pace.buf != "" || r != '0') {
			pace.buf += string(r)
		}
	case pace.buf == "":
		return false
	case r == paceEnter || r == '\n':
		n, _ := strconv.Atoi(pace.buf)
		set(n)
	case r == paceEsc:
		pace.buf = ""
	case r == paceBack || r == '\b':
		pace.buf = pace.buf[:len(pace.buf)-1]
	default:
		return false
	}
	return true
}

// paceText 는 진행 줄 끝에 붙일 글입니다. 바꿀 수 없는 실행이면 "" 입니다.
func paceText() string {
	pace.Lock()
	defer pace.Unlock()
	p := pace.pool
	if p == nil || !pace.keys && !pace.tui {
		return ""
	}
	top := p.top()
	s := fmt.Sprintf(" · 동시 %d/최대 %d", p.limit, top)
	if p.warm {
		s = fmt.Sprintf(" · 동시 1 (첫 확인 뒤 %d)/최대 %d", p.limit, top)
	}
	switch {
	case pace.buf != "":
		s += " → " + pace.buf + "_ (Enter)"
	case pace.why != "":
		s += " (" + pace.why + ")"
	case pace.keys:
		s += paceHelp
	}
	return s
}

// top 은 지금 올릴 수 있는 최대입니다.
func (p *hostPool) top() int {
	if p.files < p.max {
		return p.files
	}
	return p.max
}

// paceTop 은 지금 올릴 수 있는 최대입니다. 0 이면 바꿀 수 없는 때입니다 (TUI 의 키 안내).
func paceTop() int {
	pace.Lock()
	defer pace.Unlock()
	if pace.pool == nil {
		return 0
	}
	return pace.pool.top()
}

func setPaceTUI(on bool) {
	pace.Lock()
	pace.tui = on
	pace.Unlock()
}

func paceKeysOff() {
	pace.Lock()
	pace.off = true
	pace.Unlock()
}
