// install.go - 호스트별 사전점검, 드라이버 설치(mount/scp), 모듈 언로드 후 1회 재시도
package main

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 대상 서버에서 scp 로 받은 파일을 두는 곳
const remoteTmp = "/tmp/gpu_install"

// 원격 명령 제한시간
const (
	shortTimeout   = 5 * time.Minute
	installTimeout = 40 * time.Minute
	killTimeout    = 20 * time.Minute
)

// installCmd 는 .run 을 원격에서 제한시간(38분)을 걸어 실행하는 명령의 앞부분이다. installTimeout 보다 짧게 잡아
// 원격 설치가 먼저 끝나게 한다(관리 서버의 gossh 만 끊기면 원격 설치는 계속 돈다).
const installCmd = "timeout -k 30 2280 sh "

// 원격 스크립트 끝에 찍는 종료코드 표식
const mkRC = "GI_RC="

// 테스트에서 바꿔 끼운다.
var (
	remoteRun = runOnHost
	copyFile  = goscpFile
)

// 화면 출력은 여러 호스트가 동시에 쓰므로 줄 단위로 잠근다.
var (
	screen   io.Writer = os.Stdout
	screenMu sync.Mutex
)

// hostLog 는 호스트 하나의 로그(logs/<날짜시각>/<host>.log)다. 파일을 못 열면 화면에만 쓴다.
type hostLog struct {
	host string
	f    *os.File
}

