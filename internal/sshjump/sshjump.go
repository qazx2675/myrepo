// Package sshjump 는 gosh 안에서 친 ssh·scp 가 지금 서버에서 직접 닿지 않는 서버로 가면
// 경유 서버(ssh -J)를 거치게 한다 (v1.10.0).
//
// 경유 서버는 하위 csh 의 환경변수 GOSH_SSH_JUMP 로 정한다 (~/.cshrc 의 setenv GOSH_SSH_JUMP jumphost).
// 변수가 없으면 지금과 똑같이 ssh·scp 를 그대로 실행한다. gosh 는 이 변수가 있을 때만
// "ssh …" 줄 앞에 "<GOSH_HOME>/bin/gosh -sshjump" 를 붙이고, 여기(하위 셸에서 실행되는 gosh)가
// 실제 환경변수를 다시 확인한 뒤 ping 한 번으로 직접 닿는지 보고 ssh 를 exec 한다.
package sshjump

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// EnvName 은 경유 서버를 적는 환경변수다.
const EnvName = "GOSH_SSH_JUMP"

// jumpRe 는 -J 에 그대로 넘겨도 되는 값 ([user@]host[:port], 쉼표로 여러 개).
var jumpRe = regexp.MustCompile(`^[A-Za-z0-9_.@:,\[\]-]+$`)

// Value 는 GOSH_SSH_JUMP 값을 정리해 돌려준다. 비었거나 off·0·no·none 이거나 쓸 수 없는 글자가 있으면 "".
func Value(v string) string {
	v = strings.TrimSpace(v)
	switch strings.ToLower(v) {
	case "", "off", "0", "no", "none", "false":
		return ""
	}
	if !jumpRe.MatchString(v) || strings.HasPrefix(v, "-") {
		return ""
	}
	return v
}

// ssh·scp 의 값을 받는 옵션 글자
const sshArgOpts = "BbcDEeFIiJLlmOoPpQRSWw"
const scpArgOpts = "cDFiJloPS"

// Plan 은 한 줄의 ssh·scp 를 어떻게 실행할지다.
type Plan struct {
	Prog  string   // "ssh" | "scp"
	Args  []string // 원래 인자
	Dests []string // 대상 (ssh: 하나, scp: 원격 쪽 host 부분)
	Opts  []string // -G 로 설정을 물을 때 넘길 옵션 (-p, -l, -F, -o, -i …)
	Skip  string   // 경유를 붙이지 않는 까닭 (비면 붙일 수 있음)
}

// Parse 는 ssh·scp 인자를 읽는다. 이미 경유(-J, ProxyJump, ProxyCommand)가 있으면 Skip.
func Parse(prog string, args []string) Plan {
	p := Plan{Prog: prog, Args: args}
	opts := sshArgOpts
	if prog == "scp" {
		opts = scpArgOpts
	}
	noMore := false
	var operands []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !noMore && a == "--" {
			noMore = true
			continue
		}
		if !noMore && strings.HasPrefix(a, "-") && len(a) > 1 {
			for j := 1; j < len(a); j++ {
				c := a[j]
				if strings.IndexByte(opts, c) < 0 {
					continue
				}
				val := a[j+1:]
				if val == "" {
					if i+1 >= len(args) {
						p.Skip = "옵션 값이 없음"
						return p
					}
					i++
					val = args[i]
				}
				switch c {
				case 'J':
					p.Skip = "이미 -J 를 씀"
					return p
				case 'o':
					k := strings.ToLower(strings.TrimSpace(strings.SplitN(strings.ReplaceAll(val, "=", " "), " ", 2)[0]))
					if k == "proxyjump" || k == "proxycommand" {
						p.Skip = "이미 경유 설정이 있음"
						return p
					}
					p.Opts = append(p.Opts, "-o", val)
				case 'W':
					p.Skip = "-W 는 그대로"
					return p
				case 'p', 'l', 'F', 'i':
					p.Opts = append(p.Opts, "-"+string(c), val)
				case 'P':
					if prog == "scp" {
						p.Opts = append(p.Opts, "-p", val)
					}
				}
				break
			}
			continue
		}
		operands = append(operands, a)
		if prog == "ssh" {
			break // 대상 뒤는 원격 명령
		}
	}
	if prog == "ssh" {
		if len(operands) == 0 {
			p.Skip = "대상 없음"
			return p
		}
		p.Dests = []string{operands[0]}
		return p
	}
	for _, o := range operands {
		if h, ok := scpRemote(o); ok {
			p.Dests = append(p.Dests, h)
		}
	}
	switch {
	case len(p.Dests) == 0:
		p.Skip = "원격 쪽이 없음"
	case len(p.Dests) > 1:
		p.Skip = "원격이 둘 이상"
	}
	return p
}

