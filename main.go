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
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"gosh/internal/guide"
	"gosh/internal/home"
	"gosh/internal/sess"
	"gosh/internal/shell"
	"gosh/internal/split"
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
	if len(args) == 1 && args[0] == "-handoff-check" {
		// 실행 중인 옛 세션이 새 파일로 바꾸기 전에 물어본다 (internal/shell/upgrade.go)
		os.Exit(shell.CheckHandoff(os.Stdin, os.Stdout, Version))
	}
	if len(args) == 2 && args[0] == "-resume-fd" {
		os.Exit(resumeMain(args[1]))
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

// resumeMain 은 옛 버전이 exec 로 넘긴 세션을 이어 간다.
func resumeMain(fd string) int {
	ho, err := shell.LoadHandoff(fd)
	auto := ho != nil && ho.Auto
	if auto {
		defer func() {
			if r := recover(); r != nil {
				autoFallback(ho.Shell)
				panic(r)
			}
		}()
	}
	var code int
	if err == nil {
		code, err = shell.Resume(ho, Version)
	} else {
		code, err = shell.Rescue(ho, Version, err)
	}
	if err != nil {
		// 터미널은 Rescue 가 되돌려 놓았다
		fmt.Fprintln(os.Stderr, "gosh: 세션을 이어받지 못했습니다:", err)
		if auto {
			autoFallback(ho.Shell)
		}
		return 1
	}
	return code
}

func goshMain(args []string) int {
	fs := flag.NewFlagSet("gosh", flag.ContinueOnError)
	shellFlag := fs.String("shell", "", "하위 셸 경로 (기본: 부모 csh/tcsh → $SHELL → /bin/tcsh → /bin/csh)")
	noStatus := fs.Bool("no-status", false, "하단 상태바를 끈다")
	guardFlag := fs.String("guard", "", "위험 명령 확인: root(기본, root 일 때만) | all(모든 사용자) | off")
	doctor := fs.Bool("doctor", false, "세션·자원·설치 점검 대시보드 (터미널이 아니면 한 번 출력)")
	line := fs.Bool("line", false, "-doctor 와 함께: 한 줄 요약만 출력 (gossh 로 여러 서버)")
	links := fs.Bool("links", false, "<GOSH_HOME>/bin 에 ipinfo/unzi/hl 심볼릭 링크를 만든다")
	nested := fs.Bool("nested", false, "gosh 안에서 gosh 를 또 실행하는 것을 허용한다")
	debug := fs.String("debug", "", "디버그 로그 파일")
	ver := fs.Bool("version", false, "버전 출력")
	autoChk := fs.Bool("autostart-check", false, "자동 실행 조건(호스트 이름·터미널·겹침)을 보고 0(실행)/1(안 함)로 끝낸다. -v 와 같이 쓰면 이유 출력")
	auto := fs.Bool("auto", false, "자동 실행으로 시작 (뜨지 못하면 평소 로그인 셸로 이어 감)")
	remote := fs.Bool("remote", false, "다른 서버의 gosh 가 ssh 로 띄울 때 씀: 하위 셸을 로그인 셸로, 뜨지 못하면 평소 로그인 셸로")
	verbose := fs.Bool("v", false, "-autostart-check 이유 출력")
	paths := fs.Bool("paths", false, "F2 '도구 도움말' 내용을 출력하고 끝낸다 (Vim F2 도 이것을 씀)")
	resume := fs.Bool("r", false, "save 로 저장한 화면을 다시 보며 시작한다: gosh -r 이름 (이름이 없으면 목록에서 고르기)")
	splitFlag := fs.Bool("split", false, "창 하나에 터미널을 여러 개 나눠 띄운다: gosh -split [칸 수]  (지난번 배치로: gosh -split -r)")
	saveAs := fs.String("save", "", "gosh 안에서: 이 창의 화면을 이 이름으로 저장 (서버에 다른 save 명령이 있을 때)")
	usage := func(w io.Writer) {
		fmt.Fprintf(w, `gosh %s — csh/tcsh 를 무수정으로 감싸는 PTY 래퍼 셸

사용법: gosh [옵션]
  csh 에서 bash 치듯 gosh 를 입력해 들어가고, exit 로 원래 csh 에 돌아갑니다.

옵션:
`, Version)
		fs.SetOutput(w)
		fs.PrintDefaults()
		fmt.Fprint(w, `
멀티콜: ipinfo, unzi, hl 이름의 링크로 실행하면 그 도구로 동작합니다 (gosh ipinfo ... 도 가능).
환경변수: GOSH_SHELL(하위 셸), GOSH_HISTORY(기록 파일), GOSH_GUARD(root|all|off), GOSH_PASTE(ask|run), GOSH_GHOST(on|off), GOSH_HL_LS(on|off), GOSH_SAVE(on|off), GOSH_RECENT(on|off, 작업 기록), GOSH_SPLIT_KEY(나눈 화면의 글쇠, 기본 f8), GOMAXPROCS
`)
	}
	fs.Usage = func() {} // 아래에서 직접 낸다 (-h 는 표준 출력, 잘못 쓴 옵션은 표준 오류)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			h := home.Detect()
			usage(os.Stdout)
			fmt.Print("\n" + guide.Full(h, home.HistoryPath(h), isTTY(os.Stdout) && os.Getenv("NO_COLOR") == ""))
			return 0
		}
		usage(os.Stderr)
		return 2
	}
	if *line && !*doctor {
		fmt.Fprintln(os.Stderr, "gosh: -line 은 -doctor 와 함께 씁니다")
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
		return doctorMain(h, sh, *line)
	}
	if *splitFlag {
		return splitMain(h, sh, *guardFlag, *resume, fs.Args())
	}
	inside := os.Getenv("GOSH_ACTIVE") == "1" && !*nested
	var saved *shell.Saved
	var savedDir string
	if *saveAs != "" && !*resume {
		if !inside {
			fmt.Fprintln(os.Stderr, "gosh: -save 는 gosh 안에서 씁니다.", shell.SaveHelp())
			return 1
		}
		return toParent("save " + *saveAs)
	}
	if *resume {
		savedDir = shell.SavedDirFor(h)
		name := fs.Arg(0)
		if name == "" {
			if !isTTY(os.Stdin) || !isTTY(os.Stdout) {
				fmt.Print(shell.SavedList(savedDir))
				return 0
			}
			if savedDir == "" || len(shell.ListSaved(savedDir)) == 0 {
				fmt.Fprintln(os.Stderr, "저장한 것이 없습니다. gosh 안에서 save 이름 으로 저장합니다.")
				return 1
			}
			var err error
			if name, err = shell.PickSaved(savedDir); err != nil {
				fmt.Fprintln(os.Stderr, "gosh:", err)
				return 1
			}
			if name == "" {
				return 0
			}
		}
		var why string
		if saved, why = shell.OpenSaved(savedDir, name); saved == nil {
			fmt.Fprintln(os.Stderr, "gosh:", why)
			return 1
		}
		if inside {
			return toParent("resume " + name)
		}
	}
	if inside {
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

		Auto:       *auto,
		Resume:     saved,
		ResumeDir:  savedDir,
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

// splitMain 은 나눈 화면을 띄운다. 칸마다 이 실행 파일을 평소대로 다시 띄운다 (internal/split).
func splitMain(h, sh, guard string, resume bool, args []string) int {
	if shell.InPane() {
		fmt.Fprintln(os.Stderr, "gosh: 이미 나눈 화면 안입니다. 칸을 더 만들려면 F8 을 누른 뒤 Enter 를 누르십시오.")
		return 1
	}
	if sh == "" {
		fmt.Fprintln(os.Stderr, "gosh: csh/tcsh 를 찾을 수 없습니다. -shell 로 지정하세요.")
		return 1
	}
	n := 0
	if len(args) > 0 {
		v, err := strconv.Atoi(args[0])
		if err != nil || v < 1 || v > 9 || len(args) > 1 {
			fmt.Fprintln(os.Stderr, "gosh: 사용법: gosh -split [칸 수 1~9]   지난번 배치로: gosh -split -r")
			return 2
		}
		n = v
	}
	exe, err := os.Executable()
	if err != nil {
		exe = filepath.Join(h, "bin", "gosh")
	}
	exe = strings.TrimSuffix(exe, " (deleted)")
	sub := []string{"-nested", "-shell", sh}
	if guard != "" {
		sub = append(sub, "-guard", guard)
	}
	code, err := split.Run(split.Config{Exe: exe, Args: sub, Hist: home.HistoryPath(h), Resume: resume, Panes: n})
	if err != nil {
		fmt.Fprintln(os.Stderr, "gosh:", err)
		if code == 0 {
			code = 1
		}
	}
	return code
}

// toParent 는 이 창의 gosh 에 저장·다시 보기를 부탁한다. 다음 프롬프트에서 처리된다.
func toParent(req string) int {
	pid, _ := strconv.Atoi(os.Getenv("GOSH_PID"))
	if !sess.ParentHasCap(pid, sess.CapSave) {
		fmt.Fprintln(os.Stderr, "gosh: 이 창의 gosh 는 저장 기능이 없는 예전 버전입니다. gosh -doctor 의 U 로 바꾸거나 새 터미널에서 쓰십시오.")
		return 1
	}
	if f := strings.Fields(req); len(f) != 2 {
		fmt.Fprintln(os.Stderr, "gosh:", shell.SaveHelp())
		return 2
	}
	if err := shell.SendToParent(req); err != nil {
		fmt.Fprintln(os.Stderr, "gosh:", err)
		return 1
	}
	return 0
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
