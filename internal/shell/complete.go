package shell

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gosh/internal/width"
)

var cshBuiltins = strings.Fields(`alias bg bindkey break breaksw builtins case cd chdir complete continue default dirs echo echotc
else end endif endsw eval exec exit fg filetest foreach glob goto hashstat history hup if jobs kill limit log login logout
ls-F newgrp nice nohup notify onintr popd printenv pushd rehash repeat sched set setenv settc setty shift source stop
suspend switch telltc time umask unalias uncomplete unhash unlimit unset unsetenv wait where which while @`)

var goshBuiltins = []string{"hl", "help", ":b", ":c", "ghist", "lk", "save", "resume"}

// cmdCache 는 PATH 안의 실행 파일 이름을 기억한다 (키 입력마다 디스크를 읽지 않도록).
type cmdCache struct {
	path  string
	names map[string]bool
	real  map[string]bool // gosh 기능과 이름이 같은 진짜 명령
	list  []string
}

func newCmdCache() *cmdCache { return &cmdCache{} }

func (c *cmdCache) invalidate() { c.names = nil }

func (c *cmdCache) load(path string) {
	if c.names != nil && c.path == path {
		return
	}
	c.path = path
	c.names = map[string]bool{}
	for _, d := range strings.Split(path, ":") {
		if d == "" || d == "." {
			continue
		}
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			c.names[e.Name()] = true
		}
	}
	for _, b := range cshBuiltins {
		c.names[b] = true
	}
	c.real = map[string]bool{}
	for _, b := range goshBuiltins {
		c.real[b] = c.names[b]
		c.names[b] = true
	}
	c.list = c.list[:0]
	for n := range c.names {
		c.list = append(c.list, n)
	}
	sort.Strings(c.list)
}

func (s *Session) shellCwd() string {
	if s.shellPid > 0 {
		if d, err := os.Readlink("/proc/" + strconv.Itoa(s.shellPid) + "/cwd"); err == nil {
			return d
		}
	}
	d, _ := os.Getwd()
	return d
}

func (s *Session) isKnownCommand(w string) bool {
	if w == "" {
		return false
	}
	if strings.ContainsRune(w, '/') {
		p := s.expandTilde(w)
		if !filepath.IsAbs(p) {
			p = filepath.Join(s.shellCwd(), p)
		}
		fi, err := os.Stat(p)
		return err == nil && !fi.IsDir() && fi.Mode()&0111 != 0
	}
	if s.aliases[w] {
		return true
	}
	s.cmds.load(s.shellPATH)
	return s.cmds.names[w]
}

func (s *Session) expandTilde(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return h + p[1:]
		}
	}
	return p
}