func openHostLog(dir, host string) *hostLog {
	l := &hostLog{host: host}
	if dir != "" {
		f, err := os.OpenFile(filepath.Join(dir, host+".log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			l.say("로그 파일을 열지 못했습니다: %v", err)
		} else {
			l.f = f
		}
	}
	return l
}

func (l *hostLog) close() {
	if l.f != nil {
		l.f.Close()
	}
}

// say 는 화면과 로그 양쪽에 한 줄을 쓴다.
func (l *hostLog) say(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	screenMu.Lock()
	fmt.Fprintf(screen, "[%s] %s\n", l.host, msg)
	screenMu.Unlock()
	l.write("## " + msg + "\n")
}

// write 는 로그 파일에만 쓴다(원격 출력 전체).
func (l *hostLog) write(s string) {
	if l.f != nil {
		fmt.Fprintf(l.f, "%s %s", time.Now().Format("15:04:05"), s)
		if !strings.HasSuffix(s, "\n") {
			l.f.WriteString("\n")
		}
	}
}

// run 은 원격 스크립트를 실행하고 명령·출력·종료코드를 로그에 남긴다.
// 접속 실패 등으로 종료코드를 못 받으면 rc=-1 이다.
func (l *hostLog) run(cfg *Config, title, script string, timeout time.Duration) (string, int) {
	l.write("$ " + title + "\n" + script + "\n")
	out, rc, err := remoteRun(cfg, l.host, script, timeout)
	if out != "" {
		l.write(out + "\n")
	}
	if err != nil {
		l.write("오류: " + err.Error() + "\n")
	}
	l.write("종료코드 " + strconv.Itoa(rc) + "\n")
	return out, rc
}

// runOnHost 는 bash 스크립트를 호스트 하나에서 gossh 로 실행한다. stderr 는 stdout 에 합치고
// 마지막에 종료코드 표식을 찍어 읽는다. 래퍼는 표식 뒤 항상 exit 0 으로 끝나 gossh 가
// "ERROR: 종료코드 N" 줄을 만들지 않게 하고, 판정은 오직 표식으로 한다.
func runOnHost(cfg *Config, host, script string, timeout time.Duration) (string, int, error) {
	full := "{\n" + script + "\n} 2>&1\necho \"" + mkRC + "$?\"\nexit 0\n"
	so, se, err := runGossh(cfg, []string{host}, remoteBash(full), timeout)
	if err != nil {
		return "", -1, err
	}
	return parseRemote(so, se, host)
}

// gosshExitLine 은 gossh 가 원격 종료코드 != 0 일 때 덧붙이는 줄이다.
var gosshExitLine = regexp.MustCompile(`^ERROR: 종료코드 \d+$`)

// parseRemote 는 gossh -script 출력에서 host 의 줄만 모으고 종료코드 표식을 읽는다.
func parseRemote(stdout, stderr, host string) (string, int, error) {
	var lines []string
	rc := -1
	for _, l := range strings.Split(stdout, "\n") {
		h, v, ok := splitHostLine(l)
		if !ok || h != host {
			continue
		}
		if gosshExitLine.MatchString(v) {
			continue // gossh 가 덧붙인 종료코드 줄은 본문·판정에 쓰지 않는다
		}
		if strings.HasPrefix(v, mkRC) {
			if n, err := strconv.Atoi(strings.TrimPrefix(v, mkRC)); err == nil {
				rc = n
			}
			continue
		}
		lines = append(lines, v)
	}
	out := strings.Join(lines, "\n")
	if rc < 0 {
		r := hostReasons(stderr)[host]
		if r == "" {
			r = "종료코드를 받지 못함"
		}
		return out, rc, fmt.Errorf("%s", r)
	}
	return out, rc, nil
}

// precheck 는 사전점검이다. 진행하면 true. 건너뛰거나 fail 이면 t.Skip/t.Fail 을 채우고 false.
func precheck(cfg *Config, t *Target, l *hostLog) bool {
	st := t.Status
	if st.GPUs == 0 {
		t.Skip = "GPU 없음"
		l.say("건너뜀: lspci 에 NVIDIA GPU 가 없습니다")
		return false
	}
	var miss []string
	if !st.KernelDevel {
		miss = append(miss, "no kernel-devel")
	}
	if !st.GCC {
		miss = append(miss, "no gcc")
	}
	if len(miss) > 0 {
		t.Fail = strings.Join(miss, ", ")
		l.say("fail: %s (현재 커널 %s)", t.Fail, st.Kernel)
		return false
	}
	if needFM(st) {
		l.say("NVSwitch/fabricmanager 장비입니다. 드라이버 %s 설치 뒤 fabricmanager 를 설치합니다(현재: %s)",
			t.Version, dash(st.FabricManager))
	}
	if st.Nouveau {
		l.say("nouveau 가 로드되어 있어 언로드합니다")
		if _, rc := l.run(cfg, "nouveau 언로드", "for v in /sys/class/vtconsole/vtcon*; do grep -qi frame \"$v/name\" 2>/dev/null && echo 0 > \"$v/bind\"; done; rmmod nouveau && ! lsmod | grep -q '^nouveau '", shortTimeout); rc != 0 {
			t.Fail = "nouveau unload failed"
			l.say("fail: nouveau 언로드 실패")
			return false
		}
	}
	return true
}

// unloadScript 는 NVIDIA 서비스·관리 데몬을 멈추고 모듈을 내린다(사용자 프로세스 종료는 killJobs 에서만 한다).
// 모듈이 남아 있으면 매 반복 점유 증거를 로그에 남기고 30초 간격으로 최대 약 5분 동안 다시 시도한다.
// 끝까지 모듈이 남아 있으면 GI_WHY= 를 찍고 1 로 끝나 설치를 진행하지 않게 한다.
const unloadScript = "(\n" + gpuFreeFunc + `trap 'udev_resume' EXIT
trap 'udev_resume; exit 130' INT TERM HUP PIPE
block_mods all
start=$SECONDS
max_wait=300
wait_step=30
max_rounds=10
for round in $(seq $max_rounds); do
  echo "--- 모듈 언로드 ${round}회차 (경과 $((SECONDS - start))초/최대 ${max_wait}초)"
  stop_daemons
  unload
  loaded || { block_mods installer; exit 0; }
  log_busy $round $((SECONDS - start))
  [ $round -ge $max_rounds ] && break
  [ $((SECONDS - start)) -ge $max_wait ] && break
  echo "--- 모듈이 남아 ${wait_step}초 뒤 다시 시도합니다"
  sleep $wait_step
done
lsmod | grep -E '^(nvidia|nouveau)' || true
why
exit 1
)`

// unloadOnly 는 사용자 프로세스를 건드리지 않고 NVIDIA 서비스 중지·모듈 언로드만 한다.
// 모듈이 남아 있거나(rc>0) 결과를 받지 못하면(rc<0) t.Fail 을 채우고 설치를 진행하지 않는다.
func unloadOnly(cfg *Config, t *Target, l *hostLog) int {
	l.say("DCGM 등 NVIDIA 서비스 중지·모듈 언로드 중")
	out, rc := l.run(cfg, "서비스 중지·모듈 언로드", unloadScript, killTimeout)
	switch {
	case rc < 0:
		t.Fail = "unload result unknown(no retry)"
		l.say("fail: 모듈 언로드 결과를 받지 못해 설치하지 않습니다(대상 서버를 확인하세요)")
	case rc != 0:
		t.Fail = "nvidia module unload failed"
		l.say("fail: NVIDIA 모듈을 내리지 못해 설치하지 않습니다(rc=%d)", rc)
		l.sayWhy(out)
	}
	return rc
}

// diagScript 는 재시도도 실패했을 때 남길 점유 프로세스와 설치 로그 끝부분이다. 원인은 GI_WHY= 줄로도 찍는다.
const diagScript = gpuFreeFunc + `why
grep 'ERROR' /var/log/nvidia-installer.log 2>/dev/null | tail -n 3 | sed 's/^/GI_WHY=설치 로그 /'
echo '--- lsof /dev/nvidia*'
shopt -s nullglob
set -- /dev/nvidia* /dev/nvidia-caps/*
if [ $# -gt 0 ]; then timeout 60 lsof -b -nP "$@" 2>&1; fi
echo '--- tail -n 50 /var/log/nvidia-installer.log'
tail -n 50 /var/log/nvidia-installer.log 2>&1
true`

// verifyScript 는 설치 후 nvidia-smi 의 드라이버·CUDA 버전을 찍는다.
const verifyScript = `echo "GI_DRIVER=$(timeout 60 nvidia-smi --query-gpu=driver_version --format=csv,noheader 2>/dev/null | head -n 1)"
echo "GI_CUDA=$(timeout 60 nvidia-smi 2>/dev/null | sed -n 's/.*CUDA[ A-Za-z]*Version: *\([0-9][0-9.]*\).*/\1/p' | head -n 1)"`

// parseVerify 는 verifyScript 출력에서 드라이버·CUDA 버전을 읽는다.
func parseVerify(out string) (driver, cuda string) {
	for _, line := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch k {
		case "GI_DRIVER":
			if versionRe.MatchString(v) {
				driver = v
			}
		case "GI_CUDA":
			cuda = v
		}
	}
	return
}

