// suggest_part.go - candidates for selections that whole fields cannot print: a number without its unit,
// a part of an IP address, text in brackets or quotes, the value of a key, a name without its extension,
// and mixes of these. suggest.go runs these rules only when its own rules find nothing.
package main

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	partMaxAtoms = 10   // most parts of one line in one command
	partLook     = 2000 // lines that the choice between two ways looks at
)

// sugAtom prints one part of a line: a whole field, a field (or line) after sub(), or a piece of a split.
type sugAtom struct {
	field int      // 1-based field, 0 = the whole line, -1 = the last field
	subs  []string // regular expressions to remove, in this order
	sep   string   // awk text of the separator of a split ("" = no split)
	sepRe string   // the same separator as a regular expression
	k     int      // piece of the split
	need  int      // least number of pieces in a line of the same form
	guard []string // regular expressions that a line of the same form matches
	num   bool     // the selected text is a number
	key   string   // the name of a key=value pair
	note  string   // Korean, added to the label
}

func (a sugAtom) whole() bool { return len(a.subs) == 0 && a.sep == "" }

// id tells if two atoms print in the same way.
func (a sugAtom) id() string {
	return fmt.Sprint(a.field, "\x00", strings.Join(a.subs, "\x00"), "\x00", a.sep, "\x00", a.k)
}

func (a sugAtom) ref() string {
	if a.field < 0 {
		return "$NF"
	}
	return "$" + strconv.Itoa(a.field)
}

// sugWay prints all selected parts of a line.
type sugWay struct {
	fs    string
	atoms []sugAtom
}

func (w sugWay) whole() bool {
	for _, a := range w.atoms {
		if !a.whole() {
			return false
		}
	}
	return true
}

// key reports if a part is the value of a key.
func (w sugWay) key() bool {
	for _, a := range w.atoms {
		if a.key != "" {
			return true
		}
	}
	return false
}

// ---- regular expressions ----

// partRe compiles an awk expression for a try in Go. The real awk checks every command later.
func (x *sugX) partRe(re string) *regexp.Regexp {
	if x.res == nil {
		x.res = map[string]*regexp.Regexp{}
	}
	r, ok := x.res[re]
	if !ok {
		r, _ = regexp.CompilePOSIX(re)
		x.res[re] = r
	}
	return r
}

// partClass makes a bracket expression of the characters in set.
func partClass(set string, not bool) string {
	head, tail := "", ""
	var mid strings.Builder
	for i := 0; i < len(set); i++ {
		switch c := set[i]; c {
		case ']':
			head = "]"
		case '^':
			tail = "^" + tail
		case '-':
			tail += "-"
		case '\\', '/':
			mid.WriteString(`\` + string(c))
		default:
			mid.WriteByte(c)
		}
	}
	if not {
		return "[^" + head + mid.String() + tail + "]"
	}
	if head == "" && mid.Len() == 0 && strings.HasPrefix(tail, "^") { // [^] and [^-] have another meaning
		if tail == "^" {
			return `\^`
		}
		return "[-^]"
	}
	return "[" + head + mid.String() + tail + "]"
}

func partPunct(c byte) bool {
	return c > ' ' && c < 0x7f && !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z')
}

func partDigit(c byte) bool { return c >= '0' && c <= '9' }

var (
	partNum   = regexp.MustCompile(`^[0-9][0-9.,]*$`)
	partUnit  = regexp.MustCompile(`^[A-Za-z%]+$`)
	partIP    = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+([^0-9.].*)?$`)
	partExt   = regexp.MustCompile(`^(\.tar)?\.[A-Za-z][A-Za-z0-9]*$`)
	partKey   = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_.-]*)=(["']?)$`)
	partPairs = map[byte]byte{'[': ']', '(': ')', '<': '>', '{': '}', '"': '"', '\'': '\''}
)

const (
	partReUnits  = `[A-Za-z%]+$`
	partReNumber = `^[0-9.,]+`
	partReExt    = `\.[^.]*$`
	partReTar    = `(\.tar)?\.[^.]*$`
)

// partHasWord reports a letter or a digit of any language.
func partHasWord(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return r == '_' || r == utf8.RuneError || unicode.IsLetter(r) || unicode.IsDigit(r)
	}) >= 0
}