// unescapeWord 는 csh 가 읽는 대로 따옴표와 \ 를 푼다.
func unescapeWord(w string) string {
	var b strings.Builder
	q := byte(0)
	for i := 0; i < len(w); i++ {
		c := w[i]
		switch {
		case q != 0:
			if c == q {
				q = 0
				continue
			}
		case c == '\\' && i+1 < len(w):
			i++
			c = w[i]
		case c == '"' || c == '\'':
			q = c
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func escapeWord(w string) string {
	var b strings.Builder
	for _, r := range w {
		if strings.ContainsRune(" \t'\"\\$`!&;|()<>*?[]{}#", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

type cand struct {
	text  string // 넣을 문자열 (단어 전체)
	show  string // 목록에 보일 이름
	isDir bool
	// noSpace: 완성 뒤 띄어쓰기를 붙이지 않음 (--opt= 처럼 값이 이어지는 후보)
	noSpace bool
	desc    string // 목록에 보일 짧은 설명 (옵션·하위 명령)
	isVar   bool   // $변수 이름: $ 를 이스케이프하지 않고 넣음
}

// foldName 은 tcsh complete 설정에 맞춰 비교용 이름을 만든다.
//
//	igncase: 대소문자 무시 · enhance: 대소문자 무시 + '-' 와 '_' 를 같게 본다
func foldName(mode, n string) string {
	switch mode {
	case "enhance":
		return strings.ReplaceAll(strings.ToLower(n), "-", "_")
	case "igncase":
		return strings.ToLower(n)
	}
	return n
}

// hasPre 는 완성 앞부분 비교 (tcsh complete 설정을 따른다).
func (s *Session) hasPre(name, pre string) bool {
	if s.complMode == "enhance" || s.complMode == "igncase" {
		return strings.HasPrefix(foldName(s.complMode, name), foldName(s.complMode, pre))
	}
	return strings.HasPrefix(name, pre)
}

// candidates 는 현재 단어의 완성 후보를 돌려준다.
func (s *Session) candidates(word string, idx int, first string) []cand {
	raw := unescapeWord(word)
	if strings.HasPrefix(raw, "~") && !strings.HasPrefix(word, "~") {
		raw = "./" + raw // \~ 나 '~' 는 홈이 아니라 그 이름의 파일·폴더다
	}
	var out []cand
	for _, c := range s.rawCandidates(word, raw, idx, first) {
		if !hasCtl(c.text) { // 이름에 제어문자가 있으면 넣지 않는다 (보이는 것과 다른 명령이 됨)
			out = append(out, c)
		}
	}
	return out
}

func (s *Session) rawCandidates(word, raw string, idx int, first string) []cand {
	var out []cand
	if strings.HasPrefix(raw, "$") {
		pre := raw[1:]
		seen := map[string]bool{}
		for _, e := range os.Environ() {
			k := e[:strings.Index(e, "=")]
			if strings.HasPrefix(k, pre) && !seen[k] {
				seen[k] = true
				out = append(out, cand{text: "$" + k, show: "$" + k, isVar: true})
			}
		}
		return out
	}
	if idx == 0 && !strings.ContainsRune(raw, '/') {
		return s.cmdCands(raw)
	}
	if first == "lk" && (idx == 1 || idx >= 2 && strings.HasPrefix(firstArg(s.buf.String()), "-d") || idx == 2 && firstArg(s.buf.String()) == "-n") && !strings.HasPrefix(raw, "-") {
		// lk 바로가기 이름 완성
		s.lkLoad()
		for _, it := range s.lk.items {
			if s.hasPre(it.name, raw) {
				out = append(out, cand{text: it.name, show: it.name})
			}
		}
		return out
	}
	if idx == 1 && (first == "save" || first == "resume") && s.ownCmd(first) && !strings.HasPrefix(raw, "-") {
		// 저장한 세션 이름 완성
		for _, m := range ListSaved(SavedDir(s.cfg.HistPath, false)) {
			if s.hasPre(m.Name, raw) {
				out = append(out, cand{text: m.Name, show: m.Name})
			}
		}
		return out
	}
	return s.argOrFileCands(s.wordsBeforeCursor(), raw, first)
}

// cmdCands 는 명령 자리의 후보: alias 와 PATH 의 명령 이름.
func (s *Session) cmdCands(raw string) []cand {
	var out []cand
	s.cmds.load(s.shellPATH)
	seen := map[string]bool{}
	for a := range s.aliases {
		if s.hasPre(a, raw) {
			seen[a] = true
			out = append(out, cand{text: a, show: a})
		}
	}
	for _, n := range s.cmds.list {
		if s.hasPre(n, raw) && !seen[n] {
			out = append(out, cand{text: n, show: n})
		}
	}
	return out
}

// argOrFileCands 는 명령 인자 자리의 후보: 하위 명령·옵션, 없으면 파일·호스트 이름. words 는 커서 단어 앞의 단어들.
func (s *Session) argOrFileCands(words []string, raw, first string) []cand {
	dirOnly := first == "cd" || first == "pushd" || first == "rmdir" || first == "chdir"
	if !dirOnly {
		// 하위 명령·옵션·서비스 이름 (argcomp.go). 후보가 없으면 예전처럼 파일 이름
		if cs, ok := s.argCands(words, raw); ok && len(cs) > 0 {
			return cs
		}
	}
	out := s.fileCands(raw, dirOnly)
	if !strings.ContainsRune(raw, '/') && hostCommand(first) {
		for _, h := range knownHosts() {
			if s.hasPre(h, raw) {
				out = append(out, cand{text: h, show: h})
			}
		}
	}
	return out
}

// wordsBeforeCursor 는 현재 명령(; | & 뒤)에서 커서 단어 앞의 단어들 (\ 와 따옴표를 푼 것).
func (s *Session) wordsBeforeCursor() []string {
	words, _ := splitCommand(s.buf.r[:s.buf.cur], s.buf.quoteJoins)
	f := make([]string, len(words))
	for i, w := range words {
		f[i] = unescapeWord(w)
	}
	return f
}

// firstArg 는 줄의 둘째 단어(첫 인자)를 돌려준다.
func firstArg(line string) string {
	f := strings.Fields(line)
	if len(f) >= 2 {
		return f[1]
	}
	return ""
}

func hostCommand(c string) bool {
	switch c {
	case "ssh", "gossh", "goscp", "scp", "ping", "ipinfo", "telnet", "nslookup", "host", "dig", "traceroute", "sftp", "rsync", "curl", "wget", "nc":
		return true
	}
	return false
}

// pathPrefixExists 는 p 로 시작하는 파일·폴더가 있는지 본다.
func (s *Session) pathPrefixExists(p string) bool {
	dir, base := filepath.Split(p)
	if dir == "" {
		dir = "."
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(s.shellCwd(), dir)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), base) {
			return true
		}
	}
	return false
}

func (s *Session) fileCands(raw string, dirOnly bool) []cand {
	dir, base := filepath.Split(raw)
	look := s.expandTilde(dir)
	if look == "" {
		look = "."
	}
	if !filepath.IsAbs(look) {
		look = filepath.Join(s.shellCwd(), look)
	}
	ents, err := os.ReadDir(look)
	if err != nil {
		return nil
	}
	var out []cand
	for _, e := range ents {
		n := e.Name()
		if !s.hasPre(n, base) {
			continue
		}
		if strings.HasPrefix(n, ".") && !strings.HasPrefix(base, ".") {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(filepath.Join(look, n)); err == nil && fi.IsDir() {
				isDir = true
			}
		}
		if dirOnly && !isDir {
			continue
		}
		show := n
		if isDir {
			show += "/"
		}
		text := dir + n
		if dir == "" && strings.HasPrefix(n, "~") {
			text = "./" + n // 그대로 두면 csh 가 홈으로 풀어 쓴다
		}
		out = append(out, cand{text: text, show: show, isDir: isDir})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].show < out[j].show })
	return out
}

var hostCache []string

func knownHosts() []string {
	if hostCache != nil {
		return hostCache
	}
	seen := map[string]bool{}
	add := func(h string) {
		h = strings.TrimSpace(h)
		if h == "" || seen[h] || strings.ContainsAny(h, "*?|[]") {
			return
		}
		seen[h] = true
		hostCache = append(hostCache, h)
	}
	if f, err := os.Open("/etc/hosts"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			l := sc.Text()
			if i := strings.Index(l, "#"); i >= 0 {
				l = l[:i]
			}
			fs := strings.Fields(l)
			for _, h := range fs[min1(len(fs)):] {
				add(h)
			}
		}
		f.Close()
	}
	if home, err := os.UserHomeDir(); err == nil {
		if f, err := os.Open(filepath.Join(home, ".ssh", "known_hosts")); err == nil {
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 64*1024), 1<<20)
			n := 0
			for sc.Scan() && n < 5000 {
				fs := strings.Fields(sc.Text())
				if len(fs) == 0 || strings.HasPrefix(fs[0], "|") || strings.HasPrefix(fs[0], "@") {
					continue
				}
				for _, h := range strings.Split(fs[0], ",") {
					h = strings.TrimPrefix(h, "[")
					if i := strings.Index(h, "]"); i >= 0 {
						h = h[:i]
					}
					add(h)
				}
				n++
			}
			f.Close()
		}
	}
	sort.Strings(hostCache)
	if hostCache == nil {
		hostCache = []string{}
	}
	return hostCache
}

