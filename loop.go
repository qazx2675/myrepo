// loop.go - makes the loop text from a template, its fields and a condition. It generates only "for" loops.
package main

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// shLine is one line of generated bash. open means that the line ends with then, else or do.
type shLine struct {
	text string
	open bool
}

// loopParts is a loop before it becomes text.
type loopParts struct {
	before string // line before the loop
	head   string // "for h in ..."
	first  string // the head that has only the first value, "" if it is not known
	guard  string // line at the start of the body
	body   []shLine
	after  string // line at the end of the body
	v      loopVar
}

// BuildLoop makes the text of a loop. Error and warning texts are for the operator.
func BuildLoop(spec LoopSpec) (LoopResult, error) {
	def, ok := findTemplate(spec.Template)
	if !ok {
		return LoopResult{}, fmt.Errorf("알 수 없는 템플릿입니다: %s", spec.Template)
	}
	f, err := readFields(def.Fields, spec.Fields)
	if err != nil {
		return LoopResult{}, err
	}
	var c map[string]string
	if spec.Cond != "" {
		if c, err = readCond(def, spec); err != nil {
			return LoopResult{}, err
		}
	}
	if spec.Template == tplGossh {
		if spec.Remote != "" {
			return LoopResult{}, errors.New("gossh 는 이 서버에서만 실행합니다. 실행 위치를 '지금 서버'로 바꾸십시오")
		}
		return buildGossh(f, spec.Cond, c)
	}

	var res LoopResult
	p, err := buildParts(spec, f, &res)
	if err != nil {
		return LoopResult{}, err
	}
	if cmd, has := f["command"]; has && !strings.Contains(cmd, "{}") && spec.Template != tplCount && spec.Template != tplRetry {
		res.Warnings = append(res.Warnings, "명령에 {} 가 없습니다. 모든 값에 똑같은 명령을 실행합니다")
	}
	if spec.Cond != "" {
		fill := func(s string) (string, error) { return putVar(s, p.v) }
		if p.body, err = condLines(spec.Cond, c, p.body, fill, &p.v); err != nil {
			return LoopResult{}, err
		}
	}

	res.Text = p.render(p.head)
	if p.first != "" {
		res.FirstText = p.render(p.first)
	}
	if spec.Remote == "" {
		res.Check = []string{res.Text}
		return res, nil
	}
	script := res.Text
	if res.Text, err = overSSH(spec.Remote, script); err != nil {
		return LoopResult{}, err
	}
	if res.FirstText != "" {
		if res.FirstText, err = overSSH(spec.Remote, res.FirstText); err != nil {
			return LoopResult{}, err
		}
	}
	res.Check = []string{res.Text, script} // bash -n does not read the heredoc
	return res, nil
}

func findTemplate(id string) (TemplateDef, bool) {
	for _, t := range Templates() {
		if t.ID == id {
			return t, true
		}
	}
	return TemplateDef{}, false
}

// readFields gives each field its value. A missing key takes the default. An empty value stays empty.
func readFields(defs []FieldDef, in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, d := range defs {
		v, ok := in[d.Key]
		if !ok {
			v = d.Default
		}
		if d.Required && strings.TrimSpace(v) == "" {
			return nil, fmt.Errorf("'%s' 칸을 채우십시오", d.Label)
		}
		out[d.Key] = v
	}
	return out, nil
}

func readCond(def TemplateDef, spec LoopSpec) (map[string]string, error) {
	for _, c := range Conds() {
		if c.ID != spec.Cond {
			continue
		}
		for _, id := range def.Conds {
			if id == c.ID {
				return readFields(c.Fields, spec.CondArgs)
			}
		}
		return nil, fmt.Errorf("'%s' 조건은 '%s' 템플릿에 쓸 수 없습니다", c.Name, def.Name)
	}
	return nil, fmt.Errorf("알 수 없는 조건입니다: %s", spec.Cond)
}