// partWordStart reports an ASCII letter, a digit or "/" at the start of s.
func partWordStart(s string) bool { return s[0] < 0x80 && (s[0] == '/' || !partPunct(s[0])) }

// ---- one part of a line ----

type partOpt struct{ re, note string }

// partLeft gives the ways to remove the text l in front of the selection s. r is the text after it.
func partLeft(l, s, r string, num bool) []partOpt {
	if l == "" {
		return []partOpt{{}}
	}
	var out []partOpt
	if p := l[len(l)-1]; partPunct(p) {
		q := sugAwkRe(string(p))
		if strings.IndexByte(s+r, p) < 0 {
			out = append(out, partOpt{".*" + q, string(p) + " 뒤"})
		}
		if strings.Count(l, string(p)) == 1 {
			out = append(out, partOpt{"^" + partClass(string(p), true) + "*" + q, "첫 " + string(p) + " 뒤"})
		}
	}
	if partDigit(s[0]) && !strings.ContainsAny(l, "0123456789") {
		note := ""
		if num {
			note = "숫자만"
		}
		out = append(out, partOpt{"^[^0-9]*", note})
	}
	if partNum.MatchString(l) && partUnit.MatchString(s) {
		out = append(out, partOpt{partReNumber, "단위만"})
	}
	if !partHasWord(l) && partWordStart(s) { // "--name", or the lines of a tree in front of a name
		out = append(out, partOpt{`^[^A-Za-z0-9_\/]*`, "앞 기호 뺌"})
	}
	return out
}

// partRight gives the ways to remove the text r after the selection s.
func partRight(s, r string, num, tar bool) []partOpt {
	if r == "" {
		return []partOpt{{}}
	}
	var out []partOpt
	q := r[0]
	if num && partUnit.MatchString(r) {
		if r == "%" {
			out = append(out, partOpt{"%$", "% 뺀 숫자"})
		}
		out = append(out, partOpt{partReUnits, "단위 뺀 숫자"})
	}
	if partExt.MatchString(r) && !strings.HasSuffix(s, ".tar") {
		if tar {
			out = append(out, partOpt{partReTar, "확장자 뺌"})
		} else if strings.Count(r, ".") == 1 {
			out = append(out, partOpt{partReExt, "확장자 뺌"})
		}
	}
	if partPunct(q) {
		e := sugAwkRe(string(q))
		if strings.IndexByte(s, q) < 0 {
			out = append(out, partOpt{e + ".*", string(q) + " 앞"})
		} else if strings.Count(r, string(q)) == 1 {
			out = append(out, partOpt{e + partClass(string(q), true) + "*$", "마지막 " + string(q) + " 앞"})
		}
	}
	if num && !partDigit(q) && q != '.' && q != ',' {
		out = append(out, partOpt{"[^0-9.,].*", "숫자만"})
	}
	if !partHasWord(r) && partWordStart(s[len(s)-1:]) {
		out = append(out, partOpt{"[^A-Za-z0-9_]*$", "뒤 기호 뺌"})
	}
	if strings.Trim(r, "0123456789") == "" && !partDigit(s[len(s)-1]) {
		out = append(out, partOpt{"[0-9]+$", "끝 숫자 뺌"})
	}
	return out
}

