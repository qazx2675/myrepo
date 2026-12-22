// suggest.go - makes filter candidates for a selection and checks each one.
package main

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	sugMax     = 6               // most candidates that Suggest returns
	sugTimeout = 3 * time.Second // time limit of one filter
	sugKeyMax  = 12              // key fields: look at the first fields only
	// sugStrip removes colour codes when the captured bytes contain them.
	sugStrip = `sed 's/\x1b\[[0-9;]*[A-Za-z]//g' | `
)

// Tiers set the order of candidates. A lower tier comes first.
const (
	sugTMarker = iota // marker word on a line above
	sugTColumn        // whole column
	sugTValue         // row found by value
	sugTPos           // line number or character position
)

type sugSpan struct{ s, e int }

// sugGroup holds the selected areas of one line (trimmed, not empty).
type sugGroup struct {
	line  int
	areas []sugSpan
}

// sugExt says how to print the selected part of a line.
type sugExt struct {
	fs    string // "" = whitespace fields, else one separator
	stmt  string // awk statements that print the value
	note  string // Korean, added to the label
	idx   []int  // 1-based fields that the selection uses
	fixed bool   // uses a character position
}

func (e sugExt) id() string { return e.fs + "\x00" + e.stmt }

type sugCand struct {
	tier       int
	label      string
	exactLabel string // label when the output equals the selection
	filter     string
	fixed      bool
	exactOnly  bool // keep only when the output equals the selection
	whole      bool // the selection must be whole output lines, not a part of longer lines
	similar    bool // nothing fits exactly, this is only close
}

type sugRes struct {
	cand  sugCand
	out   string
	exact bool
}

// Suggest returns at most 6 filters that print the selected text from c.Raw.
// Each filter was run with bash on c.Raw. An empty result means no candidate passed.
func Suggest(ctx context.Context, c Capture, s Selection) []Candidate {
	groups := sugGroups(c, s)
	if len(groups) == 0 || len(c.Raw) == 0 {
		return nil
	}
	sel := sugSelLines(c, groups)
	x := &sugX{c: c, cache: map[string][][]sugSpan{}}

	if s.Shape == ShapeLines {
		return sugFinish(sugVerify(ctx, c.Raw, x.linesCands(groups), sel))
	}
	res := x.find(ctx, groups, sel)
	if len(res) == 0 {
		res = x.similar(ctx, groups, sel)
	}
	return sugFinish(res)
}

// find returns the commands that print the selection. The order of the rules: whole fields and pieces,
// parts of fields (suggest_part.go), then character positions and one rule for each line.
func (x *sugX) find(ctx context.Context, groups []sugGroup, sel []string) []sugRes {
	res := sugVerify(ctx, x.c.Raw, x.build(groups, sugExts(x.c, groups)), sel)
	if len(res) > 0 {
		return append(x.keyFirst(ctx, groups, sel), res...)
	}
	res = x.parts(ctx, groups, sel)
	old := sugVerify(ctx, x.c.Raw, append(x.fallback(groups), x.perLine(groups)...), sel)
	if len(res) == 0 {
		res = old
	} else {
		for _, r := range old { // a character position is wrong on lines where the length is different
			if r.exact && !(r.cand.fixed && r.cand.tier != sugTPos) {
				res = append(res, r)
			}
		}
	}
	if len(res) == 0 {
		res = x.partPerLine(ctx, groups, sel)
	}
	return res
}

// ---- selection ----

func sugBlank(b byte) bool { return b == ' ' || b == '\t' }