// installDriver 는 .run 을 -s 로 설치하고, 실패하면 서비스 중지·모듈 언로드 후 1회 재시도한다.
// 그래도 실패하면 lsof·설치 로그를 호스트 로그에 남기고 t.Fail 을 채운다.
// 결과를 모르거나(SSH 끊김 등) 제한시간을 넘기면 설치가 겹치지 않게 재시도하지 않는다.
func installDriver(cfg *Config, t *Target, l *hostLog) (ok bool) {
	run := remoteRunFile(cfg.AutofsPath, t.Version)
	unknown := false // 설치 결과를 모르면 아직 쓰는 중일 수 있어 .run 을 지우지 않는다
	if t.Method == methodScp {
		local := RunFile(cfg.AutofsPath, t.Version)
		l.say("scp: %s → %s/", local, remoteTmp)
		if _, rc := l.run(cfg, "임시 디렉토리", "mkdir -p "+remoteTmp, shortTimeout); rc != 0 {
			t.Fail = "mkdir " + remoteTmp + " failed"
			l.say("fail: %s", t.Fail)
			return false
		}
		if err := copyFile(cfg, local, t.Host, remoteTmp, installTimeout); err != nil {
			l.write("scp 오류: " + err.Error() + "\n")
			t.Fail = "scp failed"
			l.say("fail: scp 실패 (%v)", err)
			return false
		}
		run = path.Join(remoteTmp, path.Base(run))
		defer func() {
			if !unknown {
				l.run(cfg, "설치파일 삭제", "rm -f "+shQuote(run), shortTimeout)
			}
		}()
	}
	// 설치에 실패하면 보낸 FM rpm 을 지운다(성공하면 FM 설치 뒤에 지운다).
	defer func() {
		if !ok && !unknown {
			cleanFM(cfg, t, l)
		}
	}()
	if !prepareFM(cfg, t, l) {
		return false
	}
	// 멈춘 서비스는 설치가 끝나면 다시 켠다. 원격 작업이 아직 돌고 있을 수 있으면 켜지 않는다.
	touched := false
	defer func() {
		if !touched {
			return
		}
		if unknown {
			l.say("경고: 원격 작업이 실행 중일 수 있어 멈춘 서비스를 다시 켜지 않았습니다(대상 서버의 %s 확인)", stopStateFile)
			return
		}
		restoreStopped(cfg, l)
	}()
	// DCGM(nv-hostengine) 같은 NVIDIA 서비스가 모듈을 잡고 있으면 설치에 실패하므로 먼저 멈추고 내린다.
	touched = true
	if t.KillJobs {
		if rc := killJobs(cfg, t, l, 0); rc != 0 {
			unknown = rc < 0
			return false
		}
	} else if rc := unloadOnly(cfg, t, l); rc != 0 {
		unknown = rc < 0
		return false
	}
	if t.RemoveRpm {
		if rc := removeRpm(cfg, t, l); rc != 0 {
			unknown = rc < 0
			return false
		}
	}
	cmd := installCmd + shQuote(run) + " -s"
	// stopped 는 재시도하면 안 되는 실패면 t.Fail 을 채우고 true 를 돌려준다.
	stopped := func(rc int) bool {
		switch {
		case rc < 0:
			unknown = true
			t.Fail = "install result unknown(no retry)"
			l.say("fail: 설치 결과를 받지 못했습니다. 설치가 아직 실행 중일 수 있어 재시도하지 않습니다(대상 서버를 확인하세요)")
		case rc == 124 || rc == 137:
			t.Fail = "install timeout(no retry)"
			l.say("fail: 설치가 제한시간 38분을 넘겼거나 강제 종료됐습니다(rc=%d). 재시도하지 않습니다", rc)
		}
		return t.Fail != ""
	}
	// loadedNew 는 설치 명령이 실패로 끝났어도 요청 버전 드라이버가 이미 올라와 있는지 본다.
	// 이 경우 다시 설치하거나 fail 로 두지 않고 FM·DCGM·rc.local 까지 이어 간다.
	loadedNew := func(rc int) bool {
		out, vrc := l.run(cfg, "설치 확인", verifyScript, shortTimeout)
		if v, _ := parseVerify(out); vrc == 0 && v == t.Version {
			l.say("설치 명령은 rc=%d 로 끝났지만 드라이버 %s 가 올라와 있어 계속 진행합니다", rc, v)
			return true
		}
		return false
	}
	l.say("드라이버 %s 설치 중 (%s)", t.Version, t.Method)
	_, rc := l.run(cfg, "드라이버 설치", cmd, installTimeout)
	if rc == 0 {
		return true
	}
	if stopped(rc) {
		return false
	}
	if loadedNew(rc) {
		return true
	}
	l.say("설치 실패 → nvidia 서비스 중지·모듈 언로드 후 1회 재시도")
	if t.KillJobs {
		if rc := killJobs(cfg, t, l, 1); rc != 0 {
			unknown = rc < 0
			if !unknown {
				l.run(cfg, "실패 진단", diagScript, shortTimeout)
			}
			return false
		}
	} else if rc := unloadOnly(cfg, t, l); rc != 0 {
		unknown = rc < 0
		if !unknown {
			l.run(cfg, "실패 진단", diagScript, shortTimeout)
		}
		return false
	}
	if _, rc = l.run(cfg, "드라이버 설치(재시도)", cmd, installTimeout); rc == 0 {
		return true
	}
	if stopped(rc) {
		return false
	}
	if loadedNew(rc) {
		return true
	}
	out, _ := l.run(cfg, "실패 진단", diagScript, shortTimeout)
	t.Fail = "install failed(retry after unload)"
	l.say("fail: 재시도도 실패했습니다. 전체 내용은 호스트 로그를 보세요")
	l.sayWhy(out)
	return false
}

