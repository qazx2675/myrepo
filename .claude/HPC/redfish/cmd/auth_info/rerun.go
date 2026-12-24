package main

// rerun.go — r 키 자동 재실행 (c 키는 1회 실행): 현재 목록에서 완료되지 않은 서버만 account_create.sh 로 실행하고
// 결과를 화면의 표에 합친다. 완료 = user1 로그인 확인 + user2 계정이 있음(SKIP_EXISTS 포함).
// user1 의 SKIP_EXISTS 는 로그인이 확인되지 않은 것이라 완료로 보지 않는다.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
)

const (
	rerunScript    = "account_create.sh"
	rerunLimit     = 3 // 서버당 시도 횟수
	rerunAuthLimit = 2 // AUTH_FAIL 이 나온 서버 (계정 잠금 위험)
)

// notTried 는 그 서버에 접속을 시도하지 않은 상태입니다 (횟수에 넣지 않음).
var notTried = map[string]bool{"SKIPPED_AUTH_STOP": true, "SKIPPED_WARMUP_FAIL": true, "CANCELED": true}

// noRetry 는 다시 해도 같은 결과이거나 로그인 실패만 쌓이는 상태입니다. r 은 이런 서버를 실행하지 않습니다 (c 로 직접 1회 실행).
var noRetry = map[string]bool{"RESET_FAIL": true, "NO_ACCOUNT": true, "ACCT_DISABLED": true, "NAME_CASE_DIFF": true}

// stopRound 는 biostool 이 비밀번호 문제로 보고 나머지 서버를 멈춘 상태입니다. 다음 회차를 돌리면 멈춘 뜻이 없어집니다.
var stopRound = map[string]bool{"SKIPPED_AUTH_STOP": true, "SKIPPED_WARMUP_FAIL": true}

func blocked(rows []row) bool {
	for _, r := range rows {
		if noRetry[r.result] {
			return true
		}
	}
	return false
}

// byHost 는 행을 서버(srv, setServers)별로 묶습니다 (파일 순서). hostname 도 IP 도 없는 행은 뺍니다.
func byHost(rows []row) (order []string, by map[string][]row) {
	by = map[string][]row{}
	for _, r := range rows {
		if r.host == "-" && r.ip == "-" {
			continue
		}
		if _, ok := by[r.srv]; !ok {
			order = append(order, r.srv)
		}
		by[r.srv] = append(by[r.srv], r)
	}
	return order, by
}

// exists 는 account 가 있는지 봅니다. SKIP_EXISTS 는 user2 에서만 있는 것으로 칩니다.
func exists(rows []row, account string, user2 bool) bool {
	for _, r := range rows {
		if r.account == account && (present[r.result] || user2 && r.result == "SKIP_EXISTS") {
			return true
		}
	}
	return false
}

// doneHosts 는 완료된 서버입니다. user2 이름이 없으면(accountNames) user1 만 봅니다.
func doneHosts(rows []row) map[string]bool {
	order, by := byHost(rows)
	u1, u2 := accountNames(order, by)
	done := map[string]bool{}
	for _, h := range order {
		if u1 != "" && exists(by[h], u1, false) && (u2 == "" || exists(by[h], u2, true)) {
			done[h] = true
		}
	}
	return done
}

// resetOnly 는 없는 계정이 모두 NEED_RESET 인 서버인지 봅니다 (덮어쓰기 없이는 다시 해도 같음).
func resetOnly(rows []row, u1, u2 string) bool {
	found := false
	for i, u := range []string{u1, u2} {
		if u == "" || exists(rows, u, i == 1) {
			continue
		}
		reset := false
		for _, r := range rows {
			reset = reset || r.account == u && r.result == "NEED_RESET"
		}
		if !reset {
			return false
		}
		found = true
	}
	return found
}

// rerunTargets 는 목록의 서버 중 완료되지 않은 것입니다.
func rerunTargets(all, list []row) []string {
	done := doneHosts(all)
	order, _ := byHost(list)
	var out []string
	for _, h := range order {
		if !done[h] {
			out = append(out, h)
		}
	}
	return out
}