// buildParts makes the parts of one local template.
func buildParts(spec LoopSpec, f map[string]string, res *LoopResult) (p loopParts, err error) {
	remote := spec.Remote != ""
	switch spec.Template {
	case tplCount:
		p.v = loopVar{"", "i"}
		err = p.setRange(f["start"], f["end"])

	case tplRange:
		prefix := strings.TrimSpace(f["prefix"])
		if prefix != "" && !safeWord.MatchString(prefix) {
			return p, errors.New("앞 글자에는 영문자, 숫자, - _ . 만 쓰십시오")
		}
		p.v = loopVar{prefix, "i"}
		err = p.setRangeText(f["range"])

	case tplLines:
		p.v = loopVar{"", "i"}
		p.body = []shLine{{text: `echo "` + doubleText(f["text"], holes{"{}": p.v.double}) + `"`}}
		return p, p.setRangeText(f["range"])

	case tplHosts:
		p.v = loopVar{"", "h"}
		if err = p.setHosts(f["file"], remote, res); err != nil {
			return p, err
		}
		if f["filter"] != "" || f["output"] != "" {
			err = p.setOutput(f)
			return p, err
		}

	case tplValues:
		p.v = loopVar{"", "v"}
		var vals []string
		if vals, err = splitWords(f["values"]); err != nil {
			return p, err
		}
		if len(vals) == 0 {
			res.Warnings = append(res.Warnings, "값이 없습니다. 명령을 한 번도 실행하지 않습니다")
		}
		p.setList(vals)

	case tplFiles:
		p.v = loopVar{"", "f"}
		pat := quoteGlob(strings.TrimSpace(f["pattern"]))
		p.head = "for f in " + pat
		p.guard = `[ -e "$f" ] || continue`
		p.first = p.head + "; do\n  [ -e \"$f\" ] && break\ndone\nfor f in \"$f\""

	case tplVals:
		p.v = loopVar{"", "v"}
		src, err := pipeTo(f["source"], f["filter"], remote)
		if err != nil {
			return p, err
		}
		p.before = "mapfile -t vals < <(" + src + ")"
		p.head = `for v in "${vals[@]}"`
		p.first = `for v in "${vals[@]:0:1}"`
		p.guard = `[ -n "$v" ] || continue`

	case tplRetry:
		p.v = loopVar{"", "t"}
		if _, e := strconv.ParseFloat(f["delay"], 64); e != nil || !regexp.MustCompile(`^[0-9.]+$`).MatchString(f["delay"]) {
			return p, errors.New("쉬는 시간은 숫자로 적으십시오. 예: 3")
		}
		if err = p.setRange("1", f["count"]); err != nil {
			return p, errors.New("최대 횟수는 1 이상의 정수로 적으십시오. 예: 5")
		}
		cmd, err := putVar(f["command"], p.v)
		if err != nil {
			return p, err
		}
		p.body = []shLine{{text: group(cmd) + " && break"}}
		p.after = "sleep " + f["delay"]
		return p, nil
	}
	if err != nil {
		return p, err
	}
	cmd, err := putVar(f["command"], p.v)
	p.body = []shLine{{text: cmd}}
	return p, err
}

type holes = map[string]func(string) string

func (p *loopParts) setRange(start, end string) error {
	start, end = strings.TrimSpace(start), strings.TrimSpace(end)
	a, err1 := strconv.ParseUint(start, 10, 31)
	b, err2 := strconv.ParseUint(end, 10, 31)
	if err1 != nil || err2 != nil {
		return errors.New("번호는 0 이상의 정수로 적으십시오. 예: 0, 10")
	}
	if a > b {
		return fmt.Errorf("시작 번호 %s 이(가) 끝 번호 %s 보다 큽니다", start, end)
	}
	seq, width := "seq ", 0
	if len(start) > 1 && start[0] == '0' || len(end) > 1 && end[0] == '0' {
		seq = "seq -w "
		if width = len(start); len(end) > width {
			width = len(end)
		}
	}
	p.head = "for " + p.v.name + " in $(" + seq + start + " " + end + ")"
	p.first = fmt.Sprintf("for %s in %0*d", p.v.name, width, a)
	return nil
}

func (p *loopParts) setRangeText(s string) error {
	part := strings.Split(strings.Trim(strings.TrimSpace(s), "[]"), "-")
	if len(part) != 2 {
		return errors.New("범위는 시작-끝 으로 적으십시오. 예: 001-050")
	}
	return p.setRange(part[0], part[1])
}

// setList puts the values directly in the head.
func (p *loopParts) setList(vals []string) {
	p.head = "for " + p.v.name + " in"
	p.first = p.head
	for i, v := range vals {
		p.head += " " + quoteWord(v)
		if i == 0 {
			p.first = p.head
		}
	}
}

