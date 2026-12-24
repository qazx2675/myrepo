// auth_info 는 biostool 의 account_result.tsv 를 상태별로 나눠 보는 TUI 입니다 (사양: docs/auth_info_plan.md).
// 결과 파일은 읽기만 하며, 서버에 접속하지 않습니다.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"biostool/internal/dirlock"
)

// row 는 결과 파일의 한 줄입니다 (cells 는 헤더 순서의 전체 열).
type row struct {
	cells                                            []string
	host, ip, vendor, model, account, result, detail string
	tag                                              string // user.txt 둘째 칸 (태그 열이 없는 예전 파일이면 "-")
	svc                                              string // 서비스 IP (서버 1대를 합친 줄만, hosts 파일에서)
	srv, key                                         string // 이 행이 속한 서버의 구분 이름과 key (setServers 가 채움)
	sub                                              []row  // 서버 1대를 합친 줄일 때 그 서버의 원래 행들
	low                                              string // 검색용: cells 를 소문자로 이은 것 (parse 가 채움)
}

type table struct {
	path   string    // 읽은 원본
	mtime  time.Time // 원본의 수정 시각
	header []string
	rows   []row
}

// category 는 분류 하나입니다. 목록에 없는 상태는 "작업 실패" 로 보아 숨기지 않습니다.
type category struct {
	name, color string
	states      []string
}

const (
	catConn = iota
	catAuth
	catFail
	catSkip
	catOK
)

var cats = []category{
	{"접속불가", "31", []string{"TIMEOUT", "UNREACHABLE", "NO_HOSTS_ENTRY"}},
	{"로그인 거부", "31", []string{"AUTH_FAIL"}},
	{"작업 실패", "31", []string{"NO_ADMIN", "NO_ACCOUNT", "REJECTED", "NO_FREE_SLOT", "VERIFY_FAIL_ROLLED_BACK", "ROLLBACK_FAILED",
		"VERIFY_UNKNOWN", "ROLE_UPDATE_FAIL", "RESET_FAIL", "ACCT_DISABLED", "NAME_CASE_DIFF", "BMC_ERROR", "HTTP_ERROR", "XML_ERROR", "UNSUPPORTED"}},
	{"미실행 대상", "33", []string{"NEED_CREATE", "NEED_ROLE_UPDATE", "WOULD_CREATE", "WOULD_CHANGE", "WOULD_ROLE_UPDATE", "WOULD_RESET",
		"SKIPPED_WARMUP_FAIL", "SKIPPED_AUTH_STOP", "CANCELED"}},
	{"정상", "32", []string{"CREATED", "PRIMARY_OK", "PRESENT", "SKIP_EXISTS", "CHANGED", "ROLE_UPDATED", "PASS_RESET"}},
}

// classify 는 result 값의 분류 번호입니다.
func classify(result string) int {
	for i, c := range cats {
		for _, s := range c.states {
			if s == result {
				return i
			}
		}
	}
	for _, p := range []string{"SKIPPED_", "WOULD_", "NEED_"} {
		if strings.HasPrefix(result, p) {
			return catSkip
		}
	}
	return catFail
}

// clean 은 제어문자 등 출력할 수 없는 글자를 '?' 로 바꿉니다 (터미널 제어 시퀀스 주입 방지).
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, s)
}

// parse 는 탭 구분 결과 파일을 읽습니다. 열은 헤더 이름으로 찾습니다.
func parse(r io.Reader) (*table, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n")
	if strings.TrimSpace(lines[0]) == "" {
		return nil, errors.New("헤더 줄이 없습니다 (빈 파일)")
	}
	split := func(l string) []string {
		c := strings.Split(strings.TrimSuffix(l, "\r"), "\t")
		for i := range c {
			c[i] = clean(c[i])
		}
		return c
	}
	t := &table{header: split(lines[0])}
	col := map[string]int{}
	for i, h := range t.header {
		col[h] = i
	}
	var missing []string
	for _, n := range []string{"hostname", "ip", "result", "detail"} {
		if _, ok := col[n]; !ok {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("필요한 열이 없습니다: %s (account_result.tsv 가 맞는지 확인하십시오)", strings.Join(missing, ", "))
	}
	for _, l := range lines[1:] {
		if strings.TrimSpace(l) == "" {
			continue
		}
		c := split(l)
		for len(c) < len(t.header) {
			c = append(c, "-")
		}
		get := func(n string) string {
			if i, ok := col[n]; ok && c[i] != "" {
				return c[i]
			}
			return "-"
		}
		t.rows = append(t.rows, row{cells: c, host: get("hostname"), ip: get("ip"), vendor: get("vendor"), model: get("model"),
			account: get("account"), result: get("result"), detail: get("detail"), tag: get("tag"), low: strings.ToLower(strings.Join(c, "\t") + "\t" + koName(get("result")))})
	}
	setServers(t.rows)
	return t, nil
}

func load(path string) (*table, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("파일이 없습니다: %s", path)
	}
	if err != nil {
		return nil, fmt.Errorf("파일을 열 수 없습니다: %v", err)
	}
	defer f.Close()
	t, err := parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	t.path = path
	dirlock.Hold(filepath.Dir(path)) // 보고 있는 결과를 다른 실행의 로그 정리가 지우지 않게
	if fi, err := f.Stat(); err == nil {
		t.mtime = fi.ModTime()
	}
	return t, nil
}

