// 업무량 자동완성: 인시던트 요약을 팀 업무량 엑셀의 새 행으로 바꾼다.
//
// 점검용 실행(창을 열지 않고 고정 포트와 자료 폴더 사용. 여전히 127.0.0.1 과 토큰만 허용):
//
//	worklog-autofill.exe -no-window -port 18080 -data C:\임시\worklog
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
	s := NewServer(st, ExcelAPI{ReadReference, ReadHistory, WriteResult}, token, host, dir)
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)

	url := "http://" + host + "/#" + token // '#' 뒤는 서버나 기록으로 전송되지 않는다
	if *noWindow {
		fmt.Println(url)
	} else if err := launchWindow(url); err != nil {
		stop("브라우저를 열지 못했습니다. Edge 나 Chrome 이 설치되어 있는지 확인하세요.")
	}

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

// launchWindow 는 Edge 나 Chrome 을 주소창 없는 창으로 연다. 없으면 기본 브라우저를 쓴다.
func launchWindow(url string) error {
	for _, p := range []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
	} {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		cmd := exec.Command(p, "--app="+url, "--window-size=1180,900",
			"--user-data-dir="+filepath.Join(os.TempDir(), "worklog_autofill_profile"),
			"--no-first-run", "--no-default-browser-check")
		if cmd.Start() == nil {
			return nil
		}
	}
	cmd := exec.Command("cmd", "/c", "start", "", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}