func sugGroups(c Capture, s Selection) []sugGroup {
	areas := append([]Area(nil), s.Areas...)
	sort.SliceStable(areas, func(i, j int) bool {
		if areas[i].Line != areas[j].Line {
			return areas[i].Line < areas[j].Line
		}
		return areas[i].Start < areas[j].Start
	})
	var gs []sugGroup
	for _, a := range areas {
		if a.Line < 0 || a.Line >= len(c.Lines) {
			continue
		}
		line := c.Lines[a.Line]
		st, en := a.Start, a.End
		if st < 0 {
			st = 0
		}
		if en > len(line) {
			en = len(line)
		}
		for st < en && sugBlank(line[st]) {
			st++
		}
		for en > st && sugBlank(line[en-1]) {
			en--
		}
		if st >= en {
			continue
		}
		if n := len(gs); n > 0 && gs[n-1].line == a.Line {
			gs[n-1].areas = append(gs[n-1].areas, sugSpan{st, en})
		} else {
			gs = append(gs, sugGroup{a.Line, []sugSpan{{st, en}}})
		}
	}
	return gs
}

// sugNorm joins runs of blanks to one space. awk prints fields with one space.
func sugNorm(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\r'
	}), " ")
}

// sugSelLines gives the expected output: one line for each group.
func sugSelLines(c Capture, gs []sugGroup) []string {
	out := make([]string, len(gs))
	for i, g := range gs {
		var parts []string
		for _, a := range g.areas {
			parts = append(parts, sugNorm(c.Lines[g.line][a.s:a.e]))
		}
		out[i] = strings.Join(parts, " ")
	}
	return out
}

func sugOutLines(out string) []string {
	ls := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	for i := range ls {
		ls[i] = sugNorm(ls[i])
	}
	return ls
}

// sugContains: every selected line is inside an output line, in order.
func sugContains(out, sel []string) bool {
	j := 0
	for _, w := range sel {
		for j < len(out) && !strings.Contains(out[j], w) {
			j++
		}
		if j >= len(out) {
			return false
		}
		j++
	}
	return true
}

// sugHasLines: every selected line is a complete output line, in order.
func sugHasLines(out, sel []string) bool {
	j := 0
	for _, w := range out {
		if j < len(sel) && w == sel[j] {
			j++
		}
	}
	return j == len(sel)
}

func sugEqual(out, sel []string) bool {
	if len(out) != len(sel) {
		return false
	}
	for i := range out {
		if out[i] != sel[i] {
			return false
		}
	}
	return true
}

// ---- tokens ----

// sugTokens splits a line like awk does. fs "" = blanks, else one separator.
// Pieces of a separator split are trimmed and may be empty.
func sugTokens(line, fs string) []sugSpan {
	var out []sugSpan
	if fs == "" {
		i := 0
		for i < len(line) {
			for i < len(line) && sugBlank(line[i]) {
				i++
			}
			if i >= len(line) {
				break
			}
			st := i
			for i < len(line) && !sugBlank(line[i]) {
				i++
			}
			out = append(out, sugSpan{st, i})
		}
		return out
	}
	sep := fs[0]
	st := 0
	for i := 0; i <= len(line); i++ {
		if i == len(line) || line[i] == sep {
			a, b := st, i
			for a < b && line[a] == ' ' {
				a++
			}
			for b > a && line[b-1] == ' ' {
				b--
			}
			out = append(out, sugSpan{a, b})
			st = i + 1
		}
	}
	return out
}

// sugAlign finds the tokens i..j that the span covers exactly.
func sugAlign(toks []sugSpan, sp sugSpan) (i, j int, ok bool) {
	i, j = -1, -1
	for n, t := range toks {
		if t.e > t.s && t.s == sp.s {
			i = n
		}
		if t.e > t.s && t.e == sp.e {
			j = n
		}
	}
	return i, j, i >= 0 && j >= i
}

func sugHasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func sugPrint(idx []int) string {
	parts := make([]string, len(idx))
	for i, k := range idx {
		parts[i] = "$" + strconv.Itoa(k)
	}
	return "print " + strings.Join(parts, ",")
}

func sugRange(i, j int) []int {
	var idx []int
	for k := i; k <= j; k++ {
		idx = append(idx, k+1)
	}
	return idx
}