func min1(n int) int {
	if n > 0 {
		return 1
	}
	return 0
}

// commonPrefixC 는 complete 설정이 대소문자 무시면 무시하고 공통 앞부분을 구한다 (글자는 첫 후보 것).
func (s *Session) commonPrefixC(cs []cand) string {
	if s.complMode != "enhance" && s.complMode != "igncase" || len(cs) == 0 {
		return commonPrefix(cs)
	}
	first := []rune(cs[0].text)
	n := len(first)
	for _, c := range cs[1:] {
		r := []rune(c.text)
		i := 0
		for i < n && i < len(r) && foldName(s.complMode, string(first[i])) == foldName(s.complMode, string(r[i])) {
			i++
		}
		n = i
	}
	return string(first[:n])
}

func commonPrefix(cs []cand) string {
	if len(cs) == 0 {
		return ""
	}
	p := cs[0].text
	for _, c := range cs[1:] {
		for !strings.HasPrefix(c.text, p) {
			_, sz := lastRune(p)
			p = p[:len(p)-sz]
			if p == "" {
				return ""
			}
		}
	}
	return p
}

func lastRune(s string) (rune, int) {
	rs := []rune(s)
	if len(rs) == 0 {
		return 0, 0
	}
	r := rs[len(rs)-1]
	return r, len(string(r))
}

