package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// palette holds the ANSI colors of the old mn (empty strings = no color).
type palette struct{ R, Sec, Num, Path, Desc, Plain, Dim string }

var (
	plainPalette = palette{}
	ansiPalette  = palette{
		R:     "\x1b[0m",
		Sec:   "\x1b[1;33m",
		Num:   "\x1b[35m",
		Path:  "\x1b[36m",
		Desc:  "\x1b[32m",
		Plain: "\x1b[94m",
		Dim:   "\x1b[2m",
	}
)

// useColor is the rule of the old mn: stdout is a terminal and NO_COLOR is empty.
func useColor(isTTY bool, noColor string) bool { return isTTY && noColor == "" }

func paletteFor(w io.Writer) palette {
	if f, ok := w.(*os.File); ok && useColor(isTerminal(f), os.Getenv("NO_COLOR")) {
		return ansiPalette
	}
	return plainPalette
}

// Dispatch runs one list-mode command line (the user arguments of mnc / mn <args>).
func Dispatch(a *App, errw io.Writer, args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			PrintHelp(a.Out, a.confPath(), a.recPath())
			return 0
		case "-r":
			return RunRec(a, errw, args[1:])
		case "-q":
			return RunQuery(a, errw, args[1:])
		}
	}
	return RunList(a, errw, args)
}

func (a *App) confPath() string {
	if a.Conf != nil {
		return a.Conf.Path
	}
	return ""
}

func (a *App) recPath() string {
	if a.Rec != nil {
		return a.Rec.Path
	}
	return ""
}

// RunList is the mnc behavior: list, number move, keyword search.
func RunList(a *App, errw io.Writer, args []string) int {
	return listRun(a, errw, args, paletteFor(a.Out))
}

