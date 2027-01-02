package shell

import (
	"os"
	"strconv"
	"strings"
	"time"

	"gosh/internal/sess"
)

// 다른 창의 gosh -split 이 이 창을 찾을 때의 표시 (부탁을 주고받는 법은 internal/sess/find.go).
//
// 화면은 색을 통째로 뒤집었다 되돌린다(DECSCNM): 글자를 하나도 쓰지 않아 vim 이나 명령이 도는 중에도 깨지지 않는다.
// 제목은 탭 이름과 창 목록에도 보이므로, 가려진 창과 다른 탭도 알아볼 수 있다.

const (
	hereStep  = 400 * time.Millisecond
	hereFlash = 6  // 켜고 끄기 세 번 (안 보이는 데 있는 창은 제목과 같은 동안)
	hereSteps = 25 // 제목은 10초
	HereMsg   = "다른 창에서 찾은 창입니다"
)

// HereTitles 는 표시하는 동안 번갈아 보이는 제목이다. 창 목록에서 찾을 때도 쓰므로 여느 제목에 없을 기호를 넣는다.
var HereTitles = []string{"● 이 창", "○ 이 창"}

// Here 는 표시 하나의 진행이다.
type Here struct {
	n    int // 남은 걸음
	at   time.Time
	long bool // 끝까지 깜빡인다
}

// On 은 표시하는 중인지이다.
func (h *Here) On() bool { return h.n > 0 }

// Start 는 표시를 처음부터 시작한다.
func (h *Here) Start() { h.n, h.at, h.long = hereSteps+1, time.Now(), false }

// Long 은 하고 있는 표시를 끝까지 깜빡이게 한다. 그새 끝났으면 다시 시작하지 않는다.
func (h *Here) Long() { h.long = h.On() }

// End 는 다음 걸음에서 끝나게 한다 (그 창에서 키를 쳤다).
func (h *Here) End() {
	if h.n > 1 {
		h.n, h.at = 1, time.Now()
	}
}

// At 은 다음 걸음의 시각이다.
func (h *Here) At() time.Time {
	if h.n == 0 {
		return time.Time{}
	}
	return h.at
}

// Step 은 때가 되었으면 터미널에 보낼 제어열을 돌려준다. title 은 끝날 때 되돌릴 제목 제어열이다.
func (h *Here) Step(now time.Time, title string) string {
	if h.n == 0 || now.Before(h.at) {
		return ""
	}
	i := hereSteps + 1 - h.n
	if h.n--; h.n == 0 {
		return h.Stop(title)
	}
	h.at = now.Add(hereStep)
	b := ""
	if i == 0 {
		b = "\x1b[22;2t" // 제목을 쌓아 둔다 (xterm, 새 VTE)
	}
	if h.long || i < hereFlash {
		b += [2]string{"\x1b[?5h", "\x1b[?5l"}[i%2]
	}
	return b + "\x1b]2;" + HereTitles[i%2] + "\x07"
}

// Stop 은 화면 색과 제목을 되돌린다.
func (h *Here) Stop(title string) string {
	h.n = 0
	if title == "" {
		title = bareTitle(os.Getenv)
	}
	return "\x1b[?5l\x1b[23;2t" + title
}

// bareTitle 은 프로그램이 정한 제목을 모를 때 되돌릴 제목이다.
func bareTitle(env func(string) string) string {
	v, _ := strconv.Atoi(env("VTE_VERSION"))
	switch {
	case v > 0 && v < titleStack:
		return "\x1b]2;\x07" // 쌓아 둔 제목이 없는 VTE. 비우면 GNOME Terminal 은 처음 제목으로 돌아간다
	case v > 0 || env("XTERM_VERSION") != "":
		return ""
	}
	h, _ := os.Hostname()
	u := env("USER")
	if u == "" {
		u = "gosh"
	}
	return "\x1b]2;" + u + "@" + strings.SplitN(h, ".", 2)[0] + "\x07"
}

// titleStack 은 제목을 쌓아 두는 VTE 의 첫 판이다.
const titleStack = 5300

// IsTitle 은 b 가 창 제목을 정하는 제어열인지이다.
func IsTitle(b []byte) bool {
	return len(b) > 4 && b[1] == ']' && (b[2] == '0' || b[2] == '2') && b[3] == ';'
}

// Touched 는 b 에 사람이 이 창에서 키를 치거나 누른 것이 들어 있는지이다. 창으로 옮겨 오기만 해도 오는 것(초점 알림,
// 마우스가 지나간 것)과 터미널이 프로그램에 한 대답은 아니다: 찾아온 사람이 보기 전에 표시가 끝나면 안 된다.
func Touched(b []byte) bool {
	for len(b) > 0 {
		if len(b) < 3 || b[0] != 0x1b || b[1] != '[' {
			return true
		}
		i := 2
		for i < len(b) && (b[i] < 0x40 || b[i] > 0x7e) {
			i++
		}
		if i == len(b) {
			return true
		}
		switch arg := string(b[2:i]); {
		case arg == "" && (b[i] == 'I' || b[i] == 'O'):
		case b[i] == 'c' && (strings.HasPrefix(arg, "?") || strings.HasPrefix(arg, ">")):
		case b[i] == 'M' && strings.HasPrefix(arg, "<"):
			if n, err := strconv.Atoi(strings.SplitN(arg[1:], ";", 2)[0]); err != nil || n&(64|32|3) != 32|3 {
				return true
			}
		default:
			return true
		}
		b = b[i+1:]
	}
	return false
}

// winch 는 크기가 바뀌었거나 다른 창이 이 창을 찾을 때 온다.
func (s *Session) winch() {
	if req, ok := sess.Asked(); ok {
		switch req {
		case sess.FindOn:
			s.here.Start()
			s.setStatusMsg(HereMsg, hereSteps*hereStep)
		case sess.FindLong:
			s.here.Long()
		default:
			s.hereEnd()
		}
		s.hereTick()
		if r, c, err := getWinsize(s.ttyFd); err == nil && r == s.rows && c == s.cols {
			s.afterOutput()
			return
		}
	}
	s.resize()
}

func (s *Session) hereTick() {
	if s.here.On() && s.between() {
		s.out.WriteString(s.here.Step(time.Now(), s.title))
	}
}

// hereEnd 는 이 창에서 키를 치면 표시를 그만둔다.
func (s *Session) hereEnd() {
	if s.here.On() {
		s.here.End()
		if s.statusMsg == HereMsg {
			s.statusUntil = time.Now()
		}
	}
}
