// kspart 는 PXE 서버의 kickstart 파티션 설정을 바꾸는 TUI 다.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sys/unix"

	"gosh/internal/kspart"
)

// Version 은 setup.sh 가 -X main.Version 으로 넣는다.
var Version = "dev"

const usage = `사용법: kspart [호스트파일]

PXE 서버의 kickstart 파티션 설정을 바꿉니다. 원본 kickstart 는 쓰지 않고 사본을 만들며,
PXE 파일은 백업한 뒤 바꿉니다. 호스트 파일은 한 줄에 '호스트 [태그]' 입니다.

  -h         도움말
  -version   버전

환경 변수:
  GOSH_PXE_SERVERS  PXE 서버 이름(쉼표로 구분). 없으면 화면에서 입력
  GOSH_PXE_TFTP     PXE 서버의 TFTP 폴더 (기본 /var/lib/tftpboot)
  GOSH_PXE_ACCOUNT  보통 필요 없음. PXE 파일의 /계정/계정/....cfg 는 알아서 /user/계정/....cfg 를
                    읽습니다. 계정 이름을 정하면 그 계정 경로만 다룹니다
  GOSH_SSH_JUMP     직접 닿지 않는 서버의 경유 호스트
`

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) (code int) {
	fs := flag.NewFlagSet("kspart", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	version := fs.Bool("version", false, "")
	switch err := fs.Parse(args); {
	case err == flag.ErrHelp:
		fmt.Print(usage)
		return 0
	case err != nil || fs.NArg() > 1:
		fmt.Fprint(os.Stderr, usage)
		return 2
	case *version:
		fmt.Println("kspart", Version)
		return 0
	}
	if err := kspart.SetAccount(os.Getenv(kspart.EnvAccount)); err != nil {
		fmt.Fprintln(os.Stderr, "kspart:", clean(err.Error()))
		return 1
	}
	servers, err := kspart.Servers(os.Getenv(kspart.EnvServers))
	if err != nil {
		fmt.Fprintln(os.Stderr, "kspart:", clean(err.Error()))
		return 1
	}
	tftp, err := kspart.TFTPRoot(os.Getenv(kspart.EnvTFTP))
	if err != nil {
		fmt.Fprintln(os.Stderr, "kspart:", clean(err.Error()))
		return 1
	}
	fd := int(os.Stdin.Fd())
	for _, f := range []int{fd, int(os.Stdout.Fd())} {
		if _, err := unix.IoctlGetTermios(f, unix.TCGETS); err != nil {
			fmt.Fprintln(os.Stderr, "kspart: 터미널에서 실행해야 합니다(표준 입력·출력이 터미널이 아닙니다)")
			return 1
		}
	}

	// raw 모드에서 Ctrl+C 는 바이트로 온다. 밖에서 보낸 신호도 화면 루프가 받아 터미널을 되돌리고 끝낸다.
	sig := make(chan os.Signal, 8)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGWINCH)
	old, err := makeRaw(fd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "kspart: 터미널 설정 실패:", korean(err.Error()))
		return 1
	}
	in := make(chan []byte, 64)
	u := &ui{in: in, sig: sig, out: os.Stdout, size: func() (int, int) { return winSize(int(os.Stdout.Fd())) }}
	defer func() { // panic 으로 끝나도 실행된다
		io.WriteString(os.Stdout, "\x1b[0m\x1b[?2004l\x1b[?25h\x1b[?1049l")
		unix.IoctlSetTermios(fd, unix.TCSETS, old)
		for _, l := range u.report {
			fmt.Println(clean(l))
		}
	}()
	io.WriteString(os.Stdout, "\x1b[?1049h\x1b[?2004h\x1b[2J")
	go readInput(os.Stdin, in)

	defer func() {
		switch r := recover().(type) {
		case nil:
		case quit:
			code = r.code
		default:
			panic(r)
		}
	}()
	a := &app{ui: u, servers: servers, tftp: tftp, file: fs.Arg(0)}
	a.menu()
	return 0
}