// partAtoms lists the ways to print bytes [s,e) of the text f, best first.
func (x *sugX) partAtoms(f string, s, e, field int, tar bool) []sugAtom {
	if s == 0 && e == len(f) {
		return []sugAtom{{field: field}}
	}
	l, t, r := f[:s], f[s:e], f[e:]
	num := partNum.MatchString(t)
	var trims, splits []sugAtom
	for _, lo := range partLeft(l, t, r, num) {
		for _, ro := range partRight(t, r, num, tar) {
			a := sugAtom{field: field, num: num}
			var notes []string
			for _, o := range []partOpt{lo, ro} {
				if o.re != "" {
					a.subs = append(a.subs, o.re)
				}
				if o.note != "" {
					notes = append(notes, o.note)
				}
			}
			a.note = strings.Join(notes, ", ")
			if l != "" && r != "" && partPairs[l[len(l)-1]] == r[0] {
				a.note = l[len(l)-1:] + " " + r[:1] + " 안"
			}
			switch {
			case lo.re == partReNumber:
				a.guard = []string{partReNumber + "[A-Za-z%]"}
			case num && l == "" && (ro.re == "%$" || ro.re == partReUnits):
				a.guard = []string{"^[0-9.,]+[A-Za-z%]*$"}
			case num && lo.re == "":
				a.guard = []string{"^[0-9]"}
			case num:
				a.guard = []string{strings.TrimPrefix(lo.re, ".*") + "[0-9]"}
			default:
				for _, g := range []string{strings.TrimPrefix(lo.re, ".*"), strings.TrimSuffix(ro.re, ".*")} {
					if g != "" {
						a.guard = append(a.guard, g)
					}
				}
			}
			if v, _ := x.partTrim(a, f); v == t {
				trims = append(trims, a)
			}
		}
	}
	// a piece of a split at the characters next to the selection
	set := ""
	if l != "" {
		set = l[len(l)-1:]
	}
	if r != "" && !strings.Contains(set, r[:1]) {
		set += r[:1]
	}
	ok := !strings.ContainsAny(t, set)
	for i := 0; i < len(set); i++ {
		ok = ok && partPunct(set[i])
	}
	ipv4 := partIP.MatchString(f)
	if ok {
		a := sugAtom{field: field, num: num, k: 1, sepRe: partClass(set, false)}
		for i := 0; i < len(l); i++ {
			if strings.IndexByte(set, l[i]) >= 0 {
				a.k++
			}
		}
		a.need = a.k
		if r != "" {
			a.need++
		}
		a.sep = "/" + a.sepRe + "/"
		if len(set) == 1 {
			a.sep, a.sepRe = `"`+sugAwkStr(set)+`"`, sugAwkRe(set)
		}
		a.note = "구분자 " + set
		if ipv4 && strings.Contains(set, ".") && a.k <= 4 {
			a.need, a.note = 4, fmt.Sprintf("IP %d번째 자리", a.k)
			return append([]sugAtom{a}, trims...)
		}
		splits = append(splits, a)
	}
	return append(trims, splits...)
}

// partTrim does in Go what the awk command does with the text f.
func (x *sugX) partTrim(a sugAtom, f string) (string, bool) {
	good := true
	for _, g := range a.guard {
		if re := x.partRe(g); re == nil || !re.MatchString(f) {
			good = false
		}
	}
	if a.sep != "" {
		re := x.partRe(a.sepRe)
		if re == nil {
			return "", false
		}
		ps := re.Split(f, -1)
		if len(ps) < a.k {
			return "", false
		}
		return ps[a.k-1], good && len(ps) >= a.need
	}
	for _, s := range a.subs {
		re := x.partRe(s)
		if re == nil {
			return "", false
		}
		if at := re.FindStringIndex(f); at != nil {
			f = f[:at[0]] + f[at[1]:]
		}
	}
	return f, good
}

// partText is the field of an atom in a line.
func (x *sugX) partText(fs string, line int, a sugAtom) (string, bool) {
	k := a.field
	switch {
	case k == 0:
		return x.c.Lines[line], true
	case k < 0:
		k = len(x.toks(fs, line))
	}
	return x.tok(fs, line, k)
}

