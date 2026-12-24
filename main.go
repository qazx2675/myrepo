// gosh — RHEL 8.10 csh/tcsh 를 시스템 설정 무수정으로 감싸는 Go PTY 래퍼 셸.
//
// 멀티콜 바이너리: 실행 이름(심볼릭 링크)에 따라 gosh / ipinfo / unzi / hl 로 동작한다.
package main

import (
	_ "embed"
	"flag"
	"fmt"
	"gosh/internal/sshjump"
	"gosh/internal/sshmin"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"gosh/internal/guide"
	"gosh/internal/home"
	"gosh/internal/shell"
)

// Version 은 빌드 때 -ldflags "-X main.Version=..." 로 바꿀 수 있다.
var Version = "1.0.0"

// builtinInit 은 etc/gosh.csh 가 없거나 비었을 때 쓰는 기본 초기화 스크립트다.
//
//go:embed share/etc/gosh.csh
var builtinInit []byte

//go:embed share/etc/vimrc
var builtinVimrc []byte

func main() {
	if os.Getenv("GOMAXPROCS") == "" {
		runtime.GOMAXPROCS(2)
	}
	name := filepath.Base(os.Args[0])
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "-sshjump" {
		// gosh 가 GOSH_SSH_JUMP 가 있을 때 ssh·scp 줄 앞에 붙인다 (하위 셸에서 실행됨)
		os.Exit(sshjump.Main(args[1:]))
	}
	if len(args) > 0 && args[0] == "-sshmin" {
		// "ssh -min 서버": 최소 셸로 접속 (하위 셸에서 실행됨)
		os.Exit(sshmin.Main(args[1:]))
	}
	// "gosh ipinfo ..." 처럼 하위 명령으로도 부를 수 있다
	if name == "gosh" || strings.HasPrefix(name, "gosh") {
		if len(args) > 0 {
			switch args[0] {
			case "ipinfo", "unzi", "hl":
				name, args = args[0], args[1:]
			}
		}
	}
	switch name {
	case "ipinfo":
		os.Exit(ipinfoMain(args))
	case "unzi":
		os.Exit(unziMain(args))
	case "hl":
		os.Exit(hlMain(args))
	}
	os.Exit(goshMain(args))
}

