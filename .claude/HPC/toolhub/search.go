// search.go - question search over the recommendation list (no AI, code only).
//
// A question such as "1000대 서버에 대한 ldap설정파일을 그룹별로 확인하려면?" is cut
// into features: ASCII words and Hangul syllable pairs (bigrams). Each task of the
// recommendation list is one document. Its fields have weights (task name 3, task
// keywords 3, question 2, tool keywords 2, commands 1, descriptions 1, option
// descriptions 0.5). A query feature adds idf(feature) * (largest field weight that
// has the feature). Words that every question has ("하려면", "어떻게") are skipped.
package main

import (
	"math"
	"sort"
	"strings"
)

// qDoc is one task in the index.
type qDoc struct {
	tool, task int
	w          map[string]float64 // feature -> largest field weight
}

// qIndex is the search index of one recommendation list.
type qIndex struct {
	docs []qDoc
	idf  map[string]float64
}

// qHit is one search result: tool and task indexes into Rec.Tools.
type qHit struct {
	Tool, Task int
	Score      float64
}

// stopFeatures are features of question words. They are skipped in the query.
var stopFeatures = map[string]bool{}

func init() {
	for _, f := range strings.Fields("하려 려면 어떻 떻게 해야 야해 싶다 싶어 방법 하고 있나 하는 니다 습니 해줘 알려 려줘 할까 하나 되나 수있 있을 을까 대한 해서 하면 확인 보려 보고 하기 위해 위한 무엇 뭐야 어디 는지 은지 인지 한지 하는지 나요 까요 세요 해요 려고 되는 있는 없는 하게 보기 보는 봐야 싶은 돌리 리기 리고 돌려 려서 한번 번에 어서 인하 으로 은데 는데 싶음 어요 돼요 쓰면 이랑 까지") {
		stopFeatures[f] = true
	}
}

func isHangulSyl(r rune) bool { return r >= 0xAC00 && r <= 0xD7A3 }

func isWordByte(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' || r == '/'
}

// normalizeQuery makes ASCII lower case and turns "1000대" / "1000 대" (a number of
// servers) into the word 여러서버.
func normalizeQuery(s string) string {
	s = asciiLower(s)
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] >= '0' && rs[i] <= '9' && (i == 0 || !isWordByte(rs[i-1])) {
			j := i
			for j < len(rs) && rs[j] >= '0' && rs[j] <= '9' {
				j++
			}
			k := j
			for k < len(rs) && rs[k] == ' ' {
				k++
			}
			if k < len(rs) && rs[k] == '대' {
				b.WriteString(" 여러서버 ")
				i = k
				continue
			}
		}
		b.WriteRune(rs[i])
	}
	return b.String()
}

// features cuts text into search features (see the file comment). The text must be
// normalized. A feature can occur more than once.
func features(s string) []string {
	var out []string
	rs := []rune(s)
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case isHangulSyl(r):
			j := i
			for j < len(rs) && isHangulSyl(rs[j]) {
				j++
			}
			if j-i == 1 {
				out = append(out, string(r))
			}
			for k := i; k+1 < j; k++ {
				out = append(out, string(rs[k:k+2]))
			}
			i = j
		case isWordByte(r):
			j := i
			for j < len(rs) && isWordByte(rs[j]) {
				j++
			}
			w := strings.Trim(string(rs[i:j]), "./")
			if len(w) >= 2 {
				out = append(out, w)
				if strings.ContainsAny(w[1:], "-_./") {
					for _, p := range strings.FieldsFunc(w, func(c rune) bool { return c == '-' || c == '_' || c == '.' || c == '/' }) {
						if len(p) >= 2 && p != w {
							out = append(out, p)
						}
					}
				}
			}
			i = j
		default:
			i++
		}
	}
	return out
}