// keyAtoms lists the ways to print the value of a key=value pair that starts at the area.
func (x *sugX) keyAtoms(line string, sp sugSpan) []sugAtom {
	m := partKey.FindStringSubmatch(line[:sp.s])
	if m == nil {
		return nil
	}
	key, quote, t, r := m[1], m[2], line[sp.s:sp.e], line[sp.e:]
	num := partNum.MatchString(t)
	head := sugAwkRe(key + "=" + quote)
	del, guard := ".*"+head, head
	const word = "[A-Za-z0-9_.-]"
	if re := x.partRe(word + sugAwkRe(key+"=")); re != nil {
		for _, l := range x.c.Lines {
			if strings.Contains(l, key+"=") && re.MatchString(l) { // UUID= is also inside PARTUUID=
				del, guard = "^(.*[^A-Za-z0-9_.-])?"+head, "(^|[^A-Za-z0-9_.-])"+head
				break
			}
		}
	}
	var ends []string
	switch {
	case quote != "" && strings.HasPrefix(r, quote):
		ends = []string{sugAwkRe(quote) + ".*"}
	case quote == "" && (r == "" || strings.IndexByte(" \t,;", r[0]) >= 0):
		ends = []string{`[ \t,;].*`}
	case num && !partDigit(r[0]) && r[0] != '.' && r[0] != ',':
		ends = []string{"[^0-9.,].*"}
	}
	var out []sugAtom
	for _, e := range ends {
		a := sugAtom{subs: []string{del, e}, guard: []string{guard}, num: num, key: key, note: key + "= 값"}
		if v, _ := x.partTrim(a, line); v == t {
			out = append(out, a)
		}
	}
	return out
}

// areaWays lists the ways to print one area with the separator fs. Each way is a list of atoms.
func (x *sugX) areaWays(fs string, line int, sp sugSpan) [][]sugAtom {
	text := x.c.Lines[line]
	toks := x.toks(fs, line)
	var out [][]sugAtom
	add := func(as []sugAtom) {
		for _, a := range as {
			out = append(out, []sugAtom{a})
		}
	}
	add(x.keyAtoms(text, sp))
	lineAtoms := func() {
		if fs == "" && (sp.s == 0 || partPunct(text[sp.s-1])) && (sp.e == len(text) || partPunct(text[sp.e])) {
			add(x.partAtoms(text, sp.s, sp.e, 0, false))
		}
	}
	paired := sp.s > 0 && sp.e < len(text) && partPairs[text[sp.s-1]] == text[sp.e] && text[sp.e] != 0 &&
		strings.ContainsAny(text[sp.s:sp.e], " \t")
	if paired {
		lineAtoms()
	}
	i, j := -1, -1
	for n, t := range toks {
		if t.s <= sp.s && sp.s < t.e {
			i = n
		}
		if t.s < sp.e && sp.e <= t.e {
			j = n
		}
	}
	if i >= 0 && j >= i && j-i < partMaxAtoms && (fs == "" || i == j) {
		// the first and the last field can be cut, the fields between them are whole
		ways := [][]sugAtom{nil}
		for n := i; n <= j; n++ {
			t := toks[n]
			s, e := t.s, t.e
			if n == i {
				s = sp.s
			}
			if n == j {
				e = sp.e
			}
			as := x.partAtoms(text[t.s:t.e], s-t.s, e-t.s, n+1, x.hasTar(fs, n+1))
			if n == len(toks)-1 && i == j {
				as = append(as, x.partAtoms(text[t.s:t.e], s-t.s, e-t.s, -1, x.hasTar(fs, n+1))...)
			}
			var next [][]sugAtom
			for _, w := range ways {
				for _, a := range as {
					next = append(next, append(append([]sugAtom(nil), w...), a))
				}
			}
			ways = next
		}
		out = append(out, ways...)
	}
	if !paired {
		lineAtoms()
	}
	return out
}

// hasTar reports if a field has names like a.tar.gz.
func (x *sugX) hasTar(fs string, k int) bool {
	id := fs + "\x00" + strconv.Itoa(k)
	v, ok := x.tar[id]
	if !ok {
		for i := 0; i < len(x.c.Lines) && i < partLook && !v; i++ {
			t, _ := x.tok(fs, i, k)
			v = strings.Contains(t, ".tar.")
		}
		if x.tar == nil {
			x.tar = map[string]bool{}
		}
		x.tar[id] = v
	}
	return v
}

