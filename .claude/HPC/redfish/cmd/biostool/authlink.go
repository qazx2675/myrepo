package main

// authlink.go — 점검 끝의 계정 단계를 auth_info 로 넘깁니다. biostool 은 계정을 만들거나 바꾸지 않습니다.
//
//	점검 결과에서 로그인되지 않은 서버를 모아 보여 주고 만들지 묻는다 (묻는 조건은 예전과 같음)
//	→ 예: 결과 폴더에 넘길 목록(account_handoff.tsv)을 쓰고 auth_info 를 실행한다 (화면은 잠시 auth_info 가 씀)
//	→ auth_info 가 바뀐 서버 목록을 돌려주면 그 서버만 다시 점검해 결과에 합친다 (부른 쪽이 함)
//
// 넘기는 것은 대상, 실패한 이유, 설정 파일 경로뿐이고 비밀번호는 목록에도 명령줄에도 적지 않습니다.
// auth_info 는 bios.conf 의 auth_info_dir, 적혀 있지 않으면 /opt/auth_info 에서 찾습니다. 없으면 biostool 로 대신하지 않습니다.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"biostool/internal/via"
)

const (
	authInfoDefault = "/opt/auth_info"
	// linkVersion 은 두 툴이 주고받는 방식의 번호입니다 (auth_info 폴더의 LINK_VERSION 파일과 같아야 함).
	linkVersion     = "1"
	linkVersionFile = "LINK_VERSION"
	// envLink 는 연결을 거쳐 온 실행이라는 표시입니다. 이 표시가 있는데 다시 연결하려 하면 멈춥니다 (서로 계속 부르지 않게).
	envLink = "BIOS_AUTH_LINK"

	handoffFile   = "account_handoff.tsv"
	handoffHeader = "# auth_info handoff " + linkVersion

	// 넘기는 이유
	linkFallback = "FALLBACK"  // user1 거부, rf.conf 관리자로 로그인됨
	linkAuthFail = "AUTH_FAIL" // 둘 다 거부
	linkPrimary  = "PRIMARY"   // user1 로그인됨 (-user2: user2 를 확인할 서버)
)

// linkSet 은 점검 결과에서 고른 계정 단계 대상입니다 (서버마다 한 번).
type linkSet struct {
	Fallback, AuthFail, Primary []*hostCheck
	Down, Stopped               []*hostCheck // 접속하지 못함 / 로그인 거부가 이어져 접속하지 않음 (만들지 않고 알리기만)
}

func collectLink(run *checkRun, withUser2 bool) linkSet {
	var s linkSet
	if run == nil || run.FromDump != "" {
		return s
	}
	seen := map[string]bool{}
	for _, h := range run.Hosts {
		if h == nil || h.Target.XML {
			continue
		}
		if k := serverKey(h.Target); seen[k] {
			continue
		} else {
			seen[k] = true
		}
		switch {
		case h.Status == "" && h.CredSource == credFallback:
			s.Fallback = append(s.Fallback, h)
		case h.Status == "" && h.CredSource == credPrimary:
			if withUser2 {
				s.Primary = append(s.Primary, h)
			}
		case h.Status == StatusAuthFail:
			s.AuthFail = append(s.AuthFail, h)
		case h.Status == StatusSkippedAuthStop:
			s.Stopped = append(s.Stopped, h)
		case h.Status == StatusUnreachable || h.Status == StatusTimeout:
			s.Down = append(s.Down, h)
		}
	}
	return s
}

func (s linkSet) targets() []*hostCheck {
	return append(append(append([]*hostCheck(nil), s.Fallback...), s.AuthFail...), s.Primary...)
}

// linkNames 는 서버 이름을 최대 max 개까지 이어 적습니다.
func linkNames(hs []*hostCheck, max int) string {
	var n []string
	for i, h := range hs {
		if i == max {
			n = append(n, fmt.Sprintf("... 외 %d대", len(hs)-i))
			break
		}
		n = append(n, sanitizeDetail(h.Target.Hostname))
	}
	return strings.Join(n, "  ")
}

