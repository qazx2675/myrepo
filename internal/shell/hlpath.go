package shell

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gosh/internal/hl"
)

// hlEntry 는 hl 로 지정한 대상 하나이다.
// 경로(path)로 지정하면 그 경로가 있는 디렉토리(또는 그 위)에 있을 때와 절대 경로로 나올 때만 강조한다.
// PATH 의 명령(cmd)은 위치와 상관없이 강조한다.
type hlEntry struct {
	path string
	cmd  string
	kind hl.Kind
}

func (e hlEntry) key() string {
	if e.cmd != "" {
		return "cmd:" + e.cmd
	}
	return e.path
}

// hlResolve 는 hl 인자를 대상으로 바꾼다.
func (s *Session) hlResolve(name, cwd string) hlEntry {
	n := strings.TrimSpace(name)
	if n != "/" {
		n = strings.TrimRight(n, "/")
	}
	n = s.expandTilde(n)
	p := n
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	p = filepath.Clean(p)
	if _, err := os.Lstat(p); err == nil || strings.ContainsRune(name, '/') {
		return hlEntry{path: p, kind: hl.Classify(p)}
	}
	if s.isKnownCommand(n) {
		return hlEntry{cmd: n, kind: hl.KCommand}
	}
	return hlEntry{path: p, kind: hl.KMissing}
}

// hlItems 는 현재 디렉토리 기준으로 출력에서 찾을 글자열과 색을 만든다.
// rel 이 false 면 이름(상대 경로)은 빼고 절대 경로와 명령만 찾는다.
func hlItems(entries []hlEntry, cwd string, rel bool) []hl.Item {
	var items []hl.Item
	prefix := strings.TrimRight(cwd, "/") + "/"
	for _, e := range entries {
		c := e.kind.Badge()
		if e.cmd != "" {
			items = append(items, hl.Item{Word: e.cmd, Color: c})
			continue
		}
		items = append(items, hl.Item{Word: e.path, Color: c})
		if rel && cwd != "" && strings.HasPrefix(e.path, prefix) && len(e.path) > len(prefix) {
			items = append(items, hl.Item{Word: e.path[len(prefix):], Color: c})
		}
	}
	return items
}

// hlVisibleHere 는 지금 디렉토리에서 이름만으로 강조되는지 알려준다.
func hlVisibleHere(e hlEntry, cwd string) bool {
	if e.cmd != "" {
		return true
	}
	return strings.HasPrefix(e.path, strings.TrimRight(cwd, "/")+"/")
}

// refreshHL 은 디렉토리 이동·종류 변화를 반영한다 (프롬프트마다 호출).
func (s *Session) refreshHL() {
	if len(s.hlEntries) == 0 {
		if s.hlf.Active() {
			s.hlf.SetItems(nil)
		}
		return
	}
	cwd := s.shellCwd()
	for i := range s.hlEntries {
		if s.hlEntries[i].cmd == "" {
			s.hlEntries[i].kind = hl.Classify(s.hlEntries[i].path)
		}
	}
	s.hlCwd = cwd
	s.hlOther = false
	s.hlf.SetItems(hlItems(s.hlEntries, cwd, true))
}

// hlCheckCwd 는 실행 중 출력에서 디렉토리가 바뀌었는지 본다 ("cd 경로; ls" 같은 줄).
// /proc/<셸>/cwd 읽기는 로컬 커널 호출(NFS 아님)이라 출력 조각마다 봐도 가볍다.
func (s *Session) hlCheckCwd() {
	if cwd := s.shellCwd(); cwd != s.hlCwd {
		s.hlFlushHold()
		s.hlCwd = cwd
		s.hlf.SetItems(hlItems(s.hlEntries, cwd, !s.hlOther))
	}
}