// separators for a split of the whole line (-F), and for a split inside one field
var (
	sugLineSeps  = []string{":", ",", ";", "|", "=", "\t", "/"}
	sugFieldSeps = "/:=,;|"
)

// ---- how to print the selection ----

// sugGroupExts lists the ways to print the selection of one line.
func sugGroupExts(line string, areas []sugSpan) []sugExt {
	ws := sugTokens(line, "")
	if len(areas) > 1 { // separate areas: whole fields only
		var idx []int
		for _, a := range areas {
			i, j, ok := sugAlign(ws, a)
			if !ok {
				return nil
			}
			idx = append(idx, sugRange(i, j)...)
		}
		return []sugExt{{stmt: sugPrint(idx), idx: idx}}
	}
	a := areas[0]
	text := line[a.s:a.e]
	var out []sugExt

	// whole fields
	if i, j, ok := sugAlign(ws, a); ok {
		idx := sugRange(i, j)
		out = append(out, sugExt{stmt: sugPrint(idx), idx: idx})
	}
	// one piece of the whole line, split by a separator
	for _, sep := range sugLineSeps {
		if !strings.Contains(line, sep) || strings.Contains(text, sep) {
			continue
		}
		if i, j, ok := sugAlign(sugTokens(line, sep), a); ok && i == j {
			out = append(out, sugExt{fs: sep, stmt: "print $" + strconv.Itoa(i+1),
				note: "구분자 " + sugSepName(sep), idx: []int{i + 1}})
		}
	}
	// one piece inside one field
	for ti, t := range ws {
		if t.s > a.s || a.e > t.e || (t.s == a.s && t.e == a.e) {
			continue
		}
		f := line[t.s:t.e]
		ao, bo := a.s-t.s, a.e-t.s
		for _, sc := range sugFieldSeps {
			sb := byte(sc)
			if strings.IndexByte(f, sb) < 0 || strings.IndexByte(text, sb) >= 0 {
				continue
			}
			if (ao == 0 || f[ao-1] == sb) && (bo == len(f) || f[bo] == sb) {
				k := strings.Count(f[:ao], string(sc)) + 1
				out = append(out, sugExt{
					stmt: fmt.Sprintf(`split($%d, a, "%c"); print a[%d]`, ti+1, sc, k),
					note: "구분자 " + sugSepName(string(sc)), idx: []int{ti + 1}})
			}
		}
		break
	}
	return out
}

func sugSepName(sep string) string {
	if sep == "\t" {
		return "탭"
	}
	return sep
}

// sugExts keeps the ways that work for every selected line.
func sugExts(c Capture, groups []sugGroup) []sugExt {
	var per [][]sugExt
	for _, g := range groups {
		per = append(per, sugGroupExts(c.Lines[g.line], g.areas))
	}
	var out []sugExt
	for _, e := range per[0] {
		ok := true
		for _, p := range per[1:] {
			found := false
			for _, x := range p {
				if x.id() == e.id() {
					found = true
					break
				}
			}
			if !found {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, e)
		}
	}
	return out
}

// ---- escape ----

// sugAwkStr escapes s for the inside of an awk string in double quotes.
func sugAwkStr(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\\':
			b.WriteString(`\\`)
		case ch == '"':
			b.WriteString(`\"`)
		case ch == '\t':
			b.WriteString(`\t`)
		case ch < 0x20 || ch == 0x7f:
			fmt.Fprintf(&b, `\%03o`, ch)
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}

