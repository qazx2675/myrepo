package main

// goscp -h <옵션> : 옵션 설명 + 사용법(살펴보는 옵션만 다른 색) + 실제 출력 예시를 보여준다.
// 출력 예시는 문자열을 임의로 적지 않고, 가짜 호스트 결과(svr1~svr11)를 실제 출력 함수
// (printBunched, printUnreachableGroup, printSummary, renderHangListLocked, jobPlanText,
// calcEffectiveConcurrency 등)에 넣어 만든다.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

var ansiEscRegex = regexp.MustCompile(`\x1b(?:\[[0-9;?]*[a-zA-Z]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[()][A-Za-z0-9]|[^\[\]()])`)

func stripANSI(s string) string {
	return ansiEscRegex.ReplaceAllString(s, "")
}

const colorHelpOpt = "\033[1;35m"

const (
	exampleHostFile = "hostnamefile"
	exampleJobFile  = "joblist"
	exampleJumpHost = "jumphost"
)

var exampleElapsed = 2*time.Second + 41372915*time.Nanosecond

const (
	exampleConfMsg    = "완료 -> /etc/myapp/app.conf (1.2KB, sha256:9f86d081884c)"
	exampleConfBakMsg = "완료 -> /etc/myapp/app.conf (1.2KB, sha256:9f86d081884c) (백업 app.conf.261225_0920.bak)"
	exampleTmpMsg     = "완료 -> /tmp/app.conf (1.2KB, sha256:9f86d081884c)"
)

var exampleTimeoutMsg = "SSH 접속 실패: dial tcp 10.0.0.11:22: i/o timeout"

var scpTopicDoc = optionDoc{
	flag:    "scp",
	def:     "-",
	summary: "단일 표준 scp 호환 모드 (-w 미지정)",
	detail: []string{
		"-w 없이 'goscp [옵션] <로컬경로...> [user@]호스트:<원격경로>' 형태로 단일 서버에 빠르게 전송합니다.",
		"64MB 이하 파일은 메모리 버퍼에서 스트리밍하며, 완료 후 도착 경로·크기·SHA-256 3중 검증 및 .날짜_시간.bak 백업을 동일하게 수행합니다.",
		"결과 파일(_res_*)은 생성하지 않으며, 키 인증 실패 시 터미널에서 비밀번호를 1회 물어봅니다.",
	},
}

func isHelpArg(a string) bool {
	switch a {
	case "-h", "-help", "--h", "--help":
		return true
	}
	return false
}

func findOptionDoc(name string) (optionDoc, bool) {
	name = strings.TrimPrefix(strings.TrimPrefix(name, "-"), "-")
	if name == "scp" || name == "single" {
		return scpTopicDoc, true
	}
	for _, d := range optionDocs {
		if d.flag == name {
			return d, true
		}
	}
	return optionDoc{}, false
}

func runHelpExamples(binName string, args []string) int {
	var docs []optionDoc
	for _, a := range args {
		d, ok := findOptionDoc(a)
		if !ok {
			var names []string
			for _, d := range optionDocs {
				names = append(names, "-"+d.flag)
			}
			names = append(names, "scp")
			fmt.Fprintf(os.Stderr, "알 수 없는 옵션입니다: %s\n", a)
			fmt.Fprintf(os.Stderr, "사용 가능한 옵션: %s\n", strings.Join(names, " "))
			return 1
		}
		docs = append(docs, d)
	}
	color := isCharDevice(os.Stdout)
	for i, d := range docs {
		if i > 0 {
			fmt.Println("\n" + strings.Repeat("=", 60) + "\n")
		}
		fmt.Print(helpExampleText(binName, d, color))
	}
	return 0
}

