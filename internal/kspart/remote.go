package kspart

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"gosh/internal/sshjump"
)

const (
	EnvServers  = "GOSH_PXE_SERVERS"
	EnvTFTP     = "GOSH_PXE_TFTP"
	DefaultTFTP = "/var/lib/tftpboot"

	connectTimeout = 10              // 초. ssh ConnectTimeout
	callTimeout    = 5 * time.Minute // 접속 한 번의 상한
	maxFile        = 1 << 20         // 이보다 큰 파일은 PXE 파일·kickstart 로 보지 않는다
)

var tftpRe = regexp.MustCompile(`^(?:/[A-Za-z0-9._+-]+)+$`)

// Servers 는 GOSH_PXE_SERVERS 값(쉼표 구분)을 읽는다.
func Servers(v string) ([]string, error) {
	var out []string
	for _, s := range strings.Split(v, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !hostNameRe.MatchString(s) {
			return nil, fmt.Errorf("쓸 수 없는 PXE 서버 이름입니다: %q", s)
		}
		out = append(out, s)
	}
	return out, nil
}

// TFTPRoot 는 GOSH_PXE_TFTP 값을 확인한다. 비었으면 기본값이다.
func TFTPRoot(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return DefaultTFTP, nil
	}
	p := path.Clean(v)
	if !tftpRe.MatchString(p) || strings.Contains(v, "..") {
		return "", fmt.Errorf("쓸 수 없는 TFTP 경로입니다(절대 경로, 영문·숫자·._+-): %q", v)
	}
	return p, nil
}

// Runner 는 PXE 서버의 bash 에 script 를 표준입력으로 주고 표준출력을 돌려준다. 시험에서는 바꿔 끼운다.
type Runner interface {
	Run(ctx context.Context, script string) (stdout []byte, err error)
}

// SSH 는 `ssh root@SERVER` 로 실행하는 Runner 다. 비밀번호나 호스트 키를 묻지 않는다.
type SSH struct {
	Server string

	once   sync.Once
	args   []string
	notice string
}

// NewSSH 는 서버 이름을 확인한다. 접속은 하지 않는다.
func NewSSH(server string) (*SSH, error) {
	if !hostNameRe.MatchString(server) {
		return nil, fmt.Errorf("쓸 수 없는 PXE 서버 이름입니다: %q", server)
	}
	return &SSH{Server: server}, nil
}

// route 는 GOSH_SSH_JUMP 를 gosh 의 ssh 와 같은 규칙으로 한 번만 적용한다(ping 을 하므로 몇 초 걸릴 수 있다).
func (s *SSH) route() []string {
	s.once.Do(func() {
		args := []string{"-T", "-x",
			"-o", "BatchMode=yes",
			"-o", "ConnectTimeout=" + strconv.Itoa(connectTimeout),
			"-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=4",
			// 스크립트는 표준입력으로만 준다. root 의 로그인 셸이 csh 여도 이 줄은 뜻이 같다.
			"root@" + s.Server, "bash --noprofile --norc -s"}
		jump := sshjump.Value(os.Getenv(sshjump.EnvName))
		s.args, _ = sshjump.Route("ssh", jump, args)
		if len(s.args) > len(args) {
			s.notice = fmt.Sprintf("%s 에 직접 닿지 않아 %s 경유로 접속합니다", s.Server, sshjump.JumpName(jump))
		}
	})
	return s.args
}

// Notice 는 경유 접속일 때 화면에 보일 안내다. 직접 접속이면 "" 이다. 첫 접속 뒤에 부른다.
func (s *SSH) Notice() string {
	s.route()
	return s.notice
}

// Run 은 Runner 다.
func (s *SSH) Run(ctx context.Context, script string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ssh", s.route()...)
	cmd.Stdin = strings.NewReader(script)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	// BatchMode 는 -J 가 띄우는 ssh 에 전해지지 않는다. 제어 터미널과 askpass 를 없애 거기서도 묻지 못하게 한다.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "DISPLAY=") && !strings.HasPrefix(e, "SSH_ASKPASS") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, "SSH_ASKPASS_REQUIRE=never")
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return out.Bytes(), nil
	}
	if ctx.Err() != nil {
		return out.Bytes(), fmt.Errorf("%s: 시간이 지났거나 취소했습니다: %w", s.Server, ctx.Err())
	}
	msg := tail(errb.String())
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 255 {
		return out.Bytes(), fmt.Errorf("ssh root@%s 접속 실패: %s\n터미널에서 `ssh root@%s` 가 비밀번호를 묻지 않고 되는지 먼저 확인하세요(SSH 키, 호스트 키 등록)", s.Server, msg, s.Server)
	}
	return out.Bytes(), fmt.Errorf("%s: %v: %s", s.Server, err, msg)
}