// text 는 질문 위에 보여 줄 글입니다. dir 은 auth_info 폴더입니다 ("" 이면 줄을 뺌).
func (s linkSet) text(dir string) []string {
	var out []string
	if n := len(s.Fallback) + len(s.AuthFail); n > 0 {
		out = append(out, fmt.Sprintf("user1 으로 로그인되지 않은 서버 %d대", n), "")
		if len(s.Fallback) > 0 {
			out = append(out, fmt.Sprintf("  만들 수 있음       %d대   rf.conf 관리자로 로그인됨: %s", len(s.Fallback), linkNames(s.Fallback, 10)))
		}
		if len(s.AuthFail) > 0 {
			out = append(out, fmt.Sprintf("  관리자 입력 필요   %d대   rf.conf 관리자도 없거나 거부됨: %s", len(s.AuthFail), linkNames(s.AuthFail, 10)))
		}
		out = append(out, "")
	}
	if len(s.Down) > 0 {
		out = append(out, fmt.Sprintf("접속하지 못한 서버 %d대: %s — 만들지 않습니다", len(s.Down), linkNames(s.Down, 10)))
	}
	if len(s.Stopped) > 0 {
		out = append(out, fmt.Sprintf("로그인 거부가 이어져 접속하지 않은 서버 %d대 — 만들지 않습니다. 비밀번호부터 확인하십시오 (bash encrypt.sh)", len(s.Stopped)))
	}
	if len(s.Primary) > 0 {
		out = append(out, fmt.Sprintf("user2 를 확인할 서버 %d대 (-user2)", len(s.Primary)))
	}
	if dir != "" {
		out = append(out, "", "계정은 auth_info 가 만듭니다: "+dir)
	}
	return out
}

// question 은 만들지 묻는 문장과 빈 입력의 답입니다. 물을 것이 없으면(user2 확인만) "".
func (s linkSet) question() (q string, defaultYes bool) {
	switch {
	case len(s.Fallback) > 0:
		return fmt.Sprintf("계정을 만들까요? [user1 %d대] 재부팅·BIOS 변경은 없습니다.", len(s.Fallback)), true
	case len(s.AuthFail) > 0:
		return fmt.Sprintf("관리자 계정을 직접 입력해 만들까요? [%d대] 재부팅·BIOS 변경은 없습니다.", len(s.AuthFail)), false
	}
	return "", true
}

const linkLater = "계정을 만들지 않습니다. 나중에 만들려면: bash bios.sh account (auth_info 가 실행됩니다)"

// ---- auth_info 찾기 ----

// authDirProblem 은 dir 을 auth_info 폴더로 쓸 수 없는 이유입니다 (쓸 수 있으면 ""). toolDir 은 bios.sh 폴더입니다.
func authDirProblem(dir, toolDir string) string {
	if st, err := os.Stat(filepath.Join(dir, "auth_info.sh")); err != nil || !st.Mode().IsRegular() {
		if _, derr := os.Stat(dir); derr != nil {
			return "없음"
		}
		return "auth_info 설치 폴더가 아님"
	}
	if sameFile(dir, toolDir) {
		return "bios.sh 폴더와 같은 폴더"
	}
	b, err := os.ReadFile(filepath.Join(dir, linkVersionFile))
	if err != nil {
		return "이 bios.sh 와 연결할 수 없는 예전 판 (auth_info 를 새 판으로 설치하십시오)"
	}
	if v := strings.TrimSpace(string(b)); v != linkVersion {
		return "이 bios.sh 와 버전이 맞지 않음 (두 툴을 같은 날 받은 판으로 바꾸십시오)"
	}
	return ""
}

// authDirOf 는 설정에 적힌 auth_info 폴더와, 쓸 수 없으면 그 이유입니다.
func authDirOf(conf *Config, tool string) (dir, problem string) {
	dir = orDefault(conf.AuthInfoDir, authInfoDefault)
	return dir, authDirProblem(dir, tool)
}

var errNoAuthInfo = errors.New("auth_info 를 찾지 못했습니다")

