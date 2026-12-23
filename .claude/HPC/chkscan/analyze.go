package main

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Ref 는 분석 화면의 한 줄과 그 값이 나온 코드 줄이다.
type Ref struct {
	Text    string
	Line    int
	Unknown bool
}

type Check struct {
	Item    string // first word after FAIL
	Target  string // files, or the command with its arguments
	Std     string // the condition that means OK
	Line    int    // line of the condition
	Unknown bool   // true when Std contains ?
	Msg     string // 이 체크가 출력하는 FAIL 문구. 여러 개면 줄바꿈으로 나눈다
}

type Analysis struct {
	Files, Cmds, Stds, Msgs []Ref
	Checks                  []Check
	Err                     string
}

const (
	hole     = "<값>"
	maxLoop  = 500
	maxSteps = 20000
	maxAlts  = 40
	maxDepth = 8
	maxCond  = 200
)

// ---------------------------------------------------------------- 조건식

// atom 은 더 나눌 수 없는 조건이다.
type atom struct {
	yes, no string // 참일 때와 거짓일 때의 표기
	tgt     []string
	bare    bool // 표기에 이름이 없다
	loop    bool // 몇 번 돌지 모르는 반복에 들어감: 표기하지 않는다
	line    int
}

// cond 는 조건식 트리다. op: 'a' 단일 조건, '&' '|' 결합, 't' 'f' 상수. 부정은 항상 atom 까지 내린다.
type cond struct {
	op   byte
	at   *atom
	neg  bool
	kids []*cond
	size int
	flag bool // 플래그 변수에서 나온 조건: FAIL 원인마다 나눠 적는다
}

var cTrue, cFalse = &cond{op: 't'}, &cond{op: 'f'}

func constant(b bool) *cond {
	if b {
		return cTrue
	}
	return cFalse
}

func newAtom(yes, no string, tgt []string, bare bool) *cond {
	return &cond{op: 'a', size: 1, at: &atom{yes: yes, no: no, tgt: tgt, bare: bare}}
}

// unknown 은 규칙이 없는 조건이다. 정상이 "거짓" 쪽이면 뒤에 "아님" 을 붙인다.
func unknown(text string, tgt []string) *cond {
	t := "?" + cut60(text)
	return newAtom(t, t+" 아님", tgt, false)
}

func not(c *cond) *cond {
	switch c.op {
	case 't':
		return cFalse
	case 'f':
		return cTrue
	}
	n := *c
	if c.op == 'a' {
		n.neg = !c.neg
		return &n
	}
	n.op = '&' + '|' - c.op
	n.kids = make([]*cond, len(c.kids))
	for i, k := range c.kids {
		n.kids[i] = not(k)
	}
	return &n
}

// eq 는 두 조건이 같은지 본다.
func eq(x, y *cond) bool {
	if x.op != y.op || x.at != y.at || x.neg != y.neg || len(x.kids) != len(y.kids) {
		return false
	}
	for i := range x.kids {
		if !eq(x.kids[i], y.kids[i]) {
			return false
		}
	}
	return true
}

// join 은 조건을 묶으면서 X 또는 (X 아님 그리고 Y) 같은 군더더기를 없앤다.
func join(op byte, cs ...*cond) *cond {
	unit, zero := byte('t'), byte('f')
	if op == '|' {
		unit, zero = zero, unit
	}
	var in, out []*cond
	size := 0
	for _, c := range cs {
		if c.op == op {
			in = append(in, c.kids...)
		} else if c.op != unit {
			in = append(in, c)
		}
	}
next:
	for i, c := range in {
		if c.op == zero {
			return c
		}
		inv := not(c)
		for j, o := range in {
			if i == j {
				continue
			}
			if eq(o, inv) {
				return constant(op == '|')
			}
			if eq(o, c) && j < i {
				continue next
			}
			if c.op == 'a' {
				continue
			}
			for k, x := range c.kids {
				if eq(o, x) { // 이미 있는 조건에 포함된다
					continue next
				}
				if eq(o, inv.kids[k]) {
					rest := append(append([]*cond{}, c.kids[:k]...), c.kids[k+1:]...)
					all := append([]*cond{}, in...)
					all[i] = join(c.op, rest...)
					return join(op, all...)
				}
			}
		}
		out = append(out, c)
		size += c.size
	}
	switch {
	case len(out) == 0:
		return constant(op == '&')
	case len(out) == 1:
		return out[0]
	case size > maxCond:
		return unknown("조건이 너무 많음", nil)
	}
	return &cond{op: op, kids: out, size: size}
}

// walk 는 단일 조건을 차례로 본다.
func (c *cond) walk(f func(*atom)) {
	if c.op == 'a' {
		f(c.at)
	}
	for _, k := range c.kids {
		k.walk(f)
	}
}

func (c *cond) targets() (out []string) {
	c.walk(func(t *atom) { out = appendNew(out, t.tgt...) })
	return out
}

func (c *cond) line() (ln int) {
	c.walk(func(t *atom) {
		if ln == 0 {
			ln = t.line
		}
	})
	return ln
}

// asFlag 는 플래그 변수에서 나온 조건이라고 표시한다.
func (c *cond) asFlag() *cond {
	n := *c
	n.flag = true
	return &n
}

// noLoop 는 반복에 들어간다는 조건을 unit 으로 바꿔 없앤다.
func (c *cond) noLoop(unit *cond) *cond {
	if c.op == 'a' && c.at.loop {
		return unit
	}
	if len(c.kids) == 0 {
		return c
	}
	ks := make([]*cond, len(c.kids))
	for i, k := range c.kids {
		ks[i] = k.noLoop(constant(c.op == '&'))
	}
	n := *join(c.op, ks...)
	n.flag = c.flag
	return &n
}

// render 는 조건을 적는다. withTgt 면 조건 앞에 대상을 붙인다.
func (c *cond) render(withTgt bool) string {
	if c.op == 'a' {
		s := c.at.yes
		if c.neg {
			s = c.at.no
		}
		if withTgt && !strings.HasPrefix(s, "?") && len(c.at.tgt) > 0 {
			s = strings.Join(c.at.tgt, ", ") + ": " + s
		}
		return s
	}
	var parts []string
	for _, k := range c.kids {
		s := k.render(withTgt)
		if k.op != 'a' {
			s = "(" + s + ")"
		}
		parts = appendNew(parts, s)
	}
	if c.op == '&' {
		return strings.Join(parts, " 그리고 ")
	}
	return strings.Join(parts, " 또는 ")
}

// ---------------------------------------------------------------- 값과 상태

// val 은 단어 하나를 푼 결과다. known 이면 text 가 값이고, 아니면 text 는 <값> 이 든 틀이다.
type val struct {
	text     string
	known    bool
	more     bool // 개수를 센 값: text 이상
	raw      string
	src      *source
	status   *cond // $?
	multi    []alt // 경로에 따라 값이 다른 변수
	pre, suf string
	glob     bool
	def      *string // ${v:-def}
}

func lit(s string) val { return val{text: s, known: true, raw: s} }

func (v val) pure() bool { return v.pre+v.suf == "" }

func (v val) same(o val) bool {
	return v.known == o.known && v.text == o.text && v.more == o.more && v.src == o.src && v.status == o.status && (v.known || v.src != nil || v.raw == o.raw)
}

func (v val) targets() []string {
	switch {
	case v.src != nil:
		return v.src.targets
	case v.status != nil:
		return v.status.targets()
	case !v.known && v.raw != "":
		return []string{"?" + v.raw}
	}
	return nil
}

// alt 는 변수가 가질 수 있는 값 하나와 그 값이 되는 조건이다.
type alt struct {
	v    val
	when *cond
}

// frame 은 지금 코드에 오기까지의 조건 하나다.
type frame struct {
	c    *cond
	line int
	ok   bool     // 반대쪽이 정상이다
	msgs []string // 갈래마다 반드시 출력하는 결과 (FAIL, OK, INFO, "", 갈 수 없으면 "-")
	idx  int
}

// others 는 다른 갈래가 모두 msg 를 출력하는지 본다.
func (f frame) others(msg string) bool {
	n := 0
	for j, m := range f.msgs {
		if j == f.idx || m == "-" {
			continue
		}
		if m != msg {
			return false
		}
		n++
	}
	return n > 0
}

const ( // 끝나는 범위
	deadFn = 1 + iota
	deadLoop
	deadExit
)

type exitRec struct {
	c     *cond // 결과 표기에 쓰는 조건: FAIL 을 따로 출력한 앞 갈래는 뺀다
	full  *cond // 실제로 여기까지 오는 조건
	env   map[string][]alt
	brk   bool
	kind  string // 그때까지 출력한 결과, 오류 종료는 "ERR"
	level int
	line  int
}

type pending struct {
	item   string
	msg    string
	frames []frame
	line   int
	site   uint
}

type analyzer struct {
	src     string
	env     map[string][]alt
	funcs   map[string]*syntax.FuncDecl
	called  map[string]bool
	written map[string]bool // 스크립트가 만든 파일
	path    []frame
	exits   []exitRec
	msg     string
	dead    int
	last    *cond
	depth   int
	steps   int
	argv    []val            // "$@", 모르면 nil
	saved   map[string][]alt // 함수를 나갈 때 되돌릴 변수
	pend    []pending
	sites   map[uint]bool
	res     Analysis
}

// ---------------------------------------------------------------- 진입점

var rePathText = regexp.MustCompile(`(?:^|[\s"'=<>(\x60])(/[A-Za-z0-9._*+@/-]+)`)

