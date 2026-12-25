// Package term 은 화면형 도구(kspart, gosh -doctor)가 같이 쓰는 터미널 처리다.
package term

import (
	"os"

	"golang.org/x/sys/unix"
)

// MakeRaw 는 터미널을 raw 모드로 바꾸고 원래 설정을 돌려준다.
func MakeRaw(fd int) (*unix.Termios, error) {
	old, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil, err
	}
	t := *old
	t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	t.Oflag &^= unix.OPOST
	t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	t.Cflag &^= unix.CSIZE | unix.PARENB
	t.Cflag |= unix.CS8
	t.Cc[unix.VMIN] = 1
	t.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &t); err != nil {
		return nil, err
	}
	return old, nil
}

// Restore 는 MakeRaw 가 돌려준 설정으로 되돌린다.
func Restore(fd int, old *unix.Termios) {
	if old != nil {
		unix.IoctlSetTermios(fd, unix.TCSETS, old)
	}
}

// ReadInput 은 터미널 입력을 ch 로 보낸다. 터미널이 끊기면 ch 를 닫는다.
func ReadInput(f *os.File, ch chan<- []byte) {
	defer close(ch) // panic 이어도 화면 쪽이 끝낼 수 있게 먼저 닫는다
	defer func() { recover() }()
	buf := make([]byte, 4096)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			ch <- append([]byte(nil), buf[:n]...)
		}
		if err != nil {
			return
		}
	}
}

// WinSize 는 화면 크기다. 알 수 없으면 24x80.
func WinSize(fd int) (rows, cols int) {
	ws, err := unix.IoctlGetWinsize(fd, unix.TIOCGWINSZ)
	if err != nil || ws.Row == 0 || ws.Col == 0 {
		return 24, 80
	}
	return int(ws.Row), int(ws.Col)
}
