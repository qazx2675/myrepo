package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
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
	{"mkdir", "", "false", "원격 디렉토리 부재 시 묻지 않고 자동 생성", []string{
		"미지정 시 디렉토리가 없는 호스트를 모아둔 뒤 작업 말미에 생성 후 재전송할지(y/N) 묻습니다.",
	}},
	{"no-bak", "", "false", "기존 원격 파일 .bak 백업 생략", []string{
		"기본값은 원격에 파일이 이미 존재하면 <파일명>.bak 으로 백업한 뒤 원자적으로 교체합니다.",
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
	{"dnlgjawkrdjqghkrdls", "", "false", "치명 경로 덮어쓰기 및 공유 스토리지 다중 쓰기 승인", []string{
		"/etc/passwd, /etc/shadow, /boot/*, / 등 치명 경로와 NFS/autofs 다중 쓰기는 기본 차단됩니다.",
		"이 옵션을 주면 대상 호스트 재입력 대조 및 y/N 확인 후 전송합니다.",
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
	fmt.Fprintf(&b, "사용법 (단일 모드): %s [옵션] <로컬경로...> [user@]호스트:<원격경로>\n", name)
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
	total, concurrency, success int
	elapsed                     time.Duration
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
}

func printSummary(s runSummary) {
	fmt.Fprintln(os.Stderr, colorize(colorCyanB, "\n================= 작업 요약 ================="))
	fmt.Fprintf(os.Stderr, "총 대상 서버 : %d 대 (소요시간: %v)\n", s.total, s.elapsed)
	fmt.Fprintf(os.Stderr, " 동시 전송 수 : %d\n", s.concurrency)
	fmt.Fprintln(os.Stderr, colorize(colorGreen, fmt.Sprintf(" 정상 복사·검증 완료 : %d 대", s.success)))

	if len(s.osInstallHosts) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorYellow, fmt.Sprintf(" OS 설치중 : %d 대", len(s.osInstallHosts))))
		for _, h := range s.osInstallHosts {
			fmt.Fprintf(os.Stderr, "   - %s\n", h)
		}
		fmt.Fprintf(os.Stderr, "  -> %s 에 목록 저장됨\n", s.osInstallFile)
	}

	if s.pmMode && len(s.noSvrAutoHosts) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorYellow, fmt.Sprintf(" svrauto미접근 : 접속가능 %d대 중 %d대", s.success, len(s.noSvrAutoHosts))))
		fmt.Fprintf(os.Stderr, "  -> %s 에 목록 저장됨\n", s.noSvrAutoFile)
	}

	copyFailLine := fmt.Sprintf(" 복사·검증 실패 : %d 대", len(s.copyFailedHosts))
	if len(s.copyFailedHosts) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorRed, copyFailLine))
		fmt.Fprintf(os.Stderr, "  -> %s 에 목록 저장됨\n", s.failFile)
	} else {
		fmt.Fprintln(os.Stderr, copyFailLine)
	}

	failLine := fmt.Sprintf(" 접속·인증 불가(Timeout/인증실패 등) : %d 대", len(s.failedHosts))
	if len(s.failedHosts) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorRed, failLine))
		fmt.Fprintf(os.Stderr, "  -> %s 에 목록 저장됨\n", s.offFile)
	} else {
		fmt.Fprintln(os.Stderr, failLine)
	}

	refusedLine := fmt.Sprintf(" Refused(포트 닫힘) : %d 대", len(s.refusedHosts))
	if len(s.refusedHosts) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorRed, refusedLine))
		fmt.Fprintf(os.Stderr, "  -> %s 에 목록 저장됨\n", s.refusedFile)
	} else {
		fmt.Fprintln(os.Stderr, refusedLine)
	}

	if len(s.canceledHosts) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorYellow, fmt.Sprintf(" 사용자 취소(Ctrl+C) : %d 대", len(s.canceledHosts))))
		fmt.Fprintf(os.Stderr, "  -> %s 에 목록 저장됨\n", s.cancelFile)
	}
	if atomic.LoadInt32(&aborted) == 1 {
		fmt.Fprintln(os.Stderr, colorize(colorYellow, fmt.Sprintf(" 전체 중단됨 : 미실행 %d 대", atomic.LoadInt64(&notRunCount))))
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
	mkdirMode := fs.Bool("mkdir", false, "원격 디렉토리 부재 시 자동 생성")
	noBak := fs.Bool("no-bak", false, "기존 원격 파일 .bak 백업 생략")
	allowEmpty := fs.Bool("allow-empty", false, "0바이트 빈 파일 전송 허용")
	bMode := fs.Bool("b", false, "clush 스타일 동일 결과 호스트 묶음 출력")
	mMode := fs.Bool("m", false, "행리스트보기 (60초 이상 진행 중 호스트)")
	pmMode := fs.Bool("pm", false, "OS 설치중 감지 + /user/svrauto 접근 점검")
	scriptMode := fs.Bool("script", false, "요약·색상·질문 없이 결과만 출력")
	dangerConfirm := fs.Bool("dnlgjawkrdjqghkrdls", false, "치명 경로 덮어쓰기 및 공유 스토리지 다중 쓰기 승인")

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

	args := fs.Args()
	if len(args) < 2 {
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

	localSources := args[:len(args)-1]
	remoteDest := args[len(args)-1]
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

	// 로컬 소스 스캔 및 0바이트 가드 + 1회 해시 계산
	manifest, err := prepareSources(localSources, *recursive, *allowEmpty)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	topSingleDirName := ""
	if manifest.topCount == 1 && manifest.hasDir {
		topSingleDirName = filepath.Base(filepath.Clean(localSources[0]))
	}

	// 치명 경로 덮어쓰기 가드
	if isDangerousRemotePath(remoteDest) && !*dangerConfirm {
		printDangerBlocked(remoteDest)
		return 1
	}

	net.DefaultResolver = &net.Resolver{PreferGo: true}
	dnsSem := make(chan struct{}, dnsLookupConcurrency)
	timeout := time.Duration(*timeoutSec) * time.Second

	startInterruptHandler()

	// =========================================================================
	// 모드 2: 단일 호스트 표준 scp 호환 모드 (goscp file hostname:/root)
	// =========================================================================
	if singleMode {
		if isDangerousRemotePath(remoteDest) && *dangerConfirm {
			if code := confirmDangerSingle(singleTarget.Host, remoteDest); code >= 0 {
				return code
			}
		}

		opts := transferOpts{
			user:          effectiveUser,
			port:          effectivePort,
			timeout:       timeout,
			authMethods:   authMethods,
			pmMode:        *pmMode,
			allowMkdir:    *mkdirMode,
			noBak:         *noBak,
			multiHost:     false,
			dangerConfirm: *dangerConfirm,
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
	cleanHostFile := strings.TrimPrefix(*hostFile, "^")
	offFilename := cleanHostFile + sufResOff
	refusedFilename := cleanHostFile + sufResRefused
	failFilename := cleanHostFile + sufResFail
	cancelFilename := cleanHostFile + sufResCancel
	osInstallFilename := cleanHostFile + sufOSInstall
	noSvrAutoFilename := cleanHostFile + sufNoSvrAuto

	for _, f := range []string{offFilename, refusedFilename, failFilename, cancelFilename, osInstallFilename, noSvrAutoFilename} {
		os.Remove(f)
	}

	hosts, err := loadHostsFile(cleanHostFile)
	if err != nil {
		log.Fatalf("호스트 파일을 열 수 없습니다: %v\n", err)
	}
	if len(hosts) == 0 {
		fmt.Fprintf(os.Stderr, "경고: %s 파일에 등록된 호스트가 없습니다.\n", cleanHostFile)
		return 0
	}

	if isDangerousRemotePath(remoteDest) && *dangerConfirm {
		if code := confirmDangerHosts(hosts, remoteDest); code >= 0 {
			return code
		}
	}

	// 용량별 및 로컬 /user/ 안전장치 기반 동시성 결정
	effectiveConcurrency, limitNotice := calcEffectiveConcurrency(*concurrency, *forceConcurrency, manifest.totalBytes, localSources)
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
		noBak:         *noBak,
		multiHost:     len(hosts) > 1,
		dangerConfirm: *dangerConfirm,
		bunchMode:     bunchMode,
	}

	startTime := time.Now()
	var completed int64

	// 1차 병렬 전송
	results := runBatchTransfer(hosts, manifest, topSingleDirName, remoteDest, opts, effectiveConcurrency, dnsSem, !*scriptMode, monitorOn, &completed)

	resultMap := make(map[string]hostResult, len(hosts))
	for _, r := range results {
		resultMap[r.host] = r
	}

	// 2차 재검증: 일시적 네트워크 혼잡(Timeout/Refused) 호스트만 낮은 동시성(최대 50, 타임아웃 최대 8초)으로 재시도
	if atomic.LoadInt32(&aborted) != 1 {
		var retryHosts []string
		for _, h := range hosts {
			r := resultMap[h]
			if r.outcome == outcomeNetFail || r.outcome == outcomeRefused {
				retryHosts = append(retryHosts, h)
			}
		}
		if len(retryHosts) > 0 {
			if !*scriptMode {
				fmt.Fprintf(os.Stderr, "재검증 중(%d대, 낮은 동시성으로 재시도)...\n", len(retryHosts))
			}
			retryConc := effectiveConcurrency
			if retryConc > 50 {
				retryConc = 50
			}
			retryOpts := opts
			if retryOpts.timeout > retryConnectTimeout {
				retryOpts.timeout = retryConnectTimeout
			}
			var retryCompleted int64
			retryRes := runBatchTransfer(retryHosts, manifest, topSingleDirName, remoteDest, retryOpts, retryConc, dnsSem, false, false, &retryCompleted)
			recovered := 0
			for _, rr := range retryRes {
				resultMap[rr.host] = rr
				if rr.outcome == outcomeOK {
					recovered++
				}
			}
			if recovered > 0 && !*scriptMode {
				fmt.Fprintf(os.Stderr, "재검증 결과: %d대는 실제로 접속/전송 완료됨.\n", recovered)
			}
		}
	}

	// 구제 1: -p 미지정 시 키 인증 실패 호스트에 대해 비밀번호 입력받아 재전송
	if atomic.LoadInt32(&aborted) != 1 && pwVal == "" && !*scriptMode {
		var authFailHosts []string
		for _, h := range hosts {
			if resultMap[h].outcome == outcomeAuthFail {
				authFailHosts = append(authFailHosts, h)
			}
		}
		if len(authFailHosts) > 0 {
			fmt.Fprintf(os.Stderr, "\n패스워드 없이 접속 불가능한 서버가 %d대 있습니다 (%s).\n", len(authFailHosts), strings.Join(compressHosts(authFailHosts), ","))
			pw, perr := promptPassword("비밀번호를 입력해 해당 서버들만 재전송하시겠습니까? (빈 줄 Enter 시 건너뜀): ")
			if perr == nil && pw != "" {
				pwOpts := opts
				pwOpts.authMethods = getPasswordOnlyAuthMethods(pw)
				pwConc := effectiveConcurrency
				if pwConc > 50 {
					pwConc = 50
				}
				var pwCompleted int64
				pwRes := runBatchTransfer(authFailHosts, manifest, topSingleDirName, remoteDest, pwOpts, pwConc, dnsSem, !*scriptMode, false, &pwCompleted)
				for _, rr := range pwRes {
					resultMap[rr.host] = rr
				}
				opts.authMethods = append(opts.authMethods, getPasswordOnlyAuthMethods(pw)...)
			}
		}
	}

	// 구제 2: 원격 디렉토리 부재로 실패한 호스트에 대해 디렉토리 생성 후 재전송 여부 질문
	if atomic.LoadInt32(&aborted) != 1 && !*mkdirMode && !*scriptMode {
		var missingHosts []string
		missingDirsMap := map[string]bool{}
		for _, h := range hosts {
			r := resultMap[h]
			if r.outcome == outcomeMissingDir {
				missingHosts = append(missingHosts, h)
				if r.missingDir != "" {
					missingDirsMap[r.missingDir] = true
				}
			}
		}
		if len(missingHosts) > 0 {
			var dirList []string
			for d := range missingDirsMap {
				dirList = append(dirList, d)
			}
			fmt.Fprintf(os.Stderr, "\n원격 디렉토리가 없어 실패한 서버가 %d대 있습니다 (%s)\n", len(missingHosts), strings.Join(compressHosts(missingHosts), ","))
			if len(dirList) > 0 {
				fmt.Fprintf(os.Stderr, "  누락 경로: %s\n", strings.Join(dirList, ", "))
			}
			ans := strings.ToLower(promptLine(fmt.Sprintf("디렉토리가 없는 %d대 호스트에 디렉토리를 생성(mkdir -p)하고 다시 전송하시겠습니까? (y/N): ", len(missingHosts))))
			if ans == "y" || ans == "yes" {
				mkOpts := opts
				mkOpts.allowMkdir = true
				mkConc := effectiveConcurrency
				if mkConc > 50 {
					mkConc = 50
				}
				var mkCompleted int64
				mkRes := runBatchTransfer(missingHosts, manifest, topSingleDirName, remoteDest, mkOpts, mkConc, dnsSem, !*scriptMode, false, &mkCompleted)
				for _, rr := range mkRes {
					resultMap[rr.host] = rr
				}
			}
		}
	}

	// 최종 결과 집계 (hosts 원래 순서 유지)
	var (
		successCount    int
		failedHosts     []string
		refusedHosts    []string
		copyFailedHosts []string
		osInstallHosts  []string
		noSvrAutoHosts  []string
	)
	bunchOutputs := map[string]string{}

	for _, h := range hosts {
		r := resultMap[h]
		switch r.outcome {
		case outcomeOK:
			successCount++
			if bunchMode {
				bunchOutputs[h] = r.message
			}
			if r.svrautoBad {
				noSvrAutoHosts = append(noSvrAutoHosts, h)
			}
		case outcomeOSInstall:
			osInstallHosts = append(osInstallHosts, h)
		case outcomeRefused:
			refusedHosts = append(refusedHosts, h)
		case outcomeNetFail, outcomeAuthFail:
			failedHosts = append(failedHosts, h)
		case outcomeMissingDir, outcomeCopyFail:
			copyFailedHosts = append(copyFailedHosts, h)
		case outcomeCanceled:
			// Ctrl+C 2회 취소는 canceledHosts에 이미 기록됨, 미실행은 notRunCount로 집계
		}
	}

	if bunchMode {
		printBunched(hosts, bunchOutputs)
		printUnreachableGroup(failedHosts, refusedHosts)
	}

	canceledMu.Lock()
	localCanceled := append([]string{}, canceledHosts...)
	canceledMu.Unlock()

	writeHostsToFile(offFilename, failedHosts)
	writeHostsToFile(refusedFilename, refusedHosts)
	writeHostsToFile(failFilename, copyFailedHosts)
	writeHostsToFile(cancelFilename, localCanceled)
	writeHostsToFile(osInstallFilename, osInstallHosts)
	writeHostsToFile(noSvrAutoFilename, noSvrAutoHosts)

	if !*scriptMode {
		printSummary(runSummary{
			total:           len(hosts),
			concurrency:     effectiveConcurrency,
			success:         successCount,
			elapsed:         time.Since(startTime),
			pmMode:          *pmMode,
			osInstallHosts:  osInstallHosts,
			noSvrAutoHosts:  noSvrAutoHosts,
			copyFailedHosts: copyFailedHosts,
			failedHosts:     failedHosts,
			refusedHosts:    refusedHosts,
			canceledHosts:   localCanceled,
			osInstallFile:   osInstallFilename,
			noSvrAutoFile:   noSvrAutoFilename,
			failFile:        failFilename,
			offFile:         offFilename,
			refusedFile:     refusedFilename,
			cancelFile:      cancelFilename,
		})
	}

	if len(failedHosts) > 0 || len(refusedHosts) > 0 || len(copyFailedHosts) > 0 || len(localCanceled) > 0 {
		return 1
	}
	return 0
}
