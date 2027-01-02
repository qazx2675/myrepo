// Package xclip 은 X 서버의 복사·붙여넣기 자리(CLIPBOARD 와 PRIMARY)에 글을 넣고 읽는다.
// 외부 프로그램이나 라이브러리 없이 X11 요청을 직접 보낸다. Wayland 화면에서는 XWayland 를 거친다.
// X 는 복사한 프로그램이 글을 들고 있다가 붙여넣을 때 건네는 방식이라, 접속을 끝까지 열어 둔다.
package xclip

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
	"time"
)

const (
	wait  = 2 * time.Second
	chunk = 200 << 10 // 이보다 길면 나눠 보낸다 (INCR)
	limit = 4 << 20   // 읽어 올 글의 한도

	// 미리 정해진 이름 번호
	aPrimary = 1
	aAtom    = 4
	aInteger = 19
	aString  = 31
)

var (
	le    = binary.LittleEndian
	names = []string{"CLIPBOARD", "TARGETS", "TIMESTAMP", "UTF8_STRING", "TEXT", "text/plain;charset=utf-8", "text/plain",
		"INCR", "GOSH_SELECTION", "CLIPBOARD_MANAGER", "SAVE_TARGETS"}

	errGone = errors.New("X 접속이 끊김")
)

// Clip 은 X 서버와의 접속이다. 처음 쓸 때 접속한다.
type Clip struct {
	Display string
	Auth    []string // 더 볼 열쇠 파일

	use sync.Mutex // Set·Get·Save 는 한 번에 하나씩

	mu    sync.Mutex // 아래 값
	c     net.Conn
	seq   uint16
	rep   chan []byte
	note  chan []byte // SelectionNotify
	prop  chan []byte // 내 창의 PropertyNotify
	gone  chan struct{}
	win   uint32
	atom  map[string]uint32
	stamp uint32 // 자리를 얻은 X 시각
	text  map[uint32]string
	send  map[[2]uint32][]byte // 나눠 보내는 중인 글 (받는 창, 속성)
}

func pad(n int) int { return (n + 3) &^ 3 }

// ---------------- 접속 ----------------

func dial(display string) (c net.Conn, host, num string, err error) {
	i := strings.LastIndexByte(display, ':')
	if i < 0 {
		return nil, "", "", errors.New("DISPLAY 없음")
	}
	host, num = display[:i], display[i+1:]
	if j := strings.IndexByte(num, '.'); j >= 0 {
		num = num[:j]
	}
	n, err := strconv.Atoi(num)
	if err != nil || n < 0 || n > 59535 {
		return nil, "", "", errors.New("DISPLAY 모양이 다름")
	}
	if host == "" || host == "unix" {
		p := "/tmp/.X11-unix/X" + num
		if c, err = net.DialTimeout("unix", p, wait); err != nil {
			c, err = net.DialTimeout("unix", "@"+p, wait)
		}
	} else {
		c, err = net.DialTimeout("tcp", net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(6000+n)), wait)
	}
	return c, host, num, err
}

