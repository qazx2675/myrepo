package main

// uiko.go — 화면의 결과 코드를 한글 이름으로 보이는 곳. 이름과 설명은 internal/uitext 한곳에만 있습니다.
//
// 터미널이면 한글, 파일·파이프로 받으면 영어 코드 그대로입니다 (자동화가 읽는 글자를 바꾸지 않게).
// 결과 파일(TSV·CSV·check.res)은 언제나 영어 코드입니다. BIOS 속성 이름과 값, BMC 가 보낸 원문은 바꾸지 않습니다.

import (
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"biostool/internal/uitext"
)

// uiKO 가 true 면 화면에 코드 대신 한글 이름을 냅니다 (main 이 정함).
var uiKO bool

const (
	envScreen   = "BIOS_SCREEN" // 화면 글자 방식: utf8 / euckr / ascii (screen.go)
	screenASCII = "ascii"
)

func initScreen() { uiKO = ttyIsTerminal(int(os.Stdout.Fd())) && os.Getenv(envScreen) != screenASCII }

// uiName 은 코드의 화면 이름입니다 (계정 바이너리는 계정 표를 먼저 봄).
func uiName(code string) string {
	if !uiKO {
		return code
	}
	if accountBuild {
		return uitext.Acct(code)
	}
	return uitext.Status(code)
}

// uiNote 는 비고("DIFF [안내]")의 화면 글입니다.
func uiNote(s string) string {
	if !uiKO {
		return s
	}
	return uitext.Text(s, uiName)
}

// uiText 는 툴이 만든 글 한 줄 안의 코드를 바꿉니다.
func uiText(s string) string {
	if !uiKO {
		return s
	}
	return uitext.Line(s, uiName)
}

func uiLines(ls []string) []string {
	if !uiKO {
		return ls
	}
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = uitext.Line(l, uiName)
	}
	return out
}

// uiValue 는 기준값·현재값 칸입니다: 값이 없을 때의 (N/A) 만 바꿉니다.
func uiValue(v string) string {
	if v = showValue(v); uiKO && v == naValue {
		return "(값 없음)"
	}
	return v
}

// uiOut 은 리포트를 쓰는 w 를 한글 화면용으로 감쌉니다.
func uiOut(w io.Writer) io.Writer {
	if !uiKO {
		return w
	}
	return uitext.Writer{W: w, Name: uiName}
}

// uiPick 은 한글 화면이면 ko, 아니면 code 입니다.
func uiPick(ko, code string) string {
	if uiKO {
		return ko
	}
	return code
}

// lineNote 는 결과 줄의 비고입니다. 접속 오류는 BMC 가 돌려준 HTTP 번호를 함께 보입니다.
func lineNote(l ResultLine) string {
	n := uiNote(l.Note)
	if uiKO && l.HostError && l.HTTP >= 300 {
		n += fmt.Sprintf(" (HTTP %d)", l.HTTP)
	}
	return n
}

// ---- 기준값 옆의 기준 ----

// refHead 는 "기준값" 열 제목입니다: 줄들의 기준이 하나면 "기준값(svr001)", 여럿이거나 모르면 "기준값".
// 비교 줄은 기준 서버 이름(모르면 IP)이나 JSON 파일 이름, 프로파일 점검은 프로파일 이름(RefHost 가 비어 있고 RefLabel 이 있음)입니다.
func refHead(lines []ResultLine) string {
	if r := oneRef(lines); r != "" {
		return "기준값(" + tuiTrunc(tuiClean(r), refHeadMax) + ")"
	}
	return "기준값"
}

const refHeadMax = 20

func oneRef(lines []ResultLine) string {
	ref := ""
	for _, l := range lines {
		r := refNameOf(l)
		if r == "" || r == ref {
			continue
		}
		if ref != "" {
			return ""
		}
		ref = r
	}
	return ref
}

func refNameOf(l ResultLine) string {
	if l.RefLabel != "" {
		return l.RefLabel
	}
	return refShown(l.RefHost)
}

// refNameMemo 는 IP 로 적은 기준 서버의 이름입니다 (IP → 이름, 못 찾으면 IP). 한 번 찾은 것은 다시 찾지 않습니다.
var refNameMemo = map[string]string{}

func refShown(host string) string {
	if n, ok := refNameMemo[host]; ok {
		return n
	}
	return host
}

var dnsSlow bool

// lookupAddr 는 DNS 에서 IP 의 이름을 찾습니다 (시험에서 바꿔 끼움).
var lookupAddr = func(ip string) []string {
	ch := make(chan []string, 1)
	go func() { n, _ := net.LookupAddr(ip); ch <- n }()
	select {
	case n := <-ch:
		return n
	case <-time.After(2 * time.Second): // DNS 가 답하지 않으면 다음 이름도 기다리지 않는다
		dnsSlow = true
		return nil
	}
}

// learnRefNames 는 줄들의 기준 서버가 IP 로만 적혀 있으면 hosts 파일, 그다음 DNS 에서 이름을 찾아 둡니다.
// 화면을 그리기 전에 한 번 부릅니다 (그리는 중에는 찾지 않음).
func learnRefNames(lines []ResultLine, hostsPath string) {
	var byIP map[string][]string
	for _, l := range lines {
		h := l.RefHost
		if h == "" {
			continue
		}
		if _, ok := refNameMemo[h]; ok {
			continue
		}
		name, port := h, ""
		if x, p, ok := splitPort(h); ok {
			name, port = x, p
		}
		ip := net.ParseIP(name)
		if ip == nil {
			refNameMemo[h] = h
			continue
		}
		if byIP == nil {
			byIP = map[string][]string{}
			if b, err := os.ReadFile(hostsPath); err == nil {
				byIP = parseHostNames(string(b))
			}
		}
		n := ""
		if !ip.IsLoopback() {
			n = mgmtBase(byIP[ip.String()])
		}
		if n == "" && !ip.IsLoopback() && !dnsSlow {
			if ds := lookupAddr(ip.String()); len(ds) > 0 {
				short, _, _ := strings.Cut(strings.TrimSuffix(ds[0], "."), ".")
				n = trimMgmt(short)
			}
		}
		if n == "" {
			n = name
		}
		if port != "" {
			n += ":" + port
		}
		refNameMemo[h] = n
	}
}

