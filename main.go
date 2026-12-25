package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const (
	sufResOff     = "_res_off"
	sufResRefused = "_res_refsed"
	sufResFail    = "_res_fail"
	sufResCancel  = "_res_cancel"
	sufOSInstall  = "_os_install"
	sufNoSvrAuto  = "_nosvrauto"
)

type optionDoc struct {
	flag, arg, def, summary string
	detail                  []string
}

var optionDocs = []optionDoc{
	{"w", "<파일>", "(선택*)", "호스트 목록 파일 (병렬 SCP 모드, *미지정 시 단일 scp 모드)", []string{
		"한 줄에 호스트 하나, 또는 쉼표/공백으로 여러 개를 나열할 수 있습니다. # 으로 시작하는 줄은 주석입니다.",
		"범위 표기를 지원합니다: esxi[0001-0020], qwer[2660,2671,2826-2829], hostname[0001-0002]ev[01-03]",
		"gossh -b 가 내는 요약(svr[01-10],db1)을 그대로 넣어도 됩니다.",
		"한 줄을 '서버  파일  /목적지' 세 칸으로 적으면 서버마다 다른 파일을 각자 경로로 보냅니다. 이때는 'goscp -w 파일' 까지만 칩니다.",
		"  예) svrA  A.txt  /root        (칸은 공백·탭으로 띄움, 서버 칸에는 svr[01-10],db1 도 가능, 폴더는 -r)",
		"  보내기 전에 서버별 파일과 경로를 표로 보여 주고, 틀린 줄이 하나라도 있으면 아무것도 보내지 않고 줄 번호를 알려 줍니다.",
		"서버 이름을 가로로 띄어 나열한 목록이면 한 줄에 하나씩 세로로 정렬해 저장할지 묻습니다(원본은 .bak, -script 면 묻지 않음).",
		"중복 호스트는 자동으로 제거됩니다. -w 파일, -w=파일, -w^파일, -w파일 형태 모두 가능합니다.",
		"-w 없이 'goscp 파일 호스트:/경로' 로 실행하면 표준 scp 와 같은 단일 호스트 고속 모드로 동작합니다.",
	}},
	{"r", "", "false", "디렉토리 재귀 복사", []string{
		"로컬 디렉토리와 하위 파일·권한 구조를 유지해 원격으로 복사합니다.",
	}},
	{"u", "<계정>", "root", "SSH 접속 계정", []string{
		"단일 scp 모드에서 'user@host:/경로' 를 쓰면 그 계정이 우선합니다.",
	}},
	{"p", "<비밀번호>", "(없음)", "SSH 비밀번호 (키 인증 실패 시에만 폴백)", []string{
		"SSH 키 인증을 항상 먼저 시도하고, 키로 접속되지 않는 호스트에만 이 비밀번호를 사용합니다.",
	}},
	{"askpass", "", "false", "시작 시 비밀번호를 화면에 보이지 않게 입력받음", []string{
		"셸 히스토리에 비밀번호를 남기지 않으려 할 때 사용합니다.",
	}},
	{"i", "<키파일>", "(자동탐색)", "SSH 개인키 경로", []string{
		"지정하지 않으면 ~/.ssh/id_ed25519 → id_ecdsa → id_rsa 순서로 찾습니다.",
	}},
	{"P", "<포트>", "22", "SSH 포트 번호", []string{
		"호스트 파일에 host:포트 형태로 적은 호스트는 그 포트를 우선 사용합니다.",
	}},
	{"c", "<N>", "200", "동시 전송 수 (용량별 자동 상한 적용)", []string{
		"총 전송 용량에 따라 자동 상한이 적용됩니다: <1MB: 200 / 1~50MB: 50 / 50~500MB: 10 / 500MB+: 3.",
	}},
	{"cf", "<N>", "0", "동시 전송 수 강제 지정 (용량·/user/ 자동 제한 무시)", []string{
		"용량별 안전장치 상한을 무시하고 지정한 수량으로 병렬 전송합니다.",
	}},
	{"t", "<초>", "15", "SSH 접속 제한시간(초, 전송 중엔 미적용)", []string{
		"TCP 연결 + SSH 핸드셰이크 + 로그인까지만 적용되며, 로그인 후 대용량 전송 중에는 끊기지 않습니다.",
	}},
	{"J", "<점프서버>", "(없음)", "점프 서버 경유 전송: 모든 대상에 이 서버를 거쳐 접속 (계정 root, 포트 22)", []string{
		"gossh -J 와 같습니다. 직접 접속은 해 보지 않고 바로 점프 서버를 거치며, -w 목록(세 칸 목록 포함)·단일 scp·-r 에서 모두 됩니다.",
		"파일은 점프 서버를 지나가기만 하고 그 서버 디스크에는 남지 않습니다. 점프 서버에 설치할 것도 없습니다(TCP 포워딩).",
		"점프 서버 계정은 root, 포트는 22 만 씁니다. 대상 서버는 -u(기본 root), -P(기본 22)를 따릅니다. 대상 이름은 점프 서버가 해석합니다.",
		"점프 서버 인증은 대상과 똑같이 -i / 기본 키 / -p 를 씁니다. 점프 서버에는 한 번만 접속해서 모든 대상이 같이 씁니다.",
		fmt.Sprintf("동시 전송 수는 자동으로 %d대까지입니다(용량별 상한이 더 낮으면 그 값). -c 로 줄이고 -cf 로 강제 지정합니다.", jumpConcurrencyCap),
		"점프 서버 접속이 실패하거나 포워딩이 막혀 있으면(AllowTcpForwarding no) [점프] 안내를 한 번 찍고 대상들은 접속불가가 됩니다.",
	}},
	{"mkdir", "", "false", "원격 디렉토리 부재 시 묻지 않고 자동 생성", []string{
		"미지정 시 디렉토리가 없는 호스트를 모아둔 뒤 작업 말미에 생성 후 재전송할지(y/N) 묻습니다.",
	}},
	{"no-bak", "", "false", "기존 원격 파일 백업(.날짜_시간.bak) 생략", []string{
		"기본값은 원격에 파일이 이미 존재하면 <파일명>.261225_0920.bak(년월일_시분) 으로 백업한 뒤 원자적으로 교체합니다.",
		"보낼 때마다 새 백업이 남고 예전 백업은 덮지 않습니다. 같은 분에 또 보내면 _2, _3 이 붙습니다(app.conf.261225_0920_2.bak).",
		"날짜·시간은 goscp 를 실행한 서버의 시작 시각이라, 한 번 보낸 백업은 모든 서버에서 이름이 같습니다.",
	}},
	{"allow-empty", "", "false", "0바이트(빈 파일) 전송 허용", []string{
		"실수로 빈 파일로 원격 설정을 덮어쓰는 사고를 막기 위해 기본적으로 0바이트 원본은 차단됩니다.",
	}},
	{"b", "", "false", "결과가 같은 호스트끼리 묶어서 출력 (clush -b)", []string{
		"전송 완료 메시지 본문이 같은 호스트를 svr[01-10] 처럼 묶어 한 번만 출력합니다.",
	}},
	{"m", "", "false", "행리스트보기 (60초 이상 진행 중 호스트 확인)", []string{
		"실행 중 Enter 를 누르면 60초 이상 전송 중이거나 완료된 호스트와 진행시간을 보여줍니다.",
	}},
	{"pm", "", "false", "OS 설치중 감지 + /user/svrauto 경로 접근 점검", []string{
		"~/.profile 에 anaconda 가 있으면 OS 설치중으로 제외(<호스트파일>_os_install)합니다.",
	}},
	{"script", "", "false", "요약·색상·질문 없이 순수 결과만 출력", []string{
		"자동화 스크립트에서 호출할 때 사용합니다. 대화형 비밀번호/디렉토리 생성 질문도 생략됩니다.",
	}},
	{"dnlgjawkrdjqghkrdls", "", "false", "공유 스토리지 다중 쓰기 승인", []string{
		"여러 서버가 NFS/autofs(/user/ 등) 같은 공유 스토리지에 동시에 쓰는 것은 기본 차단되며, 이 옵션을 주면 전송합니다.",
		"/, /etc/passwd, /boot 같은 시스템 경로는 막지 않습니다. 기존 파일은 .날짜_시간.bak 으로 백업한 뒤 교체합니다.",
	}},
}

