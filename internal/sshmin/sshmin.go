// Package sshmin 은 autofs·NFS 가 멈춰 로그인 셸이 뜨지 않는 서버에 "최소 셸" 로 들어가게 한다 (v1.18.0).
//
//	ssh -min 서버  →  ssh [경유] [옵션] -t 서버 'exec /usr/bin/env -i … /bin/sh'
//
// sshd 는 원격 명령도 계정의 로그인 셸로 실행한다(csh -c '…'). 그래서 ~/.login 과 프롬프트용 설정
// (if ($?prompt)) 은 건너뛰지만 /etc/csh.cshrc 와 ~/.cshrc 의 나머지는 읽는다. 거기서 멈추면 이 방법도 멈춘다.
package sshmin

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"gosh/internal/sshjump"
)

// localPath 는 최소 셸이 명령을 찾는 곳이다. 모두 로컬 디스크에 있는 폴더라 autofs 를 건드리지 않는다.
// (/usr/local 은 NFS 로 옮겨 쓰는 곳이 있어 뺀다)
const localPath = "/usr/sbin:/usr/bin:/sbin:/bin"

// remoteCommand 는 원격에서 실행할 한 줄이다. csh·bash 어느 로그인 셸이 읽어도 뜻이 같은 글자만 쓴다.
// HOME=/ 와 빈 HISTFILE: 홈이 autofs 여도 건드리지 않고, 기록 파일도 만들지 않는다.
func remoteCommand(term, host string) string {
	return "exec /usr/bin/env -i TERM=" + clean(term, "xterm") + " HOME=/ HISTFILE= PATH=" + localPath +
		" PS1='[min] " + clean(host, "server") + "# ' /bin/sh"
}

// clean 은 원격 셸에 그대로 넘겨도 되는 글자만 있을 때 그 값을, 아니면 def 를 돌려준다.
func clean(v, def string) string {
	if v == "" {
		return def
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-._:", c)) {
			return def
		}
	}
	return v
}

// FromLine 은 "ssh -min [옵션] 서버" 에서 -min 을 뺀 인자를 돌려준다. -min 이 없으면 ok=false.
// 진짜 ssh 에서 -min 은 "-m in"(없는 MAC 이름)이라 늘 오류이므로 겹치는 쓰임이 없다.
func FromLine(line string) (args []string, ok bool) {
	f := strings.Fields(line)
	if len(f) < 2 || f[0] != "ssh" {
		return nil, false
	}
	const valOpts = "BbcDEeFIiJLlmOoPpQRSWw"
	for i := 1; i < len(f); i++ {
		if f[i] == "-min" {
			return append(append([]string{}, f[1:i]...), f[i+1:]...), true
		}
		if !strings.HasPrefix(f[i], "-") || f[i] == "--" {
			return nil, false // 서버 이름 뒤는 원격 명령
		}
		if j := strings.IndexAny(f[i][1:], valOpts); j >= 0 && j == len(f[i])-2 {
			i++ // 값은 다음 칸
		}
	}
	return nil, false
}

// split 은 ssh 인자를 접속에 필요한 옵션과 서버로 나눈다. 터미널·포트 전달·원격 명령은 버린다.
func split(args []string) (opts []string, dest string) {
	const valKeep = "BbceEFIiJlmopS"
	const valDrop = "DLOPQRWw"
	const flagKeep = "46CKk"
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			continue
		}
		if !strings.HasPrefix(a, "-") || len(a) < 2 {
			return opts, a
		}
		for j := 1; j < len(a); j++ {
			c := a[j : j+1]
			if strings.Contains(valKeep+valDrop, c) {
				v := a[j+1:]
				if v == "" {
					if i+1 >= len(args) {
						return opts, ""
					}
					i++
					v = args[i]
				}
				if strings.Contains(valKeep, c) {
					opts = append(opts, "-"+c, v)
				}
				break
			}
			if strings.Contains(flagKeep, c) {
				opts = append(opts, "-"+c)
			}
		}
	}
	return opts, ""
}

func shortHost(dest string) string {
	h := strings.TrimPrefix(dest, "ssh://")
	if i := strings.LastIndexByte(h, '@'); i >= 0 {
		h = h[i+1:]
	}
	return h
}