// completion 은 커서 자리의 후보와, 바꿀 단어의 시작 위치·지금 글자(푼 것)·감싼 따옴표(원격 명령줄일 때만)를 구한다.
func (s *Session) completion() (cs []cand, start int, raw string, quote rune) {
	rcs, rstart, rraw, quote, remote := s.remoteCands()
	if remote && len(rcs) > 0 {
		return rcs, rstart, rraw, quote
	}
	s.buf.quoteJoins = s.pathPrefixExists
	word, start, idx := s.buf.currentWord()
	first := firstWord(string(s.buf.r[:start]))
	if seg := string(s.buf.r[:start]); strings.LastIndexAny(seg, ";|&`(") >= 0 {
		seg = seg[strings.LastIndexAny(seg, ";|&`(")+1:]
		first = firstWord(seg)
	}
	cs = s.candidates(word, idx, first)
	if len(cs) > 0 && cs[0].isVar {
		// $ 부터만 바꾼다: 앞에 친 따옴표나 \ 를 지우면 변수가 풀리는지가 달라진다
		start += len([]rune(word[:strings.Index(word, "$")]))
		if _, _, open, _ := splitCmd(s.buf.r[:s.buf.cur]); open != 0 && quote == 0 {
			for i := range cs { // "$HOME 처럼 따옴표 안이면 띄어쓰기도 값이 되므로 붙이지 않는다
				cs[i].noSpace = true
			}
		}
		return cs, start, unescapeWord(word), quote
	}
	if remote && quote != 0 && rstart > start {
		start = rstart // 여는 따옴표는 남긴다
	}
	return cs, start, unescapeWord(word), quote
}

// complete 는 Tab 완성이다.
func (s *Session) complete() {
	cs, start, raw, quote := s.completion()
	switch len(cs) {
	case 0:
		s.out.WriteString("\a")
		s.render()
		return
	case 1:
		c := cs[0]
		ins, cut := escapeCand(c.text, c.isVar, quote)
		if cut {
			s.out.WriteString("\a")
		} else if c.isDir {
			ins += "/"
		} else if !c.noSpace {
			ins += " "
		}
		s.buf.replaceWord(start, ins)
		s.render()
		return
	}
	cp := s.commonPrefixC(cs)
	if len([]rune(cp)) > len([]rune(raw)) ||
		(len([]rune(cp)) == len([]rune(raw)) && cp != raw && raw != "") {
		if ins, _ := escapeCand(cp, cs[0].isVar, quote); quote == 0 || ins != string(s.buf.r[start:s.buf.cur]) {
			s.buf.replaceWord(start, ins)
			s.render()
			return
		}
	}
	s.listCands(cs)
}

// listOnly 는 tcsh 의 줄 끝 Ctrl+D: 고치지 않고 완성 후보만 보여 준다.
func (s *Session) listOnly() {
	cs, _, _, _ := s.completion()
	if len(cs) == 0 {
		s.out.WriteString("\a")
		s.render()
		return
	}
	s.listCands(cs)
}

// listCands 는 후보를 여러 열로 보여 주고 프롬프트를 다시 그린다.
// 옵션 목록은 짧은 옵션을 먼저 한 줄로 모으고(D), 설명이 있으면 한 줄에 하나씩 설명과 함께 보인다(A).
func (s *Session) listCands(cs []cand) {
	saved := append([]rune(nil), s.buf.r...)
	cur := s.buf.cur
	s.finishLine()
	var lines []string
	hasDesc := false
	for _, c := range cs {
		if c.desc != "" {
			hasDesc = true
			break
		}
	}
	short, long := splitShortLong(cs)
	switch {
	case hasDesc && len(short)+len(long) > 0:
		lines = s.descLines(append(append([]cand(nil), short...), long...))
	case hasDesc:
		lines = s.descLines(cs)
	case len(short) > 0 && len(long) > 0:
		lines = append(s.wrapLine(short), s.colLines(long)...)
	default:
		lines = s.colLines(cs)
	}
	for _, l := range lines {
		s.out.WriteString(l + "\r\n")
	}
	s.redrawPrompt()
	s.buf.r = saved
	s.buf.cur = cur
	s.render()
}