// scpRemote 는 scp 인자에서 원격 쪽([user@]host:경로, scp://)의 host 부분을 찾는다.
// 첫 ':' 앞에 '/' 가 있으면 로컬 경로다 (scp 와 같은 규칙).
func scpRemote(a string) (string, bool) {
	if strings.HasPrefix(a, "scp://") {
		h := strings.TrimPrefix(a, "scp://")
		if i := strings.IndexByte(h, '/'); i >= 0 {
			h = h[:i]
		}
		return h, h != ""
	}
	if strings.HasPrefix(a, "[") { // [IPv6]:경로
		if i := strings.Index(a, "]:"); i > 0 {
			return a[:i+1], true
		}
		return "", false
	}
	i := strings.IndexByte(a, ':')
	if i <= 0 || strings.ContainsRune(a[:i], '/') {
		return "", false
	}
	return a[:i], true
}

// hostOf 는 [user@]host[:port] 나 ssh://… 에서 host 만 꺼낸다.
func hostOf(d string) string {
	d = strings.TrimPrefix(strings.TrimPrefix(d, "ssh://"), "scp://")
	if i := strings.LastIndexByte(d, '@'); i >= 0 {
		d = d[i+1:]
	}
	if strings.HasPrefix(d, "[") {
		if i := strings.IndexByte(d, ']'); i > 0 {
			return d[1:i]
		}
	}
	if strings.Count(d, ":") == 1 {
		d = d[:strings.IndexByte(d, ':')]
	}
	if i := strings.IndexByte(d, '/'); i >= 0 {
		d = d[:i]
	}
	return d
}

func shortName(h string) string {
	h = strings.ToLower(h)
	if net := strings.Count(h, "."); net == 3 && strings.Trim(h, "0123456789.") == "" {
		return h // IPv4 는 그대로
	}
	if i := strings.IndexByte(h, '.'); i > 0 {
		return h[:i]
	}
	return h
}

// sshConfig 는 ssh -G 로 실제 접속 이름과 경유 설정을 묻는다 (~/.ssh/config 별칭·HostName 반영).
// ssh -G 를 못 쓰면 이름을 그대로 돌려준다.
var sshConfig = func(opts []string, dest string) (host string, proxied bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	args := append(append([]string{"-G"}, opts...), dest)
	out, err := exec.CommandContext(ctx, "ssh", args...).Output()
	host = hostOf(dest)
	if err != nil {
		return host, false
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 {
			continue
		}
		switch strings.ToLower(f[0]) {
		case "hostname":
			host = f[1]
		case "proxyjump", "proxycommand":
			if strings.ToLower(f[1]) != "none" {
				proxied = true
			}
		}
	}
	return host, proxied
}

// reachable 은 ping 한 번(1초)으로 직접 닿는지 본다. ping 이 없으면 닿는 것으로 본다(예전처럼 직접 접속).
var reachable = func(host string) bool {
	path, err := exec.LookPath("ping")
	if err != nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	args := []string{"-c", "1", "-W", "1", "-q", host}
	if strings.Contains(host, ":") {
		args = append([]string{"-6"}, args...)
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, io.Discard, io.Discard
	err = cmd.Run()
	if err == nil {
		return true
	}
	if ctx.Err() != nil {
		return false // 이름 찾기 등에서 3초를 넘김
	}
	if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() != 1 && ee.ExitCode() != 2 {
		return true // ping 자체가 못 돎(권한 등): 예전처럼 직접
	}
	return false
}

var hostname = os.Hostname

var verRe = regexp.MustCompile(`OpenSSH_(\d+)\.(\d+)`)

// sshVersion 은 ssh -V 의 OpenSSH 판을 major*100+minor 로 돌려준다. 모르면 0 (그대로 경유 시도).
var sshVersion = func() int {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "ssh", "-V").CombinedOutput()
	return parseVersion(string(out))
}