// refTitle 은 제목 줄의 기준 설명입니다: 기준 서버가 하나면 "기준 서버 svr001 (192.0.2.11)", 아니면 label 그대로.
func refTitle(label string, lines []ResultLine) string {
	r, ip := "", ""
	if !uiKO {
		return "기준 " + label
	}
	for _, l := range lines {
		if l.RefLabel != "" || l.RefHost == "" {
			continue
		}
		if n := refNameOf(l); r == "" {
			r, ip = n, l.RefIP
		} else if n != r {
			return "기준 " + label
		}
	}
	if r == "" {
		return "기준 " + label
	}
	if ip == "" || ip == "-" || strings.HasPrefix(r, ip) {
		return "기준 서버 " + r
	}
	return "기준 서버 " + r + " (" + ip + ")"
}

// ---- HTTP 코드 설명 ----

// httpHits 는 결과 줄(접속 오류)의 HTTP 번호를 많은 순으로 셉니다.
func httpHits(lines []ResultLine) []uitext.HTTPHit {
	var ts []string
	for _, l := range lines {
		if l.HostError && l.HTTP >= 300 {
			ts = append(ts, fmt.Sprintf("HTTP %d", l.HTTP))
		}
	}
	return uitext.Count(false, ts...)
}

// httpNoteLines 는 설명 줄들을 폭 w 의 오른쪽에 맞춥니다 (100칸보다 좁으면 왼쪽). w 가 0 이면 터미널이 아니라 왼쪽입니다.
func httpNoteLines(color bool, w int, hits []uitext.HTTPHit) []string {
	ls := uitext.HTTPLines(hits)
	max := 0
	for _, l := range ls {
		max = tuiMaxInt(max, tuiStrWidth(l))
	}
	pad := " "
	if w >= 100 {
		pad = strings.Repeat(" ", tuiMaxInt(w-max-1, 1))
	}
	out := make([]string, 0, len(ls))
	for i, l := range ls {
		st := ""
		if i%2 == 0 {
			st = tuiStYellow
		}
		if w <= 0 {
			out = append(out, l)
			continue
		}
		out = append(out, tuiSegLine(color, w, tuiSeg{pad, ""}, tuiSeg{l, st}))
	}
	return out
}

// printHTTPNotes 는 화면 출력(-plain·리포트)의 맨 아래에 HTTP 코드 설명을 냅니다. 터미널이면 결과 바로 아래, 파일·파이프면 표준에러로만 냅니다.
func printHTTPNotes(hits []uitext.HTTPHit) {
	if len(hits) == 0 {
		return
	}
	w, out := 0, io.Writer(os.Stderr)
	if ttyIsTerminal(int(os.Stdout.Fd())) {
		out = os.Stdout
		w, _ = tuiTermSize(int(os.Stdout.Fd()))
		w = tuiMaxInt(w-1, 1)
	}
	fmt.Fprintln(out)
	for _, l := range httpNoteLines(colorEnabled(os.Stdout), w, hits) {
		fmt.Fprintln(out, l)
	}
}

// withRefLabel 은 프로파일 점검 줄에 기준 이름(프로파일)을 붙입니다 (화면의 "기준값(VM)" 용).
func withRefLabel(lines []ResultLine, name string) []ResultLine {
	for i := range lines {
		lines[i].RefLabel = name
	}
	return lines
}

// onScreen 은 w 가 이 프로세스의 표준출력(한글 화면용으로 감싼 것 포함)인지 봅니다.
func onScreen(w io.Writer) bool {
	if u, ok := w.(uitext.Writer); ok {
		w = u.W
	}
	f, ok := w.(*os.File)
	return ok && f == os.Stdout
}

// printNotesFor 는 텍스트 리포트 끝에 거기 나온 HTTP 코드의 설명을 냅니다 (화면일 때만).
func printNotesFor(w io.Writer, hits []uitext.HTTPHit) {
	if uiKO && onScreen(w) {
		printHTTPNotes(uitext.Merge(hits))
	}
}

// hostCounts 는 결과에 나온 대상 수와 그중 접속·조회에 실패한 수입니다 (한 서버의 줄이 몇 개든 한 대).
func hostCounts(vgs []VendorGroups) (all, bad int) {
	seen := map[string]bool{}
	for _, vg := range vgs {
		for _, g := range vg.Groups {
			for _, l := range g.Lines {
				fail := l.HostError && !strings.HasPrefix(l.Note, StatusNoReference) && l.Note != StatusXMLReadOnly // 기준이 없는 것은 접속 실패가 아님
				if e, ok := seen[l.Host]; !ok || !e && fail {
					if seen[l.Host] = fail; !ok {
						all++
					}
					if fail {
						bad++
					}
				}
			}
		}
	}
	return all, bad
}

// countLine 은 집계 한 줄(이름, 오른쪽에 맞춘 수)입니다. 한글 이름은 두 칸 글자라 화면 폭으로 맞춥니다.
func countLine(label string, n, width int) string {
	if !uiKO {
		return fmt.Sprintf("%-16s %7s", label, commaInt(n))
	}
	return tuiPadR(uiName(label), width) + fmt.Sprintf(" %7s", commaInt(n))
}