func helpExampleText(binName string, d optionDoc, color bool) string {
	var b strings.Builder
	if d.flag == "scp" {
		b.WriteString("단일 scp 모드 (-w 미지정)\n")
	} else {
		b.WriteString(optionLabel(d) + "  (기본값: " + d.def + ")\n")
	}
	b.WriteString("    " + d.summary + "\n")
	for _, line := range d.detail {
		b.WriteString("    " + line + "\n")
	}
	for _, ex := range helpExamples()[d.flag] {
		b.WriteString("\n사용법:\n")
		b.WriteString("  " + usageLine(binName, ex.args, d, color) + "\n")
		if ex.note != "" {
			b.WriteString("  ※ " + ex.note + "\n")
		}
		b.WriteString("\n출력결과:\n")
		b.WriteString(runExample(ex, color))
	}
	return b.String()
}

func usageLine(name string, args []string, d optionDoc, color bool) string {
	parts := []string{name}
	for i := 0; i < len(args); i++ {
		if args[i] != "-"+d.flag {
			parts = append(parts, args[i])
			continue
		}
		tok := args[i]
		if d.arg != "" && i+1 < len(args) {
			i++
			tok += " " + args[i]
		}
		if color {
			tok = colorHelpOpt + tok + colorReset
		}
		parts = append(parts, tok)
	}
	return strings.Join(parts, " ")
}

type helpExample struct {
	args   []string
	note   string
	script bool
	run    func()
}

func runExample(ex helpExample, color bool) string {
	saveErr, saveOut := colorEnabled, colorOutEnabled
	colorEnabled = color && !ex.script
	colorOutEnabled = color && !ex.script
	defer func() { colorEnabled, colorOutEnabled = saveErr, saveOut }()
	return captureOutput(ex.run)
}

func captureOutput(fn func()) string {
	r, w, err := os.Pipe()
	if err != nil {
		return fmt.Sprintf("(예시 출력을 만들 수 없습니다: %v)\n", err)
	}
	done := make(chan []byte)
	go func() {
		b, _ := io.ReadAll(r)
		r.Close()
		done <- b
	}()
	saveOut, saveErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	func() {
		defer func() { os.Stdout, os.Stderr = saveOut, saveErr }()
		fn()
	}()
	w.Close()
	return string(<-done)
}

type exampleRun struct {
	hosts       []string
	msgs        map[string]string
	unreachable []string
	copyFail    map[string]string
	osInstall   []string
	noSvrAuto   []string
	bunch       bool
	script      bool
	pm          bool
	concurrency int
	jump        string
	before      func()
}

func (r exampleRun) run() {
	if r.before != nil {
		r.before()
	}
	unreach := map[string]bool{}
	for _, h := range r.unreachable {
		unreach[h] = true
	}
	osInst := map[string]bool{}
	for _, h := range r.osInstall {
		osInst[h] = true
	}

	outputs := map[string]string{}
	var copyFailHosts []string
	success := 0
	for _, h := range r.hosts {
		switch {
		case unreach[h]:
			fmt.Fprintln(os.Stderr, colorize(colorRed, fmt.Sprintf("%s: ERROR: %s", h, exampleTimeoutMsg)))
		case r.copyFail[h] != "":
			fmt.Fprintln(os.Stderr, colorize(colorRed, fmt.Sprintf("%s: ERROR: %s", h, r.copyFail[h])))
			copyFailHosts = append(copyFailHosts, h)
		case osInst[h]:
			fmt.Fprintln(os.Stderr, colorize(colorYellow, fmt.Sprintf("%s: OS 설치중 (~/.profile anaconda 감지)", h)))
		default:
			msg := r.msgs[h]
			if msg == "" {
				msg = exampleTmpMsg
			}
			if r.bunch {
				outputs[h] = msg
			} else {
				fmt.Fprintln(os.Stdout, colorizeOut(colorGreen, fmt.Sprintf("%s: %s", h, msg)))
			}
			success++
		}
	}

	if !r.script {
		fmt.Fprintln(os.Stderr, progressLabel(int64(len(r.hosts)), int64(len(r.hosts))))
	}
	if len(r.unreachable) > 0 {
		if !r.script {
			fmt.Fprintf(os.Stderr, "재검증 중(%d대, 낮은 동시성으로 재시도)...\n", len(r.unreachable))
		}
		for _, h := range r.unreachable {
			fmt.Fprintln(os.Stderr, colorize(colorRed, fmt.Sprintf("%s: ERROR: %s", h, exampleTimeoutMsg)))
		}
	}
	if r.bunch {
		printBunched(r.hosts, outputs)
		printUnreachableGroup(r.unreachable, nil)
	}
	if r.script {
		return
	}
	conc := r.concurrency
	if conc == 0 {
		conc = defaultConcurrency
	}
	printSummary(runSummary{
		total:           len(r.hosts),
		concurrency:     conc,
		success:         success,
		reachable:       success,
		elapsed:         exampleElapsed,
		pmMode:          r.pm,
		osInstallHosts:  r.osInstall,
		noSvrAutoHosts:  r.noSvrAuto,
		copyFailedHosts: copyFailHosts,
		failedHosts:     r.unreachable,
		osInstallFile:   exampleHostFile + sufOSInstall,
		noSvrAutoFile:   exampleHostFile + sufNoSvrAuto,
		failFile:        exampleHostFile + sufResFail,
		offFile:         exampleHostFile + sufResOff,
		refusedFile:     exampleHostFile + sufResRefused,
		cancelFile:      exampleHostFile + sufResCancel,
		jumpName:        r.jump,
	})
}