// ---- all parts of the selected lines ----

func partID(as []sugAtom) string {
	var ids []string
	for _, a := range as {
		ids = append(ids, a.id())
	}
	return strings.Join(ids, "\x01")
}

// score counts the lines where the atoms print text of the same kind as the selection.
func (x *sugX) score(fs string, as []sugAtom) int {
	n := 0
	for i := 0; i < len(x.c.Lines) && i < partLook; i++ {
		good := true
		for _, a := range as {
			f, ok := x.partText(fs, i, a)
			if !ok {
				good = false
				break
			}
			v, ok := x.partTrim(a, f)
			if !ok || v == "" || a.num && !partNum.MatchString(v) {
				good = false
				break
			}
		}
		if good {
			n++
		}
	}
	return n
}

// ways finds the ways that print the selection of every line. The best is first.
func (x *sugX) ways(fs string, groups []sugGroup) []sugWay {
	n := len(groups[0].areas)
	for _, g := range groups {
		if len(g.areas) != n {
			return nil
		}
	}
	best := make([][][]sugAtom, n) // for each area, the ways in order
	for ai := 0; ai < n; ai++ {
		var keep [][]sugAtom
		for gi, g := range groups {
			ws := x.areaWays(fs, g.line, g.areas[ai])
			if gi == 0 {
				keep = ws
				continue
			}
			have := map[string][]sugAtom{}
			for _, w := range ws {
				if _, ok := have[partID(w)]; !ok {
					have[partID(w)] = w
				}
			}
			var next [][]sugAtom
			for _, w := range keep {
				o, ok := have[partID(w)]
				if !ok {
					continue
				}
				for i := range w { // a header or a word among numbers: use the form that fits both
					if w[i].num && !o[i].num {
						w[i] = o[i]
					}
				}
				next = append(next, w)
			}
			keep = next
		}
		if len(keep) == 0 {
			return nil
		}
		score := map[string]int{}
		top := 0
		for _, w := range keep {
			s := x.score(fs, w)
			score[partID(w)] = s
			if s > top {
				top = s
			}
		}
		// the order of the rules decides, but a way that misses most of the lines goes back
		sort.SliceStable(keep, func(i, j int) bool {
			return score[partID(keep[i])]*2 >= top && score[partID(keep[j])]*2 < top
		})
		best[ai] = keep
	}
	var out []sugWay
	first := sugWay{fs: fs}
	for _, ws := range best {
		first.atoms = append(first.atoms, ws[0]...)
	}
	if len(first.atoms) > partMaxAtoms {
		return nil
	}
	out = append(out, first)
	if n == 1 { // other meanings of the same selection
		for _, w := range best[0][1:] {
			out = append(out, sugWay{fs: fs, atoms: w})
		}
	}
	return out
}

// ---- awk text ----

// awk gives the condition for lines of the same form, and the statements with and without that condition before them.
func (w sugWay) awk() (cond, stmt, stmtAfterCond string) {
	uses := map[int]int{}
	for _, a := range w.atoms {
		uses[a.field]++
	}
	var conds, lineCopies, preps, prepsAfter, vals []string
	splits := map[string]string{}
	vars, arrays := "xyzuvwpqrs", "abcdefghij"
	for _, a := range w.atoms {
		ref := a.ref()
		for _, g := range a.guard {
			c := ref + "~/" + g + "/"
			if a.field == 0 {
				c = "/" + g + "/"
			}
			if !partHas(conds, c) {
				conds = append(conds, c)
			}
		}
		switch {
		case a.whole():
			vals = append(vals, ref)
		case a.sep != "":
			call := ref + "," // the array name comes between the field and the separator
			arr, ok := splits[call+a.sep]
			if !ok {
				arr = arrays[:1]
				arrays = arrays[1:]
				splits[call+a.sep] = arr
				do := "split(" + ref + ", " + arr + ", " + a.sep + ")"
				preps = append(preps, do)
				conds = append(conds, do+">="+strconv.Itoa(a.need))
			}
			vals = append(vals, arr+"["+strconv.Itoa(a.k)+"]")
		default:
			target := ref
			if a.field == 0 && len(w.atoms) == 1 {
				target = ""
			} else if a.field == 0 || uses[a.field] > 1 {
				target = vars[:1]
				vars = vars[1:]
				lineCopies = append(lineCopies, target+"="+ref)
			}
			for _, s := range a.subs {
				do := "sub(/" + s + `/, ""`
				if target != "" {
					do += ", " + target
				}
				preps, prepsAfter = append(preps, do+")"), append(prepsAfter, do+")")
			}
			if target == "" {
				vals = append(vals, "$0")
			} else {
				vals = append(vals, target)
			}
		}
	}
	end := "print " + strings.Join(vals, ",")
	if end == "print $0" {
		end = "print"
	}
	join := func(ps []string) string {
		return strings.Join(append(append(append([]string(nil), lineCopies...), ps...), end), "; ")
	}
	return strings.Join(conds, "&&"), join(preps), join(prepsAfter)
}

