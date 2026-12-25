package main

// new_setup -run 진입: 상태 폴더(./<호스트파일>_run/) 유무와 워커 생존에 따라 새로 시작 / 다시 붙기 / 이어서 진행 / 결과 보기를 고른다.
// 사용자 선택(USER_ROUTE 메뉴)은 TUI 에 들어가기 전에 일반 터미널 모드에서 한다.
// 외부 동작은 runDeps 로 주입해 사례 선택을 tty·워커 없이 시험한다.

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// runDeps 는 -run 진입이 쓰는 외부 동작.
type runDeps struct {
	alive    func(dir string) bool                              // 워커 생존
	start    func(dir string) (int, error)                      // 워커 기동
	pickUser func(conf config, flagUser string) (string, error) // 사용자 선택
	confirm  func(prompt string) bool                           // y/N 질문
	askLine  func(prompt string) (string, bool)                 // 한 줄 입력(정상값 파일 질문). 입력이 끝났으면 false
	std      string                                             // -std 정상값 파일(runEntry 가 검사 뒤 절대경로로 바꿔 둔다). 빈 값 = 지정 안 함
	show     func(dir string)                                   // 화면(TUI 또는 글) 보이기
	tty      bool                                               // 대화형 터미널인지(안내 문구를 낼지)
	sleep    func(time.Duration)                                // 기존 작업이 멈추기를 기다리는 1초 쉼(nil = time.Sleep). 시험용 주입
	fresh    bool                                               // -new: 이전 상태 폴더가 있으면 보관(이름 바꿈)하고 처음부터
	auto     bool                                               // -auto: 새 작업을 질문 없는 자동 진행으로 만든다(이미 있는 작업에는 쓰지 않음)
	out, err io.Writer                                          // 안내(표준 출력, 표준 오류)
}

// runCommand 는 `new_setup -run` 의 실제 진입점이다. 종료 코드를 돌려준다.
func runCommand(hostArg, confFlag, errFlag, userFlag, stdFlag string, fresh, auto bool) int {
	tty := isTerminal(int(os.Stdin.Fd())) && isTerminal(int(os.Stdout.Fd()))
	d := runDeps{
		alive:    workerAlive,
		start:    startWorkerWait,
		pickUser: selectUser,
		confirm:  askYesNo,
		askLine:  askLine,
		std:      stdFlag,
		tty:      tty,
		fresh:    fresh,
		auto:     auto,
		out:      os.Stdout,
		err:      os.Stderr,
	}
	d.show = func(dir string) {
		if tty {
			err := runTUI(dir)
			if err == nil {
				return
			}
			fmt.Fprintf(os.Stderr, "경고: TUI 를 시작할 수 없어 현재 상태를 글로 냅니다: %v\n", err)
		}
		printPlain(os.Stdout, dir, workerAlive)
	}
	return runEntry(hostArg, confFlag, errFlag, userFlag, d)
}

// startWorkerWait 는 워커를 띄우고 lock 을 잡을 때까지 잠깐(최대 3초) 기다린다(TUI 가 곧바로 "중단됨"으로 보이지 않게).
func startWorkerWait(dir string) (int, error) {
	pid, err := startWorker(dir)
	if err != nil {
		return 0, err
	}
	for i := 0; i < 30 && !workerAlive(dir); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	return pid, nil
}

// printPlain 은 tty 가 아닐 때 현재 상태를 한 번 글로 낸다.
func printPlain(w io.Writer, dir string, alive func(string) bool) {
	st, err := loadState(dir)
	if err != nil {
		fmt.Fprintf(w, "상태를 읽을 수 없습니다: %v\n", err)
		return
	}
	fmt.Fprint(w, renderPlain(st, alive(dir), time.Now()))
}

