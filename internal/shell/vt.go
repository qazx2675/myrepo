package shell

import (
	"strconv"
	"strings"
)

// 하위 셸 출력에서 gosh 가 알아야 하는 것만 골라내는 VT 파서.
//  - OSC 7766 표지(프롬프트 시작/끝, PATH)는 화면에 내보내지 않고 이벤트로 돌려준다.
//  - CSI 는 통째로 모아 Alt-Screen 진입/해제, 스크롤 영역(DECSTBM) 설정을 알아챈다.

const markerPrefix = "7766;"

type segKind int

const (
	segText segKind = iota // 일반 글자
	segCtrl                // 제어 문자·제어열 (그대로 내보냄)
)

type vtHandler interface {
	onSeg(b []byte, k segKind)
	onMarker(payload string)
	onCSI(seq []byte, params string, private byte, final byte) []byte // 바꿀 제어열 (nil = 그대로)
	onRIS()
}

const (
	vGround = iota
	vEsc
	vCSI
	vOSC
	vOSCEsc
	vStr
	vStrEsc
	vCharset
)

type vtParser struct {
	state int
	seq   []byte // 진행 중인 제어열(ESC 포함)
	need  int    // UTF-8 한 글자가 끝나기까지 더 와야 하는 바이트 수
}

// char 는 글자 바이트를 세어 한 글자가 끝났는지 안다.
func (v *vtParser) char(c byte) {
	switch {
	case c < 0x80:
		v.need = 0
	case c < 0xc0:
		if v.need > 0 {
			v.need--
		}
	case c < 0xe0:
		v.need = 1
	case c < 0xf0:
		v.need = 2
	default:
		v.need = 3
	}
}

// inGround 는 제어열 중간이 아닌지 알려준다.
func (v *vtParser) inGround() bool { return v.state == vGround }

func (v *vtParser) feed(p []byte, h vtHandler) {
	start := -1 // 일반 글자 구간 시작
	flushText := func(i int) {
		if start >= 0 && i > start {
			h.onSeg(p[start:i], segText)
		}
		start = -1
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch v.state {
		case vGround:
			v.char(c)
			if c == 0x1b {
				flushText(i)
				v.state = vEsc
				v.seq = append(v.seq[:0], c)
				continue
			}
			if c < 0x20 || c == 0x7f {
				flushText(i)
				h.onSeg(p[i:i+1], segCtrl)
				continue
			}
			if start < 0 {
				start = i
			}
		case vEsc:
			v.seq = append(v.seq, c)
			switch c {
			case '[':
				v.state = vCSI
			case ']':
				v.state = vOSC
			case 'P', '_', '^', 'X':
				v.state = vStr
			case '(', ')', '*', '+', '#', '%', ' ':
				v.state = vCharset
			case 'c':
				v.state = vGround
				h.onSeg(v.seq, segCtrl)
				h.onRIS()
			default:
				v.state = vGround
				h.onSeg(v.seq, segCtrl)
			}
		case vCSI:
			v.seq = append(v.seq, c)
			if c >= 0x40 && c <= 0x7e {
				v.state = vGround
				body := string(v.seq[2 : len(v.seq)-1])
				var priv byte
				if len(body) > 0 && (body[0] == '?' || body[0] == '>' || body[0] == '<' || body[0] == '=') {
					priv = body[0]
					body = body[1:]
				}
				if rep := h.onCSI(v.seq, body, priv, c); rep != nil {
					h.onSeg(rep, segCtrl)
				} else {
					h.onSeg(v.seq, segCtrl)
				}
			} else if len(v.seq) > 512 {
				v.state = vGround
				h.onSeg(v.seq, segCtrl)
			}
		case vOSC:
			if c == 0x07 {
				v.endOSC(h, "\x07")
			} else if c == 0x1b {
				v.state = vOSCEsc
			} else {
				v.seq = append(v.seq, c)
				if len(v.seq) > 16384 {
					v.state = vGround
					h.onSeg(v.seq, segCtrl)
				}
			}
		case vOSCEsc:
			if c == '\\' {
				v.endOSC(h, "\x1b\\")
			} else {
				v.seq = append(v.seq, 0x1b, c)
				v.state = vOSC
			}
		case vStr:
			v.seq = append(v.seq, c)
			if c == 0x1b {
				v.state = vStrEsc
			} else if len(v.seq) > 16384 {
				v.state = vGround
				h.onSeg(v.seq, segCtrl)
			}
		case vStrEsc:
			v.seq = append(v.seq, c)
			if c == '\\' {
				v.state = vGround
				h.onSeg(v.seq, segCtrl)
			} else {
				v.state = vStr
			}
		case vCharset:
			v.seq = append(v.seq, c)
			v.state = vGround
			h.onSeg(v.seq, segCtrl)
		}
	}
	if v.state == vGround {
		flushText(len(p))
	} else if start >= 0 {
		flushText(len(p))
	}
}

func (v *vtParser) endOSC(h vtHandler, term string) {
	v.state = vGround
	body := string(v.seq[2:])
	if strings.HasPrefix(body, markerPrefix) {
		h.onMarker(body[len(markerPrefix):])
		return
	}
	out := append(append([]byte(nil), v.seq...), term...)
	h.onSeg(out, segCtrl)
}

// parseParams 는 "1;24" 를 정수 목록으로 바꾼다. 빈 값은 0.
func parseParams(s string) []int {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ";")
	out := make([]int, len(parts))
	for i, p := range parts {
		out[i], _ = strconv.Atoi(p)
	}
	return out
}