// latest 는 dirs 순서로 보아 처음으로 결과 파일(resultFiles)이 있는 폴더에서 가장 최근에 수정한 파일을 돌려줍니다.
func latest(dirs ...string) string {
	for _, d := range dirs {
		best, when := "", time.Time{}
		for p, m := range resultFiles([]string{d}) {
			if best == "" || m.After(when) || m.Equal(when) && p > best {
				best, when = p, m
			}
		}
		if best != "" {
			return best
		}
	}
	return ""
}

// searchDirs 는 결과 파일을 찾는 폴더입니다 (현재 폴더, 바이너리 폴더, 그 상위 폴더 순).
func searchDirs() []string {
	dirs := []string{"."}
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(exe), filepath.Dir(filepath.Dir(exe)))
	}
	return dirs
}

// item 은 왼쪽 목록의 한 줄입니다.
type item struct {
	key, label, color, cat string // cat: 이 줄 위에 보일 분류 제목 (분류의 첫 상태만)
	rows                   []row
}

const (
	keyProblem = "*PROBLEM"
	keyAll     = "*ALL"
)

func matches(r row, q string) bool {
	if q == "" {
		return true
	}
	low := r.low
	if low == "" {
		low = strings.ToLower(strings.Join(r.cells, "\t"))
	}
	return strings.Contains(low, strings.ToLower(q))
}

// items 는 검색어에 맞는 서버로 왼쪽 목록을 만듭니다 (0건 상태는 숨김, 문제 전체·전체는 늘 표시).
// 모든 목록은 서버 1대가 1줄입니다. 서버는 자기 행 중 하나라도 해당하는 분류마다 한 번씩 나옵니다.
func items(rows []row, q string) []item {
	ss, u1, u2 := servers(rows)
	var all, problem []row
	by := map[string][]row{}
	group := make([][]row, len(cats)) // 분류 모음 줄: 이 분류의 상태를 모두 한 목록으로 (파일 순서)
	for _, s := range ss {
		if !hit(s, q) {
			continue
		}
		all = append(all, s)
		if hasProblem(s) {
			problem = append(problem, s)
		}
		var inCat [catOK + 1]bool
		for i, r := range s.sub {
			if ci := classify(r.result); !inCat[ci] {
				inCat[ci] = true
				group[ci] = append(group[ci], s)
			}
			if !hasResult(s.sub[:i], r.result) {
				by[r.result] = append(by[r.result], s)
			}
		}
	}
	out := []item{{key: keyProblem, label: "문제 전체", color: "31", rows: problem}}
	for ci, c := range cats {
		states := append([]string(nil), c.states...)
		var extra []string // 목록에 없는 상태
		for s := range by {
			if classify(s) == ci && !contains(c.states, s) {
				extra = append(extra, s)
			}
		}
		sort.Strings(extra)
		title := c.name
		if len(group[ci]) > 0 {
			out = append(out, item{key: catKey(ci), label: c.name + " 전체", color: c.color, cat: title, rows: group[ci]})
			title = ""
		}
		for _, s := range append(states, extra...) {
			if len(by[s]) > 0 {
				out = append(out, item{key: s, label: s, color: c.color, cat: title, rows: by[s]})
				title = ""
			}
		}
	}
	title := "서버 분류"
	for i, g := range serverRows(all, u1, u2) {
		out = append(out, item{key: serverGroups[i].key, label: serverGroups[i].label, color: serverGroups[i].color, cat: title, rows: g})
		title = ""
	}
	return append(out, item{key: keyAll, label: "전체", rows: all})
}

// catKey 는 분류 모음 줄의 key 입니다.
func catKey(ci int) string { return "*C:" + cats[ci].name }

