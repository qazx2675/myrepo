// Package xwin 은 xterm 창에 그려진 그림을 읽는 데 필요한 만큼의 X11 입니다 (연결, GetGeometry, GetImage).
// 화면(DISPLAY)의 X 서버에만 붙고 읽기만 합니다. BMC 접속은 cmd/biostool/redfish.go 만 합니다.
package xwin

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Conn 은 X 서버 연결입니다.
type Conn struct{ c net.Conn }

func (x *Conn) Close() { x.c.Close() }

// Dial 은 DISPLAY(":0", "unix:0.0", "host:10.0")에 연결합니다.
func Dial(display string) (*Conn, error) {
	i := strings.LastIndexByte(display, ':')
	if i < 0 {
		return nil, errors.New("DISPLAY")
	}
	host, num := display[:i], strings.SplitN(display[i+1:], ".", 2)[0]
	n, err := strconv.Atoi(num)
	if err != nil {
		return nil, err
	}
	var c net.Conn
	if host == "" || host == "unix" {
		if c, err = net.DialTimeout("unix", "/tmp/.X11-unix/X"+num, 500*time.Millisecond); err != nil {
			c, err = net.DialTimeout("unix", "@/tmp/.X11-unix/X"+num, 500*time.Millisecond)
		}
	} else {
		c, err = net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(6000+n)), 500*time.Millisecond)
	}
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	name, data := cookie(num)
	pad := func(b []byte) []byte { return append(b, make([]byte, (4-len(b)%4)%4)...) }
	q := []byte{'l', 0, 11, 0, 0, 0, byte(len(name)), 0, byte(len(data)), 0, 0, 0}
	q = append(append(q, pad([]byte(name))...), pad(data)...)
	h := make([]byte, 8)
	if _, err = c.Write(q); err == nil {
		_, err = io.ReadFull(c, h)
	}
	if err == nil {
		_, err = io.CopyN(io.Discard, c, int64(binary.LittleEndian.Uint16(h[6:]))*4)
	}
	if err == nil && h[0] != 1 {
		err = errors.New("X 서버가 연결을 받지 않음")
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return &Conn{c}, nil
}

// cookie 는 .Xauthority 에서 이 화면 번호의 열쇠를 찾습니다. 이 서버 이름의 것이 먼저입니다.
func cookie(num string) (name string, data []byte) {
	f := os.Getenv("XAUTHORITY")
	if f == "" {
		h, _ := os.UserHomeDir()
		f = filepath.Join(h, ".Xauthority")
	}
	b, _ := os.ReadFile(f)
	me, _ := os.Hostname()
	field := func() []byte {
		if len(b) < 2 {
			b = nil
			return nil
		}
		n := int(b[0])<<8 | int(b[1])
		if len(b) < 2+n {
			b = nil
			return nil
		}
		v := b[2 : 2+n]
		b = b[2+n:]
		return v
	}
	for len(b) > 2 {
		b = b[2:] // family
		addr, no, nm, d := field(), field(), field(), field()
		if string(nm) != "MIT-MAGIC-COOKIE-1" || len(d) == 0 || len(no) > 0 && string(no) != num {
			continue
		}
		if data == nil || string(addr) == me {
			name, data = string(nm), d
		}
	}
	return name, data
}

// ask 는 요청 하나를 보내고 답을 읽습니다 (앞의 32바이트와 나머지).
func (x *Conn) ask(req []byte) (head, body []byte, err error) {
	if _, err = x.c.Write(req); err != nil {
		return nil, nil, err
	}
	head = make([]byte, 32)
	for {
		if _, err = io.ReadFull(x.c, head); err != nil {
			return nil, nil, err
		}
		if head[0] == 0 {
			return nil, nil, errors.New("X 오류 " + strconv.Itoa(int(head[1])))
		}
		if head[0] == 1 {
			break
		}
	}
	n := binary.LittleEndian.Uint32(head[4:])
	if n > 16<<20 {
		return nil, nil, errors.New("너무 큼")
	}
	body = make([]byte, n*4)
	_, err = io.ReadFull(x.c, body)
	return head, body, err
}

// Image 는 창에 지금 보이는 그림(점마다의 값)입니다.
func (x *Conn) Image(win uint32) ([]byte, error) {
	le := binary.LittleEndian
	q := []byte{14, 0, 2, 0, 0, 0, 0, 0} // GetGeometry
	le.PutUint32(q[4:], win)
	h, _, err := x.ask(q)
	if err != nil {
		return nil, err
	}
	w, ht := le.Uint16(h[16:]), le.Uint16(h[18:])
	q = make([]byte, 20) // GetImage, ZPixmap
	q[0], q[1], q[2] = 73, 2, 5
	le.PutUint32(q[4:], win)
	le.PutUint16(q[12:], w)
	le.PutUint16(q[14:], ht)
	le.PutUint32(q[16:], 0xffffffff)
	_, b, err := x.ask(q)
	return b, err
}
