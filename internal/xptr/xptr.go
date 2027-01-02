// Package xptr 는 X 서버에 마우스 자리만 묻는다. 창을 만들거나 글자를 읽거나 키를 받지 않는다.
// 외부 라이브러리 없이 X11 접속 인사, QueryPointer, XInput2 의 움직임 알림만 쓴다.
package xptr

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const wait = time.Second

var le = binary.LittleEndian

// Conn 은 X 서버와의 접속이다.
type Conn struct {
	Moved func() // Watch 한 뒤 마우스가 움직이면 한 번 부른다

	c    net.Conn
	root uint32
	xi   byte // XInput2 의 요청 번호. 없으면 0
	on   int32
	rep  chan []byte
	mu   sync.Mutex
	seq  uint16
}

// Pos 는 화면 전체에서의 마우스 자리(픽셀)다.
type Pos struct {
	X, Y int
	Down bool // 마우스 단추를 누르고 있다
}

// Dial 은 DISPLAY 의 X 서버에 접속한다.
func Dial(display string, moved func()) (*Conn, error) {
	i := strings.LastIndexByte(display, ':')
	if i < 0 {
		return nil, errors.New("DISPLAY 없음")
	}
	host, num := display[:i], display[i+1:]
	if j := strings.IndexByte(num, '.'); j >= 0 {
		num = num[:j]
	}
	n, err := strconv.Atoi(num)
	if err != nil || n < 0 || n > 59535 {
		return nil, errors.New("DISPLAY 모양이 다름")
	}
	dial := func() (net.Conn, error) {
		if host == "" || host == "unix" {
			p := "/tmp/.X11-unix/X" + num
			if c, err := net.DialTimeout("unix", p, wait); err == nil {
				return c, nil
			}
			return net.DialTimeout("unix", "@"+p, wait)
		}
		return net.DialTimeout("tcp", net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(6000+n)), wait)
	}
	for _, k := range append(cookies(host, num), nil) {
		c, err := dial()
		if err != nil {
			return nil, err
		}
		root, err := hello(c, k)
		if err == nil {
			c.SetDeadline(time.Time{})
			x := &Conn{Moved: moved, c: c, root: root, rep: make(chan []byte, 4)}
			go x.reader()
			x.findXI()
			return x, nil
		}
		c.Close()
	}
	return nil, errors.New("X 서버가 접속을 받지 않음")
}

func (x *Conn) Close() { x.c.Close() }

func pad(n int) int { return (n + 3) &^ 3 }

func hello(c net.Conn, key []byte) (uint32, error) {
	name := ""
	if key != nil {
		name = "MIT-MAGIC-COOKIE-1"
	}
	b := make([]byte, 12+pad(len(name))+pad(len(key)))
	b[0] = 'l'
	le.PutUint16(b[2:], 11)
	le.PutUint16(b[6:], uint16(len(name)))
	le.PutUint16(b[8:], uint16(len(key)))
	copy(b[12:], name)
	copy(b[12+pad(len(name)):], key)
	c.SetDeadline(time.Now().Add(wait))
	if _, err := c.Write(b); err != nil {
		return 0, err
	}
	h := make([]byte, 8)
	if _, err := io.ReadFull(c, h); err != nil {
		return 0, err
	}
	r := make([]byte, 4*int(le.Uint16(h[6:])))
	if _, err := io.ReadFull(c, r); err != nil {
		return 0, err
	}
	if h[0] != 1 || len(r) < 32 {
		return 0, errors.New("거절")
	}
	i := 32 + pad(int(le.Uint16(r[16:]))) + 8*int(r[21])
	if r[20] == 0 || i+4 > len(r) {
		return 0, errors.New("화면 없음")
	}
	return le.Uint32(r[i:]), nil
}