// hlBeforeRun 은 실행할 줄이 다른 디렉토리를 가리키는지 본다 ("ls /tmp/other" 등).
// 그러면 그 명령의 출력에 나오는 이름은 지금 디렉토리의 것이 아니므로 이름 강조를 멈추고
// 절대 경로·명령만 강조한다. cd/pushd 의 인자는 셸이 실제로 옮겨 가므로 따로 추적한다.
func (s *Session) hlBeforeRun(line string) {
	if len(s.hlEntries) == 0 {
		return
	}
	cwd := s.shellCwd()
	other := false
	for _, seg := range strings.FieldsFunc(line, func(r rune) bool { return r == ';' || r == '|' || r == '&' || r == '(' || r == ')' || r == '`' }) {
		f := strings.Fields(seg)
		if len(f) == 0 || f[0] == "cd" || f[0] == "pushd" || f[0] == "popd" || f[0] == "chdir" {
			continue
		}
		for _, a := range f[1:] {
			a = strings.Trim(a, `"'`)
			if a == "" || strings.HasPrefix(a, "-") || strings.ContainsAny(a, "*?[$<>=") {
				continue
			}
			p := s.expandTilde(a)
			if !filepath.IsAbs(p) {
				p = filepath.Join(cwd, p)
			}
			p = filepath.Clean(p)
			if p == cwd {
				continue
			}
			if fi, err := os.Stat(p); err == nil && fi.IsDir() {
				other = true
				break
			}
		}
		if other {
			break
		}
	}
	if other != s.hlOther {
		s.hlOther = other
		s.hlf.SetItems(hlItems(s.hlEntries, cwd, !other))
	}
}

// hlApply 는 add/del/clear 요청을 반영한다. 결과 메시지를 돌려준다.
func (s *Session) hlApply(op string, args []string, cwd string) []string {
	var msgs []string
	s.hlLoadSaved() // 다른 창에서 바꾼 것 위에 고친다
	switch op {
	case "clear":
		s.hlEntries = nil
	case "del":
		for _, a := range args {
			e := s.hlResolve(a, cwd)
			found := false
			for i, x := range s.hlEntries {
				if x.key() == e.key() || (e.kind == hl.KMissing && x.cmd == a) {
					s.hlEntries = append(s.hlEntries[:i], s.hlEntries[i+1:]...)
					found = true
					break
				}
			}
			if !found {
				msgs = append(msgs, "hl: 지정되지 않은 대상입니다: "+a)
			}
		}
	case "add":
		for _, a := range args {
			if strings.HasPrefix(a, "-") {
				msgs = append(msgs, "hl: 모르는 옵션입니다: "+a)
				continue
			}
			e := s.hlResolve(a, cwd)
			dup := false
			for _, x := range s.hlEntries {
				dup = dup || x.key() == e.key()
			}
			if !dup {
				s.hlEntries = append(s.hlEntries, e)
			}
			if e.kind == hl.KMissing {
				msgs = append(msgs, "hl: 아직 없는 경로라 생기면 강조합니다: "+e.path)
			}
		}
	}
	s.saveHLState()
	if err := s.hlSaveStore(); err != nil {
		msgs = append(msgs, "hl: "+err.Error())
	}
	s.refreshHL()
	s.needStatus = true
	return msgs
}

func (s *Session) saveHLState() {
	p := RuntimeFile("hlstate")
	if len(s.hlEntries) == 0 {
		os.Remove(p)
		return
	}
	var b strings.Builder
	for _, e := range s.hlEntries {
		t := e.path
		if e.cmd != "" {
			t = e.cmd
		}
		b.WriteString(e.kind.Name() + "\t" + t + "\n")
	}
	os.WriteFile(p, []byte(b.String()), 0600)
}

// hlCommand 는 프롬프트의 hl 명령이다.
func (s *Session) hlCommand(args []string) {
	cwd := s.shellCwd()
	if s.hlLoadSaved() { // 다른 창에서 바꾼 hl 목록
		s.refreshHL()
	}
	var msgs []string
	switch {
	case len(args) == 0:
	case args[0] == "-c":
		msgs = s.hlApply("clear", nil, cwd)
	case args[0] == "-d":
		msgs = s.hlApply("del", args[1:], cwd)
	case args[0] == "-h" || args[0] == "--help":
		s.out.WriteString(hlUsage)
		return
	default:
		msgs = s.hlApply("add", args, cwd)
	}
	for _, m := range msgs {
		s.out.WriteString("\x1b[33m" + m + "\x1b[0m\r\n")
	}
	s.out.WriteString(s.hlListing(cwd))
}