func contains(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}

// fileName 은 상태 값(파일에서 온 것)을 파일 이름에 쓸 수 있게 바꿉니다.
func fileName(key string) string {
	switch key {
	case keyProblem:
		return "문제전체"
	case keyAll:
		return "전체"
	}
	if name, ok := strings.CutPrefix(key, "*C:"); ok {
		return strings.ReplaceAll(name, " ", "") + "전체"
	}
	for _, g := range serverGroups {
		if g.key == key {
			return strings.ReplaceAll(g.label, " ", "")
		}
	}
	return strings.Map(func(r rune) rune {
		if r == '_' || r == '-' || r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return r
		}
		return '_'
	}, key)
}

// writeRows 는 서버당 한 줄을 0600 탭 구분 파일로 씁니다: hostname·서비스 IP·관리 IP·status(계정 상태를 합친 것)·detail,
// 서버 분류(server)면 뒤의 두 열이 user1·user2. 원본 파일은 덮어쓰지 않습니다.
func writeRows(path, src string, rows []row, server bool) error {
	if fi, err := os.Stat(path); err == nil {
		if si, err := os.Stat(src); err == nil && os.SameFile(fi, si) {
			return errors.New("원본 파일은 덮어쓰지 않습니다: " + path)
		}
		if fi.IsDir() {
			return errors.New("같은 이름의 폴더가 있습니다: " + path)
		}
	}
	// 지우고 새로 만들어 기존 파일의 권한·링크를 이어받지 않는다.
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	var sb strings.Builder
	if server {
		sb.WriteString("hostname\tservice_ip\tmgmt_ip\tuser1\tuser2\n")
	} else {
		sb.WriteString("hostname\tservice_ip\tmgmt_ip\tstatus\tdetail\n")
	}
	for _, r := range rows {
		a, b := r.result, r.detail
		if server {
			a, b = r.account, r.result
		}
		fmt.Fprintf(&sb, "%s\t%s\t%s\t%s\t%s\n", r.host, r.svc, r.ip, a, b)
	}
	_, err = f.WriteString(sb.String())
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

// saveOne 은 현재 목록을 dir/account_result_<이름>.tsv 로 저장합니다.
func saveOne(dir, src string, it item) (string, error) {
	p := filepath.Join(dir, "account_result_"+fileName(it.key)+".tsv")
	return p, writeRows(p, src, it.rows, strings.HasPrefix(it.key, serverPrefix))
}

// saveStates 는 상태별 파일을 dir/auth_info_out/ 에 저장합니다 (이전에 만든 다른 파일은 지우지 않음).
func saveStates(dir, src string, its []item) (string, int, error) {
	out := filepath.Join(dir, "auth_info_out")
	if err := os.MkdirAll(out, 0o700); err != nil {
		return out, 0, err
	}
	used := map[string]bool{}
	n := 0
	for _, it := range its {
		if it.key == keyProblem || it.key == keyAll || strings.HasPrefix(it.key, serverPrefix) {
			continue
		}
		name := fileName(it.key)
		for used[name] {
			name += "_"
		}
		used[name] = true
		if err := writeRows(filepath.Join(out, name+".tsv"), src, it.rows, false); err != nil {
			return out, n, err
		}
		n++
	}
	return out, n, nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("auth_info", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("w", "", "결과 파일(account_result.tsv)")
	hostsFile := fs.String("hosts", "", "hosts 파일")
	const usage = "사용법: auth_info [-w <account_result.tsv>] [-hosts <파일>]\n  -w 를 생략하면 results/*/account_result.tsv 중 최신 파일 (현재 폴더, 바이너리 폴더, 그 상위 폴더 순. 그 폴더 bios.conf 의 result_dir 를 따름)\n  -hosts 는 이름과 IP 를 찾을 파일 (기본 /etc/hosts, DNS 서버에는 묻지 않음). 실행하는 스크립트에도 넘깁니다"
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		fmt.Println(usage)
		return nil
	} else if err != nil || fs.NArg() > 0 {
		return errors.New("인자가 잘못되었습니다\n" + usage)
	}
	if err := useHosts(*hostsFile); err != nil {
		return fmt.Errorf("hosts 파일을 읽을 수 없습니다: %v", err)
	}
	if *path == "" {
		if *path = latest(searchDirs()...); *path == "" {
			return errors.New("results/*/account_result.tsv 를 찾지 못했습니다. -w 로 파일을 지정하십시오")
		}
	}
	t, err := load(*path)
	if err != nil {
		return err
	}
	return tui(t)
}
