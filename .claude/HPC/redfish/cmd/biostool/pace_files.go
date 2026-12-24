package main

// pace_files.go — 열린 파일 수 한도(ulimit -n)에 맞춘 동시 실행 수의 최대.
//
// 서버 한 대를 처리하는 동안 연결(=열린 파일)을 BIOS 툴은 1개, 계정 툴은 2개(관리자 세션 + 만든 계정 로그인 확인)까지 엽니다
// (모의 서버 400대로 잰 값). 여기에 결과 파일·로그 몫 fileSpare 를 더한 것이 필요한 수입니다.
//
// 보는 것은 셸에 표시되는 값이 아니라 이 프로그램의 실제 한도입니다: Go 프로그램은 시작할 때 soft 한도를 hard 한도까지 스스로
// 올리므로, ulimit -n 이 1024 로 보여도 hard 가 크면 막지 않습니다. 모자라는 것은 hard 한도이고, hard 는 root 만 올릴 수 있습니다.
// 이 프로그램이 시스템 설정을 바꾸지는 않습니다. 방법만 알려 줍니다.

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
)

const fileSpare = 40 // 표준 입출력·결과 파일·로그·닫히는 중인 연결 몫

var connPerHost = map[bool]int{false: 1, true: 2}[accountBuild]

var openFiles = openFilesNow // 시험에서 바꿔 끼움 (0 = 모름)

func filesNeeded(workers, per int) int { return workers*per + fileSpare }

// fileCap 은 한도 limit 에서 쓸 수 있는 동시 실행 수입니다. 한도를 모르면 막지 않습니다.
func fileCap(limit, per int) int {
	if limit <= 0 {
		return 1 << 30
	}
	if c := (limit - fileSpare) / per; c > 1 {
		return c
	}
	return 1
}

// fileNote 는 한도 때문에 막힌 기록입니다.
type fileNote struct {
	want, cap, limit, need int
	start                  bool // 처음부터 (bios.conf concurrency, -j)
	printed                bool // 줄 화면에 찍음
	hidden                 bool // TUI 에서 읽고 닫음
}

// hold 는 want 를 한도에 맞는 최대로 낮추고 안내를 남깁니다 (pace 를 잠근 채 부름).
func (p *hostPool) hold(want int, start bool) int {
	limit := openFiles()
	pace.why = fmt.Sprintf("열린 파일 수 한도 %d", limit)
	if n := pace.note; n == nil {
		pace.note = &fileNote{want: want, cap: p.files, limit: limit, need: filesNeeded(want, p.per), start: start}
	} else if !start { // 다시 누르면 화면(TUI)에 다시 보인다. 줄 화면에는 한 번만 찍는다
		n.hidden = false
	}
	return p.files
}

// noteFiles 는 newPool 을 쓰지 않는 cron 이 낮춘 것을 기록합니다.
func noteFiles(want, cap, per int) {
	pace.Lock()
	defer pace.Unlock()
	pace.note = &fileNote{want: want, cap: cap, limit: openFiles(), need: filesNeeded(want, per), start: true}
}

// brief 는 터미널이 아닐 때(cron, -auto, 파일로 받을 때) 로그에 남길 한 줄입니다.
func (n *fileNote) brief() string {
	return fmt.Sprintf("동시 실행 수를 %d 에서 %d(으)로 낮춰 실행합니다: 열린 파일 수 한도(ulimit -n) %d, %d 이상 필요 (/etc/security/limits.conf 의 nofile 을 올리고 다시 로그인)",
		n.want, n.cap, n.limit, n.need)
}

// guide 는 따라 할 수 있는 안내입니다. 80칸 안에 듭니다.
func (n *fileNote) guide() []string {
	v := 4096
	for v < n.need {
		v *= 2
	}
	who, root, csh := "사용자ID", os.Geteuid() == 0, strings.HasSuffix(filepath.Base(os.Getenv("SHELL")), "csh")
	if u, err := user.Current(); err == nil && u.Username != "" {
		who = u.Username
	}
	head := fmt.Sprintf("[안내] 동시 실행 수는 %d까지만 올라갑니다.", n.cap)
	if n.start {
		head = fmt.Sprintf("[안내] 동시 실행 수를 %d에서 %d(으)로 낮췄습니다.", n.want, n.cap)
	}
	out := []string{head,
		fmt.Sprintf("  열린 파일 수 한도(ulimit -n)가 %d입니다. 동시 %d에는 %d 이상 필요합니다.", n.limit, n.want, n.need)}
	now := ""
	switch _, err := exec.LookPath("prlimit"); {
	case root && csh:
		now = fmt.Sprintf("limit -h descriptors %d; limit descriptors %d", v, v)
	case root:
		now = fmt.Sprintf("ulimit -n %d", v)
	case err == nil:
		now = fmt.Sprintf("sudo prlimit --pid $$ --nofile=%d:%d", v, v)
	}
	if now != "" {
		out = append(out, "  지금 이 셸만: 아래 명령 뒤에 다시 실행", "    "+now)
	}
	check := "ulimit -Hn"
	if csh {
		check = "limit -h descriptors"
	}
	add := "/etc/security/limits.conf 끝에 두 줄 추가 (root), 다시 로그인"
	return append(out, "  계속 쓰려면: "+add,
		fmt.Sprintf("    %s soft nofile %d", who, v),
		fmt.Sprintf("    %s hard nofile %d", who, v),
		"  확인: "+check)
}

// takeFileNote 는 아직 찍지 않은 안내입니다 (줄바꿈으로 끝남, 없으면 ""). 한 실행에 한 번만 나옵니다.
func takeFileNote(tty bool) string {
	pace.Lock()
	defer pace.Unlock()
	n := pace.note
	if n == nil || n.printed || pace.tui {
		return ""
	}
	n.printed = true
	if !tty {
		return n.brief() + "\n"
	}
	return strings.Join(n.guide(), "\n") + "\n"
}

// fileNoteBrief 는 cron 로그에 남길 한 줄입니다 (막히지 않았으면 "").
func fileNoteBrief() string {
	pace.Lock()
	defer pace.Unlock()
	if pace.note == nil {
		return ""
	}
	return pace.note.brief()
}

// fileGuide 는 TUI 꼬리에 보일 안내입니다.
func fileGuide() []string {
	pace.Lock()
	defer pace.Unlock()
	if n := pace.note; n != nil && !n.hidden {
		return n.guide()
	}
	return nil
}

func hideFileGuide() {
	pace.Lock()
	if pace.note != nil {
		pace.note.hidden = true
	}
	pace.Unlock()
}