// askAuthDir 는 auth_info 를 찾지 못했을 때의 메뉴입니다. 위치를 받으면 bios.conf 에 저장합니다. 취소했으면 "".
func askAuthDir(ask *rfAsk, conf *Config, confPath, dir, problem string) (string, error) {
	w := ask.out
	from := "bios.conf 의 auth_info_dir"
	if conf.AuthInfoDir == "" {
		from = "기본 위치 (bios.conf 의 auth_info_dir 은 적혀 있지 않음)"
	}
	fmt.Fprintf(w, "auth_info 를 찾지 못했습니다. 어떻게 할까요?\n\n  찾은 곳   %s — %s\n            %s\n\n  1) 설치한 폴더 위치 입력\n  2) 설치 방법 보기\n  3) 취소\n\n"+
		"BIOS 점검·비교·수정은 auth_info 없이도 됩니다.\n", dir, problem, from)
	switch ask.pick(3) {
	case 1:
		for i := 0; i < 3; i++ {
			d, ok := ask.line("auth_info 폴더 (전체 경로): ")
			if !ok || d == "" {
				break
			}
			if !filepath.IsAbs(d) {
				fmt.Fprintln(w, "/ 로 시작하는 전체 경로를 입력하십시오.")
				continue
			}
			d = filepath.Clean(d)
			if p := authDirProblem(d, toolDir(confPath)); p != "" {
				fmt.Fprintf(w, "쓸 수 없습니다: %s\n", p)
				continue
			}
			if err := saveConfKey(confPath, "auth_info_dir", d); err != nil {
				return "", fmt.Errorf("위치를 %s 에 저장하지 못했습니다: %w", confPath, err)
			}
			conf.AuthInfoDir = d
			fmt.Fprintln(w, "확인했습니다. 다음부터 이 폴더를 씁니다")
			return d, nil
		}
	case 2:
		fmt.Fprint(w, "\n"+authInstallHelp+"\n아무것도 실행하지 않았습니다.\n")
		return "", nil
	}
	fmt.Fprintln(w, "취소했습니다. 아무것도 실행하지 않았습니다.")
	return "", nil
}

const authInstallHelp = `  1. auth_info 폴더를 이 서버에 복사합니다
  2. 그 폴더 안에서 root 로 bash install.sh
`

// cmdAuthDir 는 래퍼(lib.sh run_auth_info)가 부르는 `auth-dir` 명령입니다: auth_info 폴더를 표준출력에 한 줄로 씁니다.
// 찾지 못했으면 터미널에서는 메뉴, 아니면 이유를 표준에러에 쓰고 오류로 끝납니다.
func cmdAuthDir(args []string) error {
	fs := flag.NewFlagSet("auth-dir", flag.ContinueOnError)
	confPath := fs.String("conf", "bios.conf", "설정 파일")
	noAsk := fs.Bool("no-ask", false, "묻지 않음 (cron)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := noExtraArgs(fs); err != nil {
		return err
	}
	conf, err := loadConf(*confPath)
	if err != nil {
		return err
	}
	dir, problem := authDirOf(conf, toolDir(*confPath))
	if problem != "" {
		var ask *rfAsk
		if !*noAsk {
			ask = newRFAsk()
		}
		if ask == nil {
			return fmt.Errorf("%w: %s (%s). auth_info 를 설치하거나 bios.conf 에 auth_info_dir=<폴더> 를 적으십시오", errNoAuthInfo, dir, problem)
		}
		if dir, err = askAuthDir(ask, conf, *confPath, dir, problem); err != nil {
			return err
		}
		if dir == "" {
			return errSilent
		}
	}
	fmt.Println(dir)
	return nil
}

// errSilent 는 이미 화면에 알린 뒤 0 이 아닌 종료코드로만 끝낼 때 씁니다.
var errSilent = errors.New("")

// ---- 넘기기 ----

// handoffRow 는 넘기는 서버 한 대입니다.
type handoffRow struct {
	Target                 Target
	Why                    string
	Vendor, Model          string
	AuthVendor, Status, Ex string // Ex: 점검 때의 오류 설명
}