// mergeTable 은 nt 에 있는 서버의 행을 모두 새 행으로 바꿉니다. 열은 이름으로 맞춥니다.
func mergeTable(t, nt *table) (*table, error) {
	header := append([]string(nil), t.header...)
	for _, h := range nt.header {
		if !contains(header, h) {
			header = append(header, h)
		}
	}
	var sb strings.Builder
	sb.WriteString(strings.Join(header, "\t") + "\n")
	line := func(from []string, r row) {
		col := map[string]string{}
		for i, name := range from {
			col[name] = r.cells[i]
		}
		c := make([]string, len(header))
		for i, name := range header {
			if c[i] = col[name]; c[i] == "" {
				c[i] = "-"
			}
		}
		sb.WriteString(strings.Join(c, "\t") + "\n")
	}
	align(t.rows, nt.rows)
	_, fresh := byHost(nt.rows)
	put := map[string]bool{}
	replace := func(h string) {
		if !put[h] {
			for _, r := range fresh[h] {
				line(nt.header, r)
			}
			put[h] = true
		}
	}
	for _, r := range t.rows {
		if _, ok := fresh[r.srv]; ok {
			replace(r.srv)
		} else {
			line(t.header, r)
		}
	}
	order, _ := byHost(nt.rows)
	for _, h := range order {
		replace(h)
	}
	m, err := parse(strings.NewReader(sb.String()))
	if err != nil {
		return nil, err
	}
	m.path = t.path
	align(t.rows, m.rows) // 실행 중인 대상 목록(srv)이 이름이 바뀌어도 이어지게
	return m, nil
}

// resultRoot 는 폴더 d 의 결과 폴더입니다: d/bios.conf 의 result_dir (상대 경로는 d 기준), 없으면 d/results.
func resultRoot(d string) string {
	conf, _ := confValues(filepath.Join(d, "bios.conf"))
	r := conf["result_dir"]
	if r == "" {
		r = "results"
	}
	if filepath.IsAbs(r) {
		return r
	}
	return filepath.Join(d, r)
}

// resultFiles 는 dirs 의 결과 폴더마다 */account_result.tsv 를 찾습니다.
func resultFiles(dirs []string) map[string]time.Time {
	out := map[string]time.Time{}
	for _, d := range dirs {
		root := resultRoot(d)
		subs, _ := os.ReadDir(root)
		for _, s := range subs {
			p := filepath.Join(root, s.Name(), "account_result.tsv")
			if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
				out[p] = fi.ModTime()
			}
		}
	}
	return out
}

type rerunJob struct {
	t           *table
	dirs        []string // 결과 파일을 찾을 폴더 (스크립트 폴더, 현재 폴더)
	dir         string   // 현재 폴더 (출력 파일 위치)
	overwrite   bool
	run         func(userFile string) error
	interrupted func() bool
	out         io.Writer

	tries    map[string]int
	authFail map[string]bool // 한 번이라도 AUTH_FAIL 이면 낮은 한도를 유지
	halted   bool            // 마지막 회차에서 biostool 이 비밀번호 문제로 멈췄음 (stopRound)
}

// atLimit 은 서버 h 가 시도 한도에 닿았는지 봅니다.
func (j *rerunJob) atLimit(h string, rows []row) bool {
	for _, r := range rows {
		if strings.Contains(r.result, "AUTH_FAIL") {
			j.authFail[h] = true
		}
	}
	if j.authFail[h] {
		return j.tries[h] >= rerunAuthLimit
	}
	return j.tries[h] >= rerunLimit
}

// suspect 는 합친 결과 표 전체에서 1순위 계정이 되는 서버가 없고 rerunSuspect 대 이상이 NEED_RESET 인지 봅니다
// (설정한 비밀번호 오타 의심). r 은 일부 서버만 넘겨 biostool 이 이 판정을 못 하므로 여기서 먼저 막습니다.
func suspect(rows []row) bool {
	order, by := byHost(rows)
	u1, _ := accountNames(order, by)
	n := 0
	for _, h := range order {
		if exists(by[h], u1, false) {
			return false
		}
		for _, r := range by[h] {
			if r.account == u1 && r.result == "NEED_RESET" {
				n++
				break
			}
		}
	}
	return u1 != "" && n >= rerunSuspect
}