func optionLabel(d optionDoc) string {
	if d.arg == "" {
		return "-" + d.flag
	}
	return "-" + d.flag + " " + d.arg
}

func buildUsageText(name string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s - 고속 병렬 SCP 및 단일 SCP 배포 도구 (gossh 인증·결과파일 규칙 호환)\n\n", name)
	fmt.Fprintf(&b, "사용법 (병렬 모드): %s -w <호스트파일> [옵션] <로컬경로...> <원격경로>\n", name)
	fmt.Fprintf(&b, "사용법 (서버마다 다른 파일): %s -w <목록파일> [옵션]    (목록 한 줄: 서버  파일  /목적지)\n", name)
	fmt.Fprintf(&b, "사용법 (단일 모드): %s [옵션] <로컬경로...> [user@]호스트:<원격경로>\n", name)
	fmt.Fprintf(&b, "점프 서버 경유(-J): %s -J <점프서버> -w <호스트파일> <로컬경로...> <원격경로>    (단일 모드도 같음)\n", name)
	fmt.Fprintf(&b, "옵션별 실제 사용 예시: %s -h <옵션> [<옵션> ...]   (예: %s -h -b, %s -h r, %s -h scp)\n\n", name, name, name, name)

	b.WriteString("[옵션 표]\n")
	optW := displayWidth("옵션")
	defW := displayWidth("기본값")
	for _, d := range optionDocs {
		if w := displayWidth(optionLabel(d)); w > optW {
			optW = w
		}
		if w := displayWidth(d.def); w > defW {
			defW = w
		}
	}
	fmt.Fprintf(&b, "  %s  %s  %s\n", padRight("옵션", optW), padRight("기본값", defW), "설명")
	fmt.Fprintf(&b, "  %s  %s  %s\n", strings.Repeat("-", optW), strings.Repeat("-", defW), strings.Repeat("-", 44))
	for _, d := range optionDocs {
		fmt.Fprintf(&b, "  %s  %s  %s\n", padRight(optionLabel(d), optW), padRight(d.def, defW), d.summary)
	}
	fmt.Fprintf(&b, "\n※ 각 옵션의 상세 동작과 실제 출력 예시는 '%s -h <옵션>' 으로 확인하세요.\n", name)
	return b.String()
}