func partHas(list []string, s string) bool {
	for _, l := range list {
		if l == s {
			return true
		}
	}
	return false
}

// fits tells which lines have the form of the way: all, all but the first, or only some.
func (x *sugX) fits(w sugWay) (all, butFirst bool) {
	all, butFirst = true, len(x.c.Lines) > 1
	for i := range x.c.Lines {
		good := true
		for _, a := range w.atoms {
			if a.whole() {
				continue
			}
			f, ok := x.partText(w.fs, i, a)
			if ok {
				_, ok = x.partTrim(a, f)
			}
			good = good && ok
		}
		if !good {
			all = false
		}
		if good == (i == 0) {
			butFirst = false
		}
		if !all && !butFirst {
			break
		}
	}
	return all, butFirst
}

// partBuild makes the awk candidates of one way.
func (x *sugX) partBuild(groups []sugGroup, w sugWay) []sugCand {
	lines := sugGroupLines(groups)
	multi := len(lines) > 1
	cond, stmt, after := w.awk()
	var notes []string
	for _, a := range w.atoms {
		if a.note != "" && !partHas(notes, a.note) {
			notes = append(notes, a.note)
		}
	}
	note := ""
	if len(notes) > 0 {
		note = " (" + strings.Join(notes, ", ") + ")"
	}
	var out []sugCand
	all, butFirst := x.fits(w)
	mixed := !w.whole() && !all && !butFirst // some lines have another form: a loose condition prints wrong text
	add := func(tier int, label, exactLabel, prog string, fixed bool) {
		out = append(out, sugCand{tier: tier, label: label + note, exactLabel: exactLabel, whole: true,
			exactOnly: multi && tier == sugTColumn || mixed && tier == sugTValue, filter: "awk " + sugFSFlag(w.fs) + shQuote(prog), fixed: fixed})
	}
	if !multi {
		if prog, ok := x.marker(lines[0], stmt); ok {
			add(sugTMarker, "위 줄의 표지 단어 기준", "", prog, false)
		}
	}
	switch {
	case w.whole() && (!multi || lines[0] == 0):
		add(sugTColumn, "열 전체", "", "{"+stmt+"}", false)
		if !multi && lines[0] > 0 {
			add(sugTColumn, "첫 줄 제외 열", "", "NR>1{"+stmt+"}", false)
		}
	case all && !(multi && lines[0] == 1):
		add(sugTColumn, "열 전체", "", "{"+stmt+"}", false)
	case all, butFirst:
		add(sugTColumn, "첫 줄 제외 열", "", "NR>1{"+stmt+"}", false)
	default:
		add(sugTColumn, "같은 모양 모두", "", cond+"{"+after+"}", false)
	}
	excl := []int{}
	for _, a := range w.atoms {
		k := a.field
		if k < 0 {
			k = len(x.toks(w.fs, lines[0]))
		}
		excl = append(excl, k)
	}
	for _, c := range x.keyConds(w.fs, lines, excl) {
		add(sugTValue, "값으로 행 찾기", "", c+"{"+stmt+"}", false)
	}
	if pc := sugPosCond(lines); pc != "" {
		add(sugTPos, "줄 번호 고정", "정확한 텍스트 (위치 고정)", pc+"{"+stmt+"}", true)
	}
	return out
}