// splitShortLong 은 후보가 모두 옵션이면 짧은 옵션(-a)과 긴 옵션(--all, -Dname)으로 나눈다. 아니면 둘 다 nil.
func splitShortLong(cs []cand) (short, long []cand) {
	for _, c := range cs {
		if !strings.HasPrefix(c.show, "-") {
			return nil, nil
		}
	}
	for _, c := range cs {
		if len(c.show) == 2 {
			short = append(short, c)
		} else {
			long = append(long, c)
		}
	}
	return short, long
}

// wrapLine 은 짧은 후보를 한 칸 띄어 화면 폭에서 줄바꿈해 늘어놓는다.
func (s *Session) wrapLine(cs []cand) []string {
	var out []string
	var b strings.Builder
	w := 0
	for _, c := range cs {
		cw := width.String(c.show)
		if w > 0 && w+1+cw > s.cols-1 {
			out = append(out, b.String())
			b.Reset()
			w = 0
		}
		if w > 0 {
			b.WriteByte(' ')
			w++
		}
		b.WriteString(c.show)
		w += cw
	}
	if w > 0 {
		out = append(out, b.String())
	}
	return out
}

// descLines 는 "이름  설명" 을 한 줄에 하나씩 (이름 칸은 맞추고, 설명은 화면 폭에서 자름).
func (s *Session) descLines(cs []cand) []string {
	nameW := 0
	for _, c := range cs {
		if w := width.String(c.show); w > nameW {
			nameW = w
		}
	}
	if nameW > 26 {
		nameW = 26
	}
	limit := s.rows - 6
	if limit < 10 {
		limit = 10
	}
	var out []string
	for i, c := range cs {
		if i >= limit {
			out = append(out, "\x1b[2m… 외 "+strconv.Itoa(len(cs)-limit)+"개 (몇 글자 더 치고 Tab 으로 좁히기)\x1b[0m")
			break
		}
		name := c.show
		pad := nameW - width.String(name)
		if pad < 0 {
			pad = 0
		}
		line := name
		if c.isDir {
			line = "\x1b[1;34m" + name + "\x1b[0m"
		}
		if c.desc != "" {
			room := s.cols - 1 - nameW - 2
			if width.String(name) > nameW {
				room = s.cols - 1 - width.String(name) - 2
			}
			if room > 4 {
				line += strings.Repeat(" ", pad+2) + "\x1b[38;5;110m" + truncWidth(c.desc, room) + "\x1b[0m"
			}
		}
		out = append(out, line)
	}
	return out
}

// truncWidth 는 화면 폭 w 칸에 맞게 자른다 (넘치면 …).
func truncWidth(t string, w int) string {
	if width.String(t) <= w {
		return t
	}
	var b strings.Builder
	cur := 0
	for _, r := range t {
		rw := width.String(string(r))
		if cur+rw > w-1 {
			break
		}
		b.WriteRune(r)
		cur += rw
	}
	return b.String() + "…"
}

// colLines 는 후보를 여러 열로 (예전 방식).
func (s *Session) colLines(cs []cand) []string {
	maxW := 0
	for _, c := range cs {
		if w := width.String(c.show); w > maxW {
			maxW = w
		}
	}
	colW := maxW + 2
	ncol := (s.cols - 1) / colW
	if ncol < 1 {
		ncol = 1
	}
	limit := 200
	shown := cs
	if len(shown) > limit {
		shown = shown[:limit]
	}
	var out []string
	nrow := (len(shown) + ncol - 1) / ncol
	for r := 0; r < nrow; r++ {
		var b strings.Builder
		for c := 0; c < ncol; c++ {
			i := c*nrow + r
			if i >= len(shown) {
				break
			}
			name := shown[i].show
			if shown[i].isDir {
				b.WriteString("\x1b[1;34m" + name + "\x1b[0m")
			} else {
				b.WriteString(name)
			}
			if c < ncol-1 {
				b.WriteString(strings.Repeat(" ", colW-width.String(name)))
			}
		}
		out = append(out, b.String())
	}
	if len(cs) > limit {
		out = append(out, "\x1b[2m… 외 "+strconv.Itoa(len(cs)-limit)+"개\x1b[0m")
	}
	return out
}