// sugAwkRe escapes s for an awk regular expression between slashes.
func sugAwkRe(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case strings.IndexByte(`\^$.[]|()*+?{}/`, ch) >= 0:
			b.WriteByte('\\')
			b.WriteByte(ch)
		case ch == '\t':
			b.WriteString(`\t`)
		case ch < 0x20 || ch == 0x7f:
			fmt.Fprintf(&b, `\%03o`, ch)
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func sugFSFlag(fs string) string {
	switch fs {
	case "":
		return ""
	case "\t":
		return `-F'\t' `
	case ":", ",", "=", "/":
		return "-F" + fs + " "
	}
	return "-F" + shQuote(fs) + " "
}

// ---- candidates ----

// sugX holds the capture and a cache of the tokens of each line.
type sugX struct {
	c     Capture
	cache map[string][][]sugSpan
	res   map[string]*regexp.Regexp // for suggest_part.go
	tar   map[string]bool
}

func (x *sugX) toks(fs string, line int) []sugSpan {
	t, ok := x.cache[fs]
	if !ok {
		t = make([][]sugSpan, len(x.c.Lines))
		for i, l := range x.c.Lines {
			t[i] = sugTokens(l, fs)
		}
		x.cache[fs] = t
	}
	return t[line]
}

func (x *sugX) tok(fs string, line, k int) (string, bool) {
	ts := x.toks(fs, line)
	if k < 1 || k > len(ts) || ts[k-1].e <= ts[k-1].s {
		return "", false
	}
	return x.c.Lines[line][ts[k-1].s:ts[k-1].e], true
}

func (x *sugX) keyOK(fs string, line, k int, excl []int) (string, bool) {
	for _, e := range excl {
		if e == k {
			return "", false
		}
	}
	v, ok := x.tok(fs, line, k)
	if !ok || len(v) > 60 || !sugHasLetter(v) {
		return "", false
	}
	return v, true
}

func (x *sugX) unique(fs string, line, k int, v string) bool {
	for r := range x.c.Lines {
		if r == line {
			continue
		}
		if w, ok := x.tok(fs, r, k); ok && w == v {
			return false
		}
	}
	return true
}

func sugCond(k int, v string) string {
	return "$" + strconv.Itoa(k) + `=="` + sugAwkStr(v) + `"`
}

// keyConds gives awk conditions that find the selected rows by the value of another field.
func (x *sugX) keyConds(fs string, lines, excl []int) []string {
	if len(lines) == 1 {
		line := lines[0]
		var conds []string
		firstK, firstV := 0, ""
		for k := 1; k <= sugKeyMax; k++ {
			if v, ok := x.keyOK(fs, line, k, excl); ok {
				firstK, firstV = k, v
				conds = append(conds, sugCond(k, v))
				break
			}
		}
		bestK, bestV := 0, ""
		for k := 1; k <= sugKeyMax; k++ {
			if v, ok := x.keyOK(fs, line, k, excl); ok && len(v) > len(bestV) && x.unique(fs, line, k, v) {
				bestK, bestV = k, v
			}
		}
		if bestK > 0 && (bestK != firstK || bestV != firstV) {
			conds = append(conds, sugCond(bestK, bestV))
		}
		return conds
	}
	if len(lines) > 4 {
		return nil
	}
	for k := 1; k <= sugKeyMax; k++ {
		var parts []string
		seen := map[string]bool{}
		good := true
		for _, ln := range lines {
			v, ok := x.keyOK(fs, ln, k, excl)
			if !ok || seen[v] || !x.unique(fs, ln, k, v) {
				good = false
				break
			}
			seen[v] = true
			parts = append(parts, sugCond(k, v))
		}
		if good {
			return []string{strings.Join(parts, "||")}
		}
	}
	return nil
}

// marker builds the filter "start after a marker word on a line above".
// Example: the line "Address: 10.0.0.11" under the line "Name: node01".
func (x *sugX) marker(line int, stmt string) (string, bool) {
	lines := x.c.Lines
	fl := sugTokens(lines[line], "")
	if len(fl) == 0 || fl[0].s != 0 {
		return "", false
	}
	stem := strings.TrimRight(lines[line][:fl[0].e], ":")
	if !sugHasLetter(stem) || len(stem) > 40 {
		return "", false
	}
	n := 0
	for _, l := range lines {
		if strings.HasPrefix(l, stem) {
			n++
		}
	}
	if n < 2 { // the first word of the line is enough
		return "", false
	}
	for r := line - 1; r >= 0 && r >= line-5; r-- {
		ft := sugTokens(lines[r], "")
		if len(ft) == 0 || ft[0].s != 0 {
			continue
		}
		m := lines[r][:ft[0].e]
		if !strings.HasSuffix(m, ":") || !sugHasLetter(m) || len(m) > 40 || strings.HasPrefix(m, stem) {
			continue
		}
		return "/^" + sugAwkRe(m) + "/{f=1} f&&/^" + sugAwkRe(stem) + "/{" + stmt + "; exit}", true
	}
	return "", false
}

func sugPosCond(lines []int) string {
	n := len(lines)
	if n == 1 {
		return "NR==" + strconv.Itoa(lines[0]+1)
	}
	if lines[n-1]-lines[0] == n-1 {
		return fmt.Sprintf("NR>=%d&&NR<=%d", lines[0]+1, lines[n-1]+1)
	}
	if n > 6 {
		return ""
	}
	parts := make([]string, n)
	for i, l := range lines {
		parts[i] = "NR==" + strconv.Itoa(l+1)
	}
	return strings.Join(parts, "||")
}

func sugGroupLines(groups []sugGroup) []int {
	lines := make([]int, len(groups))
	for i, g := range groups {
		lines[i] = g.line
	}
	return lines
}

// build makes the awk candidates for the ways in exts.
func (x *sugX) build(groups []sugGroup, exts []sugExt) []sugCand {
	lines := sugGroupLines(groups)
	multi := len(lines) > 1
	var out []sugCand
	for _, e := range exts {
		flag := sugFSFlag(e.fs)
		note := ""
		if e.note != "" {
			note = " (" + e.note + ")"
		}
		e := e
		add := func(tier int, label, exactLabel, prog string, fixed bool) {
			out = append(out, sugCand{tier: tier, label: label + note, exactLabel: exactLabel,
				filter: "awk " + flag + shQuote(prog), fixed: fixed || e.fixed})
		}
		if !multi {
			if prog, ok := x.marker(lines[0], e.stmt); ok {
				add(sugTMarker, "위 줄의 표지 단어 기준", "", prog, false)
			}
			add(sugTColumn, "열 전체", "", "{"+e.stmt+"}", false)
			if lines[0] >= 1 {
				add(sugTColumn, "첫 줄 제외 열", "", "NR>1{"+e.stmt+"}", false)
			}
		} else {
			// a drag over all rows: new rows must appear too. A part of the rows stays a block (S5).
			prog := "{" + e.stmt + "}"
			label := "열 전체"
			if lines[0] >= 1 {
				prog, label = "NR>1"+prog, "첫 줄 제외 열"
			}
			add(sugTColumn, label, "", prog, false)
			out[len(out)-1].exactOnly = true
		}
		for _, cond := range x.keyConds(e.fs, lines, e.idx) {
			add(sugTValue, "값으로 행 찾기", "", cond+"{"+e.stmt+"}", false)
		}
		if pc := sugPosCond(lines); pc != "" {
			add(sugTPos, "줄 번호 고정", "정확한 텍스트 (위치 고정)", pc+"{"+e.stmt+"}", true)
		}
	}
	return out
}

// uniqueWord finds the longest word of a line that no other line contains.
func (x *sugX) uniqueWord(line int) string {
	best := ""
	for _, t := range sugTokens(x.c.Lines[line], "") {
		w := x.c.Lines[line][t.s:t.e]
		if len(w) <= len(best) || !sugHasLetter(w) && !strings.ContainsAny(w, "0123456789") {
			continue
		}
		found := false
		for r, l := range x.c.Lines {
			if r != line && strings.Contains(l, w) {
				found = true
				break
			}
		}
		if !found {
			best = w
		}
	}
	return best
}

// linesCands makes the candidates for full lines.
func (x *sugX) linesCands(groups []sugGroup) []sugCand {
	lines := sugGroupLines(groups)
	var texts []string
	for _, g := range groups {
		a := g.areas[0]
		texts = append(texts, x.c.Lines[g.line][a.s:a.e])
	}
	var out []sugCand
	if len(lines) == 1 {
		if w := x.uniqueWord(lines[0]); w != "" {
			out = append(out, sugCand{tier: sugTValue, label: "단어로 줄 찾기",
				filter: "grep -F -e " + shQuote(w)})
		}
	}
	if len(lines) <= 4 {
		args := ""
		for _, t := range texts {
			if len(t) > 300 {
				args = ""
				break
			}
			args += " -e " + shQuote(t)
		}
		if args != "" {
			out = append(out, sugCand{tier: sugTValue, label: "내용으로 줄 찾기", filter: "grep -F" + args})
		}
	}
	n := len(lines)
	switch {
	case n == 1:
		out = append(out, sugCand{tier: sugTPos, fixed: true, label: "줄 번호 고정",
			filter: fmt.Sprintf("sed -n '%dp'", lines[0]+1)})
	case lines[n-1]-lines[0] == n-1:
		out = append(out, sugCand{tier: sugTPos, fixed: true, label: "줄 번호 범위 고정",
			filter: fmt.Sprintf("sed -n '%d,%dp'", lines[0]+1, lines[n-1]+1)})
	case n <= 6:
		parts := make([]string, n)
		for i, l := range lines {
			parts[i] = strconv.Itoa(l+1) + "p"
		}
		out = append(out, sugCand{tier: sugTPos, fixed: true, label: "줄 번호 고정",
			filter: "sed -n '" + strings.Join(parts, ";") + "'"})
	}
	return out
}

// fallback uses a character position, and the text itself. It runs when no other rule works.
func (x *sugX) fallback(groups []sugGroup) []sugCand {
	var exts []sugExt
	for _, g := range groups {
		if len(g.areas) != 1 {
			return nil
		}
	}
	g0 := groups[0]
	a0 := g0.areas[0]
	line0 := x.c.Lines[g0.line]

	// a part of one field: substr($i, ...)
	ws0 := sugTokens(line0, "")
	for ti, t := range ws0 {
		if t.s > a0.s || a0.e > t.e {
			continue
		}
		same := true
		for _, g := range groups[1:] {
			ws := sugTokens(x.c.Lines[g.line], "")
			a := g.areas[0]
			if ti >= len(ws) || a.s-ws[ti].s != a0.s-t.s || a.e-a.s != a0.e-a0.s || a.e > ws[ti].e {
				same = false
			}
		}
		if same {
			exts = append(exts, sugSubstr(fmt.Sprintf("$%d", ti+1), line0[t.s:t.e],
				a0.s-t.s, a0.e-t.s, []int{ti + 1}, fmt.Sprintf("%d번째 단어의 문자 위치", ti+1))...)
		}
		break
	}
	// a part of the line: substr($0, ...)
	same := true
	for _, g := range groups[1:] {
		if g.areas[0] != a0 {
			same = false
		}
	}
	if same {
		exts = append(exts, sugSubstr("$0", line0, a0.s, a0.e, nil, "줄의 문자 위치")...)
	}
	out := x.build(groups, exts)
	if len(groups) == 1 {
		out = append(out, sugCand{tier: sugTValue, label: "글자 그대로 찾기",
			filter: "grep -oF -e " + shQuote(line0[a0.s:a0.e])})
	}
	return out
}

// perLine is for areas at different places on different lines: one awk rule for each line.
func (x *sugX) perLine(groups []sugGroup) []sugCand {
	if len(groups) < 2 || len(groups) > 6 {
		return nil
	}
	var rules []string
	for _, g := range groups {
		for _, e := range sugGroupExts(x.c.Lines[g.line], g.areas) {
			if e.fs == "" {
				rules = append(rules, sugPosCond([]int{g.line})+"{"+e.stmt+"}")
				break
			}
		}
	}
	if len(rules) != len(groups) {
		return nil
	}
	return []sugCand{{tier: sugTPos, label: "줄 번호 고정", exactLabel: "정확한 텍스트 (위치 고정)",
		filter: "awk " + shQuote(strings.Join(rules, " ")), fixed: true}}
}

// sugSubstr gives substr() ways for bytes [s,e) of text. awk counts characters or bytes by locale.
func sugSubstr(ref, text string, s, e int, idx []int, note string) []sugExt {
	rs := utf8.RuneCountInString(text[:s])
	rn := utf8.RuneCountInString(text[s:e])
	mk := func(st, n int) sugExt {
		return sugExt{stmt: fmt.Sprintf("print substr(%s, %d, %d)", ref, st, n),
			note: fmt.Sprintf("%s %d~%d", note, st, st+n-1), idx: idx, fixed: true}
	}
	out := []sugExt{mk(rs+1, rn)}
	if rs != s || rn != e-s {
		out = append(out, mk(s+1, e-s))
	}
	return out
}

// ---- check ----

func sugRun(ctx context.Context, raw []byte, filter string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, sugTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-c", filter)
	cmd.Stdin = bytes.NewReader(raw)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.WaitDelay = 500 * time.Millisecond
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", false
	}
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok { // grep exits 1 when nothing matches
			return "", false
		}
	}
	return out.String(), true
}

