// 업무정리툴: 인시던트 목록 파일(xlsx, CSV)과 날짜·번호 목록으로 팀 업무량 엑셀의 새 행을 만든다.
//
// 점검용 실행(창을 열지 않고 고정 포트와 자료 폴더 사용. 여전히 127.0.0.1 과 토큰만 허용):
//
//	업무정리툴.exe -no-window -port 18080 -data C:\임시\worklog
//
// 토큰이 든 주소를 표준 출력에 한 줄로 쓴다. 창이 없어도 10분 동안 요청이 없으면 끝난다.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const version = "0.30.0"

func main() {
	noWindow := flag.Bool("no-window", false, "창을 열지 않고 주소만 출력 (점검용)")
	port := flag.Int("port", 0, "127.0.0.1 포트. 0 이면 임의 포트")
	data := flag.String("data", "", "자료와 결과를 둘 폴더. 비우면 프로그램 폴더")
	flag.Parse()

	stop := func(msg string) {
		if *noWindow {
			fmt.Fprintln(os.Stderr, msg)
		} else {
			alert(msg)
		}
		os.Exit(1)
	}
	dir := *data
	if dir == "" {
		exe, err := os.Executable()
		if err != nil {
			stop("프로그램 폴더를 알 수 없습니다.")
		}
		dir = filepath.Dir(exe)
	}
	st, err := OpenStore(filepath.Join(dir, "worklog-data.json"))
	if err != nil {
		stop("자료 파일(worklog-data.json)을 열지 못했습니다. 프로그램 폴더의 권한을 확인하세요.")
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		stop("127.0.0.1 포트를 열지 못했습니다. 다른 프로그램이 쓰고 있는지 확인하세요.")
	}
	key := make([]byte, 32)
	rand.Read(key)
	token, host := hex.EncodeToString(key), ln.Addr().String()
	s := NewServer(st, ExcelAPI{ReadReference, ReadHistory, ReadIncidentExcel, WriteResult, ReadTimes}, token, host, dir)
	if st.Snapshot().HostClean < hostCleanVersion { // 창을 열기 전에 한 번만
		rows, _ := st.LoadHistory()
		s.cleanHostLearning(rows)
	}
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)

	url := "http://" + host + "/#" + token // '#' 뒤는 서버나 기록으로 전송되지 않는다
	if *noWindow {
		fmt.Println(url)
	} else if err := launchWindow(url); err != nil {
		stop("브라우저를 열지 못했습니다. Edge 나 Chrome 이 설치되어 있는지 확인하세요.")
	}

	s.preparePast() // 창을 연 뒤에 과거 기록을 읽는다

	prev := time.Now().Unix()
	for !s.shouldExit(time.Now()) {
		time.Sleep(2 * time.Second)
		now := time.Now().Unix()
		if now-prev > 30 { // 절전에서 깨어났다. 화면이 다시 신호를 보낼 시간을 준다
			s.beat.Store(now)
		}
		prev = now
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
}

// launchArgs 는 주소창 없는 창을 여는 인자다.
func launchArgs(url, profile string) []string {
	return []string{
		"--app=" + url, "--window-size=1500,950", "--user-data-dir=" + profile,
		"--no-first-run", "--no-default-browser-check",
		"--no-proxy-server", // 회사 프록시가 127.0.0.1 을 막지 않게 한다
		// 창이 뒤에 있거나 최소화되어도 신호가 끊기지 않게 한다
		"--disable-background-timer-throttling", "--disable-renderer-backgrounding",
		// 브라우저가 스스로 하는 업데이트 확인, 동기화 같은 외부 통신을 줄인다
		"--disable-background-networking", "--disable-component-update", "--disable-sync",
	}
}

// browserPaths 는 Edge, Chrome 순서의 설치 위치 후보다. 사용자 폴더에만 설치된 경우도 찾는다.
func browserPaths(getenv func(string) string) []string {
	var out []string
	for _, exe := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			if dir := getenv(env); dir != "" {
				out = append(out, filepath.Join(dir, exe))
			}
		}
	}
	return out
}

// launchWindow 는 Edge 나 Chrome 을 주소창 없는 창으로 연다. 없으면 기본 브라우저를 쓴다.
func launchWindow(url string) error {
	args := launchArgs(url, filepath.Join(os.TempDir(), "worklog_autofill_profile"))
	for _, p := range browserPaths(os.Getenv) {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if exec.Command(p, args...).Start() == nil {
			return nil
		}
	}
	cmd := exec.Command("cmd", "/c", "start", "", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}