// ask 는 요청 하나를 보내고 그 답을 기다린다.
func (x *Conn) ask(q []byte) ([]byte, error) {
	seq, err := x.send(q)
	if err != nil {
		return nil, err
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	for {
		select {
		case b, ok := <-x.rep:
			if !ok {
				return nil, errors.New("X 접속이 끊김")
			}
			if le.Uint16(b[2:]) != seq {
				continue // 늦게 온 지난 답
			}
			if b[0] != 1 {
				return nil, errors.New("X 오류")
			}
			return b, nil
		case <-t.C:
			return nil, errors.New("X 가 답하지 않음")
		}
	}
}

func (x *Conn) send(q []byte) (uint16, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	le.PutUint16(q[2:], uint16(len(q)/4))
	x.seq++
	x.c.SetWriteDeadline(time.Now().Add(wait))
	_, err := x.c.Write(q)
	return x.seq, err
}

func (x *Conn) reader() {
	defer close(x.rep)
	for {
		b := make([]byte, 32)
		if _, err := io.ReadFull(x.c, b); err != nil {
			return
		}
		if b[0] == 1 || b[0]&0x7f == 35 {
			if _, err := io.CopyN(io.Discard, x.c, 4*int64(le.Uint32(b[4:]))); err != nil {
				return
			}
		}
		switch {
		case b[0] < 2:
			select {
			case x.rep <- b:
			default:
			}
		case b[0]&0x7f == 35 && b[1] == x.xi && le.Uint16(b[8:]) == rawMotion:
			if atomic.CompareAndSwapInt32(&x.on, 1, 0) {
				x.selectRaw(0)
				x.Moved()
			}
		}
		// 그 밖은 모두에게 오는 알림이라 흘려보낸다
	}
}

const rawMotion = 17

// findXI 는 움직임을 알려 줄 수 있는 서버인지(XInput2) 본다.
func (x *Conn) findXI() {
	const name = "XInputExtension"
	q := make([]byte, 8+pad(len(name)))
	q[0] = 98
	le.PutUint16(q[4:], uint16(len(name)))
	copy(q[8:], name)
	b, err := x.ask(q)
	if err != nil || b[8] != 1 {
		return
	}
	xi := b[9]
	if b, err = x.ask([]byte{xi, 47, 0, 0, 2, 0, 0, 0}); err == nil && le.Uint16(b[8:]) >= 2 {
		x.xi = xi
	}
}

func (x *Conn) selectRaw(mask uint32) {
	q := make([]byte, 20)
	q[0], q[1], q[8], q[12], q[14] = x.xi, 46, 1, 1, 1 // 묶음 하나, 모든 마우스(1), 마스크 한 칸
	le.PutUint32(q[4:], x.root)
	le.PutUint32(q[16:], mask)
	x.send(q)
}

// Watch 는 다음에 마우스가 움직일 때 Moved 를 한 번 부르게 한다. 못 하는 서버면 false 다.
func (x *Conn) Watch() bool {
	if x.xi == 0 {
		return false
	}
	if atomic.CompareAndSwapInt32(&x.on, 0, 1) {
		x.selectRaw(1 << rawMotion)
	}
	return true
}

// Query 는 지금 마우스 자리를 묻는다. 한 번에 하나씩만 부른다.
func (x *Conn) Query() (Pos, error) {
	q := []byte{38, 0, 0, 0, 0, 0, 0, 0}
	le.PutUint32(q[4:], x.root)
	b, err := x.ask(q)
	if err != nil {
		return Pos{}, err
	}
	if b[1] == 0 {
		return Pos{}, errors.New("다른 화면")
	}
	return Pos{int(int16(le.Uint16(b[16:]))), int(int16(le.Uint16(b[18:]))), le.Uint16(b[24:])&0x700 != 0}, nil
}

// cookies 는 Xauthority 에서 이 화면에 쓸 만한 열쇠를 고른다. 이 컴퓨터 이름의 것을 먼저 쓴다.
func cookies(host, num string) [][]byte {
	f := os.Getenv("XAUTHORITY")
	if f == "" {
		f = filepath.Join(os.Getenv("HOME"), ".Xauthority")
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return nil
	}
	me, _ := os.Hostname()
	var near, far [][]byte
	str := func() string {
		if len(b) < 2 {
			b = nil
			return ""
		}
		n := int(binary.BigEndian.Uint16(b))
		if b = b[2:]; n > len(b) {
			b = nil
			return ""
		}
		s := string(b[:n])
		b = b[n:]
		return s
	}
	for len(b) > 2 {
		b = b[2:] // 주소 종류
		addr, no, name, key := str(), str(), str(), str()
		if name != "MIT-MAGIC-COOKIE-1" || key == "" || no != "" && no != num {
			continue
		}
		if addr == me || addr == host || addr == "" {
			near = append(near, []byte(key))
		} else {
			far = append(far, []byte(key))
		}
	}
	all := append(near, far...)
	if len(all) > 4 {
		all = all[:4]
	}
	return all
}