// Main 은 "gosh -sshmin [-nojump] [ssh 옵션] 서버" 로 불린다 (하위 셸에서 실행됨).
func Main(argv []string) int {
	jump := sshjump.Value(os.Getenv(sshjump.EnvName))
	if len(argv) > 0 && argv[0] == "-nojump" {
		jump, argv = "", argv[1:]
	}
	opts, dest := split(argv)
	if dest == "" {
		fmt.Fprintln(os.Stderr, "사용법: ssh -min [ssh 옵션] 서버")
		return 2
	}
	args := append(append([]string{}, opts...), "-t", dest, remoteCommand(os.Getenv("TERM"), shortHost(dest)))
	args = sshjump.Apply("ssh", jump, args)
	os.Stderr.WriteString("\x1b[2;36m[gosh] " + shortHost(dest) + " 에 최소 셸(/bin/sh)로 접속합니다. 나가기: exit\x1b[0m\n" +
		"\x1b[2;36m       명령은 로컬 폴더(" + localPath + ")에서만 찾습니다. /usr/bin/uptime 처럼 전체 경로도 됩니다.\x1b[0m\n" +
		"\x1b[2;36m       멈춘 autofs·NFS 폴더로 cd·ls 하거나 df 를 치면 다시 멈춥니다.\x1b[0m\n")
	path, err := exec.LookPath("ssh")
	if err != nil {
		fmt.Fprintln(os.Stderr, "ssh: Command not found.")
		return 1
	}
	err = syscall.Exec(path, append([]string{"ssh"}, args...), os.Environ())
	fmt.Fprintln(os.Stderr, "gosh: ssh 실행 실패:", err)
	return 1
}

// Cause 는 확인용 접속으로 알아낸 것이다.
type Cause int

const (
	Unknown Cause = iota // 확인용 접속이 안 됨 (비밀번호가 필요한 계정 등)
	Reached              // 최소 셸은 열리는데 autofs·NFS 를 기다리는 로그인은 안 보임
	Autofs               // autofs 응답을 기다리는 로그인이 있음
	NFS                  // NFS 응답을 기다리는 로그인이 있음
	Stuck                // 확인용 접속도 셸이 열리지 않음
)

// probeScript 는 원격 /bin/sh 가 표준입력으로 읽는다. 셸 내장 명령으로 /proc 의 stat·wchan 만 읽는다.
// cmdline·environ·cwd 는 멈춘 프로세스에서 같이 멈출 수 있어 읽지 않고, 외부 명령도 부르지 않는다.
const probeScript = `r=none
for d in /proc/[0-9]*; do
  s=; w=
  read -r s < $d/stat || continue
  set -- ${s##*) }
  [ "$5" = 0 ] && continue
  read -r w < $d/wchan
  case $w in
    autofs*) r=autofs; break;;
    nfs*|__nfs*|rpc_*|__rpc_*) r=nfs;;
  esac
done 2>/dev/null
echo "GOSH-PROBE:$r"
exit 0
`

// Probe 는 지금 멈춘 ssh 와 같은 인자로 한 번 더 접속해 원인을 본다. 묻는 것이 없고(BatchMode), 화면을 쓰지 않는다.
func Probe(sshArgs []string, timeout time.Duration) Cause {
	opts, dest := split(sshArgs)
	if dest == "" {
		return Unknown
	}
	args := append([]string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-o", "ControlMaster=no",
		"-o", "ClearAllForwardings=yes"}, opts...)
	args = append(args, dest, "/bin/sh")
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdin = strings.NewReader(probeScript)
	var out bytes.Buffer
	cmd.Stdout = &out
	// 제어 터미널을 떼고(물음이 화면에 안 나오게), 끝낼 때 -J 의 하위 ssh 까지 함께 정리한다
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if cmd.Start() != nil {
		return Unknown
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		case <-done:
		}
	}()
	cmd.Wait()
	close(done)
	return parseProbe(out.String(), ctx.Err() != nil)
}

func parseProbe(out string, timedOut bool) Cause {
	switch {
	case strings.Contains(out, "GOSH-PROBE:autofs"):
		return Autofs
	case strings.Contains(out, "GOSH-PROBE:nfs"):
		return NFS
	case strings.Contains(out, "GOSH-PROBE:none"):
		return Reached
	case timedOut:
		return Stuck
	}
	return Unknown
}