func exampleHosts(n int) []string {
	return expandHostLine(fmt.Sprintf("svr[1-%d]", n))
}

func sameMsgs(hosts []string, msg string) map[string]string {
	m := map[string]string{}
	for _, h := range hosts {
		m[h] = msg
	}
	return m
}

func confMsgsWithBak(hosts []string) map[string]string {
	m := map[string]string{}
	for i, h := range hosts {
		if i < 5 {
			m[h] = exampleConfBakMsg
		} else {
			m[h] = exampleConfMsg
		}
	}
	return m
}

func defaultCopyRun() exampleRun {
	hosts := exampleHosts(10)
	return exampleRun{hosts: hosts, msgs: sameMsgs(hosts, exampleConfMsg)}
}

const sameCopyFormat = "출력 형식은 기본 병렬 복사와 같습니다."

func helpExamples() map[string][]helpExample {
	hosts10 := exampleHosts(10)
	hosts11 := exampleHosts(11)

	return map[string][]helpExample{
		"w": {
			{
				args: []string{"-w", exampleHostFile, "./app.conf", "/etc/myapp/app.conf"},
				note: exampleHostFile + " 내용이 \"svr[1-10]\" 한 줄이면 svr1 ~ svr10 10대로 확장되어 병렬 복사됩니다.",
				run:  defaultCopyRun().run,
			},
			{
				args: []string{"-w", exampleJobFile},
				note: exampleJobFile + " 내용이 \"svrA  A.txt  /root\", \"svrB  X  /tmp\", \"svr[01-10]  app.conf  /etc/myapp/\" 세 줄인 예시입니다(서버마다 다른 파일).",
				run:  jobExample,
			},
			{
				args: []string{"./app.conf", "svr1:/root"},
				note: "-w 를 생략하면 표준 scp 와 같은 단일 호스트 모드로 동작하며 로딩바가 표시됩니다.",
				run: func() {
					fmt.Fprintln(os.Stderr, padRight("app.conf", 22)+" "+formatLoadingBar(100, loadingBarWidth)+" 100%  1.2KB/1.2KB  6.4MB/s  00:00")
					fmt.Fprintln(os.Stdout, colorizeOut(colorGreen, "svr1: 완료 -> /root/app.conf (1.2KB, sha256:9f86d081884c)"))
				},
			},
		},
		"scp": {
			{
				args: []string{"./app.conf", "svr1:/root"},
				note: "표준 scp 와 동일한 단일 호스트 문법 (기존 디렉토리 /root 지정 시 /root/app.conf 로 배치).",
				run: func() {
					fmt.Fprintln(os.Stderr, padRight("app.conf", 22)+" "+formatLoadingBar(100, loadingBarWidth)+" 100%  1.2KB/1.2KB  6.4MB/s  00:00")
					fmt.Fprintln(os.Stdout, colorizeOut(colorGreen, "svr1: 완료 -> /root/app.conf (1.2KB, sha256:9f86d081884c)"))
				},
			},
			{
				args: []string{"-P", "2222", "-r", "./pkg_dir", "admin@192.168.0.60:/opt/"},
				note: "포트(-P), 디렉토리(-r), 계정(user@)을 함께 지정한 단일 모드 예시입니다.",
				run: func() {
					fmt.Fprintln(os.Stderr, padRight("pkg_dir/", 22)+" "+formatLoadingBar(100, loadingBarWidth)+" 100%  12.40MB/12.40MB  48.20MB/s  00:00")
					fmt.Fprintln(os.Stdout, colorizeOut(colorGreen, "192.168.0.60: 완료 -> /opt/pkg_dir (파일 4개, 12.40MB)"))
				},
			},
		},
		"r": {{
			args: []string{"-w", exampleHostFile, "-r", "./pkg_dir", "/opt/pkg_dir"},
			note: "하위 디렉토리와 파일 권한을 유지하며 tar 스트리밍 후 전 파일 SHA-256 을 검증합니다.",
			run: func() {
				exampleRun{hosts: hosts10, msgs: sameMsgs(hosts10, "완료 -> /opt/pkg_dir (파일 4개, 12.40MB)"), concurrency: 50}.run()
			},
		}},
		"u": {{
			args: []string{"-w", exampleHostFile, "-u", "admin", "./app.conf", "/tmp/app.conf"},
			note: "admin 계정으로 접속합니다. " + sameCopyFormat,
			run: func() {
				exampleRun{hosts: hosts10, msgs: sameMsgs(hosts10, exampleTmpMsg)}.run()
			},
		}},
		"p": {{
			args: []string{"-w", exampleHostFile, "-p", "'비밀번호'", "./app.conf", "/tmp/app.conf"},
			note: "SSH 키 인증이 먼저 시도되고, 키 인증에 실패한 호스트만 비밀번호로 폴백 접속합니다.",
			run: func() {
				exampleRun{hosts: hosts10, msgs: sameMsgs(hosts10, exampleTmpMsg)}.run()
			},
		}},
		"askpass": {{
			args: []string{"-w", exampleHostFile, "-askpass", "./app.conf", "/tmp/app.conf"},
			note: "시작 시 터미널 에코를 끈 채 비밀번호를 입력받습니다(히스토리 노출 방지).",
			run: func() {
				exampleRun{
					hosts: hosts10,
					msgs:  sameMsgs(hosts10, exampleTmpMsg),
					before: func() {
						fmt.Fprintln(os.Stderr, "SSH 비밀번호 입력: ")
					},
				}.run()
			},
		}},
		"i": {{
			args: []string{"-w", exampleHostFile, "-i", "~/.ssh/deploy_key", "./app.conf", "/tmp/app.conf"},
			note: "지정한 개인키로 먼저 인증합니다. " + sameCopyFormat,
			run: func() {
				exampleRun{hosts: hosts10, msgs: sameMsgs(hosts10, exampleTmpMsg)}.run()
			},
		}},
		"P": {
			{
				args: []string{"-w", exampleHostFile, "-P", "2222", "./app.conf", "/tmp/app.conf"},
				note: "2222 포트로 병렬 접속합니다(호스트 파일 내 host:포트 표기가 있으면 개별 포트가 우선).",
				run: func() {
					exampleRun{hosts: hosts10, msgs: sameMsgs(hosts10, exampleTmpMsg)}.run()
				},
			},
			{
				args: []string{"-P", "2222", "./app.conf", "svr1:/tmp/app.conf"},
				note: "단일 scp 모드에서 포트를 지정한 예시입니다.",
				run: func() {
					fmt.Fprintln(os.Stdout, colorizeOut(colorGreen, "svr1: 완료 -> /tmp/app.conf (1.2KB, sha256:9f86d081884c)"))
				},
			},
		},
		"c": {
			{
				args: []string{"-w", exampleHostFile, "-c", "50", "./app.conf", "/tmp/app.conf"},
				note: "동시 전송 수를 50대로 설정한 예시입니다.",
				run: func() {
					exampleRun{hosts: hosts10, msgs: sameMsgs(hosts10, exampleTmpMsg), concurrency: 50}.run()
				},
			},
			{
				args: []string{"-w", exampleHostFile, "-c", "200", "./driver_120MB.bin", "/tmp/driver_120MB.bin"},
				note: "50MB~500MB 미만 파일은 안전장치가 동작해 동시 전송 수가 자동으로 10대로 제한됩니다.",
				run: func() {
					eff, notice := calcEffectiveConcurrency(200, 0, 120<<20, []string{"./driver_120MB.bin"})
					exampleRun{
						hosts:       hosts10,
						msgs:        sameMsgs(hosts10, "완료 -> /tmp/driver_120MB.bin (120.00MB, sha256:4a7d1ed41447)"),
						concurrency: eff,
						before: func() {
							if notice != "" {
								fmt.Fprintln(os.Stderr, colorize(colorYellow, notice))
							}
						},
					}.run()
				},
			},
		},
		"cf": {{
			args: []string{"-w", exampleHostFile, "-cf", "40", "./driver_120MB.bin", "/tmp/driver_120MB.bin"},
			note: "용량별 자동 제한(10대)을 무시하고 강제로 40대씩 병렬 전송합니다.",
			run: func() {
				exampleRun{
					hosts:       hosts10,
					msgs:        sameMsgs(hosts10, "완료 -> /tmp/driver_120MB.bin (120.00MB, sha256:4a7d1ed41447)"),
					concurrency: 40,
				}.run()
			},
		}},
		"t": {{
			args: []string{"-w", exampleHostFile, "-t", "5", "./app.conf", "/tmp/app.conf"},
			note: "svr11 은 응답 없는 서버 예시입니다(5초 안에 로그인 못 하면 접속불가 → 재검증 → _res_off 저장).",
			run: func() {
				exampleRun{hosts: hosts11, msgs: sameMsgs(hosts11, exampleTmpMsg), unreachable: []string{"svr11"}}.run()
			},
		}},
		"J": {
			{
				args: []string{"-J", exampleJumpHost, "-w", exampleHostFile, "-c", "50", "./app.conf", "/tmp/app.conf"},
				note: "모든 서버에 " + exampleJumpHost + " 를 거쳐 보냅니다(직접 접속은 해 보지 않음). 결과 줄은 직접 보낼 때와 같습니다.",
				run: func() {
					exampleRun{hosts: hosts10, msgs: sameMsgs(hosts10, exampleTmpMsg), concurrency: 50, jump: exampleJumpHost}.run()
				},
			},
			{
				args: []string{"-J", exampleJumpHost, "-r", "./pkg_dir", "svr1:/opt/"},
				note: "단일 scp 모드와 -r 에서도 같습니다. 서버마다 다른 파일을 보내는 목록이면 'goscp -J " + exampleJumpHost + " -w " + exampleJobFile + "' 입니다.",
				run: func() {
					fmt.Fprintln(os.Stdout, colorizeOut(colorGreen, "svr1: 완료 -> /opt/pkg_dir (파일 4개, 12.40MB)"))
				},
			},
			{
				args: []string{"-J", exampleJumpHost, "-w", exampleHostFile, "./app.conf", "/tmp/app.conf"},
				note: "점프 서버에 접속하지 못하거나 포워딩이 막혀 있을 때 한 번만 나오는 안내입니다. 이때 대상들은 모두 접속불가가 됩니다.",
				run: func() {
					fmt.Fprintln(os.Stderr, colorize(colorYellow, jumpConnectFailMsg(errors.New("dial tcp 10.0.0.5:22: i/o timeout"))))
					fmt.Fprintln(os.Stderr, colorize(colorYellow, jumpNoForwardMsg))
				},
			},
		},
		"mkdir": {{
			args: []string{"-w", exampleHostFile, "-mkdir", "./app.conf", "/opt/newdir/app.conf"},
			note: "원격 상위 디렉토리(/opt/newdir)가 없어도 묻지 않고 즉시 생성한 뒤 복사합니다.",
			run: func() {
				exampleRun{hosts: hosts10, msgs: sameMsgs(hosts10, "완료 -> /opt/newdir/app.conf (1.2KB, sha256:9f86d081884c)")}.run()
			},
		}},
		"no-bak": {{
			args: []string{"-w", exampleHostFile, "-no-bak", "./app.conf", "/etc/myapp/app.conf"},
			note: "기존 파일이 있어도 백업 파일(.날짜_시간.bak)을 만들지 않고 바로 원자적 교체합니다.",
			run:  defaultCopyRun().run,
		}},
		"allow-empty": {
			{
				args: []string{"-w", exampleHostFile, "./empty.flag", "/tmp/empty.flag"},
				note: "옵션 없이 0바이트 파일을 보내려 하면 안전장치가 즉시 차단합니다(종료코드 1).",
				run: func() {
					fmt.Fprintln(os.Stderr, "[안전장치] 원본 파일이 비어 있습니다 (0 바이트): ./empty.flag (-allow-empty 옵션으로 허용 가능)")
				},
			},
			{
				args: []string{"-w", exampleHostFile, "-allow-empty", "./empty.flag", "/tmp/empty.flag"},
				note: "-allow-empty 를 지정하면 0바이트 빈 파일도 정상 복사·검증됩니다.",
				run: func() {
					exampleRun{hosts: hosts10, msgs: sameMsgs(hosts10, "완료 -> /tmp/empty.flag (0B, sha256:e3b0c44298fc)")}.run()
				},
			},
		},
		"b": {{
			args: []string{"-w", exampleHostFile, "-b", "./app.conf", "/etc/myapp/app.conf"},
			note: "svr1~5 는 기존 파일이 있어 백업 생성, svr6~10 은 신규 복사, svr11 은 응답 없는 서버 예시입니다.",
			run: func() {
				exampleRun{
					hosts:       hosts11,
					msgs:        confMsgsWithBak(hosts11),
					unreachable: []string{"svr11"},
					bunch:       true,
				}.run()
			},
		}},
		"m": {{
			args: []string{"-w", exampleHostFile, "-m", "./big_pkg.tar", "/tmp/big_pkg.tar"},
			note: "터미널 실행 시 60초 이상 진행 중/완료된 호스트를 Enter 로 전환해 확인합니다.",
			run:  monitorExample,
		}},
		"pm": {{
			args: []string{"-w", exampleHostFile, "-pm", "./app.conf", "/tmp/app.conf"},
			note: "svr4 는 OS 설치중 제외, svr9·svr10 은 /user/svrauto 미접근인 예시입니다.",
			run: func() {
				exampleRun{
					hosts:     hosts10,
					msgs:      sameMsgs(hosts10, exampleTmpMsg),
					pm:        true,
					osInstall: []string{"svr4"},
					noSvrAuto: []string{"svr9", "svr10"},
				}.run()
			},
		}},
		"script": {{
			args:   []string{"-w", exampleHostFile, "-script", "./app.conf", "/tmp/app.conf"},
			note:   "작업 요약·색상·대화형 질문 없이 순수 호스트 결과만 출력합니다.",
			script: true,
			run: func() {
				exampleRun{hosts: hosts10, msgs: sameMsgs(hosts10, exampleTmpMsg), script: true}.run()
			},
		}},
		"dnlgjawkrdjqghkrdls": {
			{
				args: []string{"-w", exampleHostFile, "./app.conf", "/user/shared/app.conf"},
				note: "여러 서버가 같은 공유 스토리지에 동시에 쓰는 전송은 옵션 없이는 차단됩니다.",
				run: func() {
					hosts := exampleHosts(2)
					blocked := (&remoteOpError{code: "SHARED_FS", detail: "/user/(autofs)"}).Error()
					exampleRun{hosts: hosts, copyFail: sameMsgs(hosts, blocked)}.run()
				},
			},
			{
				args: []string{"-w", exampleHostFile, "-dnlgjawkrdjqghkrdls", "./app.conf", "/user/shared/app.conf"},
				note: "옵션을 주면 차단하지 않고 보냅니다.",
				run: func() {
					hosts := exampleHosts(2)
					exampleRun{hosts: hosts, msgs: sameMsgs(hosts, "완료 -> /user/shared/app.conf (1.2KB, sha256:9f86d081884c)")}.run()
				},
			},
		},
	}
}