const hlUsage = "사용법: hl 이름...  지정 | hl  목록 | hl -d 이름  해제 | hl -c  전체 해제\r\n" +
	"  지정한 파일·폴더는 그 경로가 있는 디렉토리에서만 이름으로 강조하고, 절대 경로는 어디서나 강조합니다.\r\n" +
	"  색은 종류별로 정해져 있습니다: 디렉토리 · 스크립트(.sh 등) · 텍스트(.txt 등) · 바이너리/명령\r\n"

func (s *Session) hlListing(cwd string) string {
	if len(s.hlEntries) == 0 {
		return "\x1b[2mhl: 강조 없음\x1b[0m\r\n"
	}
	es := append([]hlEntry(nil), s.hlEntries...)
	sort.SliceStable(es, func(i, j int) bool { return es[i].kind < es[j].kind })
	var b strings.Builder
	for _, e := range es {
		name := e.cmd
		where := "어디서나 (명령)"
		if name == "" {
			name = filepath.Base(e.path)
			where = e.path
		}
		mark := " "
		if hlVisibleHere(e, cwd) {
			mark = "\x1b[32m●\x1b[0m"
		}
		b.WriteString(mark + " " + e.kind.Badge() + name + "\x1b[0m  \x1b[2m" + e.kind.Name() + " · " + where + "\x1b[0m\r\n")
	}
	b.WriteString("\x1b[2m● 지금 디렉토리에서 이름으로 강조됨\x1b[0m\r\n")
	return b.String()
}

// hlSideFile 은 gosh 안에서 실행된 hl 도구가 남긴 요청을 처리한다.
// 한 줄에 "add|del <디렉토리>\t<이름>..." 또는 "clear" 이다.
func (s *Session) hlSideFile() {
	b, err := os.ReadFile(RuntimeFile("hl"))
	if err != nil {
		return
	}
	os.Remove(RuntimeFile("hl"))
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		if ln == "clear" {
			s.hlApply("clear", nil, "")
			continue
		}
		op, rest, _ := strings.Cut(ln, " ")
		dir, names, ok := strings.Cut(rest, "\t")
		if !ok || (op != "add" && op != "del") {
			continue
		}
		for _, m := range s.hlApply(op, strings.Split(names, "\t"), dir) {
			s.out.WriteString("\x1b[33m" + m + "\x1b[0m\r\n")
		}
	}
}

// hlLsHeader 는 화면에 바로 나오는 ls 앞에, 그 폴더에서 hl 로 지정한 항목을 한 줄로 먼저 보여 준다.
// ls 출력 자체는 바꾸지 않는다. 파이프·리다이렉션·여러 명령·글로브 인자면 아무것도 하지 않는다.
func (s *Session) hlLsHeader(line string) string {
	if len(s.hlEntries) == 0 || strings.EqualFold(os.Getenv("GOSH_HL_LS"), "off") {
		return ""
	}
	trim := strings.TrimSpace(line)
	if trim == "" || strings.ContainsAny(trim, "|><;&`()$*?[{") {
		return ""
	}
	f := strings.Fields(trim)
	switch f[0] {
	case "ls":
	case "ll", "la", "l", "lsl", "lla":
		if !s.aliases[f[0]] {
			return ""
		}
	default:
		return ""
	}
	cwd := s.shellCwd()
	dir := cwd
	n := 0
	for _, a := range f[1:] {
		if a == "--" || strings.HasPrefix(a, "-") {
			continue
		}
		n++
		p := s.expandTilde(strings.Trim(a, `"'`))
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		dir = filepath.Clean(p)
	}
	if n > 1 {
		return ""
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return ""
	}
	var names []string
	for _, e := range s.hlEntries {
		if e.cmd != "" || filepath.Dir(e.path) != dir {
			continue
		}
		if _, err := os.Lstat(e.path); err != nil {
			continue
		}
		names = append(names, e.kind.Badge()+filepath.Base(e.path)+"\x1b[0m")
	}
	if len(names) == 0 {
		return ""
	}
	return "\x1b[2m★ hl:\x1b[0m " + strings.Join(names, "  ") + "\r\n"
}