// installHost 는 호스트 하나의 설치 작업이다. 결과는 t(Skip/Fail/NewDriver/NewCUDA/Dcgm)에 남긴다.
// t.DcgmOnly 면 드라이버는 건너뛰고 DCGM 단계만 한다.
func installHost(cfg *Config, t *Target) {
	l := openHostLog(cfg.LogDir, t.Host)
	defer l.close()
	if t.RemoveDcgm && t.Dcgm == nil && !removeDCGM(cfg, t, l) {
		return
	}
	if t.RemoveOnly || t.DcgmOnly {
		t.NewDriver, t.NewCUDA = t.Status.Driver, t.Status.CUDA
		if t.DcgmOnly {
			l.say("드라이버 %s 는 같은 버전이라 건너뛰고 빠진 것만 맞춥니다", t.NewDriver)
		}
		repairHost(cfg, t, l)
		return
	}
	if !precheck(cfg, t, l) || !installDriver(cfg, t, l) {
		return
	}
	out, _ := l.run(cfg, "설치 확인", verifyScript, shortTimeout)
	t.NewDriver, t.NewCUDA = parseVerify(out)
	if t.NewDriver != t.Version {
		t.Fail = "version mismatch(" + dash(t.NewDriver) + ")"
		l.say("fail: 설치 후 nvidia-smi 버전이 %s 입니다 (요청 %s)", dash(t.NewDriver), t.Version)
		cleanFM(cfg, t, l)
		return
	}
	l.say("드라이버 %s 설치 완료 (CUDA %s)", t.NewDriver, dash(t.NewCUDA))
	if !installFM(cfg, t, l) {
		return
	}
	if cfg.SkipDcgm {
		keepDCGM(cfg, t, l)
	} else {
		installDCGM(cfg, t, l)
	}
	if t.Fail == "" {
		runRcLocal(cfg, t, l)
	}
}

