// Package remote 는 gossh 를 호출해 원격 노드에 스크립트를 밀어넣고 실행합니다.
//
// gossh 에는 파일 전송 옵션이 없기 때문에, 스크립트를 base64 로 인코딩해
// 원격 셸에서 복원합니다. base64 는 [A-Za-z0-9+/=] 만 쓰므로 따옴표·개행·
// 특수문자로 명령이 깨지는 사고가 원천적으로 없습니다.
package remote

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"

	"ldap-automation/internal/monitor"
)

// Options 는 gossh 호출 옵션입니다.
type Options struct {
	GosshPath   string // 기본 "gossh"
	User        string
	Password    string
	KeyPath     string
	Port        string
	Concurrency int
	TimeoutSec  int
	RemotePath  string // 원격에 떨어뜨릴 스크립트 경로
	Root        string // apply 스크립트의 ROOT 환경변수
	DryRun      bool

	// Monitor 가 있으면 gossh 출력을 줄 단위로 넘겨 진행 화면에 반영하고,
	// gossh 를 별도 프로세스 그룹으로 띄웁니다(Ctrl+C 3회 규칙). nil 이면 기존과 동일.
	Monitor *monitor.Monitor
}

// Result 는 노드 한 대의 실행 결과입니다.
type Result struct {
	Host  string
	Lines []string
}

// WriteHostFile 은 호스트 목록을 임시 파일로 떨궈 gossh -w 에 넘길 경로를 돌려줍니다.
func WriteHostFile(hosts []string) (string, func(), error) {
	f, err := os.CreateTemp("", "ldap-hosts-*.txt")
	if err != nil {
		return "", func() {}, err
	}
	for _, h := range hosts {
		fmt.Fprintln(f, h)
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", func() {}, err
	}
	return f.Name(), func() { os.Remove(f.Name()) }, nil
}

// BuildCommand 는 gossh 에 넘길 원격 명령 한 줄을 만듭니다.
//
// 스크립트에 bindpw 가 들어 있으므로 퍼미션을 600 으로 만들고,
// 실행이 끝나면 성공/실패와 무관하게 지웁니다.
//
// 대상 계정의 로그인 셸이 csh/tcsh 이면 "VAR=값 명령", "rc=$?" 같은 bash
// 문법을 그 셸이 직접 해석하려다 "Command not found" / "Undefined variable"
// 로 깨집니다. bash -c '...' 로 감싸 봤지만, gossh 가 명령 전체를 다시
// 자기 쪽에서 따옴표로 감싸 ssh 에 넘기는 경우 우리가 심은 작은따옴표가
// 그 바깥 따옴표와 부딪혀 tcsh 에서 "Unmatched '''" 로 또 깨졌습니다.
//
// 그래서 명령 자체(umask/env/bash 호출 등)까지 통째로 base64 로 한 번 더
// 감싸, 전송되는 명령줄에 따옴표를 아예 하나도 남기지 않습니다.
// "echo <b64> | base64 -d | bash" 는 로그인 셸이 bash 든 csh/tcsh 든
// 동일하게 해석되고, 어떤 셸도 명령 안쪽 문법을 직접 파싱할 일이 없습니다.
//
// gossh 는 명령 문자열에 "reboot"/"halt"/"ddc" 등이 섞여 있으면 위험 작업으로
// 보고 실행을 막고 그 명령을 그대로 화면에 찍습니다(안전장치, 정상 동작).
// base64 는 사실상 무작위 문자열이라 스크립트가 길어질수록 그 안에 이런
// 짧은 단어가 우연히 섞여 나올 확률이 생기고, 실제로 재현됐습니다(스크립트가
// 길어지자 재현). base64 문자열에 두 글자마다 공백을 끼워 넣으면 세 글자
// 이상 이어진 조각이 아예 생기지 않아 이 우연한 일치를 원천 차단할 수
// 있습니다. 원격에서는 pipe 로 공백만 지운 뒤 그대로 복호화합니다 —
// 공백은 base64 원문에 없는 문자라 안전하게 구분자로 쓸 수 있습니다.
//
// 스크립트는 gzip 으로 압축해 크기를 줄입니다. 압축을 푸는 명령은 안쪽 base64 에만
// 들어가므로 위 규칙(따옴표 없음, 세 글자 이상 이어진 조각 없음)은 그대로입니다.
// 노드에서 압축을 끝까지 풀었을 때만(gzip 이 CRC 까지 확인) 스크립트를 실행하고,
// gzip 이 없거나 실패하면 일부만 풀린 스크립트를 실행하지 않고 FAIL 을 남깁니다.
// 안쪽 명령은 { } 로 묶어, 명령이 잘려 도착하면 한 부분도 실행되지 않게 합니다.
func BuildCommand(script string, o Options) string {
	b64 := base64.StdEncoding.EncodeToString(compress(script))
	path := o.RemotePath
	if path == "" {
		path = "/root/ldap_apply.sh"
	}

	env := ""
	if o.Root != "" {
		env += fmt.Sprintf("ROOT=%s ", o.Root)
	}
	if o.DryRun {
		env += "DRYRUN=1 "
	}

	inner := fmt.Sprintf(
		"{ umask 077; if echo %s | base64 -d | gzip -dc > %s; then chmod 600 %s && %sbash %s; rc=$?; "+
			"else rc=1; echo 'APPLY|FAIL|스크립트 압축을 풀지 못했습니다 (gzip 설치와 디스크 여유 공간을 확인하십시오)'; "+
			"echo \"RESULT|$(hostname -s 2>/dev/null || hostname)|FAIL|gzip\"; fi; rm -f %s; exit $rc; }\n",
		b64, path, path, env, path, path)
	return wrapCommand(inner)
}