func (p *loopParts) setHosts(field string, remote bool, res *LoopResult) error {
	list, err := readHosts(field)
	if err != nil {
		return err
	}
	if list.hosts == nil {
		if remote {
			return fmt.Errorf("호스트 파일을 읽을 수 없습니다: %s", list.path)
		}
		res.Warnings = append(res.Warnings, "호스트 파일을 읽을 수 없습니다: "+list.path)
		res.HostFile = list.path
		p.head = "for h in $(grep -v '^#' " + quotePath(list.path) + ")"
		return nil
	}
	p.setList(list.hosts)
	if remote { // the file is on this server, so the names go into the loop
		return nil
	}
	if !list.plain {
		if list.path, _, err = writeHosts(list.hosts); err != nil {
			return err
		}
	}
	if list.path != strings.TrimSpace(field) {
		res.Warnings = append(res.Warnings, fmt.Sprintf("한 줄에 하나씩 적은 호스트 파일(%d대)을 만들었습니다: 현재 디렉터리의 %s", len(list.hosts), list.path))
	}
	res.HostFile = list.path
	p.head = "for h in $(grep -v '^#' " + quotePath(list.path) + ")"
	return nil
}

// setOutput makes the body that prints one line for each host.
func (p *loopParts) setOutput(f map[string]string) error {
	cmd, err := putVar(f["command"], p.v)
	if err != nil {
		return err
	}
	filter, err := putVar(f["filter"], p.v)
	if err != nil {
		return fmt.Errorf("필터: %w", err)
	}
	if cmd, err = pipeTo(cmd, filter, false); err != nil {
		return err
	}
	format := f["output"]
	if format == "" {
		format = "<결과>"
	}
	p.body = []shLine{{text: "r=" + capture(cmd)}}
	result := func(next string) string { return loopVar{"", "r"}.double(next) }
	if empty := f["empty"]; empty != "" {
		if strings.ContainsAny(empty, "'\"\\$`}") { // not safe inside ${r:-...}
			p.body = append(p.body, shLine{text: `[ -n "$r" ] || r=` + shQuote(empty)})
		} else {
			result = func(string) string { return "${r:-" + empty + "}" }
		}
	}
	p.body = append(p.body, shLine{text: `echo "` + doubleText(format, holes{"{}": p.v.double, "<결과>": result}) + `"`})
	return nil
}

func (p loopParts) render(head string) string {
	var b strings.Builder
	if p.before != "" {
		b.WriteString(p.before + "\n")
	}
	b.WriteString(head + "; do\n")
	if p.guard != "" {
		b.WriteString("  " + p.guard + "\n")
	}
	for _, l := range p.body {
		b.WriteString("  " + l.text + "\n")
	}
	if p.after != "" {
		b.WriteString("  " + p.after + "\n")
	}
	b.WriteString("done")
	return b.String()
}

// condLines puts the body in a condition. v is nil for gossh, which has no loop variable.
func condLines(id string, c map[string]string, body []shLine, fill func(string) (string, error), v *loopVar) ([]shLine, error) {
	if id == condSkip {
		skip := shLine{text: `if [ "` + v.double("") + `" = ` + shQuote(strings.TrimSpace(c["value"])) + ` ]; then continue; fi`}
		return append([]shLine{skip}, body...), nil
	}
	check, err := fill(c["check"])
	if err != nil {
		return nil, fmt.Errorf("검사할 명령: %w", err)
	}
	other := []shLine{{text: ":"}}
	if strings.TrimSpace(c["else"]) != "" {
		cmd, err := fill(c["else"])
		if err != nil {
			return nil, fmt.Errorf("아니면: %w", err)
		}
		other = []shLine{{text: cmd}}
	}
	// literal quotes a word or a path, and fills in {} if there is a loop variable.
	literal := func(s string, quote func(string) string) string {
		if v == nil || !strings.Contains(s, "{}") {
			return quote(s)
		}
		home := ""
		if strings.HasPrefix(s, "~/") {
			home, s = "~/", s[2:]
		}
		return home + `"` + doubleText(s, holes{"{}": v.double}) + `"`
	}
	var out []shLine
	add := func(open bool, text string) { out = append(out, shLine{text, open}) }
	block := func(lines []shLine) {
		for _, l := range lines {
			add(l.open, "  "+l.text)
		}
	}
	hasElse := other[0].text != ":"
	switch id {
	case condOK:
		add(true, "if "+term(check)+"then")
	case condFail:
		add(true, "if "+term(check)+"then")
		body, other, hasElse = other, body, true
	case condWord:
		src, err := pipeTo(check, "grep -qF -- "+literal(c["word"], shQuote), false)
		if err != nil {
			return nil, err
		}
		add(true, "if "+src+"; then")
	case condExists:
		add(true, "if [ -e "+literal(strings.TrimSpace(c["path"]), quotePath)+" ]; then")
	case condNumber:
		op, ok := map[string]string{">=": "-ge", ">": "-gt", "<=": "-le", "<": "-lt", "=": "-eq", "==": "-eq",
			"이상": "-ge", "초과": "-gt", "이하": "-le", "미만": "-lt", "같음": "-eq"}[strings.TrimSpace(c["op"])]
		if !ok {
			return nil, errors.New("비교 칸에는 >= > <= < = 중 하나를 적으십시오")
		}
		num := strings.TrimSpace(c["number"])
		if _, err := strconv.ParseInt(num, 10, 63); err != nil {
			return nil, errors.New("기준 숫자는 정수로 적으십시오. 예: 90")
		}
		name := ""
		if v != nil {
			name = v.double(":") + ": "
		}
		add(false, "n="+capture(trimEnd(check)))
		add(true, `if [ "$n" `+op+" "+num+" ] 2>/dev/null; then")
		block(body)
		add(true, `elif [ "$n" -eq "$n" ] 2>/dev/null; then`)
		block(other)
		add(true, "else")
		add(false, `  echo "`+name+`정수가 아닌 값이라 건너뜁니다: '$n'"`)
		add(false, "fi")
		return out, nil
	}
	block(body)
	if hasElse {
		add(true, "else")
		block(other)
	}
	add(false, "fi")
	return out, nil
}