// sugVerify runs every candidate on raw and keeps those whose output contains the selection.
func sugVerify(ctx context.Context, raw []byte, cands []sugCand, sel []string) []sugRes {
	strip := bytes.IndexByte(raw, 0x1b) >= 0
	res := make([]sugRes, len(cands))
	ok := make([]bool, len(cands))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i := range cands {
		if strings.Contains(cands[i].filter, "!") { // tcsh changes ! inside single quotes
			continue
		}
		if strip {
			cands[i].filter = sugStrip + cands[i].filter
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			out, good := sugRun(ctx, raw, cands[i].filter)
			if !good {
				return
			}
			ol := sugOutLines(out)
			if !sugContains(ol, sel) {
				return
			}
			if cands[i].whole && !sugHasLines(ol, sel) {
				return
			}
			exact := sugEqual(ol, sel)
			if cands[i].exactOnly && !exact {
				return
			}
			ok[i] = true
			res[i] = sugRes{cand: cands[i], out: strings.TrimSuffix(out, "\n"), exact: exact}
		}(i)
	}
	wg.Wait()
	var kept []sugRes
	for i := range res {
		if ok[i] {
			kept = append(kept, res[i])
		}
	}
	return kept
}

// sugFinish orders, removes doubles, and cuts the list.
func sugFinish(res []sugRes) []Candidate {
	sort.SliceStable(res, func(i, j int) bool {
		if res[i].cand.tier != res[j].cand.tier {
			return res[i].cand.tier < res[j].cand.tier
		}
		return res[i].exact && !res[j].exact
	})
	// an exact marker candidate makes the broad candidates wrong or noisy
	markerExact := false
	for _, r := range res {
		if r.cand.tier == sugTMarker && r.exact {
			markerExact = true
		}
	}
	seen := map[string]bool{}
	var out []Candidate
	for _, r := range res {
		if markerExact && !r.exact && (r.cand.tier == sugTColumn || r.cand.tier == sugTValue) {
			continue
		}
		key := r.out + "\x00" + strconv.FormatBool(r.cand.fixed) + strconv.FormatBool(r.cand.exactOnly)
		if seen[key] || seen["f\x00"+r.cand.filter] {
			continue
		}
		seen[key], seen["f\x00"+r.cand.filter] = true, true
		label := r.cand.label
		if r.exact && r.cand.exactLabel != "" {
			label = r.cand.exactLabel
		}
		out = append(out, Candidate{Label: label, Filter: r.cand.filter, Output: r.out,
			Exact: r.exact, Fixed: r.cand.fixed, Similar: r.cand.similar})
		if len(out) == sugMax {
			break
		}
	}
	return out
}