// Analyze 는 스크립트를 실행하지 않고 코드만 읽어 확인 대상과 기준을 찾는다.
func Analyze(src string, env map[string]string) (res Analysis) {
	defer func() {
		if r := recover(); r != nil {
			res = Analysis{Err: fmt.Sprint("분석 오류: ", r), Files: filesByText(src)}
		}
	}()
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil {
		ln, text := uint(0), err.Error()
		var pe syntax.ParseError
		var le syntax.LangError
		if errors.As(err, &pe) {
			ln, text = pe.Pos.Line(), pe.Text
		} else if errors.As(err, &le) {
			ln = le.Pos.Line()
		}
		return Analysis{Err: fmt.Sprintf("문법 오류 %d행: %s", ln, text), Files: filesByText(src)}
	}
	a := &analyzer{src: src, env: map[string][]alt{}, funcs: map[string]*syntax.FuncDecl{},
		called: map[string]bool{}, written: map[string]bool{}, sites: map[uint]bool{}}
	for k, v := range env {
		a.set(k, lit(v))
	}
	var names []string
	syntax.Walk(f, func(n syntax.Node) bool {
		if fd, ok := n.(*syntax.FuncDecl); ok {
			names = appendNew(names, fd.Name.Value)
			a.funcs[fd.Name.Value] = fd
		}
		return true
	})
	a.runList(f.Stmts)
	for _, n := range names {
		if !a.called[n] {
			a.path, a.exits, a.dead, a.msg = nil, nil, 0, ""
			a.callFn(n, nil)
		}
	}
	for _, p := range a.pend {
		a.finish(p)
	}
	a.missed(f)
	if a.steps > maxSteps { // 빠진 점검이 있다는 것을 화면에 보인다
		a.addCheck(Check{Std: "?스크립트가 커서 일부만 분석", Line: 1})
	}
	a.commands(f)
	for _, c := range a.res.Checks {
		a.res.Stds = addRef(a.res.Stds, Ref{c.Std, c.Line, c.Unknown})
	}
	for _, r := range [][]Ref{a.res.Files, a.res.Cmds, a.res.Msgs} {
		sort.SliceStable(r, func(i, j int) bool { return r[i].Line < r[j].Line })
	}
	return a.res
}

func filesByText(src string) []Ref {
	var out []Ref
	for i, l := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		for _, m := range rePathText.FindAllStringSubmatch(l, -1) {
			if isFile(m[1]) && !stdBin(m[1]) {
				out = addRef(out, Ref{Text: m[1], Line: i + 1})
			}
		}
	}
	return out
}

// ---------------------------------------------------------------- 결과 만들기

func (a *analyzer) addCheck(c Check) {
	c.Unknown = strings.Contains(c.Std, "?")
	for i, o := range a.res.Checks {
		if o.Item == c.Item && o.Target == c.Target && o.Std == c.Std {
			a.res.Checks[i].Msg = strings.Join(appendNew(strings.Split(o.Msg, "\n"), c.Msg), "\n")
			return
		}
	}
	a.res.Checks = append(a.res.Checks, c)
}

// finish 는 FAIL 출력 하나를 정상 조건으로 바꾼다.
func (a *analyzer) finish(p pending) {
	var fs []frame
	for _, f := range p.frames {
		if f.c = f.c.noLoop(cTrue); f.c.op == 't' {
			continue
		}
		if f.c.op == 'f' {
			return
		}
		fs = append(fs, f)
	}
	a.sites[p.site] = true
	if len(fs) == 0 {
		a.addCheck(Check{Item: p.item, Std: "?조건 없음", Line: p.line, Msg: p.msg})
		return
	}
	near, outer := fs[len(fs)-1], fs[:len(fs)-1]
	if near.c.flag && near.c.op == '|' { // 플래그를 세운 곳마다 한 줄
		var kids []*cond
		for _, k := range near.c.kids { // 나중에 세운 것이 앞에 있다
			kids = append([]*cond{k}, kids...)
		}
		sort.SliceStable(kids, func(i, j int) bool { return kids[i].line() < kids[j].line() })
		for _, k := range kids {
			p.frames = append(append([]frame{}, outer...), frame{c: k, line: k.line()})
			a.finish(p)
		}
		return
	}
	var alts, guards []*cond
	for _, f := range outer {
		switch {
		case f.others("FAIL"): // 반대쪽은 따로 한 줄이 된다
		case f.ok || f.others("OK"):
			alts = append(alts, not(f.c))
		default:
			guards = append(guards, f.c)
		}
	}
	ok, guard := join('|', append(alts, not(near.c))...), join('&', guards...)
	if ok.op == 't' || guard.op == 'f' { // 앞 조건과 모순이라 갈 수 없다
		return
	}
	tgt := strings.Join(ok.targets(), ", ")
	std := ok.render(len(ok.targets()) > 1)
	if ok.op == 'f' {
		std = "?조건 없음"
	}
	if guard.op != 't' {
		same := strings.Join(guard.targets(), ", ") == tgt
		s := guard.render(!same)
		if same && guard.op == 'a' && guard.at.bare {
			s = "대상 " + s
		}
		std += " (조건: " + s + ")"
	}
	if near.c.flag || near.line == 0 {
		near.line = near.c.line()
	}
	a.addCheck(Check{Item: p.item, Target: tgt, Std: std, Line: near.line, Msg: p.msg})
}

// missed 는 흐름을 따라가며 못 잡은 FAIL 출력을 ? 로라도 남긴다.
func (a *analyzer) missed(f *syntax.File) {
	syntax.Walk(f, func(n syntax.Node) bool {
		x, ok := n.(*syntax.CallExpr)
		if !ok || len(x.Args) == 0 || a.sites[x.Pos().Offset()] {
			return true
		}
		if c := x.Args[0].Lit(); c != "echo" && c != "printf" {
			return true
		}
		t := reEcho.ReplaceAllString(a.text(n), "")
		t = strings.NewReplacer(`"`, "", "'", "").Replace(reAnsi.ReplaceAllString(t, ""))
		if m := reStatus.FindStringSubmatch(t); m != nil && m[1] == "FAIL" {
			it := itemOf(t)
			if strings.ContainsAny(it, "$`") {
				it = "?"
			}
			msg := "" // printf 의 문구는 알 수 없다
			if x.Args[0].Lit() == "echo" {
				msg = strings.TrimSpace(reExpand.ReplaceAllString(t, hole))
			}
			a.addCheck(Check{Item: it, Std: "?조건 확인 필요", Line: line(n), Msg: msg})
		}
		return true
	})
}

func addRef(rs []Ref, r Ref) []Ref {
	for i, o := range rs {
		if o.Text == r.Text {
			rs[i].Line = min(r.Line, o.Line)
			return rs
		}
	}
	return append(rs, r)
}

func appendNew(out []string, in ...string) []string {
next:
	for _, s := range in {
		for _, o := range out {
			if o == s {
				continue next
			}
		}
		out = append(out, s)
	}
	return out
}

func cut60(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		return string(r[:60])
	}
	return s
}

func (a *analyzer) text(n syntax.Node) string {
	i, j := int(n.Pos().Offset()), int(n.End().Offset())
	if i < 0 || j > len(a.src) || i >= j {
		return ""
	}
	return a.src[i:j]
}

func line(n syntax.Node) int { return int(n.Pos().Line()) }

// ---------------------------------------------------------------- 파일과 명령 목록

var reBadPath = regexp.MustCompile(`[\s:;|&<>"'$(){}\\^,]`)

func isFile(p string) bool {
	return len(p) > 1 && p[0] == '/' && !reBadPath.MatchString(p) && p != "/dev/null" &&
		p != "/dev/tty" && !strings.HasPrefix(p, "/dev/std") && !strings.HasPrefix(p, "/dev/fd")
}

func stdBin(p string) bool {
	switch p[:strings.LastIndexByte(p, '/')+1] {
	case "/bin/", "/sbin/", "/usr/bin/", "/usr/sbin/":
		return true
	}
	return false
}

func cmdName(s string) string {
	if stdBin(s) {
		return s[strings.LastIndexByte(s, '/')+1:]
	}
	return s
}

func (a *analyzer) addFile(p string, ln int) {
	if isFile(p) {
		a.res.Files = addRef(a.res.Files, Ref{Text: p, Line: ln})
	}
}

// fileTarget 은 읽는 파일을 등록하고 확인 대상 이름을 준다.
func (a *analyzer) fileTarget(v val, ln int) string {
	if !v.known {
		if strings.Contains(v.raw, "/") {
			a.res.Files = addRef(a.res.Files, Ref{Text: "?" + v.raw, Line: ln, Unknown: true})
		}
		return "?" + v.raw
	}
	a.addFile(v.text, ln)
	if a.written[v.text] { // 원래 출처를 모른다
		return "?" + v.text
	}
	return v.text
}

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var builtins = wordSet(`. : [ [[ alias bg bind break builtin caller cd command compgen complete continue
	declare dirs disown echo enable eval exec exit export false fc fg getopts hash help history jobs kill let local
	logout mapfile popd printf pushd pwd read readarray readonly return set shift shopt source suspend test times
	trap true type typeset ulimit umask unalias unset wait`)

var readers = wordSet("cat grep egrep fgrep awk gawk sed head tail cut tr sort uniq wc")

// unwrap 은 sudo, timeout 처럼 다른 명령을 감싸는 명령을 벗긴다.
func unwrap(args []*syntax.Word) []*syntax.Word {
	for len(args) > 1 && !strings.HasPrefix(args[1].Lit(), "-") {
		switch n := cmdName(args[0].Lit()); {
		case n == "sudo" || n == "nohup" || n == "command":
			args = args[1:]
		case n == "timeout" && len(args) > 2:
			args = args[2:]
		default:
			return args
		}
	}
	return args
}

