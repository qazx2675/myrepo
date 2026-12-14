// leftover.go - 중단(Ctrl+C·세션 끊김)한 실행이 다음 실행에 영향을 주지 않게 한다.
package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

const repoOrig = "/etc/yum.repos.d/rhel.repo.gpu_install.orig"

// installingFail 은 드라이버 설치가 아직 실행 중인 서버의 실패 사유다. 아무 작업도 하지 않는다.
const installingFail = "installer still running(retry later)"

// interruptedScript 는 현황 수집에서 설치가 실행 중인지, 이전 실행이 남긴 것이 있는지 본다.
const interruptedScript = `ps -eo args= 2>/dev/null | grep -qE 'NVIDIA-Linux-x86_64-[0-9.]+\.run -s|^[^ ]*nvidia-installer( |$)' && echo GI_INSTALLING=1
{ [ -s ` + stopStateFile + ` ] || [ -f ` + repoOrig + ` ] || [ -f /run/modprobe.d/zz-gpu_install.conf ] || [ -f /run/gpu_install.modprobe ]; } && echo GI_LEFTOVER=1
`

// leftoverScript 는 rhel.repo 를 원래대로 되돌리고(yum·dnf 가 돌고 있으면 두고) 멈춘 서비스를 다시 켠다.
const leftoverScript = `orig=` + repoOrig + `
if [ -f $orig ] && ! pgrep -x 'yum|dnf' >/dev/null; then
  cat $orig >/etc/yum.repos.d/rhel.repo && rm -f $orig && echo "--- rhel.repo 복구"
fi
` + restoreScript

// CleanLeftover 는 이전 실행이 남긴 것이 있는 서버를 되돌린다. 설치가 아직 실행 중인 서버는 건드리지 않는다.
func CleanLeftover(cfg *Config, out io.Writer, ts []*Target) {
	var left []*Target
	for _, t := range ts {
		if t.Fail == "" && t.Status.Leftover {
			left = append(left, t)
		}
	}
	if len(left) == 0 {
		return
	}
	fmt.Fprintf(out, "이전 실행이 중단되어 남은 설정을 되돌립니다 (%d대: 멈춘 서비스 다시 시작, rhel.repo 복구)\n", len(left))
	var mu sync.Mutex
	RunParallel(left, max(cfg.Parallel, 1), func(t *Target) {
		_, rc, err := remoteRun(cfg, t.Host, leftoverScript, killTimeout)
		if err != nil || rc != 0 {
			mu.Lock()
			defer mu.Unlock()
			fmt.Fprintf(out, "  경고: %s 는 모두 되돌리지 못했습니다. 서버에서 확인하세요\n", t.Host)
		}
	})
}

// unfinished 는 설치 대상 중 아직 성공하지 못한 서버다. 취소하면 fail_list.retry 에 적는다.
var unfinished unfinishedList

type unfinishedList struct {
	mu   sync.Mutex
	ts   []*Target
	done map[*Target]bool
}

// start 는 설치를 시작하기 전에 건너뛰지 않는 대상을 적어 둔다.
func (u *unfinishedList) start(ts []*Target) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.ts, u.done = nil, map[*Target]bool{}
	for _, t := range ts {
		if t.Skip == "" {
			u.ts = append(u.ts, t)
		}
	}
}

func (u *unfinishedList) finish(t *Target) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.done != nil {
		u.done[t] = true
	}
}

// write 는 끝나지 않은 서버로 fail_list·fail_list.retry 를 다시 쓰고 그 수를 돌려준다.
// 설치를 시작하기 전(start 전)이면 파일을 건드리지 않고 -1 이다.
func (u *unfinishedList) write() (int, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.done == nil {
		return -1, nil
	}
	var rest []*Target
	var list strings.Builder
	for _, t := range u.ts {
		if !u.done[t] {
			rest = append(rest, t)
			fmt.Fprintf(&list, "%s %s cancelled(check host)\n", t.Host, t.Version)
		}
	}
	if len(rest) == 0 {
		os.Remove(failListFile)
		os.Remove(retryListFile)
		return 0, nil
	}
	if err := os.WriteFile(failListFile, []byte(list.String()), 0o644); err != nil {
		return 0, err
	}
	return len(rest), os.WriteFile(retryListFile, []byte(formatRetryList(rest)), 0o644)
}
