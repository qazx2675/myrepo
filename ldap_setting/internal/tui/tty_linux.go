package tui

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
	"unsafe"
)

func ioctl(fd, req uintptr, arg unsafe.Pointer) error {
	for {
		_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
		if e == 0 {
			return nil
		}
		if e != syscall.EINTR {
			return e
		}
	}
}

// tcsetsf 는 TCSETSF 입니다. 아직 읽지 않은 입력을 버리면서 설정을 바꾸므로, 화면을 닫은 뒤
// 남은 붙여넣기가 셸에서 명령으로 실행되지 않습니다.
const tcsetsf = syscall.TCSETS + 2

// TTY 는 이 프로세스의 제어 터미널(/dev/tty)입니다.
type TTY struct {
	f   *os.File
	old syscall.Termios
}

// Open 은 /dev/tty 를 엽니다. 터미널이 없으면 오류입니다(화면 설정은 아직 바꾸지 않음).
func Open() (*TTY, error) {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	t := &TTY{f: f}
	if err := ioctl(f.Fd(), syscall.TCGETS, unsafe.Pointer(&t.old)); err != nil {
		f.Close()
		return nil, err
	}
	if os.Getenv("TERM") == "dumb" {
		f.Close()
		return nil, fmt.Errorf("TERM=dumb 터미널에는 화면을 그릴 수 없습니다")
	}
	return t, nil
}

func (t *TTY) Close() { t.f.Close() }

func (t *TTY) raw() error {
	r := t.old
	r.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP |
		syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	r.Oflag &^= syscall.OPOST
	r.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	r.Cflag &^= syscall.CSIZE | syscall.PARENB
	r.Cflag |= syscall.CS8
	r.Cc[syscall.VMIN] = 1
	r.Cc[syscall.VTIME] = 0
	return ioctl(t.f.Fd(), tcsetsf, unsafe.Pointer(&r))
}

// readable 은 터미널에서 읽을 것이 생기거나(끊김 포함) timeout 이 지날 때까지 기다립니다.
func (t *TTY) readable(timeout time.Duration) bool {
	p := struct {
		fd      int32
		events  int16
		revents int16
	}{fd: int32(t.f.Fd()), events: 1} // POLLIN
	ts := syscall.NsecToTimespec(int64(timeout))
	n, _, e := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&p)), 1, uintptr(unsafe.Pointer(&ts)), 0, 0, 0)
	return e == 0 && n > 0
}

func (t *TTY) size() (w, h int) {
	var ws struct{ Row, Col, X, Y uint16 }
	if err := ioctl(t.f.Fd(), syscall.TIOCGWINSZ, unsafe.Pointer(&ws)); err != nil {
		return 0, 0
	}
	return int(ws.Col), int(ws.Row)
}

// Run 은 화면을 띄우고 저장, 이번만 사용, 취소 중 하나로 끝날 때까지 키를 처리합니다.
// 어떻게 끝나더라도(신호, 패닉 포함, SIGKILL 제외) 터미널을 원래대로 되돌립니다.
func Run(t *TTY, m *Model, be Backend, color bool) (act Action, err error) {
	sigs := make(chan os.Signal, 8)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGINT, syscall.SIGWINCH, syscall.SIGCONT)
	signal.Ignore(syscall.SIGTSTP) // 화면을 띄운 채로 멈추면 터미널이 깨진 상태로 남습니다.
	defer signal.Stop(sigs)

	defer func() {
		_, _ = t.f.WriteString(leaveScreen)
		if e := ioctl(t.f.Fd(), tcsetsf, unsafe.Pointer(&t.old)); e != nil && err == nil && act != ActCancel {
			err = fmt.Errorf("터미널을 되돌리지 못했습니다 (stty sane 을 실행하십시오): %w", e)
		}
	}()
	if err := t.raw(); err != nil {
		return ActCancel, err
	}
	if _, err := t.f.WriteString(enterScreen); err != nil {
		return ActCancel, err
	}

	// 편집기에 터미널을 넘기는 동안에는 입력 읽기를 멈춰야 편집기가 키를 가져갑니다.
	// 읽기 기한은 Fd() 를 부른 파일에서 듣지 않으므로, 읽기 전에 poll 로 기다리며 멈춤 신호를 봅니다.
	var (
		input  chan []byte
		stopRd func()
	)
	startReader := func() {
		in, stop, done := make(chan []byte), make(chan struct{}), make(chan struct{})
		input = in
		go func() {
			defer close(done)
			defer close(in)
			for {
				select {
				case <-stop:
					return
				default:
				}
				if !t.readable(50 * time.Millisecond) {
					continue
				}
				b := make([]byte, 4096)
				n, err := t.f.Read(b)
				if n > 0 {
					select {
					case in <- b[:n]:
					case <-stop:
						return
					}
				}
				if err != nil || n == 0 {
					return
				}
			}
		}()
		stopRd = func() {
			close(stop)
			<-done
		}
	}
	startReader()
	// runEditor 는 화면을 닫고 터미널을 원래대로 돌려 편집기를 실행한 뒤 다시 화면을 엽니다.
	runEditor := func() error {
		stopRd()
		_, _ = t.f.WriteString(leaveScreen)
		if e := ioctl(t.f.Fd(), tcsetsf, unsafe.Pointer(&t.old)); e != nil {
			return e
		}
		m.RunEditor()
		if err := t.raw(); err != nil {
			return err
		}
		_, _ = t.f.WriteString(enterScreen)
		startReader()
		return nil
	}

	var dec Decoder
	draw := func() {
		w, h := t.size()
		m.SetSize(w, h)
		_, _ = t.f.WriteString(Paint(m.View(), m.h, color))
	}
	draw()
	for {
		var wait <-chan time.Time
		if d := dec.Wait(); d > 0 {
			wait = time.After(d)
		}
		var events []Event
		select {
		case b, ok := <-input:
			if !ok { // 터미널이 끊김
				return ActCancel, nil
			}
			events = dec.Feed(b)
		case <-wait:
			events = dec.Flush()
		case s := <-sigs:
			switch s {
			case syscall.SIGWINCH:
				_, _ = t.f.WriteString(clearScreen)
			case syscall.SIGCONT:
				if err := t.raw(); err != nil {
					return ActCancel, err
				}
				_, _ = t.f.WriteString(enterScreen)
			case syscall.SIGINT:
				events = []Event{{Key: KeyCtrlC}}
			default:
				return ActCancel, nil
			}
		}
		for _, ev := range events {
			if ev.Key == KeyRedraw {
				_, _ = t.f.WriteString(clearScreen)
			}
			a := m.Update(ev)
			if a == ActNone {
				continue
			}
			if a == ActEdit {
				if err := runEditor(); err != nil {
					return ActCancel, err
				}
				break
			}
			if a == ActCancel || Do(m, be, a) {
				return a, nil
			}
			break // 저장에 실패하기 전에 들어온 나머지 키로 실패 화면의 질문에 답하지 않게 합니다.
		}
		draw()
	}
}