// rerunSuspect 는 bios.conf auth_fail_stop 기본값과 같습니다.
const rerunSuspect = 3

// next 는 다음 회차 대상입니다 (완료·한도 도달·noRetry 는 뺌). NEED_RESET 만 남은 서버는 덮어쓰기가 없거나,
// 덮어쓰기로 이미 실행했는데도 그대로면(비밀번호 오타 의심으로 biostool 이 거부) 뺍니다.
func (j *rerunJob) next(targets []string) []string {
	done := doneHosts(j.t.rows)
	order, by := byHost(j.t.rows)
	u1, u2 := accountNames(order, by)
	var out []string
	for _, h := range targets {
		if done[h] || j.atLimit(h, by[h]) || blocked(by[h]) || (!j.overwrite || j.tries[h] > 0) && resetOnly(by[h], u1, u2) {
			continue
		}
		out = append(out, h)
	}
	return out
}

// targetLines 는 대상 서버마다 재실행 목록의 한 줄(targetLine)을 만듭니다.
func targetLines(rows []row, targets []string) []string {
	_, by := byHost(rows)
	var out []string
	for _, h := range targets {
		if len(by[h]) > 0 {
			out = append(out, targetLine(by[h]))
		}
	}
	return out
}

// threeNames 는 "hostname<TAB>서비스IP<TAB>관리IP" 입니다.
func threeNames(rows []row) string {
	host := serverName(rows)
	return host + "\t" + serviceIP(host) + "\t" + mgmtIP(rows, host)
}

// writeTargets 는 dir/auth_info_out/rerun_targets.txt 에 대상 줄을 0600 으로 쓰고 절대 경로를 돌려줍니다.
func writeTargets(dir string, targets []string) (string, error) {
	out := filepath.Join(dir, "auth_info_out")
	if err := os.MkdirAll(out, 0o700); err != nil {
		return "", err
	}
	file, err := filepath.Abs(filepath.Join(out, "rerun_targets.txt"))
	if err != nil {
		return "", err
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return file, os.WriteFile(file, []byte(strings.Join(targets, "\n")+"\n"), 0o600)
}

// round 는 한 회차를 실행해 결과를 합치고, 실제로 시도한 대상 수를 돌려줍니다.
func (j *rerunJob) round(targets []string) (int, error) {
	file, err := writeTargets(j.dir, targetLines(j.t.rows, targets))
	if err != nil {
		return 0, err
	}
	before := resultFiles(j.dirs)
	runErr := j.run(file)
	best, when := "", time.Time{}
	for p, m := range resultFiles(j.dirs) {
		if _, old := before[p]; !old && (best == "" || m.After(when)) {
			best, when = p, m
		}
	}
	if best == "" {
		if runErr != nil {
			return 0, fmt.Errorf("새 결과 파일이 없습니다 (스크립트 실패: %v)", runErr)
		}
		return 0, errors.New("새 결과 파일이 없습니다")
	}
	nt, err := load(best)
	if err != nil {
		return 0, err
	}
	m, err := mergeTable(j.t, nt)
	if err != nil {
		return 0, err
	}
	j.t = m
	_, fresh := byHost(nt.rows)
	n := 0
	j.halted = false
	for _, h := range targets {
		for _, r := range fresh[h] {
			j.halted = j.halted || stopRound[r.result]
		}
		for _, r := range fresh[h] {
			if !notTried[r.result] {
				j.tries[h]++
				n++
				break
			}
		}
	}
	return n, nil
}

// loop 는 대상이 없어질 때까지 회차를 반복합니다.
func (j *rerunJob) loop(targets []string) {
	j.tries, j.authFail = map[string]int{}, map[string]bool{}
	for i := 1; ; i++ {
		if suspect(j.t.rows) {
			fmt.Fprintln(j.out, "\n반복 중지: 1순위 계정으로 로그인된 서버가 없고 여러 대가 NEED_RESET 입니다. 설정한 비밀번호(pass.enc)가 틀렸을 수 있습니다.\n"+
				"비밀번호를 확인한 뒤, 맞다면 c 를 눌러 서버 수를 입력하십시오.")
			return
		}
		if targets = j.next(targets); len(targets) == 0 {
			return
		}
		fmt.Fprintf(j.out, "\n=== 자동 재실행 %d회차: %d대 ===\n", i, len(targets))
		n, err := j.round(targets)
		switch {
		case j.interrupted():
			fmt.Fprintln(j.out, "\n중단 요청으로 반복을 멈춥니다")
		case err != nil:
			fmt.Fprintln(j.out, "\n반복 중지:", err)
		case j.halted:
			fmt.Fprintln(j.out, "\n반복 중지: 로그인 거부가 이어져 나머지 서버를 건너뛰었습니다 (SKIPPED_AUTH_STOP/SKIPPED_WARMUP_FAIL).\n"+
				"비밀번호를 확인하십시오 (m 키의 1~3, pass.enc·pass2.enc·rf.enc). 확인하지 않고 다시 실행하면 계정이 잠길 수 있습니다.")
		case n == 0:
			fmt.Fprintln(j.out, "\n반복 중지: 이번 회차에 시도한 대상이 없습니다")
		default:
			continue
		}
		return
	}
}

// writeNew 는 dir/<stem><ext> 를 0600 으로 새로 만듭니다 (있으면 _2, _3 …).
func writeNew(dir, stem, ext, data string) (string, error) {
	for i := 1; ; i++ {
		name := stem + ext
		if i > 1 {
			name = fmt.Sprintf("%s_%d%s", stem, i, ext)
		}
		p := filepath.Join(dir, name)
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return p, err
		}
		_, err = f.WriteString(data)
		if e := f.Close(); err == nil {
			err = e
		}
		return p, err
	}
}