func writeHandoff(path string, s linkSet) error {
	var b strings.Builder
	b.WriteString(handoffHeader + "\n# input\tip\tport\thostname\ttag\twhy\tvendor\tmodel\tauth_vendor\tdetail\n")
	add := func(why string, hs []*hostCheck) {
		for _, h := range hs {
			t, v, m := h.Target, "", ""
			if h.Info != nil {
				v, m = h.Info.Vendor, h.Info.Model
			}
			cells := []string{t.Input, t.IP, t.Port, t.Hostname, t.Tag, why, v, m, h.authVendor, h.Detail}
			for i := range cells {
				cells[i] = acctDash(sanitizeDetail(cells[i]))
			}
			b.WriteString(strings.Join(cells, "\t") + "\n")
		}
	}
	add(linkFallback, s.Fallback)
	add(linkAuthFail, s.AuthFail)
	add(linkPrimary, s.Primary)
	return replaceFile(path, []byte(b.String()), 0o600)
}

func readHandoff(path string) ([]handoffRow, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(b), "\n")
	if strings.TrimSpace(lines[0]) != handoffHeader {
		return nil, fmt.Errorf("%s: 이 auth_info 와 버전이 맞지 않는 목록입니다 (bios.sh 와 auth_info 를 같은 날 받은 판으로 바꾸십시오)", path)
	}
	var out []handoffRow
	for i, l := range lines[1:] {
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		c := strings.Split(l, "\t")
		if len(c) != 10 {
			return nil, fmt.Errorf("%s:%d: 칸 수가 맞지 않습니다", path, i+2)
		}
		for j := range c {
			c[j] = acctUnDash(c[j])
		}
		if !fixInputOK(c[0]) || (c[5] != linkFallback && c[5] != linkAuthFail && c[5] != linkPrimary) {
			return nil, fmt.Errorf("%s:%d: 읽을 수 없는 줄입니다", path, i+2)
		}
		out = append(out, handoffRow{Target: Target{Input: c[0], IP: c[1], Port: c[2], Hostname: c[3], Tag: c[4]},
			Why: c[5], Vendor: c[6], Model: c[7], AuthVendor: c[8], Ex: c[9]})
	}
	return out, nil
}

// linkResult 는 auth_info 가 돌려준 것입니다.
type linkResult struct {
	Changed []Target // 계정을 만들거나 바꾼 서버
	File    string   // 계정 결과 파일 (account_result.tsv, 없으면 "")
}

const linkResultPrefix = "# result="

func writeLinkResult(path, file string, changed []Target) error {
	out := handoffHeader + "\n"
	if file != "" {
		if a, err := filepath.Abs(file); err == nil {
			file = a
		}
		out += linkResultPrefix + file + "\n"
	}
	for _, t := range changed {
		out += acctClean(t.Input) + "\n"
	}
	return replaceFile(path, []byte(out), 0o600)
}

func readLinkResult(path string, rows []*hostCheck) (r linkResult) {
	b, err := os.ReadFile(path)
	if err != nil {
		return r
	}
	want := map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		switch {
		case strings.HasPrefix(l, linkResultPrefix):
			r.File = strings.TrimPrefix(l, linkResultPrefix)
		case l != "" && !strings.HasPrefix(l, "#"):
			want[l] = true
		}
	}
	for _, h := range rows {
		if want[h.Target.Input] {
			r.Changed = append(r.Changed, h.Target)
		}
	}
	return r
}

// linkOpts 는 계정 단계의 옵션입니다.
type linkOpts struct {
	Conf, RFConf, Hosts    string // -conf, 이번 실행에서 정한 rf.conf, -hosts
	User2, Role            bool
	DryRun, StdinOK, NoAsk bool
}

// linkRun 은 auth_info 를 실행합니다 (시험에서 바꿔 끼움). in 은 자식의 표준입력입니다.
var linkRun = func(dir string, args []string, in *os.File) error {
	cmd := exec.Command("bash", append([]string{filepath.Join(dir, "auth_info.sh")}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), envLink+"=1")
	// Ctrl+C 는 자식이 받아 끝낸다. 부모는 살아남아 결과를 합치고 화면을 되돌린다.
	ig := make(chan os.Signal, 1)
	signal.Notify(ig, os.Interrupt, syscall.SIGQUIT)
	defer signal.Stop(ig)
	return cmd.Run()
}

