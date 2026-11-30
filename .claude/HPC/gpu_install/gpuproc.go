// gpuproc.go - GPU 를 쓰는 프로세스(job) 조사, 강제 종료 질문과 실행
package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// gpuPidsFunc 는 /dev/nvidia* 를 열고 있는 PID 를 찍는 bash 함수다. 이 도구가 systemctl 로 멈추는
// DCGM·persistenced·fabricmanager 는 뺀다. 조사를 끝내지 못하면(timeout) 실패를 돌려준다.
const gpuPidsFunc = `gpu_pids() {
  local fds p c
  fds=$(timeout 60 find /proc/[0-9]*/fd -lname '/dev/nvidia*' 2>/dev/null)
  [ $? -eq 124 ] && return 1
  for p in $(printf '%s\n' "$fds" | cut -d/ -f3 | sort -un); do
    c=$(cat "/proc/$p/comm" 2>/dev/null) || continue
    case "$c" in nv-hostengine|nvidia-persiste*|nv-fabricmanage*) continue ;; esac
    echo "$p"
  done
}
`

// gpuProcScript 는 GPU 를 쓰는 프로세스를 "GI_GPUPROC=PID 사용자 실행시간 이름" 줄로 찍는다(현황 수집에 넣는다).
const gpuProcScript = gpuPidsFunc + `for p in $(gpu_pids); do
  i=$(ps -o pid=,user:32=,etime=,comm= -p "$p" | tr -s ' ' | sed 's/^ //')
  [ -n "$i" ] && echo "GI_GPUPROC=$i"
done
`

// gpuKillScript 는 실행하는 시점에 GPU 를 쓰는 프로세스를 다시 찾아 TERM 을 보내고, 10초 뒤에도 남은 것은
// KILL 한다. 현황 때의 PID 는 다른 프로세스가 다시 쓸 수 있어 쓰지 않는다. 그래도 남아 있으면 1 로 끝난다.
const gpuKillScript = "(\n" + gpuPidsFunc + `
for sig in TERM KILL; do
  pids=$(gpu_pids) || exit 1
  [ -z "$pids" ] && exit 0
  echo "--- kill -$sig"
  ps -o pid,user:32,etime,args -p "$(echo $pids | tr ' ' ',')"
  kill -$sig $pids 2>/dev/null
  for i in 1 2 3 4 5 6 7 8 9 10; do
    sleep 1
    pids=$(gpu_pids) || exit 1
    [ -z "$pids" ] && exit 0
  done
done
echo "--- 종료되지 않은 프로세스"
ps -o pid,user:32,stat,etime,args -p "$(echo $pids | tr ' ' ',')"
exit 1
)`

// AskKillJobs 는 드라이버를 설치할 서버에서 GPU 를 쓰는 프로세스를 보여 주고 강제 종료할지 한 번만 묻는다.
// y 면 설치 직전에 종료하고, n 이면 그 서버는 종료도 설치도 하지 않고 fail 로 둔다(fail_list.retry 에 남는다).
func AskKillJobs(in *bufio.Reader, out io.Writer, ts []*Target) error {
	var cand []*Target
	for _, t := range ts {
		if t.Fail == "" && t.Skip == "" && t.Status.GPUs > 0 && len(t.Status.GPUProcs) > 0 {
			cand = append(cand, t)
		}
	}
	if len(cand) == 0 {
		return nil
	}
	fmt.Fprintln(out, red+"GPU 를 사용 중인 프로세스가 있는 서버 (PID 사용자 실행시간 이름):")
	for _, t := range cand {
		fmt.Fprintf(out, "  %s\n", t.Host)
		for _, p := range t.Status.GPUProcs {
			fmt.Fprintf(out, "    %s\n", p)
		}
	}
	fmt.Fprintln(out, "y 를 입력하면 위 서버에서 설치 직전에 GPU 를 쓰는 프로세스를 모두 강제 종료합니다(그 사이 새로 시작한 것도 포함).")
	fmt.Fprintln(out, "n 을 입력하면 위 서버는 설치하지 않습니다."+reset)
	for {
		fmt.Fprintf(out, "위 %d대의 프로세스를 강제 종료하고 설치할까요? y/n: ", len(cand))
		s, err := in.ReadString('\n')
		switch strings.TrimSpace(s) {
		case "y", "Y":
			for _, t := range cand {
				t.KillJobs = true
			}
			return nil
		case "n", "N":
			for _, t := range cand {
				t.Fail = "gpu in use(not killed)"
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("강제 종료 여부를 받지 못했습니다: %w", err)
		}
		fmt.Fprintln(out, "잘못된 입력입니다.")
	}
}

// killJobs 는 GPU 를 쓰는 프로세스를 종료한다. 남아 있으면 t.Fail 을 채우고 false(설치하지 않는다).
func killJobs(cfg *Config, t *Target, l *hostLog) bool {
	l.say("GPU 사용 프로세스 강제 종료 중")
	if _, rc := l.run(cfg, "GPU 사용 프로세스 강제 종료", gpuKillScript, shortTimeout); rc != 0 {
		t.Fail = "gpu process kill failed"
		l.say("fail: GPU 사용 프로세스를 모두 종료하지 못했습니다. 남은 프로세스는 호스트 로그를 보세요")
		return false
	}
	return true
}