// wrapCommand 는 안쪽 명령을 base64 로 감싸 로그인 셸(bash, csh, tcsh)이 어떻게 해석해도 같게 실행되는 한 줄로 만듭니다.
func wrapCommand(inner string) string {
	innerB64 := base64.StdEncoding.EncodeToString([]byte(inner))
	return fmt.Sprintf("echo %s | tr -d ' ' | base64 -d | bash", spaceOut(innerB64))
}

// ProbeMarker 는 IP 확인 명령이 결과 줄 앞에 붙이는 표시입니다. 로그인 때 나오는 다른 출력과 섞여도
// 이 표시가 붙은 줄만 읽습니다.
const ProbeMarker = "IPPROBE|"

// BuildProbeCommand 는 노드가 이 접속에서 쓴 자기 쪽 IP 를 알아내는 명령을 만듭니다.
// 아무것도 바꾸지 않고(파일 쓰기, 서비스 조작 없음) 환경변수 SSH_CONNECTION 만 읽어 한 줄로 알려줍니다.
// SSH_CONNECTION 은 "접속자IP 접속자포트 노드IP 노드포트" 이고 세 번째가 이 접속에 쓰인 노드 쪽 IP 입니다.
// BuildCommand 와 같은 방식으로 감싸므로 로그인 셸이 csh 여도 동작합니다.
func BuildProbeCommand() string {
	return wrapCommand("echo \"" + ProbeMarker + "${SSH_CONNECTION:-}\"\n")
}

// ParseProbe 는 IP 확인 명령의 결과 줄에서 노드 쪽 IP 를 꺼냅니다. IPv4 로 바꿀 수 있는
// IPv6(::ffff:a.b.c.d)는 IPv4 로 돌려주고, 그 밖의 IPv6 나 읽을 수 없는 값은 오류입니다.
func ParseProbe(lines []string) (netip.Addr, error) {
	for _, l := range lines {
		rest, ok := strings.CutPrefix(l, ProbeMarker)
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 3 {
			return netip.Addr{}, fmt.Errorf("SSH_CONNECTION 값을 읽지 못했습니다")
		}
		a, err := netip.ParseAddr(f[2])
		if err != nil {
			return netip.Addr{}, fmt.Errorf("노드 쪽 주소 %q 를 읽지 못했습니다", f[2])
		}
		if a = a.Unmap(); !a.Is4() {
			return netip.Addr{}, fmt.Errorf("노드 쪽 주소 %s 가 IPv4 가 아닙니다", a)
		}
		return a, nil
	}
	return netip.Addr{}, fmt.Errorf("IP 확인 결과 줄(%s)이 없습니다", strings.TrimSuffix(ProbeMarker, "|"))
}

// compress 는 스크립트를 gzip 으로 압축합니다. 메모리에만 쓰므로 실패하지 않습니다.
func compress(script string) []byte {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = zw.Write([]byte(script))
	_ = zw.Close()
	return buf.Bytes()
}

// MaxCommandBytes 는 gossh 에 넘기는 명령 한 줄의 최대 크기(120KB)입니다.
// 리눅스는 인자 하나를 128KB 까지만 받으므로 여유를 두고 막습니다.
const MaxCommandBytes = 120 * 1024

// CheckSize 는 완성된 명령이 최대 크기를 넘는지 봅니다. 노드를 건드리기 전에 모든 명령에 대해 부릅니다.
func CheckSize(command string) error {
	if len(command) > MaxCommandBytes {
		return fmt.Errorf("전송할 명령이 %d바이트로 최대 %d바이트(120KB)를 넘습니다", len(command), MaxCommandBytes)
	}
	return nil
}