func printUsage() {
	printUsageTo(os.Stderr, filepath.Base(os.Args[0]))
}

func printUsageTo(w io.Writer, name string) {
	fmt.Fprint(w, buildUsageText(name))
}

type runSummary struct {
	jobs                        int // 세 칸 목록이면 전체 파일 건수, 아니면 0
	total, concurrency, success int
	elapsed                     time.Duration
	reachable                   int // -pm: 전송에 성공한 서버 수
	pmMode                      bool
	osInstallHosts              []string
	noSvrAutoHosts              []string
	copyFailedHosts             []string
	failedHosts                 []string
	refusedHosts                []string
	canceledHosts               []string
	osInstallFile               string
	noSvrAutoFile               string
	failFile                    string
	offFile                     string
	refusedFile                 string
	cancelFile                  string
	jumpName                    string // -J 를 준 경우에만: 점프 서버 이름
}

func printSummary(s runSummary) {
	fmt.Fprintln(os.Stderr, colorize(colorCyanB, "\n================= 작업 요약 ================="))
	unit := "대"
	if s.jobs > 0 {
		unit = "건"
		fmt.Fprintf(os.Stderr, "총 대상 서버 : %d 대, 파일 %d 건 (소요시간: %v)\n", s.total, s.jobs, s.elapsed)
	} else {
		fmt.Fprintf(os.Stderr, "총 대상 서버 : %d 대 (소요시간: %v)\n", s.total, s.elapsed)
	}
	if s.jumpName != "" {
		fmt.Fprintf(os.Stderr, " 점프 서버 : %s (모든 대상 경유)\n", s.jumpName)
	}
	fmt.Fprintf(os.Stderr, " 동시 전송 수 : %d\n", s.concurrency)
	fmt.Fprintln(os.Stderr, colorize(colorGreen, fmt.Sprintf(" 정상 복사·검증 완료 : %d %s", s.success, unit)))

	if len(s.osInstallHosts) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorYellow, fmt.Sprintf(" OS 설치중 : %d 대", len(s.osInstallHosts))))
		for _, h := range s.osInstallHosts {
			fmt.Fprintf(os.Stderr, "   - %s\n", h)
		}
		fmt.Fprintf(os.Stderr, "  -> %s 에 목록 저장됨\n", s.osInstallFile)
	}

	if s.pmMode && len(s.noSvrAutoHosts) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorYellow, fmt.Sprintf(" svrauto미접근 : 접속가능 %d대 중 %d대", s.reachable, len(s.noSvrAutoHosts))))
		fmt.Fprintf(os.Stderr, "  -> %s 에 목록 저장됨\n", s.noSvrAutoFile)
	}

	copyFailLine := fmt.Sprintf(" 복사·검증 실패 : %d %s", len(s.copyFailedHosts), unit)
	if len(s.copyFailedHosts) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorRed, copyFailLine))
		fmt.Fprintf(os.Stderr, "  -> %s 에 목록 저장됨\n", s.failFile)
	} else {
		fmt.Fprintln(os.Stderr, copyFailLine)
	}

	failLine := fmt.Sprintf(" 접속·인증 불가(Timeout/인증실패 등) : %d %s", len(s.failedHosts), unit)
	if len(s.failedHosts) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorRed, failLine))
		fmt.Fprintf(os.Stderr, "  -> %s 에 목록 저장됨\n", s.offFile)
	} else {
		fmt.Fprintln(os.Stderr, failLine)
	}

	refusedLine := fmt.Sprintf(" Refused(포트 닫힘) : %d %s", len(s.refusedHosts), unit)
	if len(s.refusedHosts) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorRed, refusedLine))
		fmt.Fprintf(os.Stderr, "  -> %s 에 목록 저장됨\n", s.refusedFile)
	} else {
		fmt.Fprintln(os.Stderr, refusedLine)
	}

	if len(s.canceledHosts) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorYellow, fmt.Sprintf(" 사용자 취소(Ctrl+C) : %d %s", len(s.canceledHosts), unit)))
		fmt.Fprintf(os.Stderr, "  -> %s 에 목록 저장됨\n", s.cancelFile)
	}
	if atomic.LoadInt32(&aborted) == 1 {
		fmt.Fprintln(os.Stderr, colorize(colorYellow, fmt.Sprintf(" 전체 중단됨 : 미실행 %d %s", atomic.LoadInt64(&notRunCount), unit)))
	}
	fmt.Fprintln(os.Stderr, colorize(colorCyanB, "============================================="))
}