// tail 은 오류 출력의 마지막 세 줄이다. 화면을 깨는 제어 문자는 뺀다.
func tail(s string) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	if len(l) > 3 {
		l = l[len(l)-3:]
	}
	for i := range l {
		l[i] = printable(strings.TrimSpace(l[i]))
	}
	return strings.Join(l, " / ")
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || (r >= 0x7f && r < 0xa0) {
			return -1
		}
		return r
	}, s)
}

// Client 는 PXE 서버 한 대에 대한 작업이다.
type Client struct {
	run  Runner
	tftp string

	// Boot 가 "UEFI" 나 "Legacy" 면 그 PXE 파일만 본다. 비면 둘 다 본다.
	Boot string
}

// NewClient 는 Runner 와 TFTP 경로(빈 값은 기본값)로 Client 를 만든다.
func NewClient(r Runner, tftp string) (*Client, error) {
	p, err := TFTPRoot(tftp)
	if err != nil {
		return nil, err
	}
	return &Client{run: r, tftp: p}, nil
}

// prelude 는 PXE 서버에서 쓰는 함수다. bash 와 coreutils 만 쓴다(getent, 있으면 gethostip).
// 전체를 { } 로 묶어서, 연결이 끊겨 스크립트가 잘리면 아무것도 실행되지 않는다.
// 출력은 매번 다른 표지(N)로 시작하는 줄만 읽는다. 로그인 스크립트가 찍는 글과 섞이지 않는다.
const prelude = `{
export LC_ALL=C
PATH=$PATH:/usr/bin:/bin:/usr/sbin:/sbin
set -o pipefail
umask 077
tmp=
trap '[ -z "$tmp" ] || rm -f -- "$tmp"' EXIT
trap 'exit 1' HUP INT TERM PIPE
say() { printf '%s %s\n' "$N" "$*" || exit 1; }
fail() { say E "$(printf '%s: %s' "$1" "$2" | base64 -w0)"; exit 3; }
try() { local p=$1 e; shift; e=$("$@" 2>&1) || fail "$p" "$e"; }
sum() { local s; s=$(sha256sum < "$1") && printf %s "${s%% *}"; }

# 호스트 이름을 IP 로: res 번호 호스트
res() {
  local x= a= r=
  if type -P gethostip >/dev/null; then x=$(gethostip -x "$2" 2>/dev/null); x=${x%%[!0-9A-Fa-f]*}; fi
  while read -r a _; do
    case " $r " in *" $a "*) ;; *) r="$r $a" ;; esac
  done < <(getent ahostsv4 "$2" 2>/dev/null)
  say H "$1" "x=$x$r"
}

# 파일 읽기: rd 번호 파일. A 없음, X 일반 파일 아님, B 너무 큼, E 읽기 실패, R 내용
rd() {
  local l=0 m d
  [ -L "$2" ] && l=1
  if [ ! -e "$2" ]; then
    if [ $l = 1 ]; then say F "$1" X; else say F "$1" A; fi
    return
  fi
  [ -f "$2" ] || { say F "$1" X; return; }
  m=$(stat -L -c '%s %h' -- "$2" 2>/dev/null) || { say F "$1" E; return; }
  [ "${m% *}" -le "$MAX" ] || { say F "$1" B; return; }
  d=$(base64 -w0 < "$2" 2>/dev/null) || { say F "$1" E; return; }
  say F "$1" R "$l" "${m#* }" "$d"
}

# 이 kickstart 를 쓰는 PXE 파일: used kickstart 번호 TFTP
used() {
  local f c
  for f in "$3"/grub.cfg* "$3"/pxelinux.cfg/*; do
    case $f in *.bak-*|*.tmp.*) continue ;; esac
    [ -f "$f" ] && [ -r "$f" ] || continue
    c=
    IFS= read -r -d '' c < "$f"
    [[ $c == *"$1"* ]] && say U "$2" "$(printf %s "$f" | base64 -w0)"
  done
  return 0
}

# 백업 목록: bks TFTP
bks() {
  local f re='^(grub\.cfg-)?[0-9A-F]{8}\.bak-[0-9]{14}$'
  for f in "$1"/grub.cfg-*.bak-* "$1"/pxelinux.cfg/*.bak-*; do
    [[ ${f##*/} =~ $re ]] && [ -f "$f" ] && [ ! -L "$f" ] && say L "$f"
  done
  return 0
}

# 미리보기 때와 같은지: chk 파일 해시(- 는 없음)
chk() {
  if [ "$2" = - ]; then
    if [ -e "$1" ] || [ -L "$1" ]; then fail "$1" '없던 파일이 생겼습니다. 다시 스캔하세요'; fi
    return 0
  fi
  if [ ! -f "$1" ] || [ -L "$1" ] || [ "$(sum "$1")" != "$2" ]; then
    fail "$1" '미리보기 뒤에 내용이 바뀌었습니다. 다시 스캔하세요'
  fi
}

# 어떤 백업과도 겹치지 않는 시각을 T 에: stamp 파일...
stamp() {
  local n f ok
  for n in 1 2 3 4 5; do
    T=$(date +%Y%m%d%H%M%S)
    ok=1
    for f in "$@"; do
      if [ -e "$f.bak-$T" ] || [ -L "$f.bak-$T" ]; then ok=0; fi
    done
    if [ $ok = 1 ]; then say T "$T"; return 0; fi
    sleep 1
  done
  fail "$1" '백업 이름을 정하지 못했습니다'
}

# 파일 하나를 통째로 바꾼다: put 본뜰파일 그해시 대상 옛해시(- 는 없음) 새해시 [새 내용 base64]
# 같은 폴더의 임시 파일을 cp -p 로 만들어 다 쓰고 확인한 뒤 이름을 바꾼다. 반만 쓴 파일이 남지 않는다.
put() {
  local from=$1 to=$3 t m e
  say S
  [ "$(sum "$from")" = "$2" ] || fail "$from" '미리보기 뒤에 내용이 바뀌었습니다. 다시 스캔하세요'
  t=$(mktemp -- "$to.tmp.XXXXXX" 2>&1) || fail "$to" "$t"
  tmp=$t
  try "$to" cp -p --preserve=all -- "$from" "$tmp"
  if [ $# -gt 5 ]; then
    e=$( { printf %s "$6" | base64 -d > "$tmp"; } 2>&1 ) || fail "$to" "$e"
  fi
  [ "$(sum "$tmp")" = "$5" ] || fail "$to" '쓴 내용을 다시 읽으니 다릅니다'
  m=$(stat -L -c '%a %u %g' -- "$from") && [ "$(stat -c '%a %u %g' -- "$tmp")" = "$m" ] ||
    fail "$to" '소유자나 권한을 원본과 같게 하지 못했습니다'
  chk "$to" "$4"
  if [ "$4" = - ]; then
    try "$to" ln -T -- "$tmp" "$to"
    try "$to" rm -f -- "$tmp"
  else
    try "$to" mv -fT -- "$tmp" "$to"
  fi
  tmp=
  [ "$(sum "$to")" = "$5" ] || fail "$to" '바꾼 뒤 다시 읽으니 내용이 다릅니다'
}

# 백업: bk 파일 해시. 이미 있는 백업은 덮어쓰지 않는다
bk() { put "$1" "$2" "$1.bak-$T" - "$2"; }

printf '\n'
say BEGIN
`