// runEntry 는 사례를 고른다.
//
//	(a) 상태 폴더 없음            → 사용자 선택 → 상태 만들기 → 워커 기동 → 화면
//	(b) 있고 워커 살아 있음        → 화면만 붙음(-user 는 무시)
//	(c) 있고 워커 없음, 미완료      → "이어서 진행할까요? (y/N)" y: 워커 재기동 + 화면 / N: 마지막 상태 화면
//	(d) 완료(또는 중지됨)          → 최종 표 화면과 결과 파일 경로
func runEntry(hostArg, confFlag, errFlag, userFlag string, d runDeps) int {
	dir := stateDirFor(hostArg)
	if d.std != "" { // 워커·보관(-new) 전에 검사한다
		abs, err := checkStdFile(d.std)
		if err != nil {
			fmt.Fprintf(d.err, "오류: -std: %v\n", err)
			return 2
		}
		d.std = abs
	}
	if d.fresh {
		if code := archiveOldState(dir, d); code != 0 {
			return code
		}
	}
	st, err := loadState(dir)
	switch {
	case err == nil:
		return runExisting(dir, hostArg, confFlag, errFlag, st, userFlag, d)
	case os.IsNotExist(err):
		return runNew(dir, hostArg, confFlag, errFlag, userFlag, d)
	}
	fmt.Fprintf(d.err, "오류: %v\n처음부터 다시 하려면 -new 를 붙여 실행하세요(이전 상태는 .old-<시각> 으로 보관): new_setup -run -new %s  (상태 폴더 %s)\n", err, hostArg, dir)
	return 2
}

// archiveOldState 는 -new 처리: 이전 상태 폴더가 있으면 워커가 살아 있을 때는 거절(종료코드 2)하고,
// 아니면 지우지 않고 <폴더>.old-<YYYYMMDD-HHMMSS> 로 이름을 바꿔 보관한다(같은 이름이 있으면 -2, -3 …). 폴더가 없으면 아무것도 안 한다.
func archiveOldState(dir string, d runDeps) int {
	if _, err := os.Lstat(dir); err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		fmt.Fprintf(d.err, "오류: 상태 폴더를 확인할 수 없습니다: %v\n", err)
		return 2
	}
	if d.alive(dir) {
		fmt.Fprintf(d.err, "오류: -new 를 쓸 수 없습니다. 이 호스트파일의 작업이 아직 진행 중입니다(워커 실행 중): %s\n"+
			"먼저 같은 명령(-new 없이)으로 화면에 붙어 S 로 작업을 중지하고 워커가 끝난 뒤 다시 -new 로 실행하세요.\n", dir)
		return 2
	}
	dst, err := archiveDir(dir, time.Now())
	if err != nil {
		fmt.Fprintf(d.err, "오류: 이전 상태 폴더를 보관할 수 없습니다: %v\n", err)
		return 2
	}
	fmt.Fprintf(d.err, "알림: 이전 상태를 지우지 않고 보관했습니다: %s\n처음부터 새로 시작합니다.\n", dst)
	return 0
}

// archiveDir 는 dir 을 <dir>.old-<YYYYMMDD-HHMMSS> 로 이름을 바꾸고 새 이름을 돌려준다.
func archiveDir(dir string, now time.Time) (string, error) {
	base := dir + ".old-" + now.Format("20060102-150405")
	dst := base
	for i := 2; ; i++ {
		if _, err := os.Lstat(dst); os.IsNotExist(err) {
			break
		}
		dst = fmt.Sprintf("%s-%d", base, i)
	}
	if err := os.Rename(dir, dst); err != nil {
		return "", err
	}
	return dst, nil
}

func runNew(dir, hostArg, confFlag, errFlag, userFlag string, d runDeps) int {
	clean := strings.TrimPrefix(hostArg, "^")
	raw, err := os.ReadFile(clean)
	if err != nil {
		fmt.Fprintf(d.err, "오류: 호스트 파일을 읽을 수 없습니다: %v\n", err)
		return 2
	}
	if len(parseHostLines(string(raw))) == 0 {
		fmt.Fprintf(d.err, "오류: %s 에 등록된 호스트가 없습니다.\n", clean)
		return 2
	}
	conf, confPath, err := loadConf(confFlag)
	if err != nil {
		fmt.Fprintf(d.err, "오류: %v\n", err)
		return 2
	}
	for _, m := range conf.Warnings {
		fmt.Fprintf(d.err, "경고: %s\n", m)
	}
	if err := remoteConfErr(conf); err != nil {
		fmt.Fprintf(d.err, "오류: %v\n", err)
		return 2
	}
	_, errPath, err := loadErrList(errFlag)
	if err != nil {
		fmt.Fprintf(d.err, "오류: %v\n", err)
		return 2
	}
	std := d.std
	switch {
	case std != "":
	case d.tty && d.askLine != nil:
		std = askStdFile(d)
	default:
		fmt.Fprintln(d.err, "경고: 정상값 파일(-std)이 지정되지 않아 정상값 비교 없이 진행합니다. 지정하려면: new_setup -run -std <파일> ...")
	}
	user, err := d.pickUser(conf, userFlag)
	if err != nil {
		fmt.Fprintf(d.err, "오류: %v\n", err)
		return 2
	}
	st, err := newRunState(hostArg, confPath, errPath, user)
	if err != nil {
		fmt.Fprintf(d.err, "오류: %v\n", err)
		return 2
	}
	st.StdFile = std
	st.Detail = "워커 시작 중"
	if d.auto {
		st.Auto = &autoState{}
	}
	if err := saveState(dir, st); err != nil {
		fmt.Fprintf(d.err, "오류: 상태 파일을 쓸 수 없습니다: %v\n", err)
		return 2
	}
	pid, err := d.start(dir)
	if err != nil {
		fmt.Fprintf(d.err, "오류: 워커를 시작할 수 없습니다: %v\n", err)
		return 2
	}
	fmt.Fprintf(d.err, "워커 시작: pid %d, 상태 폴더 %s\n", pid, dir)
	d.show(dir)
	afterShow(dir, hostArg, d)
	return 0
}