// finish 는 완료 목록과 합친 표를 쓰고 요약을 출력합니다. 합친 표를 썼으면 j.t.path 를 그 파일로 바꿉니다.
func (j *rerunJob) finish(targets []string, now time.Time) {
	ts := now.Format("20060102150405")
	done := doneHosts(j.t.rows)
	order, by := byHost(j.t.rows)
	var list strings.Builder
	for _, h := range order {
		if done[h] {
			list.WriteString(threeNames(by[h]) + "\n")
		}
	}
	limit := 0
	for _, h := range targets {
		if !done[h] && j.atLimit(h, by[h]) {
			limit++
		}
	}
	// 항목 이름을 같은 폭으로 맞춘다 (한글은 2칸)
	put := func(label, v string) { fmt.Fprintf(j.out, "  %s : %s\n", tuiPadR(label, 11), v) }
	left := len(order) - len(done)
	rest := fmt.Sprintf("%d대", left)
	if targets != nil {
		rest += fmt.Sprintf(" (이번 대상 중 시도 한도 도달 %d대)", limit)
	}
	next := "모두 완료했습니다"
	if left > 0 {
		next = "화면의 7(서버 분류)이나 summary.tsv 에서 사유를 확인하십시오"
		for _, r := range j.t.rows {
			if r.result == "NEED_RESET" || r.result == "NEED_CREATE" {
				next += "\n    NEED_RESET/NEED_CREATE 가 비밀번호 의심 때문이면: 비밀번호 확인 후 c 를 눌러 서버 수를 입력하십시오"
				break
			}
		}
	}
	fmt.Fprintln(j.out, "\n\x1b[1;36m=== 결과 ===\x1b[0m")
	put("완료", fmt.Sprintf("%d대", len(done)))
	put("남음", rest)
	put("다음 할 일", next)
	save := func(label, p string, err error) {
		if err != nil {
			put(label, "저장 실패: "+err.Error())
		} else {
			put(label, p)
		}
	}
	p, err := writeNew(j.dir, "done_"+ts, ".list", list.String())
	save("완료 목록", p, err)
	p, err = saveSummary(j.dir, j.t.rows)
	save("서버별 요약", p, err)

	var sb strings.Builder
	sb.WriteString(strings.Join(j.t.header, "\t") + "\n")
	for _, r := range j.t.rows {
		sb.WriteString(strings.Join(r.cells[:len(j.t.header)], "\t") + "\n")
	}
	out := filepath.Join(j.dir, "auth_info_out")
	p, err = "", os.MkdirAll(out, 0o700)
	if err == nil {
		p, err = writeNew(out, "merged_"+ts, ".tsv", sb.String())
	}
	save("합친 결과", p, err)
	if err == nil {
		j.t.path, j.t.mtime = p, now
	}
}