// stepError 는 PXE 서버의 스크립트가 스스로 멈춘 까닭이다. 그 뒤 단계는 실행되지 않았다.
type stepError struct{ msg string }

func (e *stepError) Error() string { return e.msg }

// lostError 는 스크립트가 끝까지 갔는지 모른다는 뜻이다(연결 끊김, 취소).
type lostError struct {
	err     error
	started bool // 스크립트가 시작된 것을 봤다
}

func (e *lostError) Error() string { return e.err.Error() }
func (e *lostError) Unwrap() error { return e.err }

// call 은 body 를 한 번의 접속으로 실행하고 결과 줄(낱말로 나눔)을 돌려준다.
func (c *Client) call(ctx context.Context, body string) ([][]string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, err
	}
	nonce := "kspart-" + hex.EncodeToString(b[:])
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	out, err := c.run.Run(ctx, "N="+nonce+"\nMAX="+strconv.Itoa(maxFile)+"\n"+prelude+body+"say END\nexit 0\n}\n")
	var recs [][]string
	started := false
	for _, l := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(l, nonce+" ") {
			continue
		}
		f := strings.Fields(l)[1:]
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "BEGIN":
			started = true
		case "END":
			return recs, nil
		case "E":
			msg := "알 수 없는 오류"
			if len(f) > 1 {
				if d, err := base64.StdEncoding.DecodeString(f[1]); err == nil {
					msg = printable(string(d))
				}
			}
			return recs, &stepError{msg}
		default:
			recs = append(recs, f)
		}
	}
	if err == nil {
		err = errors.New("PXE 서버의 작업이 끝까지 실행되지 않았습니다")
	}
	return recs, &lostError{err, started}
}