func main() {
	os.Exit(runCLI(os.Args))
}

func runCLI(argv []string) int {
	resetExecState()
	fs := flag.NewFlagSet(filepath.Base(argv[0]), flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	hostFile := fs.String("w", "", "호스트 목록 파일 경로")
	recursive := fs.Bool("r", false, "디렉토리 재귀 복사")
	user := fs.String("u", "root", "SSH 접속 계정")
	password := fs.String("p", "", "SSH 접속 비밀번호")
	askPass := fs.Bool("askpass", false, "실행 시작 시 비밀번호를 숨김 입력")
	keyPath := fs.String("i", "", "SSH 키 파일 경로")
	port := fs.String("P", "22", "SSH 포트")
	concurrency := fs.Int("c", defaultConcurrency, "동시 전송 수")
	forceConcurrency := fs.Int("cf", 0, "동시 전송 수 강제 지정 (용량·/user/ 자동 제한 무시)")
	timeoutSec := fs.Int("t", 15, "접속 타임아웃 초 (기본 15초)")
	jumpSpec := fs.String("J", "", "점프 서버 호스트명: 모든 대상에 이 서버를 거쳐 접속 (계정 root, 포트 22)")
	mkdirMode := fs.Bool("mkdir", false, "원격 디렉토리 부재 시 자동 생성")
	noBak := fs.Bool("no-bak", false, "기존 원격 파일 백업(.날짜_시간.bak) 생략")
	allowEmpty := fs.Bool("allow-empty", false, "0바이트 빈 파일 전송 허용")
	bMode := fs.Bool("b", false, "clush 스타일 동일 결과 호스트 묶음 출력")
	mMode := fs.Bool("m", false, "행리스트보기 (60초 이상 진행 중 호스트)")
	pmMode := fs.Bool("pm", false, "OS 설치중 감지 + /user/svrauto 접근 점검")
	scriptMode := fs.Bool("script", false, "요약·색상·질문 없이 결과만 출력")
	dangerConfirm := fs.Bool("dnlgjawkrdjqghkrdls", false, "공유 스토리지 다중 쓰기 승인")

	binName := filepath.Base(argv[0])
	if len(argv) == 1 {
		printUsageTo(os.Stderr, binName)
		return 1
	}
	if len(argv) == 2 && isHelpArg(argv[1]) {
		printUsageTo(os.Stdout, binName)
		return 0
	}
	if len(argv) > 2 && isHelpArg(argv[1]) {
		return runHelpExamples(binName, argv[2:])
	}

	fs.Usage = func() { printUsageTo(os.Stderr, binName) }
	if err := fs.Parse(preprocessArgs(argv[1:])); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}

	stdoutTTY = isCharDevice(os.Stdout)
	stderrTTY = isCharDevice(os.Stderr)
	colorEnabled = !*scriptMode && stderrTTY
	colorOutEnabled = !*scriptMode && stdoutTTY

	jumpHost := ""
	var jumpErr error
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "J" { // -J "" 처럼 빈 값도 직접 접속으로 넘어가지 않고 오류로 알린다
			jumpHost, jumpErr = parseJumpHost(*jumpSpec)
		}
	})
	if jumpErr != nil {
		fmt.Fprintf(os.Stderr, "-J 값이 올바르지 않습니다: %v (형식: -J 호스트명)\n", jumpErr)
		return 1
	}

	args := fs.Args()
	cleanHostFile := strings.TrimPrefix(*hostFile, "^")

	// 목록 파일을 먼저 읽어 세 칸(서버 파일 목적지) 목록인지 본다. 파일·경로 인자가 있으면 기존 방식이다.
	var jobs []sendJob
	if cleanHostFile != "" && (len(args) == 0 || len(args) >= 2) {
		lines, err := readListLines(cleanHostFile)
		switch {
		case err != nil:
			fmt.Fprintf(os.Stderr, "호스트 파일을 열 수 없습니다: %v\n", err)
			return 1
		case len(args) == 0 && (hasJobLine(lines) || hasJobHint(lines)):
			var problems []lineProblem
			jobs, problems = parseJobLines(lines, jobOptions{recursive: *recursive, allowEmpty: *allowEmpty})
			if len(problems) > 0 {
				printLineProblems(cleanHostFile, problems)
				return 1
			}
		case hasJobLine(lines):
			fmt.Fprintf(os.Stderr, "%s 에 이미 서버마다 보낼 파일과 목적지가 적혀 있습니다. 뒤의 파일·경로는 빼고 '%s -w %s' 로 실행하세요. (아무것도 보내지 않았습니다)\n", cleanHostFile, binName, cleanHostFile)
			return 1
		case !*scriptMode && isTerminal(os.Stdin):
			offerVertical(cleanHostFile, lines, promptLine)
		}
	}
	jobMode := len(jobs) > 0

	if len(args) < 2 && !jobMode {
		if cleanHostFile != "" && len(args) == 0 {
			fmt.Fprintf(os.Stderr, "보낼 파일과 경로가 없습니다. '%s -w %s <파일> <원격경로>' 로 실행하거나, 목록의 각 줄을 '서버  파일  /목적지' 세 칸으로 적어 주세요.\n전체 사용법: %s -h\n", binName, cleanHostFile, binName)
			return 1
		}
		printUsageTo(os.Stderr, binName)
		return 1
	}

	// 단일 표준 scp 모드 판별: -w 가 없고 마지막 인자가 [user@]host:path 형식인 경우
	singleMode := false
	var singleTarget remoteTarget
	if *hostFile == "" {
		rt, ok := parseRemoteTarget(args[len(args)-1])
		if !ok {
			fmt.Fprintln(os.Stderr, "-w <호스트파일> 을 지정하거나 'goscp [옵션] <로컬경로> [user@]호스트:<원격경로>' 형식으로 실행하세요.")
			printUsageTo(os.Stderr, binName)
			return 1
		}
		singleMode = true
		singleTarget = rt
	}

	var localSources []string
	remoteDest := ""
	if !jobMode {
		localSources = args[:len(args)-1]
		remoteDest = args[len(args)-1]
	}
	effectiveUser := *user
	effectivePort := *port
	if singleMode {
		remoteDest = singleTarget.Path
		if singleTarget.User != "" {
			effectiveUser = singleTarget.User
		}
		if singleTarget.Port != "" && *port == "22" {
			effectivePort = singleTarget.Port
		}
	}

	// 비밀번호 숨김 입력 (-askpass)
	pwVal := *password
	if *askPass && pwVal == "" {
		pw, err := promptPassword("SSH 비밀번호 입력: ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "비밀번호 입력 실패: %v\n", err)
			return 1
		}
		pwVal = pw
	}

	// 인증 수단 구성 (키 최우선, 비밀번호 폴백)
	authMethods, hasKeys, err := getAuthMethodsWithCount(*keyPath, pwVal)
	if err != nil {
		fmt.Fprintf(os.Stderr, "SSH 인증 설정 오류: %v\n", err)
		return 1
	}
	if !hasKeys && pwVal == "" && *scriptMode {
		fmt.Fprintln(os.Stderr, "SSH 인증 설정 오류: 사용 가능한 SSH 키가 없고 -p/-askpass 비밀번호도 지정되지 않았습니다.")
		return 1
	}

	// 로컬 소스 스캔 및 0바이트 가드 + 1회 해시 계산 (세 칸 목록은 읽을 때 이미 마침)
	var manifest *sourceManifest
	topSingleDirName := ""
	if !jobMode {
		manifest, err = prepareSources(localSources, *recursive, *allowEmpty)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if manifest.topCount == 1 && manifest.hasDir {
			topSingleDirName = filepath.Base(filepath.Clean(localSources[0]))
		}
	}

	net.DefaultResolver = &net.Resolver{PreferGo: true}
	dnsSem := make(chan struct{}, dnsLookupConcurrency)
	timeout := time.Duration(*timeoutSec) * time.Second
	bakStamp := ""
	if !*noBak {
		bakStamp = time.Now().Format(bakStampFormat)
	}

	var jump *jumpConfig
	if jumpHost != "" {
		jump = newJumpConfig(jumpHost, jumpPort, authMethods, timeout)
		defer jump.close()
	}

	startInterruptHandler()

	// =========================================================================
	// 모드 2: 단일 호스트 표준 scp 호환 모드 (goscp file hostname:/root)
	// =========================================================================
	if singleMode {
		opts := transferOpts{
			user:          effectiveUser,
			port:          effectivePort,
			timeout:       timeout,
			authMethods:   authMethods,
			pmMode:        *pmMode,
			allowMkdir:    *mkdirMode,
			bakStamp:      bakStamp,
			multiHost:     false,
			dangerConfirm: *dangerConfirm,
			jump:          jump,
		}

		res := runSingleTransfer(singleTarget.Host, manifest, topSingleDirName, remoteDest, opts, dnsSem, !*scriptMode)

		// 키 인증 실패 시 표준 scp 처럼 비밀번호 1회 물어봐 재시도
		if res.outcome == outcomeAuthFail && pwVal == "" && !*scriptMode {
			pw, perr := promptPassword(fmt.Sprintf("%s@%s's password: ", effectiveUser, singleTarget.Host))
			if perr == nil && pw != "" {
				opts.authMethods = getPasswordOnlyAuthMethods(pw)
				res = runSingleTransfer(singleTarget.Host, manifest, topSingleDirName, remoteDest, opts, dnsSem, !*scriptMode)
			}
		}

		// 원격 디렉토리 부재 시 즉시 생성 여부 질문 후 재시도
		if res.outcome == outcomeMissingDir && !*mkdirMode && !*scriptMode {
			ans := strings.ToLower(promptLine(fmt.Sprintf("원격 디렉토리(%s)가 없습니다. 생성(mkdir -p)하고 전송하시겠습니까? (y/N): ", res.missingDir)))
			if ans == "y" || ans == "yes" {
				opts.allowMkdir = true
				res = runSingleTransfer(singleTarget.Host, manifest, topSingleDirName, remoteDest, opts, dnsSem, !*scriptMode)
			}
		}

		if res.outcome == outcomeOK {
			fmt.Fprintln(os.Stdout, colorizeOut(colorGreen, fmt.Sprintf("%s: %s", res.host, res.message)))
			return 0
		}
		fmt.Fprintln(os.Stderr, colorize(colorRed, fmt.Sprintf("%s: ERROR: %s", res.host, res.message)))
		return 1
	}

	// =========================================================================
	// 모드 1: 병렬 SCP 모드 (-w <hostfile>)
	// =========================================================================
	offFilename := cleanHostFile + sufResOff
	refusedFilename := cleanHostFile + sufResRefused
	failFilename := cleanHostFile + sufResFail
	cancelFilename := cleanHostFile + sufResCancel
	osInstallFilename := cleanHostFile + sufOSInstall
	noSvrAutoFilename := cleanHostFile + sufNoSvrAuto

	for _, f := range []string{offFilename, refusedFilename, failFilename, cancelFilename, osInstallFilename, noSvrAutoFilename} {
		os.Remove(f)
	}

	if !jobMode {
		hosts, err := loadHostsFile(cleanHostFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "호스트 파일을 열 수 없습니다: %v\n", err)
			return 1
		}
		for _, h := range hosts {
			jobs = append(jobs, sendJob{host: h, manifest: manifest, topDir: topSingleDirName, dest: remoteDest})
		}
	}
	if len(jobs) == 0 {
		fmt.Fprintf(os.Stderr, "경고: %s 파일에 등록된 호스트가 없습니다.\n", cleanHostFile)
		return 0
	}
	hosts := jobHosts(jobs)

	if jobMode && !*scriptMode {
		fmt.Fprint(os.Stderr, jobPlanText(cleanHostFile, jobs))
	}

	// 용량별 및 로컬 /user/ 안전장치 기반 동시성 결정 (서버마다 파일이 다르면 가장 큰 것 기준)
	var maxBytes int64
	for _, j := range jobs {
		if j.manifest.totalBytes > maxBytes {
			maxBytes = j.manifest.totalBytes
		}
		if jobMode {
			localSources = append(localSources, j.src)
		}
	}
	effectiveConcurrency, limitNotice := calcEffectiveConcurrency(*concurrency, *forceConcurrency, maxBytes, localSources)
	if jump != nil && *forceConcurrency <= 0 && effectiveConcurrency > jumpConcurrencyCap {
		effectiveConcurrency = jumpConcurrencyCap
		if len(hosts) > jumpConcurrencyCap { // 대상이 상한보다 적으면 달라지는 것이 없어 알리지 않음
			limitNotice = fmt.Sprintf("[안전장치] 점프 서버 경유 전송이라 동시 전송 수를 %d대로 제한합니다. (강제 지정: -cf <숫자>)", jumpConcurrencyCap)
		}
	}
	if limitNotice != "" && !*scriptMode {
		fmt.Fprintln(os.Stderr, colorize(colorYellow, limitNotice))
	}

	// -m 행리스트 설정
	if *mMode {
		if !stderrTTY || !isCharDevice(os.Stdin) {
			fmt.Fprintln(os.Stderr, "[-m] 터미널에서 실행한 경우에만 행리스트보기를 쓸 수 있어 무시합니다.")
		} else if restore, err := enableCbreak(int(os.Stdin.Fd())); err != nil {
			fmt.Fprintf(os.Stderr, "[-m] 키 입력 모드를 설정할 수 없어 무시합니다: %v\n", err)
		} else {
			cbreakRestore = restore
			monitorOn = true
		}
	}

	bunchMode := *bMode && !*scriptMode
	opts := transferOpts{
		user:          effectiveUser,
		port:          effectivePort,
		timeout:       timeout,
		authMethods:   authMethods,
		pmMode:        *pmMode,
		allowMkdir:    *mkdirMode,
		bakStamp:      bakStamp,
		multiHost:     len(hosts) > 1,
		dangerConfirm: *dangerConfirm,
		bunchMode:     bunchMode,
		jump:          jump,
	}

	startTime := time.Now()

	// 1차 병렬 전송
	results := runBatchTransfer(jobs, opts, effectiveConcurrency, dnsSem, !*scriptMode, monitorOn)

	// 결과가 want 중 하나인 작업의 번호를 돌려준다.
	pick := func(want ...transferOutcome) (idx []int) {
		for i, r := range results {
			for _, w := range want {
				if r.outcome == w {
					idx = append(idx, i)
				}
			}
		}
		return idx
	}
	jobsAt := func(idx []int) (out []sendJob) {
		for _, i := range idx {
			out = append(out, jobs[i])
		}
		return out
	}
	// 고른 작업만 낮은 동시성(최대 50)으로 다시 보내고 결과를 바꿔 넣는다.
	resend := func(idx []int, o transferOpts, showProgress bool) {
		conc := effectiveConcurrency
		if conc > 50 {
			conc = 50
		}
		for n, r := range runBatchTransfer(jobsAt(idx), o, conc, dnsSem, showProgress, false) {
			results[idx[n]] = r
		}
	}

	// 2차 재검증: 일시적 네트워크 혼잡(Timeout/Refused) 호스트만 낮은 동시성(최대 50, 타임아웃 최대 8초)으로 재시도
	if atomic.LoadInt32(&aborted) != 1 {
		if retry := pick(outcomeNetFail, outcomeRefused); len(retry) > 0 {
			if !*scriptMode {
				fmt.Fprintf(os.Stderr, "재검증 중(%d대, 낮은 동시성으로 재시도)...\n", len(jobHosts(jobsAt(retry))))
			}
			jump.beginRecheck()
			retryOpts := opts
			if retryOpts.timeout > retryConnectTimeout {
				retryOpts.timeout = retryConnectTimeout
			}
			resend(retry, retryOpts, false)
			var recovered []int
			for _, i := range retry {
				if results[i].outcome == outcomeOK {
					recovered = append(recovered, i)
				}
			}
			if len(recovered) > 0 && !*scriptMode {
				fmt.Fprintf(os.Stderr, "재검증 결과: %d대는 실제로 접속/전송 완료됨.\n", len(jobHosts(jobsAt(recovered))))
			}
		}
	}

	// 구제 1: -p 미지정 시 키 인증 실패 호스트에 대해 비밀번호 입력받아 재전송
	if atomic.LoadInt32(&aborted) != 1 && pwVal == "" && !*scriptMode {
		if authFail := pick(outcomeAuthFail); len(authFail) > 0 {
			authFailHosts := jobHosts(jobsAt(authFail))
			fmt.Fprintf(os.Stderr, "\n패스워드 없이 접속 불가능한 서버가 %d대 있습니다 (%s).\n", len(authFailHosts), strings.Join(compressHosts(authFailHosts), ","))
			pw, perr := promptPassword("비밀번호를 입력해 해당 서버들만 재전송하시겠습니까? (빈 줄 Enter 시 건너뜀): ")
			if perr == nil && pw != "" {
				pwOpts := opts
				pwOpts.authMethods = getPasswordOnlyAuthMethods(pw)
				resend(authFail, pwOpts, !*scriptMode)
				opts.authMethods = append(opts.authMethods, getPasswordOnlyAuthMethods(pw)...)
			}
		}
	}

	// 구제 2: 원격 디렉토리 부재로 실패한 호스트에 대해 디렉토리 생성 후 재전송 여부 질문
	if atomic.LoadInt32(&aborted) != 1 && !*mkdirMode && !*scriptMode {
		if missing := pick(outcomeMissingDir); len(missing) > 0 {
			missingHosts := jobHosts(jobsAt(missing))
			var dirList []string
			seenDir := map[string]bool{}
			for _, i := range missing {
				if d := results[i].missingDir; d != "" && !seenDir[d] {
					seenDir[d] = true
					dirList = append(dirList, d)
				}
			}
			fmt.Fprintf(os.Stderr, "\n원격 디렉토리가 없어 실패한 서버가 %d대 있습니다 (%s)\n", len(missingHosts), strings.Join(compressHosts(missingHosts), ","))
			if len(dirList) > 0 {
				fmt.Fprintf(os.Stderr, "  누락 경로: %s\n", strings.Join(dirList, ", "))
			}
			ans := strings.ToLower(promptLine(fmt.Sprintf("디렉토리가 없는 %d대 호스트에 디렉토리를 생성(mkdir -p)하고 다시 전송하시겠습니까? (y/N): ", len(missingHosts))))
			if ans == "y" || ans == "yes" {
				mkOpts := opts
				mkOpts.allowMkdir = true
				resend(missing, mkOpts, !*scriptMode)
			}
		}
	}

	// 최종 결과 집계 (목록 순서 유지)
	okIdx := pick(outcomeOK)
	osInstallJobs := jobsAt(pick(outcomeOSInstall))
	refusedJobs := jobsAt(pick(outcomeRefused))
	failedJobs := jobsAt(pick(outcomeNetFail, outcomeAuthFail))
	copyFailedJobs := jobsAt(pick(outcomeMissingDir, outcomeCopyFail))
	var canceledJobs, noSvrAutoJobs []sendJob
	for _, i := range pick(outcomeCanceled) {
		if !results[i].notRun { // 미실행은 notRunCount 로 집계
			canceledJobs = append(canceledJobs, jobs[i])
		}
	}
	bunchOutputs := map[string]string{}
	for _, i := range okIdx {
		if bunchMode {
			if prev := bunchOutputs[jobs[i].host]; prev != "" {
				bunchOutputs[jobs[i].host] = prev + "\n" + results[i].message
			} else {
				bunchOutputs[jobs[i].host] = results[i].message
			}
		}
		if results[i].svrautoBad {
			noSvrAutoJobs = append(noSvrAutoJobs, jobs[i])
		}
	}
	noSvrAutoHosts := jobHosts(noSvrAutoJobs)

	if bunchMode {
		printBunched(hosts, bunchOutputs)
		printUnreachableGroup(jobHosts(failedJobs), jobHosts(refusedJobs))
	}

	writeJobsToFile(offFilename, failedJobs)
	writeJobsToFile(refusedFilename, refusedJobs)
	writeJobsToFile(failFilename, copyFailedJobs)
	writeJobsToFile(cancelFilename, canceledJobs)
	writeJobsToFile(osInstallFilename, osInstallJobs)
	writeHostsToFile(noSvrAutoFilename, noSvrAutoHosts)

	if !*scriptMode {
		sum := runSummary{
			total:           len(hosts),
			concurrency:     effectiveConcurrency,
			success:         len(okIdx),
			reachable:       len(jobHosts(jobsAt(okIdx))),
			elapsed:         time.Since(startTime),
			pmMode:          *pmMode,
			osInstallHosts:  jobHosts(osInstallJobs),
			noSvrAutoHosts:  noSvrAutoHosts,
			copyFailedHosts: jobNames(copyFailedJobs),
			failedHosts:     jobNames(failedJobs),
			refusedHosts:    jobNames(refusedJobs),
			canceledHosts:   jobNames(canceledJobs),
			osInstallFile:   osInstallFilename,
			noSvrAutoFile:   noSvrAutoFilename,
			failFile:        failFilename,
			offFile:         offFilename,
			refusedFile:     refusedFilename,
			cancelFile:      cancelFilename,
			jumpName:        jumpHost,
		}
		if jobMode {
			sum.jobs = len(jobs)
		}
		printSummary(sum)
	}

	if len(failedJobs) > 0 || len(refusedJobs) > 0 || len(copyFailedJobs) > 0 || len(canceledJobs) > 0 {
		return 1
	}
	return 0
}