// open 은 접속하고 보이지 않는 창 하나를 만든다.
func (x *Clip) open() error {
	x.mu.Lock()
	ok := x.c != nil
	x.mu.Unlock()
	if ok {
		return nil
	}
	c, host, num, err := dial(x.Display)
	if err != nil {
		return err
	}
	var root, base uint32
	keys := append(cookies(host, num, x.Auth), nil)
	for i, k := range keys {
		if root, base, err = hello(c, k); err == nil {
			break
		}
		c.Close()
		if i == len(keys)-1 {
			return err
		}
		if c, _, _, err = dial(x.Display); err != nil {
			return err
		}
	}
	c.SetDeadline(time.Time{})
	x.mu.Lock()
	x.c, x.seq, x.win, x.atom = c, 0, base, map[string]uint32{}
	x.rep, x.note, x.prop, x.gone = make(chan []byte, 8), make(chan []byte, 4), make(chan []byte, 64), make(chan struct{})
	x.text, x.send = map[uint32]string{}, map[[2]uint32][]byte{}
	go x.reader(c, x.rep, x.note, x.prop, x.gone)
	x.mu.Unlock()
	// 창 만들기: 1×1, 화면에 띄우지 않는다. 내 속성이 바뀌면 알려 받는다(1<<22)
	q := make([]byte, 36)
	q[0] = 1
	for i, v := range []uint32{base, root} {
		le.PutUint32(q[4+4*i:], v)
	}
	le.PutUint16(q[12:], 0xfff6) // -10, -10
	le.PutUint16(q[14:], 0xfff6)
	le.PutUint16(q[16:], 1)
	le.PutUint16(q[18:], 1)
	le.PutUint16(q[22:], 2) // InputOnly
	le.PutUint32(q[28:], 1<<11)
	le.PutUint32(q[32:], 1<<22)
	if _, err := x.out(q); err != nil {
		return err
	}
	for _, n := range names {
		q := make([]byte, 8+pad(len(n)))
		q[0] = 16
		le.PutUint16(q[4:], uint16(len(n)))
		copy(q[8:], n)
		b, err := x.ask(q)
		if err != nil {
			x.drop()
			return err
		}
		x.mu.Lock()
		x.atom[n] = le.Uint32(b[8:])
		x.mu.Unlock()
	}
	return nil
}

func (x *Clip) drop() {
	x.mu.Lock()
	if x.c != nil {
		x.c.Close()
		x.c = nil
	}
	x.mu.Unlock()
}

// Close 는 접속을 닫는다. 들고 있던 글도 사라진다.
func (x *Clip) Close() { x.drop() }

func hello(c net.Conn, key []byte) (root, base uint32, err error) {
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
	if _, err = c.Write(b); err != nil {
		return
	}
	h := make([]byte, 8)
	if _, err = io.ReadFull(c, h); err != nil {
		return
	}
	r := make([]byte, 4*int(le.Uint16(h[6:])))
	if _, err = io.ReadFull(c, r); err != nil {
		return
	}
	if h[0] != 1 || len(r) < 32 {
		return 0, 0, errors.New("X 서버가 접속을 받지 않음")
	}
	i := 32 + pad(int(le.Uint16(r[16:]))) + 8*int(r[21])
	if r[20] == 0 || i+4 > len(r) {
		return 0, 0, errors.New("X 화면 없음")
	}
	return le.Uint32(r[i:]), le.Uint32(r[4:]) | 1, nil
}