// rcLocalScript 는 설치가 끝난 서버에서 /etc/rc.local 을 실행한다(최대 10분).
// 없으면 건너뛰고, 실행 권한이 없으면 bash 로 실행한다. rc.local 이 띄운 데몬이 출력을 붙잡아
// gossh 가 끝나지 않는 일이 없게 출력은 임시 파일로 받아 끝난 뒤 보여 준다.
const rcLocalScript = `(
if [ ! -e /etc/rc.local ]; then echo GI_RCLOCAL=none; exit 0; fi
log=$(mktemp /tmp/gpu_install_rclocal.XXXXXX) || exit 1
if [ -x /etc/rc.local ]; then
  timeout 600 /etc/rc.local </dev/null >"$log" 2>&1
else
  timeout 600 bash /etc/rc.local </dev/null >"$log" 2>&1
fi
rc=$?
cat "$log"; rm -f "$log"
exit $rc
)`

// runRcLocal 은 드라이버·DCGM 설치에 성공한 서버에서 /etc/rc.local 을 실행한다. 실패하면 t.Fail 을 채운다.
func runRcLocal(cfg *Config, t *Target, l *hostLog) {
	out, rc := l.run(cfg, "rc.local 실행", rcLocalScript, 11*time.Minute)
	switch {
	case strings.Contains(out, "GI_RCLOCAL=none"):
		l.say("/etc/rc.local 이 없어 건너뜁니다")
	case rc != 0:
		t.Fail = fmt.Sprintf("rc.local failed(rc=%d)", rc)
		l.say("fail: /etc/rc.local 실행 실패(종료코드 %d, 124 는 10분 초과). 출력은 호스트 로그를 보세요", rc)
	default:
		l.say("/etc/rc.local 실행 완료")
	}
}