func (a *analyzer) commands(f *syntax.File) {
	var rows []Ref // 줄마다 하나
	add := func(ln int, t string, unk bool) {
		for i := range rows {
			if r := &rows[i]; r.Line == ln {
				if !strings.Contains(", "+r.Text+", ", ", "+t+", ") {
					r.Text += ", " + t
				}
				r.Unknown = r.Unknown || unk
				return
			}
		}
		rows = append(rows, Ref{t, ln, unk})
	}
	syntax.Walk(f, func(n syntax.Node) bool {
		c, ok := n.(*syntax.CallExpr)
		if !ok || len(c.Args) == 0 {
			return true
		}
		args := unwrap(c.Args)
		name, ok := literal(args[0])
		if !ok {
			t := strings.Trim(a.text(args[0]), `"`)
			if v := ident(args[0]); v != "" {
				t = "$" + v
			}
			add(line(c), "?"+cut60(t), true)
			return true
		}
		name = cmdName(strings.ReplaceAll(name, `\`, ""))
		if name == "" || builtins[name] || a.funcs[name] != nil {
			return true
		}
		switch name {
		case "systemctl", "sysctl", "getenforce", "rpm", "chkconfig", "service":
			for _, w := range args[1:] {
				if s, ok := literal(w); ok {
					name += " " + s
				}
			}
		}
		add(line(c), name, false)
		return true
	})
	for _, r := range rows {
		a.res.Cmds = addRef(a.res.Cmds, r)
	}
}

// ---------------------------------------------------------------- 변수

func (a *analyzer) set(name string, v val) {
	if v.def != nil { // v=${v:-0}
		v = val{text: hole, raw: v.raw}
	}
	if v.multi != nil && v.pure() {
		a.env[name] = v.multi
		return
	}
	v.multi, v.def = nil, nil
	a.env[name] = []alt{{v, cTrue}}
}

func (a *analyzer) lookup(name string) val {
	alts := a.env[name]
	switch len(alts) {
	case 0:
		return val{text: hole, raw: "$" + name}
	case 1:
		v := alts[0].v
		if v.raw == "" || strings.HasPrefix(v.raw, "$(") || strings.HasPrefix(v.raw, "`") {
			v.raw = "$" + name
		}
		return v
	}
	return val{text: hole, raw: "$" + name, multi: alts}
}

func unescape(s string, quoted bool) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (!quoted || strings.IndexByte("$`\"\\\n", s[i+1]) >= 0) {
			i++
			if s[i] == '\n' {
				continue
			}
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] && strings.Count(s, s[:1]) == 2 {
		return s[1 : len(s)-1]
	}
	return s
}

func hasGlob(s string) bool { return strings.ContainsAny(s, "*?[") }

func (a *analyzer) word(w *syntax.Word) val {
	if w == nil {
		return lit("")
	}
	var ps []val
	var add func(parts []syntax.WordPart, quoted bool)
	add = func(parts []syntax.WordPart, quoted bool) {
		for _, p := range parts {
			v := val{text: hole, raw: a.text(p)}
			switch x := p.(type) {
			case *syntax.Lit:
				v = lit(unescape(x.Value, quoted))
				v.glob = !quoted && hasGlob(x.Value)
			case *syntax.SglQuoted:
				v = lit(x.Value)
			case *syntax.DblQuoted:
				add(x.Parts, true)
				continue
			case *syntax.ParamExp:
				v = a.param(x)
				v.glob = !quoted && v.known && hasGlob(v.text)
			case *syntax.CmdSubst:
				v = a.subst(x)
			case *syntax.ArithmExp:
				if n := a.arith(x.X); n.known {
					v = n
				}
				if x.X != nil {
					a.arithSet(x.X)
				}
			}
			ps = append(ps, v)
		}
	}
	add(w.Parts, false)
	if len(ps) == 1 {
		return ps[0]
	}
	out := val{known: true, raw: unquote(a.text(w))}
	var in val // 못 푼 부분
	unk := 0
	for _, p := range ps {
		if p.more { // 정확한 수를 모른다
			p.known, p.text = false, hole
		}
		out.text += p.text
		out.glob = out.glob || p.glob
		if !p.known {
			unk++
			p.pre = out.suf + p.pre
			in, out.suf = p, p.suf
		} else {
			out.suf += p.text
		}
	}
	out.known = unk == 0
	if unk == 1 {
		out.src, out.status, out.multi, out.pre, out.def = in.src, in.status, in.multi, in.pre, in.def
	} else {
		out.suf = ""
	}
	return out
}

func (a *analyzer) param(x *syntax.ParamExp) val {
	bad := val{text: hole, raw: a.text(x)}
	if x.Param == nil || x.Excl || x.Length || x.Width || x.Slice != nil || x.Names != 0 || x.Repl != nil || x.Index != nil {
		return bad
	}
	if x.Param.Value == "?" {
		return val{text: hole, raw: "$?", status: a.last}
	}
	v := a.lookup(x.Param.Value)
	if x.Exp == nil {
		return v
	}
	d := a.word(x.Exp.Word)
	if x.Exp.Op == syntax.AssignUnset || x.Exp.Op == syntax.AssignUnsetOrNull { // ${v:=5} 는 변수도 바꾼다
		a.env[x.Param.Value] = nil
	}
	switch {
	case x.Exp.Op != syntax.DefaultUnset && x.Exp.Op != syntax.DefaultUnsetOrNull:
		return bad
	case v.src != nil && d.known:
		v.def = &d.text
		return v
	case v.known && v.text != "":
		return v
	}
	return bad
}

// ident 는 x 가 변수 하나일 때 그 이름이다. (( )) 안에서는 $ 가 없어도 변수다.
func ident(x syntax.Node) string {
	w, ok := x.(*syntax.Word)
	if !ok || w == nil || len(w.Parts) != 1 {
		return ""
	}
	p := w.Parts[0]
	if q, ok := p.(*syntax.DblQuoted); ok && len(q.Parts) == 1 {
		p = q.Parts[0]
	}
	switch p := p.(type) {
	case *syntax.Lit:
		if syntax.ValidName(p.Value) {
			return p.Value
		}
	case *syntax.ParamExp:
		if p.Param != nil && p.Exp == nil && p.Index == nil && p.Repl == nil && p.Slice == nil && !p.Length && !p.Excl {
			return p.Param.Value
		}
	}
	return ""
}

func (a *analyzer) arith(x syntax.ArithmExpr) val {
	switch x := x.(type) {
	case *syntax.Word:
		if n := ident(x); n != "" {
			return a.lookup(n)
		}
		return a.word(x)
	case *syntax.ParenArithm:
		return a.arith(x.X)
	}
	if x == nil {
		return val{text: hole}
	}
	return val{text: hole, raw: a.text(x)}
}

// reIncr 은 n=$((n+1)), n++, n+=1 처럼 개수를 세는 대입이다.
var reIncr = regexp.MustCompile(`\b(\w+)(?:\+\+|\+=[1-9]\d*\b|=\$\(\( *\$?(\w+) *\+ *[1-9]\d* *\)\))`)

// counted 는 n 이 개수를 세는 대입이면 그 변수 이름을 준다.
func (a *analyzer) counted(n syntax.Node) string {
	t := a.text(n)
	m := reIncr.FindStringSubmatch(t)
	if m == nil || m[0] != t || m[2] != "" && m[2] != m[1] {
		return ""
	}
	return m[1]
}

// bump 는 개수를 세는 변수를 늘린다. 반복 때문에 정확한 수는 알 수 없어 "1 이상" 으로 둔다.
func (a *analyzer) bump(name string) {
	var out []alt
	for _, x := range a.env[name] {
		if n, err := strconv.Atoi(x.v.text); !x.v.known || err != nil || n < 0 {
			a.env[name] = nil
			return
		}
		v := lit("1")
		v.more, v.raw = true, "$"+name
		out = addAlt(out, alt{v, x.when})
	}
	a.env[name] = out
}

// addAlt 는 같은 값이면 조건을 합친다.
func addAlt(out []alt, x alt) []alt {
	for i, o := range out {
		if o.v.same(x.v) {
			out[i].when = join('|', o.when, x.when)
			return out
		}
	}
	return append(out, x)
}

func (a *analyzer) assign(as *syntax.Assign) *cond {
	if as.Name == nil {
		return cTrue
	}
	name, ln := as.Name.Value, line(as)
	if as.Naked || as.Index != nil || as.Array != nil {
		a.env[name] = nil
		return cTrue
	}
	if a.counted(as) != "" && !as.Append { // n+=1 은 문자열을 잇는다
		a.bump(name)
		return cTrue
	}
	v := a.word(as.Value)
	if as.Append {
		o := a.lookup(name)
		if o.known && v.known && !o.more {
			v = lit(o.text + v.text)
		} else {
			v = val{text: o.text + v.text, raw: "$" + name}
		}
	}
	if v.known && !stdBin(v.text) {
		a.addFile(v.text, ln)
	}
	a.set(name, v)
	c := cTrue
	if as.Value != nil {
		syntax.Walk(as.Value, func(n syntax.Node) bool {
			cs, ok := n.(*syntax.CmdSubst)
			if ok {
				c = unknown(a.text(cs), nil)
				if len(cs.Stmts) == 1 {
					c = a.status(cs.Stmts[0])
				}
			}
			return !ok
		})
	}
	return c
}

// ---------------------------------------------------------------- $(...) 의 출처

// source 는 $(...) 로 얻은 값의 출처다.
type source struct {
	targets []string
	keys    []string // 찾는 이름
	pats    []string // grep/awk 패턴 원문
	keyCol  int      // awk $N=="이름" 의 N
	unclean bool     // keys 가 단순한 이름이 아니다
	reader  bool     // 파일 내용을 읽는다
	part    bool     // 줄의 일부만 뽑았다
	field   string   // 표시할 열
	row     string
	count   bool // 줄 수
	opaque  bool // 값이 어떻게 변했는지 모른다
	note    string
	trim    string // 뺀 주석: 줄 수를 셀 때만 적는다
	rhs     string // 기준값으로 쓰였을 때 ? 뒤에 적을 명령
}

func (a *analyzer) subst(x *syntax.CmdSubst) val {
	s := &source{}
	if a.steps++; a.steps > maxSteps {
		return val{text: hole, raw: a.text(x)}
	}
	if len(x.Stmts) == 1 {
		st := flat(x.Stmts[0])
		for i, p := range st {
			a.stage(s, p, i == 0)
		}
		if len(st) > 1 {
			s.rhs = cut60(a.text(x.Stmts[0]))
		}
	} else {
		s.opaque, s.rhs = true, cut60(a.text(x))
		a.touch(x)
	}
	return val{text: hole, raw: a.text(x), src: s}
}

// flat 은 파이프를 단계로 나눈다.
func flat(s *syntax.Stmt) []*syntax.Stmt {
	if b, ok := s.Cmd.(*syntax.BinaryCmd); ok && (b.Op == syntax.Pipe || b.Op == syntax.PipeAll) {
		return append(flat(b.X), flat(b.Y)...)
	}
	return []*syntax.Stmt{s}
}

// touch 는 뜻을 못 푸는 코드에서 파일만 모은다.
func (a *analyzer) touch(n syntax.Node) {
	syntax.Walk(n, func(n syntax.Node) bool {
		if c, ok := n.(*syntax.CallExpr); ok && a.steps < maxSteps {
			a.steps++
			a.callFiles(c)
		}
		return true
	})
}

// callFiles 는 명령 인자에 있는 절대 경로를 모은다. grep 패턴이나 awk 프로그램은 뺀다.
func (a *analyzer) callFiles(c *syntax.CallExpr) {
	args := unwrap(c.Args)
	if len(args) == 0 {
		return
	}
	name, vs := cmdName(a.word(args[0]).text), a.words(args[1:])
	if name == "echo" || name == "printf" {
		return
	}
	if readers[name] {
		vs = parseArgs(name, vs).files
	}
	for _, v := range vs {
		if v.known {
			a.addFile(v.text, line(c))
		}
	}
}

func (a *analyzer) words(ws []*syntax.Word) []val {
	out := []val{}
	for _, w := range ws {
		if vs, ok := a.allArgs(w); ok {
			out = append(out, vs...)
			continue
		}
		out = append(out, a.word(w))
	}
	return out
}

// cmdText 는 명령과 인자를 풀어 적는다. 못 푼 인자가 있으면 ? 를 앞에 붙인다.
func (a *analyzer) cmdText(args []*syntax.Word) string {
	out, q := "", ""
	for i, w := range args {
		v := a.word(w)
		t := v.text
		if !v.known || v.more {
			q, t = "?", v.raw
		} else if t == "" || strings.ContainsAny(t, " \t\n") {
			t = a.text(w)
		} else if i == 0 {
			t = cmdName(t)
		}
		out += " " + t
	}
	return q + strings.Join(strings.Fields(out), " ")
}

type opts struct {
	flags string            // 값이 없는 옵션
	val   map[string]string // 값이 있는 옵션
	prog  string            // 패턴이나 프로그램
	files []val
	bad   bool
}

// parseArgs 는 텍스트 명령의 인자를 옵션, 패턴, 파일로 나눈다.
func parseArgs(name string, args []val) opts {
	o := opts{val: map[string]string{}}
	with := map[string]string{"grep": "efmABC", "egrep": "efmABC", "fgrep": "efmABC", "awk": "Fvf", "gawk": "Fvf",
		"sed": "ef", "head": "nc", "tail": "nc", "cut": "dfcb", "sort": "ktoS"}[name]
	prog := strings.Contains(with, "ef") || strings.Contains(with, "Fvf") // 첫 인자가 패턴이다
	for i := 0; i < len(args); i++ {
		v := args[i]
		if !v.known || len(v.text) < 2 || v.text[0] != '-' {
			if prog {
				o.prog, prog = v.text, false
				o.bad = o.bad || !v.known
			} else {
				o.files = append(o.files, v)
			}
			continue
		}
		if v.text[1] == '-' {
			o.bad = o.bad || !strings.HasPrefix(v.text, "--color")
			continue
		}
		for j := 1; j < len(v.text); j++ {
			k := v.text[j : j+1]
			if !strings.Contains(with, k) {
				o.flags += k
				continue
			}
			arg := lit(v.text[j+1:])
			if arg.text == "" && i+1 < len(args) {
				i++
				arg = args[i]
			}
			o.bad = o.bad || !arg.known
			if k == "e" {
				o.bad = o.bad || !prog // -e 가 두 개
				o.prog, prog = arg.text, false
			} else {
				o.val[k] = arg.text
			}
			break
		}
	}
	return o
}

// stage 는 파이프 한 단계를 출처 기록에 반영한다.
func (a *analyzer) stage(s *source, st *syntax.Stmt, first bool) {
	ln, in := line(st), ""
	for _, r := range st.Redirs {
		if r.Op == syntax.RdrIn {
			in = a.fileTarget(a.word(r.Word), ln)
		}
	}
	if st.Cmd == nil && in != "" && first { // $(< file)
		s.targets, s.reader, s.rhs = []string{in}, true, in
		return
	}
	c, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || len(c.Args) == 0 || st.Negated {
		s.opaque, s.rhs = true, cut60(a.text(st))
		a.touch(st)
		return
	}
	args := unwrap(c.Args)
	nv := a.word(args[0])
	name := cmdName(nv.text)
	a.callFiles(c)
	if first {
		s.rhs = name
		if !nv.known {
			s.rhs = nv.raw
		} else if t := cut60(a.cmdText(args)); !strings.HasPrefix(t, "?") {
			s.rhs = t
		}
	}
	if !readers[name] {
		if first {
			s.targets = []string{a.cmdText(args)}
			if a.funcs[name] != nil { // 스크립트 안의 함수는 외부에서 모른다
				s.targets[0] = "?" + strings.TrimPrefix(s.targets[0], "?")
			}
			s.opaque = !nv.known || a.funcs[name] != nil || name == "echo" || name == "printf" || name == "expr" || name == "bc"
		} else {
			s.opaque = true
		}
		return
	}
	o := parseArgs(name, a.words(args[1:]))
	if first {
		s.reader = true
		for _, f := range o.files {
			s.targets = appendNew(s.targets, a.fileTarget(f, ln))
		}
		if len(o.files) == 0 && in != "" {
			s.targets = []string{in}
		}
		s.opaque = len(s.targets) == 0
	}
	if o.bad || !s.apply(name, o) {
		s.opaque = true
	}
}

const reBlank = `(?:\[\[:(?:space|blank):\]\]|\\s|\[ \\t\]| )`

var (
	reComment = regexp.MustCompile(`^(?:[\^$#;|()\\*+?]|` + reBlank + `)*$`)
	reKeyPre  = regexp.MustCompile(`^(?:\^|\\<|\\b|` + reBlank + `\*?)+`)
	reKeySuf  = regexp.MustCompile(`(?:\.\*|\\>|\\b|[=:]|` + reBlank + `(?:\*|\\?\+)?)+$`)
	reKey     = regexp.MustCompile(`^[#/A-Za-z_\p{Hangul}][-\w.#/ \p{Hangul}]*$`)
	reDigits  = regexp.MustCompile(`^\d+$`)
	reAwk     = regexp.MustCompile(`^\s*([^{}]*?)\s*(?:\{\s*print\s*(?:\$(\w+))?\s*(?:;\s*(?:exit)?\s*;?)?\s*\})?\s*$`)
	reAwkEq   = regexp.MustCompile(`^\$(\w+) *== *(?:"([^"]*)"|(\d+))$`)
	reAwkRe   = regexp.MustCompile(`^(!|\$\w+ *!?~)? *\(?/((?:[^/\\]|\\.)+)/\)?$`)
	reSedDel  = regexp.MustCompile(`^/((?:[^/\\]|\\.)+)/d$`)
	reSedCut  = regexp.MustCompile(`^s([/|,#])(["'%]|\[["'\\]+\]|` + reBlank + `[*+]?)([/|,#])([/|,#])g?$`)
	keyDots   = strings.NewReplacer(`\.`, ".", `\-`, "-", `\/`, "/", `\_`, "_")
)

// find 는 패턴으로 줄을 고른다. 정규식 장식을 떼어 설정 이름만 남긴다.
func (s *source) find(pat string) {
	k := keyDots.Replace(reKeySuf.ReplaceAllString(reKeyPre.ReplaceAllString(pat, ""), ""))
	s.unclean = s.unclean || !reKey.MatchString(k)
	s.keys, s.pats = append(s.keys, k), append(s.pats, pat)
}

// skip 은 grep -v 처럼 줄을 빼는 단계다. 주석을 빼는 것은 적지 않는다.
func (s *source) skip(pat string) {
	n := `"` + pat + `" 제외`
	if !reComment.MatchString(pat) && pat != "grep" {
		s.addNote(n)
	} else if len(s.pats) == 0 {
		s.trim += " (" + n + ")"
	}
}

func (s *source) addNote(n string) {
	if !strings.Contains(s.note, n) {
		s.note += " (" + n + ")"
	}
}

// pick 은 n 번째 열을 뽑는 단계다. 이름만으로 어느 값인지 모를 때는 열 번호도 적는다.
func (s *source) pick(n, delim string) bool {
	ws := strings.Trim(delim, " \t") == "" || delim == `\t`
	if s.count || s.part {
		return n == "1" && (ws || delim == "%")
	}
	s.part = true
	plain, keyed := ws || delim == "=" || delim == ":", len(s.keys) > 0
	if keyed && n == "1" && plain && strings.HasPrefix(s.pats[0], "^") {
		return false // 값이 아니라 이름을 뽑았다
	}
	num, _ := strconv.Atoi(n)
	switch {
	case delim == "=" && n != "1" && keyed:
		return true
	case keyed && s.reader && plain && n != "1" && (s.keyCol > 0 && num == s.keyCol+1 || s.keyCol == 0 && num == 2):
		return true
	}
	s.field = n + "열"
	if n == "NF" {
		s.field = "마지막 열"
	}
	if !plain {
		s.field = "'" + delim + "' 구분 " + s.field
	}
	return true
}

// apply 는 텍스트 명령 하나를 반영한다. 뜻을 모르면 false 다.
func (s *source) apply(name string, o opts) bool {
	has := func(f string) bool { return strings.ContainsAny(o.flags, f) }
	switch name {
	case "cat":
		return o.flags == ""
	case "wc":
		ok := o.flags == "l" && !s.count
		s.count = true
		return ok
	case "head", "tail":
		if o.val["n"] != "1" && o.flags != "1" {
			return false
		}
		if len(s.keys) == 0 && !s.count {
			ok := s.row == ""
			s.row = map[string]string{"head": "첫 행", "tail": "마지막 행"}[name]
			return ok
		}
		return true
	case "tr": // 공백이나 따옴표를 지우는 것은 같은 값으로 본다
		set := ""
		for _, f := range o.files {
			set += f.text
		}
		return strings.Trim(o.flags, "ds") == "" && strings.Trim(strings.ReplaceAll(set, "[:space:]", ""), " \"'%") == ""
	case "cut":
		f, d := o.val["f"], o.val["d"]
		if d == "" {
			d = "\t"
		}
		return reDigits.MatchString(f) && o.flags == "" && s.pick(f, d)
	case "grep", "egrep", "fgrep":
		if s.count || has("lLno") || o.prog == "" || o.val["f"]+o.val["A"]+o.val["B"]+o.val["C"] != "" {
			return false
		}
		if has("v") {
			s.skip(o.prog)
		} else {
			s.find(o.prog)
			if has("i") {
				s.addNote("대소문자 무시")
			}
		}
		s.count = has("c")
		return true
	case "sed":
		for _, p := range strings.Split(o.prog, ";") {
			p = strings.TrimSpace(p)
			if m := reSedDel.FindStringSubmatch(p); m != nil {
				s.skip(m[1])
			} else if !reSedCut.MatchString(p) {
				return false
			}
		}
		return strings.Trim(o.flags, "rE") == ""
	case "awk", "gawk":
		return !s.count && o.val["v"]+o.val["f"] == "" && s.awk(o.prog, o.val["F"])
	}
	return false
}

func (s *source) awk(p, fs string) bool {
	m := reAwk.FindStringSubmatch(p)
	if m == nil || strings.Contains(m[1], "||") {
		return false
	}
	for _, c := range strings.Split(m[1], "&&") {
		c = strings.TrimSpace(c)
		if x := reAwkEq.FindStringSubmatch(c); x != nil {
			k := x[2]
			if !reKey.MatchString(k) {
				s.unclean, k = true, c
			}
			s.keys, s.pats = append(s.keys, k), append(s.pats, k)
			s.keyCol, _ = strconv.Atoi(x[1])
		} else if x := reAwkRe.FindStringSubmatch(c); x != nil {
			if strings.Contains(x[1], "!") {
				s.skip(x[2])
			} else {
				s.find(x[2])
			}
		} else if c != "" && c != "NF" {
			return false
		}
	}
	if f := m[2]; f != "" && f != "0" {
		return (f == "NF" || reDigits.MatchString(f)) && (s.keyCol == 0 || f != strconv.Itoa(s.keyCol)) && (len(fs) < 2 || fs == `\t`) && s.pick(f, fs)
	}
	return true
}

func quoteAll(ps []string) string { return `"` + strings.Join(ps, `" "`) + `"` }

// name 은 기준 앞에 붙일 이름이다.
func (s *source) name() string {
	n := s.row
	if len(s.keys) > 0 {
		n = strings.Join(s.keys, " ")
		if s.unclean {
			n = quoteAll(s.pats)
			if s.field == "" {
				n += " 값"
			}
		}
	}
	return strings.TrimSpace(n + " " + s.field)
}

// whole 은 이름을 찾은 줄 전체가 값인지 본다.
func (s *source) whole() bool { return len(s.keys) > 0 && !s.part && !s.count }

func (s *source) atom(yes, no string, bare bool) *cond {
	return newAtom(yes+s.note, no+s.note, s.targets, bare)
}

func (s *source) exist() *cond {
	n := quoteAll(s.pats)
	return s.atom(n+" 있음", n+" 없음", false)
}

// ---------------------------------------------------------------- 비교

var symbol = map[string]string{"=": "=", "==": "=", "!=": "!=", "-eq": "=", "-ne": "!=", "-ge": ">=", "-gt": ">", "-le": "<=", "-lt": "<",
	"n==": "=", "n!=": "!=", "n>=": ">=", "n>": ">", "n<=": "<=", "n<": "<"} // n 은 (( )) 의 숫자 비교
var negate = map[string]string{"=": "!=", "!=": "=", ">=": "<", ">": "<=", "<=": ">", "<": ">="}
var mirror = map[string]string{"=": "=", "!=": "!=", ">=": "<=", ">": "<", "<=": ">=", "<": ">"}

// eval 은 두 값이 모두 정해졌을 때 비교한다.
func eval(op string, num bool, x val, r val) (res, ok bool) {
	if !num && !x.more {
		return (x.text == r.text) == (op == "="), true
	}
	p, e1 := strconv.Atoi(strings.TrimSpace(x.text))
	q, e2 := strconv.Atoi(strings.TrimSpace(r.text))
	if e1 != nil || e2 != nil || x.more && (q > p || q == p && op != ">=" && op != "<") {
		return false, false
	}
	switch op { // more 면 p 는 q 보다 큰 값의 대표다
	case "=":
		return p == q, true
	case "!=":
		return p != q, true
	case ">=":
		return p >= q, true
	case ">":
		return p > q, true
	case "<=":
		return p <= q, true
	}
	return p < q, true
}

// byPath 는 길마다 값이 다른 변수를 검사해 참이 되는 길의 조건을 준다.
func byPath(alts []alt, text string, test func(val) (bool, bool)) *cond {
	var hits []*cond
	for _, x := range alts {
		h, ok := test(x.v)
		if !ok || !x.v.known {
			return unknown(text, nil)
		}
		if h {
			hits = append(hits, x.when)
		}
	}
	return join('|', hits...).asFlag()
}

// compare 는 l op r 을 조건으로 바꾼다. 와일드카드 비교는 풀지 않는다.
func (a *analyzer) compare(rawOp string, l, r val, text string) *cond {
	op, num := symbol[rawOp], strings.HasPrefix(rawOp, "-") || strings.HasPrefix(rawOp, "n")
	if op == "" || r.glob {
		return unknown(text, l.targets())
	}
	if !r.known && (l.known || l.src == nil && l.status == nil && l.multi == nil && r.src != nil) {
		l, r, op = r, l, mirror[op]
	}
	if r.more { // 센 값은 기준값이 될 수 없다
		if l.known && !l.more {
			l, r, op = r, l, mirror[op]
		} else {
			r.known = false
		}
	}
	if !l.pure() { // [ x$a = xb ]
		if !r.known || len(r.text) < len(l.pre)+len(l.suf) || !strings.HasPrefix(r.text, l.pre) || !strings.HasSuffix(r.text, l.suf) {
			return unknown(text, l.targets())
		}
		r = lit(r.text[len(l.pre) : len(r.text)-len(l.suf)])
		l.pre, l.suf = "", ""
	}
	if l.status != nil {
		switch {
		case r.known && r.text == "0" && op == "=":
			return l.status
		case r.known && r.text == "0" && (op == "!=" || op == ">"):
			return not(l.status)
		}
		return unknown(text, l.targets())
	}
	test := func(x val) (bool, bool) { return eval(op, num, x, r) }
	if r.known && l.multi != nil {
		return byPath(l.multi, text, test)
	}
	if r.known && l.known {
		if b, ok := test(l); ok {
			return constant(b)
		}
		return unknown(text, nil)
	}
	s := l.src
	switch {
	case s == nil || s.opaque:
		return unknown(text, l.targets())
	case !r.known:
		e := r.raw
		if r.src != nil && r.pure() {
			e = r.src.rhs
		}
		sym := func(op string) string { return "?" + strings.TrimPrefix(op, "=") + cut60(e) }
		return s.atom(sym(op), sym(negate[op]), false)
	case s.count:
		return s.countCond(op, r.text, text)
	case r.text == "" && !num:
		return onEmpty(op == "=", l, text)
	case r.text == "" || num && s.whole():
		return unknown(text, s.targets)
	}
	nm := s.name()
	if s.whole() {
		nm = ""
	}
	show := func(op string) string {
		if nm == "" {
			op = strings.TrimPrefix(op, "=")
		}
		return nm + op + r.text
	}
	c := s.atom(show(op), show(negate[op]), nm == "")
	if l.def != nil { // 값이 없을 때 쓰는 기본값도 기준에 든다
		if b, ok := test(lit(*l.def)); !ok {
			return unknown(text, s.targets)
		} else if b {
			c.at.yes += " 또는 값 없음"
		} else {
			c.at.no += " 또는 값 없음"
		}
	}
	return c
}

func (s *source) countCond(op, n, text string) *cond {
	if !reDigits.MatchString(n) {
		return unknown(text, s.targets)
	}
	nm := "줄 수"
	if len(s.pats) == 0 {
		s.note = s.trim + s.note
	}
	if len(s.pats) > 0 {
		switch op + n {
		case ">0", ">=1", "!=0":
			return s.exist()
		case "=0", "<1", "<=0":
			return not(s.exist())
		}
		nm = quoteAll(s.pats) + " 줄 수"
	}
	return s.atom(nm+op+n, nm+negate[op]+n, false)
}

// onEmpty 는 값이 비었는지 보는 조건이다. empty 면 비었을 때 참이다.
func onEmpty(empty bool, v val, text string) *cond {
	s := v.src
	switch {
	case !v.pure():
		return constant(!empty)
	case v.multi != nil:
		return byPath(v.multi, text, func(x val) (bool, bool) { return (x.text == "") == empty, true })
	case v.known:
		return constant((v.text == "") == empty)
	case s == nil || s.opaque || s.count || v.def != nil:
		return unknown(text, v.targets())
	}
	c := s.exist()
	if !s.whole() {
		n := strings.TrimSpace(strings.TrimSuffix(s.name(), " 값") + " 값")
		c = s.atom(n+" 있음", n+" 없음", s.name() == "")
	}
	if empty {
		return not(c)
	}
	return c
}

func (a *analyzer) unary(op string, v val, text string, ln int) *cond {
	switch {
	case op == "-z" || op == "-n":
		return onEmpty(op == "-z", v, text)
	case v.known && v.text == "":
	case op == "-f" || op == "-e" || op == "-d" || op == "-a":
		return newAtom("있음", "없음", []string{a.fileTarget(v, ln)}, true)
	case op == "-s":
		return newAtom("내용 있음", "비었거나 없음", []string{a.fileTarget(v, ln)}, true)
	}
	return unknown(text, nil)
}

// bracket 은 [ ... ] 와 test 의 인자를 해석한다. 괄호는 풀지 않는다.
func (a *analyzer) bracket(ws []*syntax.Word, text string, ln int) *cond {
	for _, op := range []string{"-o", "-a"} { // -a 가 먼저 묶인다
		for i := 1; i+1 < len(ws); i++ {
			if ws[i].Lit() == op && symbol[ws[i-1].Lit()] == "" && ws[i-1].Lit() != "!" {
				sub := func(ws []*syntax.Word) *cond {
					t := "["
					for _, w := range ws {
						t += " " + a.text(w)
					}
					return a.bracket(ws, t+" ]", ln)
				}
				return join(map[string]byte{"-o": '|', "-a": '&'}[op], sub(ws[:i]), sub(ws[i+1:]))
			}
		}
	}
	switch {
	case len(ws) > 1 && ws[0].Lit() == "!":
		return not(a.bracket(ws[1:], text, ln))
	case len(ws) == 3:
		return a.compare(ws[1].Lit(), a.word(ws[0]), a.word(ws[2]), text)
	case len(ws) == 2:
		return a.unary(ws[0].Lit(), a.word(ws[1]), text, ln)
	case len(ws) == 1:
		return onEmpty(false, a.word(ws[0]), text)
	}
	return unknown(text, nil)
}

// double 은 [[ ... ]] 를 해석한다. =~ 는 풀지 않는다.
func (a *analyzer) double(x syntax.TestExpr) *cond {
	text := "[[ " + a.text(x) + " ]]"
	switch x := x.(type) {
	case *syntax.ParenTest:
		return a.double(x.X)
	case *syntax.Word:
		return onEmpty(false, a.word(x), text)
	case *syntax.UnaryTest:
		if x.Op == syntax.TsNot {
			return not(a.double(x.X))
		}
		if w, ok := x.X.(*syntax.Word); ok {
			return a.unary(x.Op.String(), a.word(w), text, line(x))
		}
	case *syntax.BinaryTest:
		switch x.Op {
		case syntax.AndTest:
			return join('&', a.double(x.X), a.double(x.Y))
		case syntax.OrTest:
			return join('|', a.double(x.X), a.double(x.Y))
		}
		l, ok1 := x.X.(*syntax.Word)
		r, ok2 := x.Y.(*syntax.Word)
		if ok1 && ok2 {
			return a.compare(x.Op.String(), a.word(l), a.word(r), text)
		}
	}
	return unknown(text, nil)
}

// arithCond 는 (( ... )) 를 해석한다.
func (a *analyzer) arithCond(x syntax.ArithmExpr) *cond {
	if x == nil {
		return cFalse
	}
	text := "(( " + a.text(x) + " ))"
	switch x := x.(type) {
	case *syntax.ParenArithm:
		return a.arithCond(x.X)
	case *syntax.BinaryArithm:
		switch x.Op {
		case syntax.AndArit:
			return join('&', a.arithCond(x.X), a.arithCond(x.Y))
		case syntax.OrArit:
			return join('|', a.arithCond(x.X), a.arithCond(x.Y))
		}
		if op := "n" + x.Op.String(); symbol[op] != "" {
			return a.compare(op, a.arith(x.X), a.arith(x.Y), text)
		}
	case *syntax.Word:
		return a.compare("n!=", a.arith(x), lit("0"), text)
	}
	return unknown(text, nil)
}

// arithSet 은 산술식이 바꾸는 변수를 반영한다. 1 씩 세는 것만 값을 안다.
func (a *analyzer) arithSet(x syntax.Node) {
	if n := a.counted(x); n != "" {
		a.bump(n)
		return
	}
	for _, m := range reSet.FindAllStringSubmatch(a.text(x), -1) {
		a.env[m[1]] = nil
	}
}

// status 는 명령의 성공을 조건으로 바꾼다.
func (a *analyzer) status(s *syntax.Stmt) *cond {
	text, st, src := a.text(s), flat(s), &source{}
	last, ok := st[len(st)-1].Cmd.(*syntax.CallExpr)
	if !ok || len(last.Args) == 0 {
		return unknown(text, nil)
	}
	args := unwrap(last.Args)
	name := cmdName(a.word(args[0]).text)
	c := unknown(text, nil)
	switch {
	case a.funcs[name] != nil:
	case strings.HasSuffix(name, "grep") && readers[name]:
		for i, x := range st {
			a.stage(src, x, i == 0)
		}
		c = unknown(text, src.targets)
		if !src.opaque && len(src.pats) > 0 {
			return src.exist() // 부정은 부른 쪽이 처리한다
		}
	case len(st) > 1:
		a.stage(src, st[0], true)
		c = unknown(text, src.targets)
	case name == "true" || name == ":" || name == "echo" || name == "printf":
		return cTrue
	case name == "false":
		return cFalse
	default:
		a.callFiles(last)
		yes, no, cmd := "성공", "실패", a.cmdText(args)
		if f := strings.Fields(cmd); len(f) == 3 && f[0] == "systemctl" && f[1] == "is-active" {
			yes, no = "active", "active 아님"
		} else if len(f) == 3 && f[0] == "rpm" && f[1] == "-q" {
			yes, no = "설치됨", "설치 안 됨"
		}
		c = newAtom(yes, no, []string{cmd}, true)
	}
	return c
}

// ---------------------------------------------------------------- 실행 흐름 따라가기

func clone(m map[string][]alt) map[string][]alt {
	o := make(map[string][]alt, len(m))
	for k, v := range m {
		o[k] = v
	}
	return o
}

func push(path []frame, f frame) []frame { return append(append([]frame{}, path...), f) }

// arm 은 갈림길의 갈래 하나다. cond 가 nil 이면 else 다.
type arm struct {
	cond func() *cond
	line int
	body func()
	only bool // 앞 갈래와 겹칠 수 없다 (case 의 단순 문자열)
}

type outcome struct {
	c     *cond
	env   map[string][]alt
	msg   string
	dead  int
	exits []exitRec
}

// fork 는 갈래를 모두 따라간 뒤 다시 합친다.
func (a *analyzer) fork(arms []arm) {
	msgs := make([]string, len(arms))
	var outs []outcome
	prev, rest, elseLine := cTrue, cTrue, arms[0].line // prev 는 FAIL 을 따로 출력한 앞 갈래를 뺀 것이다
	for i, m := range arms {
		c := cTrue
		if m.cond != nil {
			c = m.cond()
		} else {
			m.line = elseLine
		}
		own, full := join('&', prev, c), join('&', rest, c)
		if m.only {
			own = c
		}
		msgs[i] = "-"
		if full.op != 'f' {
			env, path, exits, msg := a.env, a.path, a.exits, a.msg
			a.env, a.exits, a.msg = clone(env), nil, ""
			a.path = push(path, frame{c: own, line: m.line, msgs: msgs, idx: i})
			if m.body != nil {
				m.body()
			}
			msgs[i] = a.msg
			for j := range a.exits {
				a.exits[j].c = join('&', own, a.exits[j].c)
				a.exits[j].full = join('&', full, a.exits[j].full)
			}
			outs = append(outs, outcome{full, a.env, a.msg, a.dead, a.exits})
			a.env, a.path, a.exits, a.msg, a.dead = env, path, exits, msg, 0
		}
		rest = join('&', rest, not(c))
		if msgs[i] != "FAIL" {
			if prev.op == 't' {
				elseLine = m.line
			}
			prev = join('&', prev, not(c))
		}
	}
	if len(outs) == 0 {
		return
	}
	var live []outcome
	msg, dead := outs[0].msg, deadExit
	for _, o := range outs {
		for _, e := range o.exits {
			a.leave(e)
		}
		if o.msg != msg {
			msg = ""
		}
		dead = min(dead, o.dead)
		if o.dead == 0 {
			live = append(live, o)
		}
	}
	if msg != "" {
		a.msg = msg
	}
	if len(live) == 0 {
		a.dead = dead
		return
	}
	a.merge(live)
}

// merge 는 여러 길의 변수를 하나로 합치고 그 뒤 코드를 이어 간다.
func (a *analyzer) merge(outs []outcome) {
	var live []outcome
	for _, o := range outs {
		if o.c.op != 'f' {
			live = append(live, o)
		}
	}
	if len(outs) > 0 {
		a.dead = 0
	}
	if len(live) == 0 {
		return
	}
	a.env = map[string][]alt{}
	for _, o := range live {
		for k := range o.env {
			if _, done := a.env[k]; !done {
				a.env[k] = mergeVar(live, k)
			}
		}
	}
}

func mergeVar(live []outcome, k string) []alt {
	base, same := live[0].env[k], true
	var all []alt
	for _, o := range live {
		as := o.env[k]
		same = same && len(as) == len(base) && (len(as) == 0 || &as[0] == &base[0])
		if len(as) == 0 {
			as = []alt{{val{text: hole, raw: "$" + k}, cTrue}}
		}
		for _, x := range as {
			all = addAlt(all, alt{x.v, join('&', o.c, x.when)})
		}
	}
	switch {
	case same:
		return base
	case len(all) == 1:
		all[0].when = cTrue
	case len(all) > maxAlts:
		return nil
	}
	return all
}

// leave 는 여기서 끝나는 길을 기록하고, 남은 코드에 "끝나지 않은 조건" 을 건다.
func (a *analyzer) leave(e exitRec) {
	a.exits = append(a.exits, e)
	if e.kind != "FAIL" && e.kind != "ERR" && e.c.op != 't' {
		a.path = push(a.path, frame{c: not(e.c), ok: e.kind == "OK", line: e.line})
	}
}

// scope 는 body 안의 level 탈출을 끝내고 더 바깥으로 나가는 탈출만 남긴다. 탈출이 있었는지와
// body 다음(return, continue 포함)으로 가는 길, break 한 길을 준다. 변수를 합치는 것은 부른 쪽이 한다.
func (a *analyzer) scope(level int, body func()) (left bool, next, broke []outcome) {
	path, exits := a.path, a.exits
	a.exits = nil
	body()
	got := a.exits
	a.path, a.exits = path, exits
	rest := cTrue // 앞에서 빠져나가지 않은 조건
	for _, e := range got {
		if e.level != level {
			a.leave(e)
			continue
		}
		o := outcome{c: join('&', rest, e.full), env: e.env}
		rest = join('&', rest, not(e.full))
		if e.brk {
			broke = append(broke, o)
		} else {
			next = append(next, o)
		}
	}
	if a.dead == 0 {
		next = append([]outcome{{c: rest, env: a.env}}, next...) // 나중에 끝난 길이 앞에 온다
	}
	return len(got) > 0, next, broke
}

func (a *analyzer) runList(list []*syntax.Stmt) *cond {
	c := cTrue
	for _, s := range list {
		c = a.run(s)
	}
	return c
}

func (a *analyzer) run(s *syntax.Stmt) *cond {
	a.steps++
	if a.dead != 0 || a.steps > maxSteps {
		return cTrue
	}
	c := a.cmd(s)
	for _, r := range s.Redirs {
		if r.Op == syntax.Hdoc || r.Op == syntax.DashHdoc || r.Op == syntax.WordHdoc {
			continue
		}
		if v := a.word(r.Word); v.known && isFile(v.text) {
			a.addFile(v.text, line(r))
			if r.Op != syntax.RdrIn {
				a.written[v.text] = true
			}
		}
	}
	c.walk(func(t *atom) {
		if t.line == 0 {
			t.line = line(s)
		}
	})
	if s.Negated {
		c = not(c)
	}
	a.last = c
	return c
}

// isolated 는 변수와 exit 가 밖으로 나가지 않는 서브셸이다.
func (a *analyzer) isolated(f func()) {
	env, path, exits, dead := a.env, a.path, a.exits, a.dead
	a.env = clone(env)
	f()
	a.env, a.path, a.exits, a.dead = env, path, exits, dead
}

func (a *analyzer) cmd(s *syntax.Stmt) *cond {
	switch x := s.Cmd.(type) {
	case *syntax.CallExpr:
		return a.call(s, x)
	case *syntax.DeclClause:
		for _, as := range x.Args {
			if as.Name != nil && a.saved != nil && x.Variant.Value != "export" && x.Variant.Value != "readonly" {
				if _, ok := a.saved[as.Name.Value]; !ok {
					a.saved[as.Name.Value] = a.env[as.Name.Value]
				}
			}
			if !as.Naked || x.Variant.Value == "local" {
				a.assign(as)
			}
		}
		return cTrue
	case *syntax.Block:
		return a.runList(x.Stmts)
	case *syntax.Subshell:
		c := cTrue
		a.isolated(func() { c = a.runList(x.Stmts) })
		return c
	case *syntax.TestClause:
		return a.double(x.X)
	case *syntax.ArithmCmd:
		c := a.arithCond(x.X)
		if x.X != nil {
			a.arithSet(x.X)
		}
		return c
	case *syntax.LetClause:
		for _, e := range x.Exprs {
			a.arithSet(e)
		}
	case *syntax.BinaryCmd:
		return a.binary(s, x)
	case *syntax.IfClause:
		var arms []arm
		cl := x
		for ; cl != nil && len(cl.Cond) > 0; cl = cl.Else {
			in := cl
			arms = append(arms, arm{cond: func() *cond { return a.runList(in.Cond) }, line: line(in.Cond[len(in.Cond)-1]),
				body: func() { a.runList(in.Then) }})
		}
		last := arm{}
		if cl != nil {
			last.body = func() { a.runList(cl.Then) }
		}
		a.fork(append(arms, last))
	case *syntax.CaseClause:
		a.caseClause(x)
	case *syntax.ForClause:
		a.forClause(x)
	case *syntax.WhileClause:
		a.unsettle(x)
		a.runList(x.Cond)
		a.once(x.Do)
	case nil:
		return cTrue
	}
	return unknown(a.text(s), nil)
}

func (a *analyzer) binary(s *syntax.Stmt, x *syntax.BinaryCmd) *cond {
	if x.Op == syntax.Pipe || x.Op == syntax.PipeAll {
		c := a.status(s)
		for _, p := range flat(s) {
			a.isolated(func() { a.run(p) })
		}
		return c
	}
	l, r := a.run(x.X), cTrue
	if a.dead != 0 {
		return l
	}
	op, enter := byte('&'), l
	if x.Op == syntax.OrStmt {
		op, enter = '|', not(l)
	}
	a.fork([]arm{{cond: func() *cond { return enter }, line: line(x.X), body: func() { r = a.run(x.Y) }}, {}})
	return join(op, l, r)
}

func (a *analyzer) caseClause(x *syntax.CaseClause) {
	v := a.word(x.Word)
	only := true
	var arms []arm
	for _, it := range x.Items {
		c := cFalse
		for _, p := range it.Patterns {
			pv, k := a.word(p), cTrue
			if !pv.known || it.Op != syntax.Break {
				k = unknown("case "+a.text(x.Word)+" in "+a.text(p)+")", v.targets())
			} else if pv.text != "*" || !pv.glob {
				k = a.compare("=", v, pv, "case "+a.text(x.Word)+" in "+a.text(p)+")")
			}
			only = only && pv.known && !pv.glob && it.Op == syntax.Break
			c = join('|', c, k)
		}
		c.walk(func(t *atom) { t.line = max(t.line, line(it)) })
		arms = append(arms, arm{cond: func() *cond { return c }, line: line(it), body: func() { a.runList(it.Stmts) }, only: only})
	}
	if len(arms) > 0 {
		a.fork(append(arms, arm{}))
	}
}

func (a *analyzer) forClause(x *syntax.ForClause) {
	it, ok := x.Loop.(*syntax.WordIter)
	var words []val
	known := ok && !x.Select && it.InPos.IsValid()
	if ok {
		for _, w := range it.Items {
			if vs, ok := a.allArgs(w); ok {
				for _, v := range vs {
					known = known && v.known
				}
				words = append(words, vs...)
				continue
			}
			v := a.word(w)
			switch {
			case !v.known || strings.Contains(v.text, "{"):
				known = false
			case strings.HasPrefix(a.text(w), `"`) || strings.HasPrefix(a.text(w), "'"):
				words = append(words, lit(v.text))
			default:
				for _, f := range strings.Fields(v.text) {
					words = append(words, lit(f))
				}
			}
		}
	}
	if !known || len(words) > maxLoop {
		a.unsettle(x)
		if ok {
			a.env[it.Name.Value] = nil
		}
		a.once(x.Do)
		return
	}
	alive, falls := cTrue, true // alive 는 아직 break 하지 않은 조건
	var broke []outcome
	for _, w := range words {
		if a.dead != 0 || alive.op == 'f' {
			break
		}
		a.addFile(w.text, line(x))
		a.set(it.Name.Value, w)
		n := len(a.exits)
		_, next, b := a.scope(deadLoop, func() { a.runList(x.Do) })
		for i := n; i < len(a.exits); i++ {
			a.exits[i].full = join('&', alive, a.exits[i].full)
		}
		for i := range b {
			c := b[i].c
			b[i].c = join('&', alive, c)
			broke = append([]outcome{b[i]}, broke...)
			b[i].c = not(c)
		}
		for _, o := range b {
			alive = join('&', alive, o.c)
		}
		if falls = len(next) > 0; !falls {
			break
		}
		a.merge(next)
	}
	if len(broke) > 0 {
		if falls {
			broke = append([]outcome{{c: alive, env: a.env}}, broke...)
		}
		a.merge(broke)
	}
}

// once 는 몇 번 돌지 모르는 반복을 0번 또는 1번 도는 갈림길로 본다.
func (a *analyzer) once(body []*syntax.Stmt) {
	in := &cond{op: 'a', size: 1, at: &atom{loop: true}}
	a.fork([]arm{{cond: func() *cond { return in }, body: func() {
		_, next, broke := a.scope(deadLoop, func() { a.runList(body) })
		a.merge(append(next, broke...))
	}}, {}})
}

// reSet 은 변수가 바뀔 수 있는 곳이다.
var reSet = regexp.MustCompile(`\b([A-Za-z_]\w*)(?:\[[^\]]*\])? *(?:\+\+|--|[-+*/%&|^]?=(?:[^=]|$))`)

// reAssign 은 읽지 않고 쓰기만 하는 곳이다.
var reAssign = regexp.MustCompile(`(?m)(?:^|[\s;(])[A-Za-z_]\w*=`)

// unsettle 은 반복 안에서 바뀌고 또 읽히는 변수를 모르는 값으로 만든다. 1 씩 세는 것은 괜찮다.
func (a *analyzer) unsettle(loop syntax.Node) {
	text, seen := a.text(loop), map[string]bool{}
	var visit func(n syntax.Node) bool
	visit = func(n syntax.Node) bool { // 부르는 함수의 본문도 본다
		if c, ok := n.(*syntax.CallExpr); ok && len(c.Args) > 0 {
			if f := c.Args[0].Lit(); a.funcs[f] != nil && !seen[f] {
				seen[f] = true
				text += "\n" + a.text(a.funcs[f].Body)
				syntax.Walk(a.funcs[f].Body, visit)
			}
		}
		return true
	}
	syntax.Walk(loop, visit)
	rest := reAssign.ReplaceAllString(reIncr.ReplaceAllStringFunc(text, func(t string) string {
		if m := reIncr.FindStringSubmatch(t); m[2] == "" || m[2] == m[1] {
			return ""
		}
		return t
	}), " ")
	for _, m := range reSet.FindAllStringSubmatch(text, -1) {
		if a.env[m[1]] != nil && regexp.MustCompile(`\b`+m[1]+`\b`).MatchString(rest) {
			a.env[m[1]] = nil
		}
	}
}

// ---------------------------------------------------------------- 함수와 명령 호출

// positional 은 $1.. 을 채우고 이전 값을 준다. args 가 nil 이면 모르는 값이다.
func (a *analyzer) positional(args []val) map[string][]alt {
	save := map[string][]alt{}
	a.argv = args
	all := val{known: true, raw: "$*"}
	for i := 1; i <= max(9, len(args)); i++ {
		k := strconv.Itoa(i)
		save[k], a.env[k] = a.env[k], nil
		if i <= len(args) {
			a.set(k, args[i-1])
			all.text += " " + args[i-1].text
			all.known = all.known && args[i-1].known
		} else if args != nil {
			a.set(k, lit(""))
		}
	}
	all.text = strings.TrimPrefix(all.text, " ")
	for _, k := range []string{"*", "@", "#"} {
		save[k], a.env[k] = a.env[k], nil
		if args != nil && k != "#" {
			a.set(k, all)
		}
	}
	return save
}

// allArgs 는 w 가 "$@" 이고 인자를 알 때 그 인자들이다.
func (a *analyzer) allArgs(w *syntax.Word) ([]val, bool) {
	if a.argv == nil || len(w.Parts) != 1 || ident(w) != "@" {
		return nil, false
	}
	_, quoted := w.Parts[0].(*syntax.DblQuoted)
	return a.argv, quoted
}

func (a *analyzer) callFn(name string, args []val) *cond {
	a.called[name] = true
	un := unknown(name, nil)
	if a.depth >= maxDepth {
		return un
	}
	outer, argv, c := a.saved, a.argv, cTrue
	a.saved = a.positional(args)
	a.depth++
	left, next, _ := a.scope(deadFn, func() { c = a.run(a.funcs[name].Body) })
	if left {
		c = un
	}
	a.merge(next)
	a.depth--
	for k, v := range a.saved {
		a.env[k] = v
	}
	a.saved, a.argv = outer, argv
	return c
}

func (a *analyzer) call(s *syntax.Stmt, x *syntax.CallExpr) *cond {
	if len(x.Args) == 0 {
		c := cTrue
		for _, as := range x.Assigns {
			c = a.assign(as)
		}
		return c
	}
	args := unwrap(x.Args)
	nv := a.word(args[0])
	name := cmdName(nv.text)
	if !nv.known {
		a.callFiles(x)
		return unknown(a.text(x), nil)
	}
	if a.funcs[name] != nil {
		return a.callFn(name, a.words(args[1:]))
	}
	switch name {
	case "[", "test":
		ws := args[1:]
		if name == "[" && len(ws) > 0 {
			ws = ws[:len(ws)-1]
		}
		return a.bracket(ws, a.text(x), line(x))
	case "echo", "printf", ":":
		if len(args) > 2 && args[1].Lit() == "-v" { // printf -v 변수
			a.env[args[2].Lit()] = nil
			return cTrue
		}
		a.print(name, x, args[1:])
		return cTrue
	case "exit", "return", "continue", "break":
		e := exitRec{c: cTrue, full: cTrue, env: clone(a.env), brk: name == "break", kind: a.msg, level: deadExit, line: line(x)}
		if name == "return" && a.depth > 0 {
			e.level = deadFn
		} else if name == "continue" || name == "break" {
			e.level = deadLoop
		} else if a.msg == "" && len(args) > 1 {
			if v := a.word(args[1]); v.known && v.text != "0" {
				e.kind = "ERR"
			}
		}
		a.exits, a.dead = append(a.exits, e), e.level
		return cTrue
	case "read", "mapfile", "readarray", "unset", "getopts":
		for _, w := range args[1:] {
			a.env[w.Lit()] = nil
		}
		return cTrue
	case "shift", "set":
		a.positional(nil)
		return cTrue
	case "eval", ".", "source":
		t := "?"
		if name != "eval" && len(args) > 1 {
			t = a.fileTarget(a.word(args[1]), line(x))
		}
		switch t[strings.LastIndexByte(t, '/')+1:] {
		case "functions", "profile", ".bashrc", ".bash_profile", "bashrc":
		default:
			a.env = map[string][]alt{} // 불러온 코드가 변수를 바꿀 수 있다
		}
		return unknown(a.text(x), nil)
	}
	return a.status(&syntax.Stmt{Cmd: x, Position: x.Pos(), Redirs: s.Redirs})
}

// ---------------------------------------------------------------- 출력 문구

var (
	reAnsi    = regexp.MustCompile(`(?:\\033|\\0?33|\\e|\\E|\\x1[bB]|\x1b)\[[0-9;]*m`)
	reStatus  = regexp.MustCompile(`^\s*(OK|FAIL|INFO)(?:[^A-Za-z0-9_]|$)`)
	reVerb    = regexp.MustCompile(`%([-+ 0#]*)(\*|[0-9]*)(\.(?:\*|[0-9]*))?[a-zA-Z%]`)
	reEcho    = regexp.MustCompile(`^(?:echo|printf)\s+(?:-\w+\s+)?`)
	reExpand  = regexp.MustCompile(`\$(?:\w+|\{[^}]*\}|\([^)]*\))|\x60[^\x60]*\x60`)
	reEchoOpt = regexp.MustCompile(`^-[neE]+$`)
	escapes   = strings.NewReplacer(`\n`, "\n", `\t`, "\t")
)

func itemOf(text string) string {
	f := strings.Fields(strings.TrimLeft(strings.TrimPrefix(text, "FAIL"), " \t:|,-]"))
	if len(f) == 0 {
		return ""
	}
	if strings.Contains(f[0], hole) {
		return "?"
	}
	return strings.TrimRight(f[0], ":,|")
}

// format 은 printf 처럼 형식을 채운다. 인자가 남으면 형식을 되풀이한다.
func format(f string, args []val) string {
	var sb strings.Builder
	next := func() (v val) {
		if len(args) > 0 {
			v, args = args[0], args[1:]
		}
		return v
	}
	for {
		n := len(args)
		sb.WriteString(reVerb.ReplaceAllStringFunc(f, func(m string) string {
			if strings.HasSuffix(m, "%") {
				return "%"
			}
			p := reVerb.FindStringSubmatch(m)
			if p[2] == "*" {
				p[2] = next().text
			}
			if p[3] == ".*" {
				next()
			}
			v := next()
			width, err := strconv.Atoi(p[2])
			if !v.known || v.more || err != nil || width > 200 { // 모르는 값은 채움 공백도 <값> 에 든다
				return v.text
			}
			fill := strings.Repeat(" ", max(0, width-len([]rune(v.text))))
			switch {
			case strings.Contains(p[1], "-"):
				return v.text + fill
			case strings.Contains(p[1], "0") && !strings.HasSuffix(m, "s"):
				return strings.ReplaceAll(fill, " ", "0") + v.text
			}
			return fill + v.text
		}))
		if len(args) == 0 || len(args) == n {
			return sb.String()
		}
	}
}

func (a *analyzer) print(name string, x *syntax.CallExpr, ws []*syntax.Word) {
	if a.steps++; a.steps > maxSteps {
		return
	}
	// 문구에 든 플래그 변수(RESULT=FAIL)는 값마다 따로 출력한 것으로 본다.
	for _, w := range ws {
		n := ident(w)
		if q, ok := w.Parts[0].(*syntax.DblQuoted); ok && n == "" && len(q.Parts) > 0 {
			n = ident(&syntax.Word{Parts: q.Parts[:1]})
		}
		alts, path, msg, isFlag := a.env[n], a.path, a.msg, false
		for _, l := range alts {
			isFlag = isFlag || l.v.known && reStatus.MatchString(reAnsi.ReplaceAllString(l.v.text, ""))
		}
		if !isFlag || len(alts) < 2 {
			continue
		}
		for _, l := range alts {
			a.env[n], a.path = []alt{{l.v, cTrue}}, push(path, frame{c: l.when.asFlag()})
			a.print(name, x, ws)
		}
		a.env[n], a.path, a.msg = alts, path, msg
		return
	}
	for name == "echo" && len(ws) > 0 && reEchoOpt.MatchString(ws[0].Lit()) {
		ws = ws[1:]
	}
	vs, text := a.words(ws), ""
	if name == "echo" {
		for _, v := range vs {
			text += " " + v.text
		}
	} else if len(vs) > 0 {
		text = format(vs[0].text, vs[1:])
	}
	ln, got := line(x), ""
	for _, t := range strings.Split(escapes.Replace(reAnsi.ReplaceAllString(text, "")), "\n") {
		t = strings.TrimSpace(t)
		m := reStatus.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		a.res.Msgs = addRef(a.res.Msgs, Ref{Text: t, Line: ln})
		if got != "FAIL" {
			got = m[1]
		}
		if m[1] == "FAIL" {
			a.pend = append(a.pend, pending{itemOf(t), t, append([]frame{}, a.path...), ln, x.Pos().Offset()})
		}
	}
	if got != "" {
		a.msg = got
	}
}