func runExisting(dir, hostArg, confFlag, errFlag string, st *runState, userFlag string, d runDeps) int {
	if d.auto && st.Auto == nil {
		fmt.Fprintf(d.err, "알림: 이미 있는 작업은 -auto 없이 시작돼 -auto 를 무시합니다. 자동 진행으로 처음부터 하려면: new_setup -run -new -auto %s\n", hostArg)
	}
	if d.std != "" && !d.alive(dir) { // 워커가 없으면 상태를 직접 고쳐도 경쟁이 없다(워커가 살아 있으면 아래에서 std.req 로 알린다)
		st.StdFile = d.std
		if err := saveState(dir, st); err != nil {
			fmt.Fprintf(d.err, "경고: 정상값 파일(-std)을 상태에 쓰지 못했습니다: %v\n", err)
		} else {
			fmt.Fprintf(d.err, "알림: 정상값 파일(-std)을 %s 로 바꿨습니다\n", d.std)
		}
	}
	switch {
	case d.alive(dir):
		// 이미 실행 중인 같은 작업: 터미널이면 기존 작업을 끄고 처음부터 다시 할지 묻는다(N·tty 아님 = 아래 다시 붙기)
		if d.tty && d.confirm != nil && d.confirm(dupRunPrompt) {
			return restartRun(dir, hostArg, confFlag, errFlag, st, userFlag, d)
		}
		if userFlag != "" && userFlag != st.User {
			fmt.Fprintf(d.err, "알림: 이미 진행 중인 작업이라 -user 는 무시합니다(사용자: %s)\n", st.User)
		}
		if d.std != "" && d.std != st.StdFile {
			if err := writeStdReq(dir, d.std); err != nil {
				fmt.Fprintf(d.err, "경고: 정상값 파일(-std) 변경을 워커에 알리지 못했습니다: %v\n", err)
			} else {
				fmt.Fprintf(d.err, "알림: 정상값 파일(-std)을 %s 로 바꾸도록 워커에 요청했습니다(재판정 때 반영)\n", d.std)
			}
		}
		// 다시 붙으면 표가 마지막 판정 그대로라 낡아 있을 수 있으므로 워커에 재판정을 요청한다(Ctrl-L 과 같음)
		if err := writeRejudgeReq(dir); err == nil {
			fmt.Fprintln(d.err, "알림: 최신 상태로 보이도록 워커에 재판정을 요청했습니다(판정이 끝나면 표가 바뀝니다)")
		}
	case st.Finished():
		fmt.Fprintf(d.err, "알림: 끝난 작업입니다(%s). 처음부터 다시 하려면 -new 를 붙여 실행하세요(이전 상태는 .old-<시각> 으로 보관): new_setup -run -new %s\n", st.Detail, hostArg)
	default:
		fmt.Fprintf(d.err, "알림: 작업이 중단되어 있습니다(%s 단계). 처음부터 다시 하려면 -new 를 붙여 실행하세요(이전 상태는 .old-<시각> 으로 보관): new_setup -run -new %s\n", stageName(st.Stage), hostArg)
		if d.confirm("작업이 중단되어 있습니다. 이어서 진행할까요? (y/N) ") {
			pid, err := d.start(dir)
			if err != nil {
				fmt.Fprintf(d.err, "오류: 워커를 시작할 수 없습니다: %v\n", err)
				return 2
			}
			fmt.Fprintf(d.err, "워커 재기동: pid %d\n", pid)
		} else {
			fmt.Fprintln(d.err, "이어서 진행하지 않고 마지막 상태만 보여 줍니다.")
		}
	}
	d.show(dir)
	afterShow(dir, hostArg, d)
	return 0
}