// jobExample은 세 칸 목록 실행 화면(보내기 전 표 -> 결과 -> 요약)을 보여준다.
func jobExample() {
	var jobs []sendJob
	add := func(hosts, src, dest string, size int64) {
		for _, h := range expandHostLine(hosts) {
			jobs = append(jobs, sendJob{host: h, src: src, dest: dest, manifest: &sourceManifest{totalBytes: size}, listed: true})
		}
	}
	add("svrA", "A.txt", "/root", 1229)
	add("svrB", "X", "/tmp", 312)
	add("svr[01-10]", "app.conf", "/etc/myapp/", 1229)
	fmt.Fprint(os.Stderr, jobPlanText(exampleJobFile, jobs))
	for _, j := range jobs {
		msg := fmt.Sprintf("%s 완료 -> %s/%s (%s, sha256:9f86d081884c)", j.src, strings.TrimSuffix(j.dest, "/"), j.src, formatBytes(j.manifest.totalBytes))
		fmt.Fprintln(os.Stdout, colorizeOut(colorGreen, j.host+": "+msg))
	}
	printSummary(runSummary{total: 12, jobs: len(jobs), concurrency: defaultConcurrency, success: len(jobs), elapsed: exampleElapsed})
}

func monitorExample() {
	saveOn, saveTimes, saveStart, saveText := monitorOn, hostTimes, monitorStart, progressText
	defer func() { monitorOn, hostTimes, monitorStart, progressText = saveOn, saveTimes, saveStart, saveText }()

	now := time.Now()
	monitorOn = true
	monitorStart = now.Add(-130 * time.Second)
	hostTimes = map[string]*hostTiming{
		"svr3": {start: now.Add(-125 * time.Second)},
		"svr7": {start: now.Add(-75 * time.Second)},
		"svr5": {start: now.Add(-200 * time.Second), end: now.Add(-110 * time.Second)},
	}
	progressText = progressLabel(8, 10)
	hosts := exampleHosts(10)
	r := exampleRun{hosts: hosts, msgs: sameMsgs(hosts, "완료 -> /tmp/big_pkg.tar (180.00MB, sha256:3a7bd3e2360a)"), concurrency: 10}
	r.before = func() {
		fmt.Fprintln(os.Stderr, "※ 실행 중 화면 맨 아래 진행률 줄:")
		fmt.Fprintln(os.Stderr, progressText)
		fmt.Fprintln(os.Stderr, "※ Enter 를 누르면 보이는 행리스트 화면 (다시 Enter 로 원래 화면):")
		list := captureOutput(func() {
			outMu.Lock()
			renderHangListLocked()
			outMu.Unlock()
		})
		fmt.Fprintln(os.Stderr, stripANSI(list))
		fmt.Fprintln(os.Stderr, "※ 작업이 끝난 뒤 화면:")
		hostTimes = map[string]*hostTiming{}
	}
	r.run()
}