// q 는 셸 작은따옴표로 묶는다. 값은 이미 허용 글자만 있지만 한 번 더 막는다.
func q(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func hash(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// remoteFile 은 PXE 서버에서 읽은 파일이다.
type remoteFile struct {
	state   string // rd 의 글자
	symlink bool
	links   int
	data    []byte
}

func (f remoteFile) absent() bool { return f.state == "A" }

// problem 은 읽지 못한 까닭이다. 읽었으면 "" 이다.
func (f remoteFile) problem() string {
	switch f.state {
	case "R":
		return ""
	case "A":
		return "파일이 없습니다"
	case "X":
		return "일반 파일이 아닙니다"
	case "B":
		return "파일이 너무 큽니다"
	}
	return "파일을 읽지 못했습니다"
}

// writeProblem 은 이 파일을 바꾸면 다른 파일까지 바뀌거나 연결이 끊기는 까닭이다.
func (f remoteFile) writeProblem() string {
	if p := f.problem(); p != "" {
		return p
	}
	if f.symlink {
		return "심볼릭 링크라서 바꾸지 않습니다"
	}
	if f.links != 1 {
		return "하드링크가 여러 개라서 바꾸지 않습니다"
	}
	return ""
}

var bakRe = regexp.MustCompile(`\.bak-[0-9]{14}$`)

// safePath 는 PXE 서버의 셸에 줄 수 있는 경로인지 본다: kickstart 와 그 백업, TFTP 폴더 안의 파일.
func (c *Client) safePath(p string) bool {
	return SafeKSPath(bakRe.ReplaceAllString(p, "")) || (tftpRe.MatchString(p) && path.Clean(p) == p && strings.HasPrefix(p, c.tftp+"/"))
}

// read 는 여러 파일을 한 번의 접속으로 읽는다.
func (c *Client) read(ctx context.Context, paths []string) (map[string]remoteFile, error) {
	res := map[string]remoteFile{}
	var uniq []string
	var body strings.Builder
	seen := map[string]bool{}
	for _, p := range paths {
		if seen[p] {
			continue
		}
		seen[p] = true
		if !c.safePath(p) {
			return nil, fmt.Errorf("쓸 수 없는 경로입니다: %q", p)
		}
		fmt.Fprintf(&body, "rd %d %s\n", len(uniq), q(RealPath(p)))
		uniq = append(uniq, p)
	}
	if len(uniq) == 0 {
		return res, nil
	}
	recs, err := c.call(ctx, body.String())
	if err != nil {
		return nil, err
	}
	for _, r := range recs {
		if r[0] != "F" || len(r) < 3 {
			continue
		}
		i, err := strconv.Atoi(r[1])
		if err != nil || i < 0 || i >= len(uniq) {
			return nil, fmt.Errorf("PXE 서버의 답을 읽지 못했습니다: %q", r[1])
		}
		f := remoteFile{state: r[2]}
		if f.state == "R" {
			if len(r) < 5 {
				return nil, errors.New("PXE 서버의 답을 읽지 못했습니다")
			}
			f.symlink = r[3] == "1"
			f.links, _ = strconv.Atoi(r[4])
			if len(r) > 5 { // 빈 파일이면 내용이 없다
				if f.data, err = base64.StdEncoding.DecodeString(r[5]); err != nil {
					return nil, fmt.Errorf("%s: 내용을 읽지 못했습니다: %v", uniq[i], err)
				}
			}
		}
		res[uniq[i]] = f
	}
	if len(res) != len(uniq) {
		return nil, errors.New("PXE 서버의 답이 모자랍니다")
	}
	return res, nil
}