// dupRunPrompt 는 워커가 이미 살아 있는 작업을 다시 -run 했을 때의 질문.
const dupRunPrompt = "이 호스트파일의 -run 작업이 이미 실행 중입니다.\n" +
	"  y: 기존 작업을 S(중지)로 중단하고 처음부터 다시 실행(이전 상태는 .old-<시각> 으로 보관)\n" +
	"  N: 기존 작업에 이어서 붙기\n" +
	"기존 작업을 끄고 다시 실행할까요? (y/N) "

// stopWaitSecs 는 중지 요청 뒤 기존 워커가 끝나기를 기다리는 최대 초.
const stopWaitSecs = 120

// restartRun 은 y 를 고른 경우: 기존 워커에 중지(stop.req)를 요청하고 끝나기를 기다린 뒤 이전 상태를 보관하고 새 작업을 만든다.
// -auto 는 기존 작업이 -auto 였거나 이번에 -auto 를 줬으면 유지하고, -std 는 이번에 안 줬으면 기존 작업 것을 이어받으며,
// 사용자는 기존 작업의 사용자를 그대로 쓴다(메뉴를 다시 띄우지 않는다). 시간 안에 안 멈추면 상태를 건드리지 않고 종료코드 2.
func restartRun(dir, hostArg, confFlag, errFlag string, st *runState, userFlag string, d runDeps) int {
	if err := writeStopReq(dir); err != nil {
		fmt.Fprintf(d.err, "오류: 기존 작업에 중지를 요청하지 못했습니다: %v\n", err)
		return 2
	}
	fmt.Fprintln(d.err, "알림: 기존 작업에 중지(S)를 요청했습니다. 워커가 멈추기를 기다립니다(최대 120초).")
	if !waitWorkerGone(dir, d) {
		fmt.Fprintf(d.err, "오류: 기존 작업이 %d초 안에 멈추지 않았습니다. 화면에 붙어(N) 상태를 확인하세요: new_setup -run %s\n", stopWaitSecs, hostArg)
		return 2
	}
	if code := archiveOldState(dir, d); code != 0 {
		return code
	}
	if userFlag != "" && userFlag != st.User {
		fmt.Fprintf(d.err, "알림: 기존 작업의 사용자(%s)를 이어받아 -user 는 무시합니다\n", st.User)
	}
	user := st.User
	d.pickUser = func(config, string) (string, error) { return user, nil }
	d.auto = d.auto || st.Auto != nil
	if d.std == "" && st.StdFile != "" {
		if abs, err := checkStdFile(st.StdFile); err != nil {
			fmt.Fprintf(d.err, "경고: 기존 작업의 정상값 파일(-std)을 쓸 수 없어 이어받지 않습니다: %v\n", err)
		} else {
			d.std = abs
		}
	}
	return runNew(dir, hostArg, confFlag, errFlag, "", d)
}

// waitWorkerGone 은 워커가 끝날 때까지 1초 간격으로 확인한다(최대 stopWaitSecs 초, 10초마다 안내). 끝났으면 true.
func waitWorkerGone(dir string, d runDeps) bool {
	sleep := d.sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	for i := 1; i <= stopWaitSecs; i++ {
		if !d.alive(dir) {
			return true
		}
		sleep(time.Second)
		if i%10 == 0 && i < stopWaitSecs {
			fmt.Fprintf(d.err, "기존 작업이 멈추기를 기다리는 중… (%d초)\n", i)
		}
	}
	return !d.alive(dir)
}

// afterShow 는 화면을 나온 뒤 안내(다시 붙는 법·결과 파일)를 낸다. tty 가 아니면 생략한다.
func afterShow(dir, hostArg string, d runDeps) {
	if !d.tty {
		return
	}
	st, err := loadState(dir)
	if err != nil {
		return
	}
	switch {
	case st.Finished():
		fmt.Fprintf(d.err, "작업이 끝났습니다. 결과 파일: %s\n", filepath.Join(dir, resultFile))
	case d.alive(dir):
		fmt.Fprintf(d.err, "화면만 나왔습니다. 작업은 백그라운드에서 계속됩니다. 다시 붙으려면 같은 경로에서 같은 명령을 실행하세요: new_setup -run %s\n", hostArg)
	default:
		fmt.Fprintf(d.err, "워커가 실행 중이 아닙니다. 이어서 하려면 같은 경로에서 같은 명령을 실행하세요: new_setup -run %s\n", hostArg)
	}
}