// cookies 는 Xauthority 에서 이 화면에 쓸 만한 열쇠를 고른다. 이 컴퓨터 이름의 것을 먼저 쓴다.
func cookies(host, num string, more []string) [][]byte {
	f := os.Getenv("XAUTHORITY")
	if f == "" {
		f = filepath.Join(os.Getenv("HOME"), ".Xauthority")
	}
	l := append([]string{f}, more...)
	if host == "" {
		// Wayland 의 GNOME 은 열쇠를 여기에 둔다. XAUTHORITY 를 잃은 셸에서도 복사가 되게 한다
		g, _ := filepath.Glob(filepath.Join("/run/user", strconv.Itoa(os.Getuid()), ".mutter-Xwaylandauth.*"))
		l = append(l, g...)
	}
	var b []byte
	for i, p := range l {
		if i == 0 || p != f {
			t, _ := os.ReadFile(p)
			b = append(b, t...)
		}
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

// ---------------- 요청과 답 ----------------

func (x *Clip) out(q []byte) (uint16, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.put(q)
}

// put 은 mu 를 쥔 채 요청을 보낸다. 길이는 여기서 적는다.
func (x *Clip) put(q []byte) (uint16, error) {
	if x.c == nil {
		return 0, errGone
	}
	le.PutUint16(q[2:], uint16(len(q)/4))
	x.seq++
	x.c.SetWriteDeadline(time.Now().Add(wait))
	_, err := x.c.Write(q)
	return x.seq, err
}

func (x *Clip) ask(q []byte) ([]byte, error) {
	seq, err := x.out(q)
	if err != nil {
		return nil, err
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	for {
		select {
		case b := <-x.rep:
			if le.Uint16(b[2:]) != seq {
				continue // 늦게 온 지난 답
			}
			if b[0] != 1 {
				return nil, errors.New("X 오류")
			}
			return b, nil
		case <-x.gone:
			return nil, errGone
		case <-t.C:
			return nil, errors.New("X 가 답하지 않음")
		}
	}
}

func (x *Clip) reader(c net.Conn, rep, note, prop chan []byte, gone chan struct{}) {
	defer func() {
		x.mu.Lock()
		if x.c == c {
			x.c = nil
		}
		x.mu.Unlock()
		c.Close()
		close(gone)
	}()
	give := func(ch chan []byte, b []byte) {
		select {
		case ch <- b:
		default:
		}
	}
	for {
		b := make([]byte, 32)
		if _, err := io.ReadFull(c, b); err != nil {
			return
		}
		if b[0] == 1 || b[0]&0x7f == 35 {
			if n := 4 * int(le.Uint32(b[4:])); n > 0 {
				if n > limit+64 {
					return
				}
				b = append(b, make([]byte, n)...)
				if _, err := io.ReadFull(c, b[32:]); err != nil {
					return
				}
			}
		}
		switch b[0] & 0x7f {
		case 0, 1:
			give(rep, b)
		case 28:
			if le.Uint32(b[4:]) == x.win {
				give(prop, b)
			} else if b[16] == 1 {
				x.more(le.Uint32(b[4:]), le.Uint32(b[8:])) // 받는 쪽이 한 조각을 가져갔다
			}
		case 29: // 다른 프로그램이 새로 복사했다
			x.mu.Lock()
			if s := le.Uint32(b[12:]); int32(le.Uint32(b[4:])-x.stamp) >= 0 {
				delete(x.text, s)
			}
			x.mu.Unlock()
		case 30:
			x.serve(b)
		case 31:
			give(note, b)
		}
	}
}

// ---------------- 건네기 ----------------

func (x *Clip) setProp(win, prop, typ uint32, format byte, data []byte, mode byte) {
	q := make([]byte, 24+pad(len(data)))
	q[0], q[1], q[16] = 18, mode, format
	le.PutUint32(q[4:], win)
	le.PutUint32(q[8:], prop)
	le.PutUint32(q[12:], typ)
	le.PutUint32(q[20:], uint32(len(data)/int(format/8)))
	copy(q[24:], data)
	x.put(q)
}

func words(v ...uint32) []byte {
	b := make([]byte, 4*len(v))
	for i, w := range v {
		le.PutUint32(b[4*i:], w)
	}
	return b
}

// watch 는 다른 창의 속성이 바뀌는 것을 알려 받거나 그만둔다.
func (x *Clip) watch(win uint32, on bool) {
	q := make([]byte, 16)
	q[0] = 2
	le.PutUint32(q[4:], win)
	le.PutUint32(q[8:], 1<<11)
	if on {
		le.PutUint32(q[12:], 1<<22)
	}
	x.put(q)
}

// serve 는 붙여넣으려는 프로그램의 부탁(SelectionRequest)에 답한다.
func (x *Clip) serve(b []byte) {
	x.mu.Lock()
	defer x.mu.Unlock()
	win, sel, target, prop := le.Uint32(b[12:]), le.Uint32(b[16:]), le.Uint32(b[20:]), le.Uint32(b[24:])
	if prop == 0 {
		prop = target
	}
	t, ok := x.text[sel]
	done := prop
	a := x.atom
	switch {
	case !ok:
		done = 0
	case target == a["TARGETS"]:
		x.setProp(win, prop, aAtom, 32, words(a["TARGETS"], a["TIMESTAMP"], a["UTF8_STRING"], a["text/plain;charset=utf-8"], a["text/plain"], a["TEXT"], aString), 0)
	case target == a["TIMESTAMP"]:
		x.setProp(win, prop, aInteger, 32, words(x.stamp), 0)
	case target == a["UTF8_STRING"] || target == a["TEXT"] || target == a["text/plain;charset=utf-8"] || target == a["text/plain"] || target == aString:
		typ, data := target, []byte(t)
		if target == a["TEXT"] {
			typ = a["UTF8_STRING"]
		}
		if target == aString {
			data = latin(t)
		}
		if len(data) > chunk {
			x.watch(win, true)
			x.setProp(win, prop, a["INCR"], 32, words(uint32(len(data))), 0)
			x.send[[2]uint32{win, prop}] = append(words(typ), data...)
		} else {
			x.setProp(win, prop, typ, 8, data, 0)
		}
	default:
		done = 0
	}
	e := make([]byte, 44)
	e[0], e[12] = 25, 31
	le.PutUint32(e[4:], win)
	copy(e[16:], b[4:8]) // 시각
	le.PutUint32(e[20:], win)
	le.PutUint32(e[24:], sel)
	le.PutUint32(e[28:], target)
	le.PutUint32(e[32:], done)
	x.put(e)
}

func (x *Clip) more(win, prop uint32) {
	x.mu.Lock()
	defer x.mu.Unlock()
	k := [2]uint32{win, prop}
	d, ok := x.send[k]
	if !ok {
		return
	}
	typ, d := le.Uint32(d), d[4:]
	n := len(d)
	if n > chunk {
		n = chunk
	}
	x.setProp(win, prop, typ, 8, d[:n], 0)
	if n == 0 { // 빈 조각이 끝이라는 뜻이다
		delete(x.send, k)
		x.watch(win, false)
		return
	}
	x.send[k] = append(words(typ), d[n:]...)
}

func latin(t string) []byte {
	var b []byte
	for _, r := range t {
		if r > 0xff {
			r = '?'
		}
		b = append(b, byte(r))
	}
	return b
}

// ---------------- 쓰기 ----------------

func drain(ch chan []byte) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

// now 는 X 서버의 시각이다. 내 창의 속성을 건드려 알아낸다.
func (x *Clip) now() (uint32, error) {
	drain(x.prop)
	x.mu.Lock()
	x.setProp(x.win, x.atom["GOSH_SELECTION"], aString, 8, nil, 2)
	x.mu.Unlock()
	select {
	case b := <-x.prop:
		return le.Uint32(b[12:]), nil
	case <-x.gone:
		return 0, errGone
	case <-time.After(wait):
		return 0, errors.New("X 가 답하지 않음")
	}
}

// Set 은 글을 복사해 둔다: 가운데 단추 붙여넣기(PRIMARY)와 Ctrl+Shift+V(CLIPBOARD) 모두.
func (x *Clip) Set(t string) error {
	x.use.Lock()
	defer x.use.Unlock()
	if err := x.open(); err != nil {
		return err
	}
	at, err := x.now()
	if err != nil {
		return err
	}
	x.mu.Lock()
	sels := []uint32{aPrimary, x.atom["CLIPBOARD"]}
	x.stamp = at
	for _, s := range sels {
		x.text[s] = t
		q := make([]byte, 16)
		q[0] = 22
		copy(q[4:], words(x.win, s, at))
		x.put(q)
	}
	x.mu.Unlock()
	for _, s := range sels {
		b, err := x.ask(append([]byte{23, 0, 0, 0}, words(s)...))
		if err != nil {
			return err
		}
		if le.Uint32(b[8:]) != x.win {
			return errors.New("X 가 복사를 받지 않음")
		}
	}
	return nil
}

// Get 은 복사해 둔 글을 읽는다. primary 면 마지막으로 끌어서 고른 글이다.
func (x *Clip) Get(primary bool) (string, error) {
	x.use.Lock()
	defer x.use.Unlock()
	if err := x.open(); err != nil {
		return "", err
	}
	x.mu.Lock()
	sel := x.atom["CLIPBOARD"]
	if primary {
		sel = aPrimary
	}
	t, mine := x.text[sel]
	x.mu.Unlock()
	if mine {
		return t, nil
	}
	b, err := x.convert(sel, x.atom["UTF8_STRING"])
	if err == nil && b == nil {
		b, err = x.convert(sel, x.atom["text/plain;charset=utf-8"]) // Wayland 프로그램 가운데는 이 이름만 아는 것이 있다
	}
	if err == nil && b == nil {
		if b, err = x.convert(sel, aString); err == nil {
			r := make([]rune, len(b))
			for i, c := range b {
				r[i] = rune(c)
			}
			b = []byte(string(r))
		}
	}
	return string(b), err
}

// convert 는 다른 프로그램이 들고 있는 글을 받아 온다. 그 모양으로 줄 수 없으면 nil 이다.
func (x *Clip) convert(sel, target uint32) ([]byte, error) {
	drain(x.note)
	prop := x.atom["GOSH_SELECTION"]
	if _, err := x.out(append([]byte{24, 0, 0, 0}, words(x.win, sel, target, prop, 0)...)); err != nil {
		return nil, err
	}
	end := time.After(wait)
	select {
	case b := <-x.note:
		if le.Uint32(b[20:]) == 0 {
			return nil, nil
		}
	case <-x.gone:
		return nil, errGone
	case <-end:
		return nil, errors.New("복사한 프로그램이 답하지 않음")
	}
	drain(x.prop)
	typ, d, err := x.take(prop)
	if err != nil || typ != x.atom["INCR"] {
		return d, err
	}
	var all []byte
	for {
		select {
		case b := <-x.prop:
			if b[16] != 0 || le.Uint32(b[8:]) != prop {
				continue
			}
			_, d, err := x.take(prop)
			if err != nil || len(d) == 0 {
				return all, err
			}
			if all = append(all, d...); len(all) > limit {
				return nil, errors.New("붙여넣을 글이 너무 김")
			}
		case <-x.gone:
			return nil, errGone
		case <-time.After(wait):
			return nil, errors.New("복사한 프로그램이 답하지 않음")
		}
	}
}

// take 는 내 창의 속성을 읽고 지운다.
func (x *Clip) take(prop uint32) (typ uint32, d []byte, err error) {
	b, err := x.ask(append([]byte{20, 1, 0, 0}, words(x.win, prop, 0, 0, limit/4)...))
	if err != nil {
		return 0, nil, err
	}
	n := int(le.Uint32(b[16:])) * int(b[1]) / 8
	if 32+n > len(b) {
		n = len(b) - 32
	}
	if d = b[32 : 32+n]; d == nil {
		d = []byte{}
	}
	return le.Uint32(b[8:]), d, nil
}

// Save 는 끝내기 전에 복사해 둔 글을 바탕 화면의 보관 프로그램에 맡긴다. 그런 프로그램이 없으면 아무 일도 없다.
func (x *Clip) Save() {
	if !x.use.TryLock() {
		return
	}
	defer x.use.Unlock()
	x.mu.Lock()
	_, mine := x.text[x.atom["CLIPBOARD"]]
	ok := x.c != nil && mine
	x.mu.Unlock()
	if !ok {
		return
	}
	drain(x.note)
	b, err := x.ask(append([]byte{23, 0, 0, 0}, words(x.atom["CLIPBOARD_MANAGER"])...))
	if err != nil || le.Uint32(b[8:]) == 0 {
		return
	}
	x.out(append([]byte{24, 0, 0, 0}, words(x.win, x.atom["CLIPBOARD_MANAGER"], x.atom["SAVE_TARGETS"], x.atom["GOSH_SELECTION"], x.stamp)...))
	select {
	case <-x.note:
	case <-x.gone:
	case <-time.After(time.Second):
	}
}