// summaryStatus 는 완료가 아닌 서버의 상태 문구입니다. 사유는 없는 계정 행의 result 값입니다.
func summaryStatus(rows []row, u1, u2 string) string {
	has1, has2 := u1 != "" && exists(rows, u1, false), u2 != "" && exists(rows, u2, true)
	var reasons []string
	add := func(account string) {
		for _, r := range rows {
			if r.account == account && !contains(reasons, r.result) {
				reasons = append(reasons, r.result)
			}
		}
	}
	if u1 != "" && !has1 {
		add(u1)
	}
	if u2 != "" && !has2 {
		add(u2)
	}
	if len(reasons) == 0 { // 그 계정의 행이 없으면 계정이 안 적힌 행(접속 실패 등)
		add("-")
	}
	why := strings.Join(reasons, ", ")
	if why == "" {
		why = "-"
	}
	if !has1 && !has2 {
		for _, r := range rows {
			if classify(r.result) == catConn {
				return "접속불가: " + r.result
			}
		}
	}
	switch {
	case has1:
		return "user1만 있음: " + why
	case has2:
		return "user2만 있음: " + why
	}
	gone := "확인 안됨: " // 접속·인증 오류 등: 있는지 없는지 모름
	if why == "NEED_CREATE" {
		gone = "없음: "
	}
	if u2 == "" {
		return "user1 " + gone + why
	}
	return "둘 다 " + gone + why
}

// saveSummary 는 dir/auth_info_out/summary.tsv 에 표 전체를 서버당 한 줄(hostname, 서비스 IP, 관리 IP, [상태])로 씁니다.
func saveSummary(dir string, rows []row) (string, error) {
	out := filepath.Join(dir, "auth_info_out")
	p := filepath.Join(out, "summary.tsv")
	if err := os.MkdirAll(out, 0o700); err != nil {
		return p, err
	}
	done := doneHosts(rows)
	order, by := byHost(rows)
	u1, u2 := accountNames(order, by)
	var sb strings.Builder
	for _, h := range order {
		status := "완료"
		if !done[h] {
			status = summaryStatus(by[h], u1, u2)
		}
		fmt.Fprintf(&sb, "%s\t[%s]\n", threeNames(by[h]), status)
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return p, err
	}
	return p, os.WriteFile(p, []byte(sb.String()), 0o600)
}

// findScript 는 현재 폴더, 없으면 바이너리 폴더의 상위 폴더에서 스크립트 name 을 찾습니다.
func findScript(name string) (string, error) {
	dirs := []string{"."}
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(filepath.Dir(exe)))
	}
	for _, d := range dirs {
		p := filepath.Join(d, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return filepath.Abs(p)
		}
	}
	return "", errors.New(name + " 를 찾지 못했습니다 (현재 폴더, 바이너리의 상위 폴더)")
}

// readLine 은 뒤의 입력을 남겨 두도록 한 바이트씩 읽습니다.
func readLine(r io.Reader) string {
	var sb strings.Builder
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n > 0 {
			if b[0] == '\n' {
				break
			}
			sb.WriteByte(b[0])
		}
		if err != nil {
			break
		}
	}
	return strings.TrimRight(sb.String(), "\r")
}

