// app_cmd.go - the Command tab, and the way from a candidate to a loop or to many servers.
package main

import (
	"regexp"
	"sort"
	"strings"
)

// openCommand runs the command of the command line. A field has one line, so more lines go to the direct edit.
func (a *app) openCommand(cmd string) {
	cmd = strings.TrimSpace(cmd)
	if strings.Contains(cmd, "\n") {
		a.tab, a.focus = tabLoop, focus{fList, 0}
		a.loop.openText(withFilter(Capture{Target: a.target.String(), Command: cmd}, ""))
		a.say("여러 줄 명령이라 직접 편집으로 열었습니다. F5 로 실행합니다")
		return
	}
	a.command.SetText(strings.ReplaceAll(cmd, "\t", " "))
	a.runCommand()
}

func (a *app) runCommand() {
	cmd, host := strings.TrimSpace(a.command.String()), strings.TrimSpace(a.target.String())
	if cmd == "" {
		a.focus = focus{fCommand, 0}
		a.fail("명령을 입력하십시오. 예: df -h")
		return
	}
	if host != "" {
		if _, err := sshArgs(host); err != nil {
			a.fail(err.Error())
			return
		}
	}
	p := plan{label: cmd, text: cmd, target: host, where: host, limit: commandLimit, danger: dangerous(cmd)}
	if host == "" && p.danger && isGossh(cmd) {
		p.gossh, p.servers = true, -1
	}
	if !a.ready(p.gossh) {
		return
	}
	if p.danger || a.untrusted == cmd {
		a.confirmRun(p)
		return
	}
	a.startRun(p)
}

var (
	hostWord = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*$`)
	hostLike = regexp.MustCompile(`[A-Za-z].*[.0-9]|^\d+(\.\d+){3}$|:.*:`)
	// The argument of these commands is a host name.
	hostCmds = map[string]bool{"nslookup": true, "host": true, "dig": true, "ping": true, "getent": true, "traceroute": true}
)

// hostWords gives the words of a command that can be a host name, the best one first.
// sure = the argument of this command is a host name. "cat df.txt" also has a word like a host name.
func hostWords(cmd string) (words []string, sure bool) {
	if i := strings.IndexAny(cmd, "|;&<>"); i >= 0 {
		cmd = cmd[:i]
	}
	all, err := splitWords(cmd)
	if err != nil || len(all) == 0 {
		return nil, false
	}
	seen := map[string]bool{}
	for _, w := range all[1:] {
		if hostWord.MatchString(w) && strings.Trim(w, "0123456789") != "" && !seen[w] {
			seen[w] = true
			words = append([]string{w}, words...) // the name is mostly the last word: getent hosts node
		}
	}
	if len(words) == 0 {
		return nil, false
	}
	sort.SliceStable(words, func(i, j int) bool { return hostLike.MatchString(words[i]) && !hostLike.MatchString(words[j]) })
	if len(words) > 3 {
		words = words[:3]
	}
	return words, hostCmds[all[0]]
}

type loopChoice struct {
	label string
	spec  LoopSpec
	field string // the field that the operator fills in
	msg   string
}

// loopChoices gives the loops that the L key can make from a candidate.
func loopChoices(c Capture, filter string) []loopChoice {
	var hosts, vals []loopChoice
	words, sure := hostWords(c.Command)
	for _, w := range words {
		spec := templateFromFilter(c.Command, filter, w)
		spec.Remote = c.Target
		hosts = append(hosts, loopChoice{"호스트 파일의 이름마다 반복: " + w + " 자리에 이름을 넣습니다", spec,
			"file", "호스트 파일을 적으십시오. F5 로 실행합니다"})
	}
	val := func(label, source, remote string) {
		vals = append(vals, loopChoice{label, LoopSpec{Template: tplVals, Remote: remote,
			Fields: map[string]string{"source": source, "filter": filter, "command": ""}},
			"command", "값마다 실행할 명령을 적으십시오. {} 자리에 값이 들어갑니다"})
	}
	if c.Target == "" {
		val("드래그한 값마다 반복: 뽑은 값으로 다른 명령을 실행합니다", c.Command, "")
	} else {
		val("드래그한 값마다 반복: "+c.Target+" 에서 실행합니다", c.Command, c.Target)
		val("드래그한 값마다 반복: 지금 서버에서 실행합니다",
			"ssh -o BatchMode=yes "+quoteWord(c.Target)+" "+quoteBoth(c.Command), "")
	}
	if sure {
		return append(hosts, vals...)
	}
	return append(vals, hosts...)
}

// loopMenu is the L key.
func (a *app) loopMenu(cand Candidate) {
	c := *a.out.cap
	if strings.Contains(c.Command, "\n") {
		a.fail("여러 줄 명령의 결과로는 다시 반복문을 만들 수 없습니다. Enter 나 S 를 쓰십시오")
		return
	}
	ch := loopChoices(c, cand.Filter)
	d := &dialog{title: "반복문에 사용", okLabel: "선택",
		body: []string{"명령: " + withFilter(c, cand.Filter), "", "무엇을 반복합니까?"}}
	for _, x := range ch {
		d.items = append(d.items, x.label)
	}
	d.ok = func() string {
		x := ch[d.sel]
		a.toFields(func() {
			a.openSpec(x.spec, x.field)
			a.say(x.msg)
		})
		return ""
	}
	a.dlg = d
}

// manyServers is the G key: the gossh template with the command and the filter.
func (a *app) manyServers(cand Candidate) {
	c := *a.out.cap
	c.Target = ""
	if strings.Contains(c.Command, "\n") {
		a.fail("여러 줄 명령은 gossh 로 실행할 수 없습니다")
		return
	}
	a.toFields(func() {
		a.openSpec(LoopSpec{Template: tplGossh, Fields: map[string]string{"command": withFilter(c, cand.Filter)}}, "file")
		a.say("서버 이름이 있는 호스트 파일을 적고 F5 를 누르십시오")
		a.ready(true) // only for the message when gossh is missing
	})
}

func (a *app) drawCmd(y, h int) []string {
	w := a.w - 2
	tw := 10 + w/8
	cw := a.w - tw - 14
	out := []string{" 대상 " + fieldView(&a.target, tw, a.focus.kind == fTarget, "지금 서버") +
		" 명령 " + fieldView(&a.command, cw, a.focus.kind == fCommand, "예: df -h") + "  "}
	a.onClick(6, y, tw, 1, func(MouseEvt) { a.focus = focus{fTarget, 0} })
	a.onClick(12+tw, y, cw, 1, func(MouseEvt) { a.focus = focus{fCommand, 0} })
	inner := h - 4
	ch := 8 // Suggest gives at most 6 candidates, and the command needs 2 rows
	oh := inner - ch
	out = append(out, "+"+rule(a.outTitle(), w)+"+")
	for _, r := range a.drawOut(1, y+2, w, oh) {
		out = append(out, "|"+r+"|")
	}
	out = append(out, "+"+rule(a.candTitle(), w)+"+")
	for _, r := range a.drawCands(1, y+3+oh, w, ch) {
		out = append(out, "|"+r+"|")
	}
	return append(out, "+"+rule("", w)+"+")
}