func listRun(a *App, errw io.Writer, args []string, pal palette) int {
	out := bufio.NewWriter(a.Out)
	defer out.Flush()
	c := a.Conf
	first := ""
	if len(args) > 0 {
		first = args[0]
	}
	switch first {
	case "", "ls", "-l":
		all := make([]int, len(c.Items))
		for i := range all {
			all[i] = i
		}
		showEntries(out, c, all, pal)
		return 0
	}
	if len(args) == 1 && isDigits(args[0]) {
		return goNumber(a, out, errw, args[0], pal)
	}
	return doSearch(a, out, errw, args, pal)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// showEntries prints items in the format of show_entries of the old mn.
func showEntries(w io.Writer, c *Conf, idx []int, pal palette) {
	lastTop := ""
	lastSec := "\x01"
	for _, i := range idx {
		it := c.Items[i]
		sec := it.SectionString()
		top, sub := sec, ""
		if k := strings.IndexByte(sec, '/'); k >= 0 {
			top, sub = sec[:k], sec[k+1:]
		}
		if top != lastTop {
			fmt.Fprintf(w, "%s%s%s\n", pal.Sec, top, pal.R)
			lastTop = top
		}
		if sec != lastSec && sub != "" {
			fmt.Fprintf(w, " %s%s%s\n", pal.Sec, sub, pal.R)
		}
		lastSec = sec

		ind := " "
		if sub != "" {
			ind = "   "
		}
		if it.IsPath {
			fmt.Fprintf(w, "%s- %s[%d]%s %s%s%s\n", ind, pal.Num, it.Num, pal.R, pal.Path, it.Name, pal.R)
		} else {
			fmt.Fprintf(w, "%s- %s%s%s\n", ind, pal.Plain, it.Name, pal.R)
		}
		pad := ind + "     "
		for n, dl := range it.DescLines() {
			if n == 0 {
				fmt.Fprintf(w, "%s%s|_%s %s%s%s\n", pad, pal.Dim, pal.R, pal.Desc, dl, pal.R)
			} else {
				fmt.Fprintf(w, "%s   %s%s%s\n", pad, pal.Desc, dl, pal.R)
			}
		}
	}
}

// doCd writes the move line and prints the move message (do_cd of the old mn).
func doCd(a *App, w io.Writer, errw io.Writer, p, key string, pal palette) int {
	if err := WriteCd(a.CdFile, p); err != nil {
		if errors.Is(err, ErrUnsafePath) {
			fmt.Fprintf(errw, "오류: 경로에 사용할 수 없는 문자(\" ` $ \\ 줄바꿈)가 있어 이동하지 않습니다: %s\n", p)
		} else {
			fmt.Fprintf(errw, "오류: %s 파일에 기록할 수 없습니다.\n", a.CdFile)
		}
		return 1
	}
	RecordMove(a.StatsPath, key)
	fmt.Fprintf(w, "이동: %s%s%s\n", pal.Path, p, pal.R)
	directShell(a, errw, p)
	return 0
}

func goNumber(a *App, w io.Writer, errw io.Writer, arg string, pal palette) int {
	np := a.Conf.PathCount()
	if len(arg) > 9 {
		fmt.Fprintf(errw, "오류: 번호가 범위를 벗어났습니다 (1~%d).\n", np)
		return 1
	}
	n, _ := strconv.Atoi(arg) // digits only, at most 9: decimal even with leading zeros
	idx := a.Conf.PathItem(n)
	if idx < 0 {
		fmt.Fprintf(errw, "오류: 번호 %s 은(는) 범위를 벗어났습니다 (1~%d).\n", arg, np)
		return 1
	}
	return doCd(a, w, errw, a.Conf.Items[idx].Name, a.Conf.Items[idx].Key, pal)
}

func doSearch(a *App, w io.Writer, errw io.Writer, args []string, pal palette) int {
	joined := strings.Join(args, " ")
	kw := asciiLower(joined)
	var hits []int
	pm, qm, only := 0, 0, -1
	for i, it := range a.Conf.Items {
		hay := asciiLower(it.Name + " " + strings.Join(it.DescLines(), "\n"))
		if strings.Contains(hay, kw) {
			hits = append(hits, i)
			if it.IsPath {
				pm++
				only = i
			} else {
				qm++
			}
		}
	}
	if len(hits) == 0 {
		fmt.Fprintf(errw, "일치하는 항목이 없습니다: %s\n", joined)
		return 1
	}
	if pm == 1 && qm == 0 {
		return doCd(a, w, errw, a.Conf.Items[only].Name, a.Conf.Items[only].Key, pal)
	}
	showEntries(w, a.Conf, hits, pal)
	if pm >= 1 {
		fmt.Fprintln(w, "번호로 이동: mnc <번호>")
	}
	return 0
}

// RunRec handles "-r", "-r <tool>" and "-r <tool> <n>" (args after -r). A tool name can
// have spaces ("GPU 체크스크립트"): the words before a last number are the name.
func RunRec(a *App, errw io.Writer, args []string) int {
	r := a.Rec
	if r == nil || !r.Found {
		p := ""
		if r != nil {
			p = r.Path
		}
		fmt.Fprintf(errw, "오류: recommend.conf 가 없습니다: %s\n", p)
		return 1
	}
	name, num := strings.Join(args, " "), ""
	if len(args) >= 2 && isDigits(args[len(args)-1]) && r.toolIndex(name) < 0 {
		// "RHEL 8" is a tool name when such a tool exists, else tool "RHEL" task 8
		name, num = strings.Join(args[:len(args)-1], " "), args[len(args)-1]
	}
	out := bufio.NewWriter(a.Out)
	defer out.Flush()
	if len(args) == 0 {
		for i, t := range r.Tools {
			note := ""
			if t.Item < 0 {
				note = " (목록에 없음)"
			}
			fmt.Fprintf(out, "[%d] %s (%d개)%s\n", i+1, t.Name, len(t.Tasks), note)
		}
		return 0
	}
	ti := r.toolIndex(name)
	if ti < 0 {
		fmt.Fprintf(errw, "오류: 추천 작업이 있는 도구가 아닙니다: %s (목록: mnc -r)\n", name)
		return 1
	}
	t := r.Tools[ti]
	if num == "" {
		fmt.Fprintln(out, t.Name)
		for i, tk := range t.Tasks {
			fmt.Fprintf(out, "[%d] %s\n", i+1, tk.Q)
			for _, l := range tk.A {
				fmt.Fprintf(out, "    $ %s\n", l)
			}
			for _, l := range tk.D {
				fmt.Fprintf(out, "    # %s\n", l)
			}
		}
		return 0
	}
	n, err := strconv.Atoi(num)
	if err != nil || n < 1 || n > len(t.Tasks) {
		fmt.Fprintf(errw, "오류: 번호 %s 은(는) 범위를 벗어났습니다 (1~%d).\n", num, len(t.Tasks))
		return 1
	}
	tk := t.Tasks[n-1]
	if len(tk.A) == 0 {
		fmt.Fprintf(errw, "오류: 작업 %d 에는 명령(A 줄)이 없습니다.\n", n)
		return 1
	}
	for _, l := range tk.A {
		fmt.Fprintln(out, l)
	}
	return 0
}

// maxQueryHits is the number of results of mnc -q.
const maxQueryHits = 5

// RunQuery is mnc -q "질문": the best tasks for a question, with commands and option descriptions.
func RunQuery(a *App, errw io.Writer, args []string) int {
	q := strings.TrimSpace(strings.Join(args, " "))
	if q == "" {
		fmt.Fprintln(errw, `사용법: mnc -q "질문"   예) mnc -q "1000대 서버의 ldap 설정파일을 그룹별로 확인"`)
		return 1
	}
	hits := buildQIndex(a.Rec).Search(q, maxQueryHits)
	if len(hits) == 0 {
		fmt.Fprintf(errw, "일치하는 추천 작업이 없습니다: %s (전체 목록: mnc -r)\n", q)
		return 1
	}
	out := bufio.NewWriter(a.Out)
	defer out.Flush()
	for i, h := range hits {
		tl := &a.Rec.Tools[h.Tool]
		tk := &tl.Tasks[h.Task]
		fmt.Fprintf(out, "[%d] %s - %s\n", i+1, tl.Name, tk.Q)
		for _, l := range tk.A {
			fmt.Fprintf(out, "    $ %s\n", l)
		}
		for _, o := range taskOpts(a.Rec.Tools, tl, tk) {
			fmt.Fprintf(out, "    옵션 %s: %s\n", o.Flag, o.Desc)
		}
		for _, l := range tk.D {
			fmt.Fprintf(out, "    # %s\n", l)
		}
		fmt.Fprintf(out, "    (명령만 출력: mnc -r %s %d)\n", shellWord(tl.Name), h.Task+1)
	}
	return 0
}

// shellWord quotes s for a copy-paste command line when it has a space.
func shellWord(s string) string {
	if strings.ContainsAny(s, " \t") {
		return `"` + s + `"`
	}
	return s
}

// PrintHelp prints the help of mn and mnc.
func PrintHelp(w io.Writer, confPath, recPath string) {
	fmt.Fprintf(w, `사용법: mn [명령]     (mnc 는 TUI 없이 목록만 출력)

  mn                      TUI 시작 (터미널이 아니면 목록 출력)
  mnc, mnc -l, mnc ls     전체 목록 출력
  mn <번호>               해당 번호의 디렉토리로 이동 (mnc <번호> 도 같음)
  mn <키워드...>          경로/설명(도구는 이름/설명)에서 검색
                          경로 항목이 1개만 일치하면 바로 이동,
                          여러 개면 일치 목록만 출력
  mn -r                   추천 작업이 있는 도구 목록
  mn -r <도구>            도구의 추천 작업 전체 (Q/A/D, 번호 포함)
  mn -r <도구> <번호>     해당 추천 작업의 명령만 출력 (복사용)
  mn -q "질문"            질문으로 추천 작업 찾기 (상위 5개, 명령·옵션 설명 포함)
                          예) mn -q "1000대 서버의 ldap 설정파일을 그룹별로 확인"
  mn --no-mouse           마우스 모드 없이 TUI 시작
  검색 중 F2              검색창 한/영 전환 (바꾸기: MN_HANGUL_KEY=f3 등, f2~f9 ctrl-space ctrl-영문자)
  mn -h, --help, help     이 도움말

설정 파일: %s
추천 작업: 바이너리 내장 + %s (선택, 현장 추가용)
dir.conf 찾는 순서: $MN_CONF -> 바이너리 옆 dir.conf -> /etc/dir/dir.conf (없으면 빈 목록과 안내)
종료 코드: 0 정상, 1 인자 오류/일치 없음
`, confPath, recPath)
}