// console 은 화면을 닫고 일반 터미널에서 묻고 실행하는 동안의 입력·시그널입니다.
type console struct {
	sig           chan os.Signal
	stopped, quit bool   // Ctrl+C 등을 받음 / TERM·HUP (TUI 종료)
	reset         func() // 터미널을 시작 때 상태로 (자식이 중간에 죽어도 입력이 되게)
}

func newConsole(reset func()) *console {
	c := &console{sig: make(chan os.Signal, 8), reset: reset}
	signal.Notify(c.sig, tuiQuitSignals()...)
	return c
}

func (c *console) close() { signal.Stop(c.sig) }

func (c *console) interrupted() bool {
	for {
		select {
		case v := <-c.sig:
			c.stopped = true
			c.quit = c.quit || v != os.Interrupt
		default:
			return c.stopped
		}
	}
}

// line 은 q 를 묻고 한 줄을 받습니다. 중단 요청이 있었으면 false.
// 질문이 보이기 전에 친 글자는 버립니다 (앞 단계에서 미리 친 y 가 덮어쓰기 질문의 답이 되지 않게).
func (c *console) line(q string) (string, bool) {
	if isTTY(int(os.Stdin.Fd())) {
		flushInput(int(os.Stdin.Fd()))
	}
	fmt.Print(q)
	a := readLine(os.Stdin)
	return a, !c.interrupted()
}

func (c *console) ask(q string) bool {
	a, ok := c.line(q + " [y/N] ")
	a = strings.ToLower(strings.TrimSpace(a))
	return ok && (a == "y" || a == "yes")
}