// checkStdFile 은 -std 파일을 절대경로로 바꿔 형식을 검사한다.
func checkStdFile(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if _, err := parseStdFile(abs); err != nil {
		return "", err
	}
	return abs, nil
}

// askStdFile 은 새 작업을 -std 없이 시작할 때 안내하고 y/n 으로 지금 지정할지 묻는다.
// y 면 경로를 받아(잘못되면 오류를 보이고 다시, 빈 입력이면 없이 진행) 절대경로를 돌려준다. n·입력 끝이면 "".
func askStdFile(d runDeps) string {
	fmt.Fprintln(d.err, "정상값 파일(-std)이 지정되지 않았습니다. 'new_setup -run -std <파일> ...' 로 지정해서 실행하는 것을 권장합니다.")
	for {
		a, ok := d.askLine("지금 정상값 파일을 지정할까요? [y/n] ")
		if !ok {
			return ""
		}
		switch strings.ToLower(a) {
		case "n", "no":
			return ""
		case "y", "yes":
			for {
				p, ok := d.askLine("정상값 파일 경로: ")
				if !ok || p == "" {
					return ""
				}
				abs, err := checkStdFile(p)
				if err != nil {
					fmt.Fprintf(d.err, "오류: %v\n", err)
					continue
				}
				return abs
			}
		}
	}
}

// stdinReader 는 -run 진입의 질문들(y/n·경로·사용자 번호)이 함께 쓰는 표준 입력(미리 입력한 줄을 잃지 않게 하나만 둔다).
var stdinReader = bufio.NewReader(os.Stdin)

// askLine 은 표준 입력에서 한 줄을 읽는다(앞뒤 공백 제거). 입력이 끝났으면 false.
func askLine(prompt string) (string, bool) {
	fmt.Fprint(os.Stderr, prompt)
	line, err := stdinReader.ReadString('\n')
	if err != nil && line == "" {
		return "", false
	}
	return strings.TrimSpace(line), true
}

// askYesNo 는 표준 입력에서 y/N 을 읽는다(입력이 없으면 N).
func askYesNo(prompt string) bool {
	fmt.Fprint(os.Stderr, prompt)
	line, _ := stdinReader.ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
}

// selectUser 는 stress-test 의 stress_run.sh 와 같은 방식으로 사용자를 정한다.
// 설정 USER_ROUTE 가 있으면 info_mn.sh 메뉴를 보여 주고 "Input Number: " 로 번호를 받아 info.sh <번호> 출력을 쓴다(비면 오류).
// 없으면 -user, 그것도 없으면 환경변수 USER.
func selectUser(conf config, flagUser string) (string, error) {
	if conf.UserRoute != "" {
		return userFromRoute(conf.UserRoute, stdinReader, os.Stdout, os.Stderr)
	}
	if flagUser != "" {
		return flagUser, nil
	}
	if u := os.Getenv("USER"); u != "" {
		return u, nil
	}
	return "", fmt.Errorf("사용자를 알 수 없습니다. -user 로 지정하세요")
}

// userFromRoute 는 route 폴더의 info_mn.sh(메뉴 출력) → 번호 입력 → info.sh <번호>(사용자 출력) 를 실행한다.
func userFromRoute(route string, in *bufio.Reader, out, errw io.Writer) (string, error) {
	menu := exec.Command("bash", filepath.Join(route, "info_mn.sh"))
	menu.Stdout, menu.Stderr = out, errw
	if err := menu.Run(); err != nil {
		return "", fmt.Errorf("%s 실행 실패: %v", filepath.Join(route, "info_mn.sh"), err)
	}
	fmt.Fprint(out, "Input Number: ")
	line, _ := in.ReadString('\n')
	num := strings.TrimSpace(line)
	var buf strings.Builder
	cmd := exec.Command("bash", filepath.Join(route, "info.sh"), num)
	cmd.Stdout, cmd.Stderr = &buf, errw
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s 실행 실패: %v", filepath.Join(route, "info.sh"), err)
	}
	user := strings.TrimSpace(buf.String())
	if user == "" {
		return "", fmt.Errorf("user 값이 없습니다 (USER_ROUTE 스크립트 확인)")
	}
	return user, nil
}