// handOff 는 목록을 쓰고 auth_info 를 실행한 뒤 바뀐 서버를 돌려줍니다.
func handOff(dir string, run *checkRun, s linkSet, o linkOpts, in *os.File) (linkResult, error) {
	if os.Getenv(envLink) != "" {
		return linkResult{}, errors.New("auth_info 에서 온 실행이라 다시 연결하지 않습니다 (두 툴이 서로를 계속 부르지 않게 멈춤)")
	}
	if via.Name() != "" && !hasJump(dir) {
		return linkResult{}, errors.New("이 auth_info 는 경유 접속(-J)을 모르는 예전 판입니다: " + dir + " (새 판으로 설치하십시오)")
	}
	base, err := filepath.Abs(run.Dir)
	if err != nil {
		return linkResult{}, err
	}
	list, res := filepath.Join(base, handoffFile), filepath.Join(base, "account_changed.txt")
	if err := writeHandoff(list, s); err != nil {
		return linkResult{}, fmt.Errorf("넘길 목록: %w", err)
	}
	_ = os.Remove(res)
	args := []string{"handoff", "-list", list, "-changed", res, "-conf", absPath(o.Conf)}
	if o.RFConf != "" {
		args = append(args, "-rf-conf", absPath(o.RFConf))
	}
	if o.Hosts != "" {
		args = append(args, "-hosts", absPath(o.Hosts))
	}
	for _, f := range []struct {
		on   bool
		name string
	}{{o.User2, "-user2"}, {o.Role, "-role"}, {o.DryRun, "-dry-run"}, {o.StdinOK, "-stdin-ok"}} {
		if f.on {
			args = append(args, f.name)
		}
	}
	err = linkRun(dir, args, in)
	r := readLinkResult(res, s.targets())
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			err = fmt.Errorf("auth_info 가 오류로 끝났습니다 (종료코드 %d)", ee.ExitCode())
		}
	}
	return r, err
}

// hasJump 는 dir 의 툴이 -J(환경변수 BIOS_JUMP)를 이어받는 판인지입니다. 모르는 판은 말없이 직접 접속하므로 넘기지 않습니다.
func hasJump(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "lib.sh"))
	return err == nil && strings.Contains(string(b), "take_jump()")
}

func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// offerAccountLink 는 터미널(-plain, 옛 check)에서 점검 끝에 부르는 계정 단계입니다. 바뀐 서버는 다시 점검해 결과에 합칩니다.
func offerAccountLink(rc *runContext, run *checkRun, o linkOpts, in *os.File, w io.Writer, color bool) error {
	if os.Getenv(envLink) != "" {
		return nil
	}
	s := collectLink(run, o.User2 && rc.Conf.User2 != "")
	if len(s.targets()) == 0 {
		return nil
	}
	dir, problem := authDirOf(rc.Conf, toolDir(o.Conf))
	shown := dir
	if problem != "" {
		shown = ""
	}
	fmt.Fprintln(w)
	for _, l := range s.text(shown) {
		fmt.Fprintln(w, l)
	}
	pr := newTermPrompter(in, w, o.StdinOK).(*termPrompter)
	q, defYes := s.question()
	switch {
	case o.NoAsk:
		fmt.Fprintln(w, linkLater)
		return nil
	case o.DryRun:
	case !pr.interactive():
		fmt.Fprintln(w, "터미널이 아니어서 묻지 않습니다. "+linkLater)
		return nil
	case q != "":
		pr.flushInput()
		if ok, _ := pr.Confirm(q, defYes); !ok {
			fmt.Fprintln(w, linkLater)
			return nil
		}
	}
	if problem != "" {
		ask := newRFAsk()
		if ask == nil || o.DryRun {
			fmt.Fprintf(w, "auth_info 를 찾지 못해 계정을 만들지 않습니다: %s (%s)\n%s", dir, problem, authInstallHelp)
			return nil
		}
		var err error
		if dir, err = askAuthDir(ask, rc.Conf, o.Conf, dir, problem); err != nil || dir == "" {
			return err
		}
	}
	r, err := handOff(dir, run, s, o, in)
	if r.File != "" {
		fmt.Fprintln(w, "계정 결과: "+filepath.ToSlash(r.File))
	}
	if len(r.Changed) > 0 && !o.DryRun {
		if rerr := recheckChanged(rc, run, r.Changed, w, color); rerr != nil {
			fmt.Fprintln(w, "경고: 재점검 결과 기록 중 오류: "+rerr.Error())
		}
	}
	return err
}
