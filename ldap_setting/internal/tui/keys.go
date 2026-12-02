package tui

import (
	"bytes"
	"time"
	"unicode/utf8"
)

// Key 는 해석한 키의 종류입니다.
type Key int

const (
	KeyText   Key = iota // Text 에 입력한 글자
	KeyPaste             // Text 에 붙여넣은 내용(검사하기 전)
	KeyReject            // 받지 않은 입력. Text 에 이유
	KeyEnter
	KeyTab
	KeyShiftTab
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPgUp
	KeyPgDn
	KeyBackspace
	KeyDelete
	KeyEsc
	KeyCtrlC
	KeyAdd     // Ctrl+N
	KeyRemove  // Ctrl+D
	KeyFill    // Ctrl+F
	KeyRedraw  // Ctrl+L
	KeyControl // 쓰지 않는 제어 키(Ctrl+Z 등)
)

// Event 는 키 하나, 한꺼번에 들어온 글자, 또는 붙여넣기 하나입니다.
type Event struct {
	Key  Key
	Text string
}

const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
	pasteMax   = 64 * 1024
	seqMax     = 32

	escWait  = 150 * time.Millisecond // 단독 Esc 로 볼 때까지 기다리는 시간
	tailWait = time.Second            // 덜 온 이스케이프 열, 한글, 붙여넣기의 나머지를 기다리는 시간
)

const (
	msgMultiLine = "여러 줄이나 제어문자가 함께 들어와 입력하지 않았습니다. 값 한 개만 한 줄로 복사해 붙여넣으십시오"
	msgBroken    = "깨진 글자가 들어와 입력하지 않았습니다. 터미널의 문자 설정(UTF-8)을 확인하십시오"
	msgPasteBig  = "붙여넣은 내용이 너무 길어 입력하지 않았습니다"
	msgPasteCut  = "붙여넣기가 끝까지 오지 않아 입력하지 않았습니다. 다시 붙여넣으십시오"
)

// Decoder 는 터미널에서 읽은 바이트를 키로 나눕니다. 나뉘어 도착한 이스케이프 열과 UTF-8 글자는 이어 붙입니다.
type Decoder struct {
	buf     []byte // 아직 끝까지 오지 않은 부분
	inPaste bool
	paste   []byte
	tooBig  bool
}

// Wait 는 나머지를 기다릴 시간입니다. 0 이면 기다릴 것이 없습니다.
func (d *Decoder) Wait() time.Duration {
	switch {
	case d.inPaste:
		return tailWait
	case len(d.buf) == 0:
		return 0
	case len(d.buf) == 1 && d.buf[0] == 0x1b:
		return escWait
	}
	return tailWait
}

// Flush 는 기다려도 나머지가 오지 않았을 때 부릅니다.
func (d *Decoder) Flush() []Event {
	buf, inPaste := d.buf, d.inPaste
	*d = Decoder{}
	switch {
	case inPaste:
		return []Event{{KeyReject, msgPasteCut}}
	case len(buf) == 1 && buf[0] == 0x1b:
		return []Event{{Key: KeyEsc}}
	case len(buf) > 0 && buf[0] != 0x1b:
		return []Event{{KeyReject, msgBroken}}
	}
	return nil
}

// Feed 는 한 번에 읽은 바이트를 해석합니다.
//
// 한 번에 들어온 글자 뒤에 줄바꿈이나 제어문자가 있고 그 뒤에 글자가 또 있으면, 터미널이 표시해 주지 않은
// 여러 줄 붙여넣기로 보고 그 덩어리를 모두 버립니다(Enter 로 실행되는 것을 막음).
func (d *Decoder) Feed(b []byte) []Event {
	d.buf = append(d.buf, b...)
	var out, seg []Event
	flush := func() {
		out = append(out, checkBurst(seg)...)
		seg = nil
	}
	for len(d.buf) > 0 {
		if d.inPaste {
			i := bytes.Index(d.buf, []byte(pasteEnd))
			n := i
			if i < 0 {
				n = partialEnd(d.buf)
			}
			if len(d.paste)+n > pasteMax {
				d.tooBig = true
			}
			if !d.tooBig {
				d.paste = append(d.paste, d.buf[:n]...)
			}
			d.buf = d.buf[n:]
			if i < 0 {
				break
			}
			d.buf = d.buf[len(pasteEnd):]
			if d.tooBig {
				seg = append(seg, Event{KeyReject, msgPasteBig})
			} else {
				seg = append(seg, Event{KeyPaste, string(d.paste)})
			}
			d.inPaste, d.paste, d.tooBig = false, nil, false
			flush()
			continue
		}
		ev, n, state := next(d.buf)
		if state == needMore {
			break
		}
		d.buf = d.buf[n:]
		switch state {
		case sequence:
			flush()
			out = append(out, ev)
		case pasteBegin:
			flush()
			d.inPaste = true
		case ignored:
			flush()
		default:
			if k := len(seg) - 1; ev.Key == KeyText && k >= 0 && seg[k].Key == KeyText {
				seg[k].Text += ev.Text
			} else {
				seg = append(seg, ev)
			}
		}
	}
	flush()
	if len(d.buf) == 0 {
		d.buf = nil
	}
	return out
}