// buildQIndex indexes every task of r.
func buildQIndex(r *Rec) *qIndex {
	ix := &qIndex{idf: map[string]float64{}}
	if r == nil {
		return ix
	}
	add := func(w map[string]float64, text string, weight float64) {
		for _, f := range features(normalizeQuery(text)) {
			if w[f] < weight {
				w[f] = weight
			}
		}
	}
	for ti := range r.Tools {
		tl := &r.Tools[ti]
		for ki := range tl.Tasks {
			tk := &tl.Tasks[ki]
			w := map[string]float64{}
			add(w, tl.Name, 3)
			for _, k := range tk.K {
				add(w, k, 3)
			}
			add(w, tk.Q, 2)
			for _, k := range tl.K {
				add(w, k, 2)
			}
			for _, a := range tk.A {
				add(w, a, 1)
			}
			for _, d := range tk.D {
				add(w, d, 1)
			}
			for _, o := range tl.Opts {
				add(w, o.Flag+" "+o.Desc, 0.5)
			}
			ix.docs = append(ix.docs, qDoc{tool: ti, task: ki, w: w})
		}
	}
	df := map[string]int{}
	for _, d := range ix.docs {
		for f := range d.w {
			df[f]++
		}
	}
	n := float64(len(ix.docs))
	for f, c := range df {
		ix.idf[f] = math.Log(1 + n/float64(c))
	}
	return ix
}

// Search returns at most max tasks that match the question, best first. Equal
// scores keep the order of the recommendation list.
func (ix *qIndex) Search(q string, max int) []qHit {
	if ix == nil {
		return nil
	}
	seen := map[string]bool{}
	var qf []string
	for _, f := range features(normalizeQuery(q)) {
		if !seen[f] && !stopFeatures[f] {
			seen[f] = true
			qf = append(qf, f)
		}
	}
	if len(qf) == 0 {
		return nil
	}
	var hits []qHit
	for _, d := range ix.docs {
		s := 0.0
		for _, f := range qf {
			if w, ok := d.w[f]; ok {
				s += ix.idf[f] * w
			}
		}
		if s > 0 {
			hits = append(hits, qHit{Tool: d.tool, Task: d.task, Score: s})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if max > 0 && len(hits) > max {
		hits = hits[:max]
	}
	return hits
}

// taskOpts returns the option descriptions of the options that the task's commands
// use: first the O lines of the tool itself, then, for a command that runs another
// tool of the list (for example gossh in the ldap_check task), the O lines of that
// tool. An option is used when the command has it as a word ("-w", or "-w=x") outside
// quotes and before the first |, >, & or ;. tools can be nil.
func taskOpts(tools []Tool, tl *Tool, tk *Task) []Opt {
	var out []Opt
	have := func(flag string) bool {
		for _, o := range out {
			if o.Flag == flag {
				return true
			}
		}
		return false
	}
	add := func(opts []Opt, words []string) {
		for _, o := range opts {
			if !have(o.Flag) && hasOptionWord(words, o.Flag) {
				out = append(out, o)
			}
		}
	}
	words := make([][]string, len(tk.A))
	for i, a := range tk.A {
		words[i] = commandWords(a)
	}
	for _, o := range tl.Opts {
		for _, w := range words {
			if !have(o.Flag) && hasOptionWord(w, o.Flag) {
				out = append(out, o)
			}
		}
	}
	for _, w := range words {
		name := commandName(w)
		for k := range tools {
			if &tools[k] != tl && name != "" && asciiEqualFold(tools[k].Name, name) {
				add(tools[k].Opts, w)
			}
		}
	}
	return out
}

func hasOptionWord(words []string, flag string) bool {
	for _, w := range words {
		if w == flag || strings.HasPrefix(w, flag+"=") {
			return true
		}
	}
	return false
}

// commandWords returns the words of the first command in a shell line. Quoted text
// is dropped, and the line ends at the first |, >, & or ; outside quotes.
func commandWords(cmd string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range cmd {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == ' ' || r == '\t':
			flush()
		case r == '|' || r == '>' || r == '&' || r == ';':
			flush()
			return out
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// commandName returns the program name of command words: environment settings
// (X=1) are skipped, "bash x.sh" and "sh x.sh" give the script, and the folder and
// ".sh" are removed ("bash /a/ldap_check.sh" gives "ldap_check").
func commandName(words []string) string {
	i := 0
	for i < len(words) && strings.Contains(words[i], "=") && !strings.HasPrefix(words[i], "-") {
		i++
	}
	if i < len(words) && (words[i] == "bash" || words[i] == "sh") {
		i++
	}
	if i >= len(words) {
		return ""
	}
	n := words[i]
	n = n[strings.LastIndexByte(n, '/')+1:]
	return strings.TrimSuffix(n, ".sh")
}