// partFSes lists the separators to try. A line without blanks is probably a list like CSV.
func (x *sugX) partFSes(groups []sugGroup) []string {
	line := x.c.Lines[groups[0].line]
	var seps []string
	for _, sep := range sugLineSeps {
		ok := true
		for _, g := range groups {
			ok = ok && strings.Contains(x.c.Lines[g.line], sep)
		}
		if ok && sep != "=" && sep != "/" {
			seps = append(seps, sep)
		}
	}
	sort.SliceStable(seps, func(i, j int) bool {
		return strings.Count(line, seps[i]) > strings.Count(line, seps[j])
	})
	if len(sugTokens(line, "")) == 1 && len(seps) > 0 {
		return append(seps, "")
	}
	return append([]string{""}, seps...)
}

// parts finds commands for a selection with the rules of this file. The commands are checked.
func (x *sugX) parts(ctx context.Context, groups []sugGroup, sel []string) []sugRes {
	for _, fs := range x.partFSes(groups) {
		var res []sugRes
		var out string
		for tries, w := range x.ways(fs, groups) {
			if tries == 6 || ctx.Err() != nil {
				break
			}
			r := sugVerify(ctx, x.c.Raw, x.partBuild(groups, w), sel)
			if !partGood(r, len(groups)) {
				continue
			}
			if len(res) == 0 {
				res = r
				out = partColumn(r)
				if len(groups) > 1 || w.key() { // the name of a key says it all
					break
				}
				continue
			}
			// a second meaning of the selection, if the result is different
			if c := partColumn(r); c != "" && c != out && partTail(c) != out {
				for _, one := range r {
					if one.cand.tier == sugTColumn {
						res = append(res, one)
					}
				}
				break
			}
		}
		if len(res) > 0 {
			return res
		}
	}
	return nil
}

// partGood: the command for exactly these lines prints exactly the selection, so the way is right.
func partGood(rs []sugRes, n int) bool {
	for _, r := range rs {
		if r.exact && (r.cand.tier == sugTPos || n > 1) {
			return true
		}
	}
	return false
}

// partTail is text without its first line: a header is no other meaning.
func partTail(s string) string {
	_, tail, _ := strings.Cut(s, "\n")
	return tail
}

func partColumn(rs []sugRes) string {
	for _, r := range rs {
		if r.cand.tier == sugTColumn {
			return r.out
		}
	}
	return ""
}

// keyFirst gives the command for the value of a key when the key is in another field on other lines:
// a field number prints wrong text there.
func (x *sugX) keyFirst(ctx context.Context, groups []sugGroup, sel []string) []sugRes {
	if len(groups) != 1 || len(groups[0].areas) != 1 {
		return nil
	}
	g := groups[0]
	as := x.keyAtoms(x.c.Lines[g.line], g.areas[0])
	if len(as) == 0 {
		return nil
	}
	re := x.partRe("(^|[^A-Za-z0-9_.-])" + sugAwkRe(as[0].key+"="))
	if re == nil {
		return nil
	}
	place := func(line int) int {
		at := re.FindStringIndex(x.c.Lines[line])
		if at == nil {
			return -1
		}
		return len(sugTokens(x.c.Lines[line][:at[1]], ""))
	}
	here, moved := place(g.line), false
	for i := 0; i < len(x.c.Lines) && i < partLook; i++ {
		if p := place(i); p >= 0 && p != here {
			moved = true
			break
		}
	}
	if !moved {
		return nil
	}
	res := sugVerify(ctx, x.c.Raw, x.partBuild(groups, sugWay{atoms: as[:1]}), sel)
	if !partGood(res, 1) {
		return nil
	}
	for _, r := range res {
		if r.cand.tier == sugTColumn {
			r.cand.tier = sugTMarker
			return []sugRes{r}
		}
	}
	return nil
}