// sh 는 bash 스크립트를 터미널에 그대로 연결해 실행합니다.
func (c *console) sh(args ...string) error {
	cmd := exec.Command("bash", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	c.reset()
	return err
}

func (c *console) pause() {
	c.interrupted()
	if !c.quit {
		c.line("\nEnter 를 누르면 화면으로 돌아갑니다 ")
	}
}

// job 은 account_create.sh 를 extra 옵션으로 실행하는 작업입니다.
func (s *state) job(c *console, script string, overwrite bool, extra ...string) *rerunJob {
	j := &rerunJob{t: s.t, dir: s.dir, dirs: []string{filepath.Dir(script), s.dir}, overwrite: overwrite,
		interrupted: c.interrupted, out: os.Stdout, tries: map[string]int{}, authFail: map[string]bool{}}
	j.run = func(userFile string) error {
		return c.sh(append([]string{script, "-user", userFile}, append(hostsArgs(), extra...)...)...)
	}
	return j
}

// targetTable 은 실행 전에 보일 대상 표입니다 (앞 5대).
func targetTable(rows []row, targets []string) string {
	_, by := byHost(rows)
	var sb strings.Builder
	fmt.Fprintf(&sb, "대상 %d대 (hosts 파일: %s)\n", len(targets), hostsPath())
	line := func(c ...string) {
		sb.WriteString("  " + tuiPadR(c[0], 24) + "  " + tuiPadR(c[1], 15) + "  " + c[2] + "\n")
	}
	line("hostname", "서비스 IP", "관리 IP")
	for i, h := range targets {
		if i == 5 {
			fmt.Fprintf(&sb, "  … 외 %d대\n", len(targets)-i)
			break
		}
		line(strings.Split(threeNames(by[h]), "\t")...)
	}
	return sb.String()
}

// intro 는 실행 전에 제목·대상·설명을 보여 줍니다.
func intro(title string, rows []row, targets []string, lines ...string) {
	fmt.Printf("\n\x1b[1;36m=== %s ===\x1b[0m\n%s", title, targetTable(rows, targets))
	for _, l := range lines {
		fmt.Println(l)
	}
	fmt.Println("취소: n 또는 Enter (Ctrl+C 는 누른 뒤 Enter)")
}

// rerun 은 r 키: 묻고 나서 대상이 없어질 때까지 반복 실행합니다.
func (s *state) rerun(c *console, targets []string) {
	script, err := findScript(rerunScript)
	if err != nil {
		s.msg = err.Error()
		return
	}
	_, by := byHost(s.t.rows)
	var run []string
	for _, h := range targets {
		if !blocked(by[h]) {
			run = append(run, h)
		}
	}
	if len(run) == 0 {
		s.msg = "자동 재실행할 서버가 없습니다: RESET_FAIL·NO_ACCOUNT·ACCT_DISABLED·NAME_CASE_DIFF 는 원인을 고친 뒤 c 로 실행하십시오"
		return
	}
	if n := len(targets) - len(run); n > 0 {
		fmt.Printf("\n%d대는 뺐습니다 (RESET_FAIL·NO_ACCOUNT·ACCT_DISABLED·NAME_CASE_DIFF: 원인을 고친 뒤 c 로 실행)\n", n)
	}
	targets = run
	intro("자동 재실행 (account_create.sh 반복)", s.t.rows, targets,
		fmt.Sprintf("완료되지 않은 서버만 실행합니다. 서버당 %d회(AUTH_FAIL 은 %d회)까지,", rerunLimit, rerunAuthLimit),
		"더 할 것이 없으면 멈춥니다.",
		"끝나면 결과를 화면에 합치고 파일로 저장합니다.")
	fmt.Println("\n[1/3] y = 시작. 계정이 없는 BMC 에는 계정을 만듭니다.")
	if !c.ask(fmt.Sprintf("%d대를 자동 재실행할까요?", len(targets))) {
		s.msg = "자동 재실행을 취소했습니다"
		return
	}
	fmt.Println("[2/3] y = 있는 계정도 실제 로그인까지 확인합니다 (더 오래 걸립니다).")
	verify := c.ask("로그인까지 확인할까요 (-verify)?")
	fmt.Println("[3/3] y = 있는 계정의 비밀번호를 설정값으로 바꿉니다.\n      n = 바꿔야만 하는 서버(NEED_RESET)는 건너뜁니다.")
	overwrite := c.ask("있는 계정의 비밀번호를 설정값으로 덮어쓸까요 (되돌릴 수 없음)?")
	if c.stopped {
		s.msg = "자동 재실행을 취소했습니다"
		return
	}
	extra := []string{"-y"}
	if overwrite {
		extra = append(extra, "-overwrite")
	}
	if verify {
		extra = append(extra, "-verify")
	}
	j := s.job(c, script, overwrite, extra...)
	if len(j.next(targets)) == 0 {
		fmt.Println("\n실행할 대상이 없습니다 (NEED_RESET 만 남은 서버는 덮어쓰기를 해야 합니다)")
	} else {
		j.loop(targets)
		j.finish(targets, time.Now())
		s.t = j.t
	}
	c.pause()
}

// createOnce 는 c 키: account_create.sh 를 손으로 실행하듯 한 번 돌립니다 (스크립트의 질문은 사용자가 답함).
func (s *state) createOnce(c *console, targets []string) {
	script, err := findScript(rerunScript)
	if err != nil {
		s.msg = err.Error()
		return
	}
	intro("계정 생성 1회 (account_create.sh)", s.t.rows, targets,
		"손으로 실행할 때처럼 한 번 돌립니다.", "생성·덮어쓰기 질문은 스크립트가 직접 묻습니다.")
	fmt.Println("\n[1/2] y = 스크립트를 실행합니다.")
	if !c.ask(fmt.Sprintf("%d대에 계정 생성을 실행할까요?", len(targets))) {
		s.msg = "계정 생성을 취소했습니다"
		return
	}
	var extra []string
	fmt.Println("[2/2] y = 있는 계정도 실제 로그인까지 확인합니다.")
	if c.ask("로그인까지 확인할까요 (-verify)?") {
		extra = []string{"-verify"}
	}
	if c.stopped {
		s.msg = "계정 생성을 취소했습니다"
		return
	}
	j := s.job(c, script, true, extra...)
	if _, err := j.round(targets); c.interrupted() {
		fmt.Println("\n중단 요청을 받았습니다")
	} else if err != nil {
		fmt.Println("\n결과를 합치지 않았습니다:", err)
	}
	j.finish(nil, time.Now())
	s.t = j.t
	c.pause()
}
