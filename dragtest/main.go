//go:build linux

// dragtest: checks whether the terminal sends mouse drag (motion while pressed) events.
// Raw mode code copied from toolhub tty_linux.go.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

func ioctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg)); e != 0 {
		return e
	}
	return nil
}

// makeRaw puts the terminal in raw mode and returns the function that restores the old mode.
func makeRaw(f *os.File) (func(), error) {
	fd := f.Fd()
	var old syscall.Termios
	if err := ioctl(fd, syscall.TCGETS, unsafe.Pointer(&old)); err != nil {
		return nil, err
	}
	t := old
	t.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP |
		syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	t.Oflag &^= syscall.OPOST
	t.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	t.Cflag &^= syscall.CSIZE | syscall.PARENB
	t.Cflag |= syscall.CS8
	t.Cc[syscall.VMIN] = 1
	t.Cc[syscall.VTIME] = 0
	if err := ioctl(fd, syscall.TCSETS, unsafe.Pointer(&t)); err != nil {
		return nil, err
	}
	return func() { _ = ioctl(fd, syscall.TCSETS, unsafe.Pointer(&old)) }, nil
}

const (
	mouseOn  = "\x1b[?1000h\x1b[?1002h\x1b[?1006h"
	mouseOff = "\x1b[?1006l\x1b[?1002l\x1b[?1000l"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "-h" || os.Args[1] == "--help") {
		fmt.Println("사용법: dragtest  (터미널에서 마우스를 눌러 끌어 보고, q 를 누르면 판정을 출력합니다)")
		return
	}
	restoreTTY, err := makeRaw(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "터미널이 아닙니다 (raw 모드 실패):", err)
		os.Exit(1)
	}
	var once sync.Once
	restore := func() {
		once.Do(func() {
			os.Stdout.WriteString(mouseOff)
			restoreTTY()
		})
	}
	defer restore()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-sig
		restore()
		os.Stdout.WriteString("\r\n중단됨\r\n")
		os.Exit(130)
	}()

	out := func(format string, a ...interface{}) {
		fmt.Printf(format+"\r\n", a...)
	}
	os.Stdout.WriteString(mouseOn)
	out("마우스를 눌러 끌었다가 놓아 보세요. 끝내려면 q (또는 Ctrl+C).")

	var presses, drags, releases, dragsInPress, bestDrag int
	pressed := false
	buf := make([]byte, 0, 256)
	tmp := make([]byte, 256)
loop:
	for {
		n, err := os.Stdin.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
		}
		for len(buf) > 0 {
			if buf[0] == 'q' || buf[0] == 'Q' || buf[0] == 3 {
				break loop
			}
			if buf[0] != 0x1b {
				buf = buf[1:]
				continue
			}
			// ESC [ < b ; x ; y (M|m)
			if len(buf) >= 3 && !(buf[1] == '[' && buf[2] == '<') {
				buf = buf[1:]
				continue
			}
			end := -1
			for i := 3; i < len(buf); i++ {
				if buf[i] == 'M' || buf[i] == 'm' {
					end = i
					break
				}
				if !(buf[i] == ';' || (buf[i] >= '0' && buf[i] <= '9')) {
					end = -2
					break
				}
			}
			if end == -1 {
				break // incomplete: read more
			}
			if end == -2 {
				buf = buf[1:]
				continue
			}
			f := strings.Split(string(buf[3:end]), ";")
			final := buf[end]
			buf = buf[end+1:]
			if len(f) != 3 {
				continue
			}
			b, _ := strconv.Atoi(f[0])
			col, _ := strconv.Atoi(f[1])
			row, _ := strconv.Atoi(f[2])
			switch {
			case b&64 != 0: // wheel: ignore
			case final == 'm':
				releases++
				out("놓음   행 %d 열 %d  (이번 누름 동안 끌기 %d회)", row, col, dragsInPress)
				if dragsInPress > bestDrag {
					bestDrag = dragsInPress
				}
				pressed = false
			case b&32 != 0:
				if pressed {
					drags++
					dragsInPress++
					out("끌기   행 %d 열 %d", row, col)
				} else {
					out("이동   행 %d 열 %d (누르지 않음)", row, col)
				}
			default:
				presses++
				pressed = true
				dragsInPress = 0
				out("누름   행 %d 열 %d", row, col)
			}
		}
		if err != nil {
			break
		}
	}
	verdict := "드래그 안 됨"
	if bestDrag > 0 {
		verdict = "드래그 됨"
	}
	restore()
	fmt.Printf("누름 %d회, 끌기 %d회, 놓음 %d회\n%s\n", presses, drags, releases, verdict)
}
