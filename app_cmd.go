// app_cmd.go - the command line of the screen and pasted text.
package main

import (
	"fmt"
	"strings"
)

// openCommand runs a command given on the command line of cmdpick.
func (a *app) openCommand(cmd string) {
	cmd = strings.TrimSpace(cmd)
	if strings.Contains(cmd, "\n") {
		a.command.SetText(strings.ReplaceAll(strings.SplitN(cmd, "\n", 2)[0], "\t", " "))
		a.fail("여러 줄 명령은 한 줄씩 쓰십시오. 첫 줄만 넣었습니다")
		return
	}
	a.command.SetText(strings.ReplaceAll(cmd, "\t", " "))
	a.runCommand()
}

func (a *app) runCommand() {
	cmd := strings.TrimSpace(a.command.String())
	if cmd == "" {
		a.focus = focus{fCommand, 0}
		a.fail("명령을 입력하십시오. 예: df -h  (비워 두면 결과 칸에 글을 붙여 넣을 수 있습니다)")
		return
	}
	p := plan{label: cmd, text: cmd, limit: commandLimit, danger: dangerous(cmd)}
	if !a.ready() {
		return
	}
	if p.danger {
		a.confirmRun(p)
		return
	}
	a.startRun(p)
}

// pasteText puts pasted text in the output, as if a command printed it. The command stays empty,
// so a picked filter goes to the command line alone with the cursor in front of it.
func (a *app) pasteText(text string) {
	if a.run != nil {
		a.fail("실행 중에는 붙여 넣을 수 없습니다")
		return
	}
	if strings.TrimSpace(a.command.String()) != "" {
		a.fail("명령이 있을 때는 붙여 넣지 않습니다. 명령을 지우면 결과 칸에 붙여 넣을 수 있습니다")
		return
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if len(text) > captureMax {
		text = text[:captureMax]
	}
	c := Capture{Raw: []byte(text), Pasted: true}
	c.Lines = splitLines(c.Raw)
	a.out.set(c, "붙여넣은 글")
	a.focus = focus{fOut, 0}
	a.say(fmt.Sprintf("붙여넣은 글 %d줄. 필요한 글자를 드래그하십시오", len(a.out.doc.Lines)))
}

func (a *app) drawCmd(y, h int) []string {
	w := a.w - 2
	cw := a.w - 8
	hint := "실행할 명령 입력 후 Enter · 예: df -h  (여러 줄 붙여 넣으면 아래로)"
	if a.focus.kind != fCommand {
		hint = "클릭하고 명령 입력 후 Enter · 예: df -h  (여러 줄 붙여 넣으면 아래로)"
	}
	out := []string{" 명령 " + fieldView(&a.command, cw, a.focus.kind == fCommand, hint) + "  "}
	a.onClick(6, y, cw, 1, func(MouseEvt) { a.focus = focus{fCommand, 0} })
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