// capture makes $(cmd). "$((" would start arithmetic.
func capture(cmd string) string {
	if strings.HasPrefix(cmd, "(") {
		cmd = " " + cmd
	}
	return "$(" + cmd + ")"
}

// trimEnd removes spaces and ";" from the end of a command.
func trimEnd(cmd string) string {
	t := strings.TrimRight(cmd, " \t\n;")
	if strings.HasSuffix(t, `\`) { // find ... {} \;
		return strings.TrimRight(cmd, " \t\n")
	}
	return strings.TrimSpace(t)
}

// term ends a command, so that a shell keyword can follow on the same line.
func term(cmd string) string {
	cmd = trimEnd(cmd)
	if strings.HasSuffix(cmd, "&") {
		return cmd + " "
	}
	return cmd + "; "
}

// group puts { } around a command that has more than one part, so that the next | or && applies to all of it.
func group(cmd string) string {
	cmd = trimEnd(cmd)
	st, err := quoteStates(cmd)
	if err != nil {
		return cmd
	}
	for i := range cmd {
		if st[i] != qPlain {
			continue
		}
		amp := cmd[i] == '&' && (i == 0 || cmd[i-1] != '>' && cmd[i-1] != '<') && (i+1 == len(cmd) || cmd[i+1] != '>')
		if amp || cmd[i] == ';' || cmd[i] == '\n' || strings.HasPrefix(cmd[i:], "||") {
			return "{ " + term(cmd) + "}"
		}
	}
	return cmd
}

// pipeTo joins a command and a filter. noInput stops the command from reading the script of a remote loop.
func pipeTo(cmd, filter string, noInput bool) (string, error) {
	for _, s := range []string{cmd, filter} {
		if _, err := quoteStates(s); err != nil {
			return "", err
		}
	}
	filter = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(filter), "|"))
	if noInput {
		cmd = "{ " + term(cmd) + "} </dev/null"
	} else if filter != "" {
		cmd = group(cmd)
	} else {
		cmd = trimEnd(cmd)
	}
	if filter != "" {
		cmd += " | " + filter
	}
	return cmd, nil
}

// quoteGlob quotes a file pattern, but keeps the pattern characters and a leading "~/".
func quoteGlob(p string) string {
	var b strings.Builder
	if strings.HasPrefix(p, "~/") {
		b.WriteString("~/")
		p = p[2:]
	}
	text := ""
	flush := func() {
		if text != "" {
			b.WriteString(quoteWord(text))
			text = ""
		}
	}
	for _, r := range p {
		if strings.ContainsRune("*?[]{}", r) {
			flush()
			b.WriteRune(r)
		} else {
			text += string(r)
		}
	}
	flush()
	return b.String()
}

// overSSH runs a loop on another server. "bash -s" makes the login shell of that server unimportant.
func overSSH(host, script string) (string, error) {
	args, err := sshArgs(host)
	if err != nil {
		return "", err
	}
	text := "ssh"
	for _, a := range args {
		text += " " + quoteWord(a)
	}
	script += " </dev/null"
	end := "EOF"
	for i := 1; strings.Contains(script, end); i++ {
		end = "EOF" + strconv.Itoa(i)
	}
	return text + " 'bash -s' <<'" + end + "'\n" + script + "\n" + end, nil
}

// templateFromFilter makes the host file loop for a command and a filter from a drag. value is the host name in the command.
func templateFromFilter(command, filter, value string) LoopSpec {
	value = strings.TrimSpace(value)
	return LoopSpec{Template: tplHosts, Fields: map[string]string{
		"file":    "hosts.txt",
		"command": putHole(command, value),
		"filter":  putHole(filter, value),
		"output":  "{} <결과>",
		"empty":   defaultEmpty,
	}}
}

// gosshCommand makes the command that runs cmd on all hosts of the file. The login shell there can be bash or tcsh.
func gosshCommand(hostFile, cmd string) (text string, warnings []string) {
	if strings.Contains(cmd, "!") {
		warnings = append(warnings, "명령에 ! 가 있습니다. 로그인 셸이 tcsh 이면 ! 가 다른 글자로 바뀔 수 있어서 bash 로 감쌌습니다. 실행 결과를 확인하십시오")
	}
	if strings.Contains(cmd, "\n") {
		warnings = append(warnings, "명령이 여러 줄입니다. 로그인 셸이 tcsh 인 서버에서는 실패할 수 있습니다. 한 줄로 쓰십시오")
	}
	if needsBash(cmd) {
		cmd = "bash -c " + quoteBoth(cmd)
	}
	return gosshText(hostFile, cmd), warnings
}

func gosshText(hostFile, cmd string) string {
	return "gossh -w " + quotePath(hostFile) + " " + quoteBoth(cmd)
}

var bashOnly = regexp.MustCompile("2>|>&|&>|\\$\\(|\\$\\{|\\$'|[<>]\\(|<<|\\(\\(|\\[\\[|(^|[;&|({]\\s*)(\\w+=|(if|for|case|export|source|\\.)\\s)")

// needsBash tells if tcsh cannot read a command in the same way as bash.
func needsBash(cmd string) bool {
	st, err := quoteStates(cmd)
	if err != nil {
		return false
	}
	b := []byte(cmd)
	for i := range b {
		if st[i] == qSingle || st[i] == qEscaped {
			b[i] = 'x'
		}
	}
	return strings.Contains(cmd, "!") || bashOnly.Match(b)
}

func buildGossh(f map[string]string, cond string, c map[string]string) (LoopResult, error) {
	list, err := readHosts(f["file"])
	if err != nil {
		return LoopResult{}, err
	}
	res := LoopResult{Gossh: true, HostFile: list.path}
	if list.hosts == nil {
		res.Warnings = append(res.Warnings, "호스트 파일을 읽을 수 없습니다: "+list.path)
	} else if list.path != strings.TrimSpace(f["file"]) {
		res.Warnings = append(res.Warnings, fmt.Sprintf("적은 서버 이름으로 호스트 파일(%d대)을 만들었습니다: 현재 디렉터리의 %s", len(list.hosts), list.path))
	}
	cmd := strings.TrimSpace(f["command"])
	for _, s := range []string{cmd, c["check"], c["else"]} {
		if _, err := quoteStates(s); err != nil {
			return LoopResult{}, err
		}
		if strings.Contains(s, "\n") {
			return LoopResult{}, errors.New("gossh 명령은 한 줄로 쓰십시오")
		}
	}
	all := cmd + c["check"] + c["else"] + c["path"] + c["word"]
	if strings.Contains(all, "{}") && !strings.Contains(all, "-exec") && !strings.Contains(all, "xargs") {
		res.Warnings = append(res.Warnings, "gossh 템플릿은 {} 를 서버 이름으로 바꾸지 않습니다. 서버 이름을 값으로 쓰려면 '호스트: 여기서' 템플릿을 고르십시오")
	}
	inner := cmd
	if cond != "" {
		keep := func(s string) (string, error) { return s, nil }
		lines, err := condLines(cond, c, []shLine{{text: cmd}}, keep, nil)
		if err != nil {
			return LoopResult{}, err
		}
		inner = ""
		for _, l := range lines {
			if l.open {
				inner += strings.TrimSpace(l.text) + " "
			} else {
				inner += term(l.text)
			}
		}
		inner = trimEnd(inner)
	}
	text, warn := gosshCommand(list.path, inner)
	res.Warnings = append(res.Warnings, warn...)
	if cond != "" {
		text = gosshText(list.path, "bash -c "+quoteBoth(inner))
	}
	flag := "gossh -w "
	if strings.EqualFold(strings.TrimSpace(f["group"]), "y") {
		text = strings.Replace(text, flag, "gossh -b -w ", 1)
		flag = "gossh -b -w "
	}
	res.Text = text
	res.Check = []string{text, inner}
	if list.hosts != nil {
		// A process substitution holds the first host, so no file is necessary.
		rest := strings.TrimPrefix(text, flag+quotePath(list.path))
		res.FirstText = flag + `<(printf '%s\n' ` + quoteWord(list.hosts[0]) + ")" + rest
	}
	return res, nil
}