// partialEnd 는 버퍼 끝에 걸린 pasteEnd 의 앞부분을 남기고 옮길 수 있는 바이트 수입니다.
func partialEnd(b []byte) int {
	for n := len(pasteEnd) - 1; n > 0; n-- {
		if bytes.HasSuffix(b, []byte(pasteEnd[:n])) {
			return len(b) - n
		}
	}
	return len(b)
}

func checkBurst(seg []Event) []Event {
	text, control := false, false
	for _, e := range seg {
		if e.Key == KeyReject { // 깨진 글자나 너무 긴 붙여넣기와 함께 들어온 글자도 넣지 않습니다.
			return []Event{e}
		}
	}
	for _, e := range seg {
		switch e.Key {
		case KeyText:
			if control {
				return []Event{{KeyReject, msgMultiLine}}
			}
			text = true
		case KeyBackspace, KeyPaste:
		case KeyEnter, KeyTab:
			control = true
		default: // Ctrl 키
			if text {
				return []Event{{KeyReject, msgMultiLine}}
			}
			control = true
		}
	}
	return seg
}

type nextState int

const (
	plain      nextState = iota // 글자나 제어 키
	sequence                    // 방향키 등
	ignored                     // 모르는 이스케이프 열
	pasteBegin                  // 붙여넣기 시작
	needMore                    // 나머지가 더 와야 함
)

// next 는 버퍼 앞의 키 하나와 쓴 바이트 수를 돌려줍니다.
func next(b []byte) (Event, int, nextState) {
	switch c := b[0]; {
	case c == 0x1b:
		return nextEscape(b)
	case c == '\r' || c == '\n':
		return Event{Key: KeyEnter}, 1, plain
	case c == '\t':
		return Event{Key: KeyTab}, 1, plain
	case c == 0x7f || c == 0x08:
		return Event{Key: KeyBackspace}, 1, plain
	case c == 0x03:
		return Event{Key: KeyCtrlC}, 1, plain
	case c == 0x0e:
		return Event{Key: KeyAdd}, 1, plain
	case c == 0x04:
		return Event{Key: KeyRemove}, 1, plain
	case c == 0x06:
		return Event{Key: KeyFill}, 1, plain
	case c == 0x0c:
		return Event{Key: KeyRedraw}, 1, plain
	case c < 0x20:
		return Event{Key: KeyControl}, 1, plain
	}
	if !utf8.FullRune(b) {
		return Event{}, 0, needMore
	}
	r, n := utf8.DecodeRune(b)
	if r == utf8.RuneError && n == 1 {
		return Event{KeyReject, msgBroken}, 1, plain
	}
	return Event{KeyText, string(b[:n])}, n, plain
}

func nextEscape(b []byte) (Event, int, nextState) {
	if len(b) == 1 {
		return Event{}, 0, needMore
	}
	switch {
	case b[1] == 0x1b:
		return Event{Key: KeyEsc}, 1, sequence
	case b[1] < 0x20 || b[1] == 0x7f:
		return Event{Key: KeyEsc}, 1, sequence
	case b[1] != '[' && b[1] != 'O': // Alt+글자
		if !utf8.FullRune(b[1:]) {
			return Event{}, 0, needMore
		}
		_, n := utf8.DecodeRune(b[1:])
		return Event{}, 1 + n, ignored
	}
	j := 2
	if b[1] == '[' {
		for j < len(b) && b[j] >= 0x20 && b[j] <= 0x3f {
			j++
		}
	}
	if j > seqMax {
		return Event{}, j, ignored
	}
	if j == len(b) {
		return Event{}, 0, needMore
	}
	if b[j] < 0x40 || b[j] > 0x7e { // 중간에 끊긴 열. 끊은 바이트는 다음에 해석합니다.
		return Event{}, j, ignored
	}
	if string(b[:j+1]) == pasteStart {
		return Event{}, j + 1, pasteBegin
	}
	arg := string(b[2:j])
	key, ok := map[byte]Key{'A': KeyUp, 'B': KeyDown, 'C': KeyRight, 'D': KeyLeft,
		'H': KeyHome, 'F': KeyEnd, 'Z': KeyShiftTab}[b[j]]
	if b[j] == '~' {
		key, ok = map[string]Key{"1": KeyHome, "7": KeyHome, "4": KeyEnd, "8": KeyEnd,
			"3": KeyDelete, "5": KeyPgUp, "6": KeyPgDn}[arg]
	}
	if b[1] == 'O' && b[j] == 'M' { // 숫자 키패드의 Enter
		key, ok = KeyEnter, true
	}
	if !ok {
		return Event{}, j + 1, ignored
	}
	return Event{Key: key}, j + 1, sequence
}