func parseVersion(s string) int {
	m := verRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	return a*100 + b
}

// Decide 는 경유를 붙일지와 까닭을 정한다.
func Decide(jump string, p Plan) (use bool, why string) {
	if jump == "" {
		return false, "꺼짐"
	}
	if p.Skip != "" {
		return false, p.Skip
	}
	jh := shortName(hostOf(strings.Split(jump, ",")[0]))
	if me, err := hostname(); err == nil && shortName(me) == jh {
		return false, "지금 서버가 경유 서버"
	}
	any := false
	for _, d := range p.Dests {
		h, proxied := sshConfig(p.Opts, d)
		if proxied {
			return false, "ssh 설정에 이미 경유가 있음"
		}
		if shortName(h) == jh || shortName(hostOf(d)) == jh {
			return false, "대상이 경유 서버"
		}
		if !reachable(h) {
			any = true
		}
	}
	if !any {
		return false, "직접 닿음"
	}
	return true, ""
}

// Args 는 경유를 붙인 인자를 만든다. ssh 는 -J, scp 는 옛 OpenSSH 도 아는 -o ProxyJump=.
func Args(prog, jump string, args []string) []string {
	if prog == "ssh" {
		return append([]string{"-J", jump}, args...)
	}
	return append([]string{"-o", "ProxyJump=" + jump}, args...)
}

// Notice 는 경유할 때 화면에 한 번 보이는 안내다.
func Notice(jump, target string) string {
	j := JumpName(jump)
	return fmt.Sprintf("\x1b[2;36m[gosh] %s 에 직접 닿지 않아 %s 경유로 접속합니다. 끄기: F3\x1b[0m\n"+
		"\x1b[2;36m       끄면 직접 닿지 않는 서버는 예전처럼 %s 에 먼저 접속해야 합니다.\x1b[0m\n", target, j, j)
}

// JumpName 은 안내에 보일 경유 서버 이름이다 (여러 단계면 첫 서버).
func JumpName(jump string) string {
	if i := strings.IndexByte(jump, ','); i > 0 {
		return jump[:i]
	}
	return jump
}

// Route 는 필요하면 경유를 붙인 인자와, 화면에 보일 안내(없으면 "")를 돌려준다. 아무것도 출력하지 않는다.
func Route(prog, jump string, args []string) (final []string, notice string) {
	if jump == "" {
		return args, ""
	}
	p := Parse(prog, args)
	if use, _ := Decide(jump, p); !use {
		return args, ""
	}
	if v := sshVersion(); v > 0 && v < 703 {
		return args, "\x1b[2;36m[gosh] 이 서버의 ssh 는 경유 옵션(-J, OpenSSH 7.3 부터)을 몰라 직접 접속합니다\x1b[0m\n"
	}
	return Args(prog, jump, args), Notice(jump, hostOf(p.Dests[0]))
}

// Apply 는 필요하면 경유를 붙인 인자를 돌려주고, 경유할 때는 안내를 한 번 보인다.
func Apply(prog, jump string, args []string) []string {
	final, notice := Route(prog, jump, args)
	if notice != "" {
		os.Stderr.WriteString(notice)
	}
	return final
}

// Main 은 "gosh -sshjump ssh|scp 인자…" 로 불린다. 어떤 경우든 마지막엔 ssh·scp 를 exec 한다.
func Main(argv []string) int {
	if len(argv) == 0 || (argv[0] != "ssh" && argv[0] != "scp") {
		fmt.Fprintln(os.Stderr, "사용법: gosh -sshjump ssh|scp 인자…")
		return 2
	}
	prog, args := argv[0], argv[1:]
	final := Apply(prog, Value(os.Getenv(EnvName)), args)
	path, err := exec.LookPath(prog)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: Command not found.\n", prog)
		return 1
	}
	err = syscall.Exec(path, append([]string{prog}, final...), os.Environ())
	fmt.Fprintf(os.Stderr, "gosh: %s 실행 실패: %v\n", prog, err)
	return 1
}