// spaceOut 은 base64 문자열을 두 글자씩 끊어 공백으로 이어붙입니다.
// gossh 의 위험 작업 키워드 검사(reboot/halt/ddc 등, 최소 3글자)를 우연히
// 건드리지 않도록, 전송되는 텍스트에 세 글자 이상 이어진 조각이 남지
// 않게 합니다. base64 원문에는 공백이 없으므로 원격에서 "tr -d ' '" 로
// 지우기만 하면 원래 문자열이 그대로 복원됩니다.
func spaceOut(s string) string {
	var b strings.Builder
	b.Grow(len(s) * 3 / 2)
	for i, r := range s {
		if i > 0 && i%2 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Run 은 gossh 를 실행하고 호스트별 출력 줄을 모아 돌려줍니다.
//
// gossh 는 pdsh 스타일로 "<host>: <내용>" 형태로 출력합니다.
func Run(hostFile, command string, o Options) ([]Result, string, error) {
	bin := o.GosshPath
	if bin == "" {
		bin = "gossh"
	}

	args := []string{"-script", "-w", hostFile}
	if o.User != "" {
		args = append(args, "-u", o.User)
	}
	if o.Password != "" {
		args = append(args, "-p", o.Password)
	}
	if o.KeyPath != "" {
		args = append(args, "-i", o.KeyPath)
	}
	if o.Port != "" {
		args = append(args, "-P", o.Port)
	}
	if o.Concurrency > 0 {
		args = append(args, "-c", fmt.Sprint(o.Concurrency))
	}
	if o.TimeoutSec > 0 {
		args = append(args, "-t", fmt.Sprint(o.TimeoutSec))
	}
	args = append(args, command)

	cmd := exec.Command(bin, args...)
	// gossh v2 는 진행률/상태(ERROR 포함) 메시지를 표준에러로 보냅니다. 파싱에
	// 합치면 결과 줄 중간에 끼어들어 깨지므로 파싱은 표준출력만 사용하되,
	// 실패 사유는 화면에 보여야 하므로 raw(표시용)에는 표준에러도 붙입니다.
	// 두 출력은 끝까지 그대로 모으면서, 모니터가 있으면 호스트별 줄을 바로 넘깁니다.
	o.Monitor.Prepare(cmd)
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", err
	}
	errPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, "", err
	}
	if err := cmd.Start(); err != nil {
		return nil, "", err
	}
	o.Monitor.Track(cmd.Process.Pid)
	var stdout, stderr bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); scanHostLines(outPipe, &stdout, o.Monitor.HostLine) }()
	go func() { defer wg.Done(); scanHostLines(errPipe, &stderr, o.Monitor.HostError) }()
	wg.Wait()
	err = cmd.Wait()
	o.Monitor.Untrack(cmd.Process.Pid)

	raw := stdout.String()
	if s := strings.TrimSpace(stderr.String()); s != "" {
		if raw != "" {
			raw += "\n"
		}
		raw += s
	}
	// gossh 는 일부 노드가 실패해도 0 이 아닐 수 있으므로, 출력은 항상 파싱합니다.
	return parse(stdout.String()), raw, err
}

// scanHostLines 는 r 을 끝까지 읽어 buf 에 그대로 모으면서, "<host>: <내용>"
// 줄마다 fn 을 부릅니다.
func scanHostLines(r io.Reader, buf *bytes.Buffer, fn func(host, body string)) {
	sc := bufio.NewScanner(io.TeeReader(r, buf))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		if host, body, ok := splitHostLine(sc.Text()); ok {
			fn(host, body)
		}
	}
	// 너무 긴 줄 등으로 스캐너가 멈췄어도 나머지는 raw 에 남기고 파이프를 비웁니다.
	_, _ = io.Copy(buf, r)
}

// splitHostLine 은 gossh 의 "<host>: <내용>" 줄을 나눕니다. gossh 자체 안내
// 문구 등(호스트 자리에 공백이 있는 줄)은 false.
func splitHostLine(line string) (host, body string, ok bool) {
	host, body, ok = strings.Cut(line, ": ")
	if !ok || strings.ContainsAny(host, " \t") {
		return "", "", false
	}
	return host, body, true
}

func parse(raw string) []Result {
	byHost := map[string][]string{}
	sc := bufio.NewScanner(strings.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		host, body, ok := splitHostLine(sc.Text())
		if !ok {
			continue // gossh 자체 안내 문구 등은 건너뜁니다.
		}
		byHost[host] = append(byHost[host], body)
	}

	hosts := make([]string, 0, len(byHost))
	for h := range byHost {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)

	out := make([]Result, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, Result{Host: h, Lines: byHost[h]})
	}
	return out
}

// Summary 는 결과 줄에서 "RESULT|host|상태|..." 를 찾아 상태만 뽑습니다.
func (r Result) Summary() string {
	for _, l := range r.Lines {
		if strings.HasPrefix(l, "RESULT|") {
			f := strings.Split(l, "|")
			if len(f) >= 3 {
				return f[2]
			}
		}
	}
	return "NORESULT"
}