func goshMain(args []string) int {
	fs := flag.NewFlagSet("gosh", flag.ContinueOnError)
	shellFlag := fs.String("shell", "", "하위 셸 경로 (기본: 부모 csh/tcsh → $SHELL → /bin/tcsh → /bin/csh)")
	noStatus := fs.Bool("no-status", false, "하단 상태바를 끈다")
	guardFlag := fs.String("guard", "", "위험 명령 확인: root(기본, root 일 때만) | all(모든 사용자) | off")
	doctor := fs.Bool("doctor", false, "설치·환경 점검 결과를 출력하고 끝낸다")
	links := fs.Bool("links", false, "<GOSH_HOME>/bin 에 ipinfo/unzi/hl 심볼릭 링크를 만든다")
	nested := fs.Bool("nested", false, "gosh 안에서 gosh 를 또 실행하는 것을 허용한다")
	debug := fs.String("debug", "", "디버그 로그 파일")
	ver := fs.Bool("version", false, "버전 출력")
	autoChk := fs.Bool("autostart-check", false, "자동 실행 조건(호스트 이름·터미널·겹침)을 보고 0(실행)/1(안 함)로 끝낸다. -v 와 같이 쓰면 이유 출력")
	auto := fs.Bool("auto", false, "자동 실행으로 시작 (뜨지 못하면 평소 로그인 셸로 이어 감)")
	remote := fs.Bool("remote", false, "다른 서버의 gosh 가 ssh 로 띄울 때 씀: 하위 셸을 로그인 셸로, 뜨지 못하면 평소 로그인 셸로")
	verbose := fs.Bool("v", false, "-autostart-check 이유 출력")
	paths := fs.Bool("paths", false, "F2 '경로 및 도움말' 내용을 출력하고 끝낸다 (Vim F2 도 이것을 씀)")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, `gosh %s — csh/tcsh 를 무수정으로 감싸는 PTY 래퍼 셸

사용법: gosh [옵션]
  csh 에서 bash 치듯 gosh 를 입력해 들어가고, exit 로 원래 csh 에 돌아갑니다.

옵션:
`, Version)
		fs.PrintDefaults()
		fmt.Fprintf(os.Stderr, `
멀티콜: ipinfo, unzi, hl 이름의 링크로 실행하면 그 도구로 동작합니다 (gosh ipinfo ... 도 가능).
환경변수: GOSH_SHELL(하위 셸), GOSH_HISTORY(기록 파일), GOSH_GUARD(root|all|off), GOSH_PASTE(ask|run), GOSH_GHOST(on|off), GOSH_HL_LS(on|off), GOMAXPROCS
`)
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	h := home.Detect()
	if *ver {
		fmt.Printf("gosh %s (%s/%s, %s)\nGOSH_HOME=%s\n", Version, runtime.GOOS, runtime.GOARCH, runtime.Version(), h)
		return 0
	}
	if *links {
		return makeLinks(h)
	}
	if *paths {
		fmt.Print(guide.Text(h, home.HistoryPath(h), isTTY(os.Stdout) && os.Getenv("NO_COLOR") == ""))
		return 0
	}
	if *autoChk {
		return autostartCheck(h, *verbose)
	}
	sh := pickShell(*shellFlag)
	if *remote {
		*auto = true
		if autoCheck(h, false, true) != 0 {
			autoPlain(sh)
		}
	} else if *auto && autostartCheck(h, false) != 0 {
		// 로그인 스크립트가 검사 결과를 잘못 읽었어도 조건이 안 맞으면 gosh 를 띄우지 않는다
		autoPlain(sh)
	}
	if *auto {
		defer func() {
			if r := recover(); r != nil {
				autoFallback(sh)
				panic(r)
			}
		}()
	}
	if *doctor {
		return doctorMain(h, sh)
	}
	if os.Getenv("GOSH_ACTIVE") == "1" && !*nested {
		fmt.Fprintln(os.Stderr, "gosh: 이미 gosh 세션 안입니다. (exit 로 나가거나, 정말 겹쳐 실행하려면 gosh -nested)")
		return 1
	}
	if sh == "" {
		fmt.Fprintln(os.Stderr, "gosh: csh/tcsh 를 찾을 수 없습니다. -shell 로 지정하세요.")
		if *auto {
			autoFallback("")
		}
		return 1
	}
	g := *guardFlag
	if g == "" {
		g = os.Getenv("GOSH_GUARD")
	}
	if g == "" {
		g = "root"
	}
	code, err := shell.Run(shell.Config{
		Home:     h,
		Shell:    sh,
		Version:  Version,
		HistPath: home.HistoryPath(h),
		NoStatus: *noStatus,
		Login:    *remote,
		Guard:    g,
		Debug:    *debug,

		InitScript: builtinInit,
		VimRC:      builtinVimrc,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "gosh:", err)
		if *auto {
			autoFallback(sh) // 시작 단계 실패: 로그인이 막히지 않게 평소 셸로
		}
		if code == 0 {
			code = 1
		}
	}
	return code
}

func isCsh(p string) bool {
	b := filepath.Base(p)
	b = strings.TrimPrefix(b, "-")
	return b == "csh" || b == "tcsh"
}

// pickShell 은 하위 셸을 고른다.
func pickShell(flagVal string) string {
	// gosh 는 csh/tcsh 위에서만 동작한다. bash 등을 지정하면 알리고 무시한다.
	for _, c := range []struct{ name, val string }{{"-shell", flagVal}, {"GOSH_SHELL", os.Getenv("GOSH_SHELL")}} {
		if c.val == "" {
			continue
		}
		if isCsh(c.val) {
			return c.val
		}
		fmt.Fprintf(os.Stderr, "gosh: %s=%s 는 csh/tcsh 가 아니라서 쓰지 않습니다 (gosh 는 csh/tcsh 위에서 동작)\n", c.name, c.val)
	}
	// gosh 를 실행한 부모가 csh/tcsh 이면 같은 것을 쓴다
	if exe, err := os.Readlink("/proc/" + strconv.Itoa(os.Getppid()) + "/exe"); err == nil && isCsh(exe) {
		if fi, err := os.Stat(exe); err == nil && !fi.IsDir() {
			return exe
		}
	}
	if v := os.Getenv("SHELL"); v != "" && isCsh(v) {
		return v
	}
	for _, c := range []string{"/bin/tcsh", "/bin/csh", "/usr/bin/tcsh", "/usr/bin/csh"} {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	return ""
}

func makeLinks(h string) int {
	bin := filepath.Join(h, "bin")
	rc := 0
	for _, n := range []string{"ipinfo", "unzi", "hl"} {
		p := filepath.Join(bin, n)
		if fi, err := os.Lstat(p); err == nil {
			if fi.Mode()&os.ModeSymlink == 0 {
				fmt.Printf("건너뜀: %s (링크가 아닌 파일이 이미 있음)\n", p)
				continue
			}
			os.Remove(p)
		}
		if err := os.Symlink("gosh", p); err != nil {
			fmt.Fprintf(os.Stderr, "실패: %s: %v\n", p, err)
			rc = 1
			continue
		}
		fmt.Printf("링크: %s -> gosh\n", p)
	}
	return rc
}