// partPerLine is for lines where the parts are at different places: one awk rule for each line.
func (x *sugX) partPerLine(ctx context.Context, groups []sugGroup, sel []string) []sugRes {
	if len(groups) < 2 || len(groups) > 6 {
		return nil
	}
	var rules []string
	for _, g := range groups {
		ws := x.ways("", []sugGroup{g})
		if len(ws) == 0 {
			return nil
		}
		_, stmt, _ := ws[0].awk()
		rules = append(rules, sugPosCond([]int{g.line})+"{"+stmt+"}")
	}
	res := sugVerify(ctx, x.c.Raw, []sugCand{{tier: sugTPos, label: "정확한 텍스트 (위치 고정)", whole: true,
		exactOnly: true, filter: "awk " + shQuote(strings.Join(rules, " ")), fixed: true}}, sel)
	return res
}

// ---- the closest commands ----

// similar gives the closest commands when nothing prints exactly the selection.
func (x *sugX) similar(ctx context.Context, groups []sugGroup, sel []string) []sugRes {
	var out []sugRes
	add := func(rs []sugRes) {
		for _, r := range rs {
			r.cand.label = "비슷함: " + r.cand.label
			r.cand.exactLabel = ""
			r.cand.similar = true
			r.exact = false
			r.cand.tier = len(out) // keep this order
			out = append(out, r)
		}
	}
	rest, restSel := groups, sel
	if groups[0].line == 0 && len(groups) > 1 { // the drag began on the header
		rest, restSel = groups[1:], sel[1:]
		var exact []sugRes
		for _, r := range x.find(ctx, rest, restSel) {
			if r.exact {
				r.cand.label += ", 머리글 뺌"
				exact = append(exact, r)
			}
		}
		add(exact)
	}
	sel = append([]string(nil), sel...)
	for i, g := range groups { // two parts of one field are not next to each other in the output
		if len(g.areas) > 1 {
			sel[i] = ""
			for _, a := range g.areas {
				if t := sugNorm(x.c.Lines[g.line][a.s:a.e]); len(t) > len(sel[i]) {
					sel[i] = t
				}
			}
		}
	}
	// the whole fields that the selection touches
	count, top, idx := map[string]int{}, "", []int(nil)
	for _, g := range rest {
		var is []int
		for n, t := range x.toks("", g.line) {
			for _, a := range g.areas {
				if t.s < a.e && a.s < t.e {
					is = append(is, n+1)
					break
				}
			}
		}
		id := fmt.Sprint(is)
		if count[id]++; len(is) > 0 && len(is) <= partMaxAtoms && count[id] > count[top] {
			top, idx = id, is
		}
	}
	if len(idx) > 0 {
		stmt := sugPrint(idx)
		var cands []sugCand
		cand := func(label, prog string, fixed bool) {
			cands = append(cands, sugCand{label: label, filter: "awk " + shQuote(prog), fixed: fixed})
		}
		rows := func() {
			lines := sugGroupLines(groups)
			for _, c := range x.keyConds("", lines, idx) {
				cand("값으로 행 찾기", c+"{"+stmt+"}", false)
			}
			if pc := sugPosCond(lines); pc != "" {
				cand("줄 번호 고정", pc+"{"+stmt+"}", true)
			}
		}
		if n := len(groups); n > 1 && n < len(x.c.Lines)-1 {
			rows()
		}
		if groups[0].line > 0 {
			cand("첫 줄 제외 열", "NR>1{"+stmt+"}", false)
		}
		cand("열 전체", "{"+stmt+"}", false)
		if len(groups) == 1 {
			rows()
		}
		add(sugVerify(ctx, x.c.Raw, cands, sel))
	}
	if len(out) == 0 {
		rs := sugVerify(ctx, x.c.Raw, x.linesCands(groups), sel)
		for i := range rs {
			rs[i].cand.label = "줄 전체, " + rs[i].cand.label
		}
		add(rs)
	}
	return out
}
