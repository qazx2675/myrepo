package main

// tui_render.go — TUI·평문 화면 조각을 만드는 순수 함수: 한글 표시 폭, 색, 결과 줄·요약 표(칸 맞춤), 탭 줄,
// 키 안내 줄바꿈, 도움말, 비 tty 평문 출력. 표시 폭 함수는 auto_setup render.go 이식 (이름 앞에 tui).

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"biostool/internal/uitext"
)

// ---- 표시 폭 (동아시아 너비: 한글/CJK/전각 = 2칸) ----

// tuiRuneWidth 는 터미널 표시 칸 수입니다 (제어문자·결합문자·제로폭 0, 한글/CJK/전각 2, 나머지 1).
func tuiRuneWidth(r rune) int {
	switch {
	case r == 0 || r < 0x20 || (r >= 0x7f && r < 0xa0):
		return 0
	case r >= 0x0300 && r <= 0x036f, r >= 0x200b && r <= 0x200f, r >= 0xfe00 && r <= 0xfe0f, r == 0xfeff:
		return 0
	case r >= 0x1100 && r <= 0x115f, // 한글 자모
		r >= 0x2e80 && r <= 0x303e, // CJK 부수·기호
		r >= 0x3041 && r <= 0x33ff, // 가나·한글 호환 자모·CJK 호환
		r >= 0x3400 && r <= 0x4dbf,
		r >= 0x4e00 && r <= 0x9fff, // CJK 통합 한자
		r >= 0xa000 && r <= 0xa4cf,
		r >= 0xa960 && r <= 0xa97f,
		r >= 0xac00 && r <= 0xd7a3, // 한글 음절
		r >= 0xf900 && r <= 0xfaff,
		r >= 0xfe30 && r <= 0xfe6f,
		r >= 0xff00 && r <= 0xff60, // 전각
		r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1f64f,
		r >= 0x1f900 && r <= 0x1f9ff,
		r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}

func tuiStrWidth(s string) int {
	w := 0
	for _, r := range s {
		w += tuiRuneWidth(r)
	}
	return w
}

// tuiClean 은 제어문자(ESC·TAB 포함)를 '?' 로 바꿔 터미널 제어 시퀀스 주입을 막습니다 (값은 BMC·파일에서 온 것).
func tuiClean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || (r >= 0x7f && r < 0xa0) {
			return '?'
		}
		return r
	}, s)
}

// tuiTrunc 는 표시 폭 w 안으로 줄이고 잘렸으면 끝을 … 로 바꿉니다.
func tuiTrunc(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if tuiStrWidth(s) <= w {
		return s
	}
	var sb strings.Builder
	used := 0
	for _, r := range s {
		rw := tuiRuneWidth(r)
		if used+rw > w-1 {
			break
		}
		sb.WriteRune(r)
		used += rw
	}
	sb.WriteString("…")
	return sb.String()
}

// tuiPadR 는 폭 w 로 줄이고(…) 오른쪽을 공백으로 채웁니다.
func tuiPadR(s string, w int) string {
	s = tuiTrunc(tuiClean(s), w)
	if n := w - tuiStrWidth(s); n > 0 {
		s += strings.Repeat(" ", n)
	}
	return s
}

// tuiStripANSI 는 ANSI 시퀀스를 지웁니다 (테스트·폭 계산용).
func tuiStripANSI(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			i = j
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func tuiMaxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func tuiMinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---- 색 ----

const (
	tuiStGreen  = "32"
	tuiStYellow = "33"
	tuiStGray   = "90"
	tuiStRed    = "31"
	tuiStBold   = "1"
	tuiStCyan   = "1;36"
	tuiStRev    = "7"
	tuiStUnder  = "1;4" // 굵은 밑줄 (지금 움직이지 않는 탭 줄의 선택 탭)

	tuiStDim        = "2"    // 흐리게 (키 안내 그룹 이름)
	tuiStRedBold    = "1;31" // 오류 안내 표시 [!]
	tuiStYellowBold = "1;33" // 안내 줄 글
	tuiStStage      = "1;7"  // 단계 줄의 지금 단계 (굵게 + 반전)
)

// tuiSeg 는 색 하나를 가진 글자 조각입니다.
type tuiSeg struct{ t, st string }

func tuiPaint(color bool, st, t string) string {
	if !color || st == "" || t == "" {
		return t
	}
	return "\x1b[" + st + "m" + t + "\x1b[0m"
}

// tuiSegLine 은 조각들을 폭 width 안으로 줄여 한 줄로 만듭니다 (width<=0 이면 자르지 않음).
func tuiSegLine(color bool, width int, segs ...tuiSeg) string {
	var sb strings.Builder
	left := width
	for _, s := range segs {
		full := tuiClean(s.t)
		if width <= 0 {
			sb.WriteString(tuiPaint(color, s.st, full))
			continue
		}
		if left <= 0 {
			break
		}
		t := tuiTrunc(full, left)
		sb.WriteString(tuiPaint(color, s.st, t))
		if t != full { // 잘렸으면 뒤 조각은 버린다 (… 가 반복되지 않게)
			break
		}
		left -= tuiStrWidth(t)
	}
	return sb.String()
}

// ---- 결과 줄·요약 표 ----

// 필터 (TUI 키와 같은 글자)
const (
	tuiFilterAll  = 'a'
	tuiFilterOK   = 'o'
	tuiFilterDiff = 'f'
	tuiFilterNA   = 'n'
	tuiFilterSum  = 's'
)

func tuiFilterName(f rune) string {
	switch f {
	case tuiFilterOK:
		return uiPick("정상만", "OK만")
	case tuiFilterDiff:
		return uiPick("다름만", "difference만")
	case tuiFilterNA:
		return uiPick("확인 불가만", "N/A만")
	case tuiFilterSum:
		return "요약"
	}
	return "전체"
}

// tuiFilterLines 는 필터에 맞는 줄만 고릅니다 (전체·요약은 모두).
func tuiFilterLines(lines []ResultLine, f rune) []ResultLine {
	want := ""
	switch f {
	case tuiFilterOK:
		want = TagOK
	case tuiFilterDiff:
		want = TagDiff
	case tuiFilterNA:
		want = TagNA
	default:
		return lines
	}
	var out []ResultLine
	for _, l := range lines {
		if l.Tag == want {
			out = append(out, l)
		}
	}
	return out
}

// tuiCount 는 태그별 줄 수입니다.
func tuiCount(lines []ResultLine) (ok, diff, na int) {
	for _, l := range lines {
		switch l.Tag {
		case TagOK:
			ok++
		case TagDiff:
			diff++
		default:
			na++
		}
	}
	return
}

// tuiCountReboot 는 줄들에서 재부팅하면 바뀔 값(change)과 적용 Job 이 없는 Pending(noJob)을 셉니다.
func tuiCountReboot(lines ...ResultLine) (change, noJob int) {
	for _, l := range lines {
		switch {
		case l.Reboot == "":
		case strings.HasSuffix(l.Reboot, rebootNoJobTail):
			noJob++
		default:
			change++
		}
	}
	return
}

// tuiTagStyle 은 태그·현재값 색입니다: 호스트 오류 빨강, OK 초록, difference 노랑, N/A 회색 (XML 비교 제외 줄도 회색).
func tuiTagStyle(l ResultLine) string {
	if lineIsError(l) {
		return tuiStRed
	}
	switch l.Tag {
	case TagOK:
		return tuiStGreen
	case TagDiff:
		return tuiStYellow
	}
	return tuiStGray
}

func tuiDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// tuiLineHead 는 결과 줄 표의 머리입니다. 기준값 옆에 무엇을 기준으로 했는지 붙입니다.
func tuiLineHead(lines []ResultLine) []string {
	if uiKO {
		return []string{"결과", "호스트", "IP", "벤더", "모델", "BIOS", "속성", refHead(lines), "현재값", "비고"}
	}
	return []string{"태그", "host", "ip", "vendor", "model", "bios", "attr", refHead(lines), "현재값", "비고"}
}

// tuiLineRow 는 결과 줄 1개를 칸으로 나눕니다. 기준값은 항상 초록(호스트 오류 줄도), 태그·현재값은 태그 색,
// 호스트 오류 줄은 태그·현재값·비고가 빨강.
// 비고는 OK 줄이 초록, 그 밖(difference·N/A)과 재부팅하면 바뀔 값이 있는 OK 줄은 노랑.
func tuiLineRow(l ResultLine) []tuiSeg {
	tag := tuiTagStyle(l)
	note := tuiStYellow
	switch {
	case lineIsError(l):
		note = tuiStRed
	case l.Tag == TagOK && l.Reboot == "":
		note = tuiStGreen
	}
	return []tuiSeg{
		{"[" + uiName(l.Tag) + "]", tag},
		{tuiDash(l.Host), ""}, {tuiDash(l.IP), ""}, {tuiDash(l.Vendor), ""}, {tuiDash(l.Model), ""},
		{tuiDash(l.BiosVersion), ""}, {tuiDash(l.Attr), ""},
		{uiValue(l.Expected), tuiStGreen},
		{uiValue(l.Current), tag},
		{tuiDash(lineNote(l)), note},
	}
}

// tuiHostSum 은 요약(s) 화면의 호스트 1줄입니다.
type tuiHostSum struct {
	Host, IP, Model, Mgmt string
	OK, Diff, NA          int
	HTTP                  int    // 접속 오류의 HTTP 번호
	Err                   string // 호스트 오류 비고 (없으면 "")
	Reboot, NoJob         int    // 지금은 맞지만 재부팅하면 바뀔 값 / 그중 적용 Job 이 없는 Pending (tuiCountReboot)
}

// tuiSummarize 는 그룹의 줄을 호스트별로 셉니다 (g.Hosts 순서).
func tuiSummarize(g LineGroup) []tuiHostSum {
	idx := map[string]int{}
	out := make([]tuiHostSum, 0, len(g.Hosts))
	for _, h := range g.Hosts {
		idx[h] = len(out)
		out = append(out, tuiHostSum{Host: h})
	}
	for _, l := range g.Lines {
		i, ok := idx[l.Host]
		if !ok {
			idx[l.Host] = len(out)
			i = len(out)
			out = append(out, tuiHostSum{Host: l.Host})
		}
		s := &out[i]
		if s.IP == "" {
			s.IP = l.IP
		}
		if s.Model == "" {
			s.Model = l.Model
		}
		if s.Mgmt == "" {
			s.Mgmt = l.MgmtVersion
			if s.Mgmt == "" || s.Mgmt == "-" {
				s.Mgmt = l.MgmtModel
			}
		}
		if l.HostError {
			s.Err, s.HTTP = tuiDash(l.Note), l.HTTP
		}
		ch, nj := tuiCountReboot(l)
		s.Reboot, s.NoJob = s.Reboot+ch, s.NoJob+nj
		switch l.Tag {
		case TagOK:
			s.OK++
		case TagDiff:
			s.Diff++
		default:
			s.NA++
		}
	}
	return out
}

func tuiSummaryHead() []string {
	if uiKO {
		return []string{"호스트", "IP", "모델", "관리 장치", "정상", "다름", "확인 불가", "비고"}
	}
	return []string{"host", "ip", "model", "mgmt", "OK", "difference", "N/A", "비고"}
}

func tuiSummaryRow(s tuiHostSum) []tuiSeg {
	num := func(n int, st string) tuiSeg {
		if n == 0 {
			st = tuiStGray
		}
		return tuiSeg{strconv.Itoa(n), st}
	}
	plain, errSt := "", tuiStRed
	if s.Err == xmlCompareNote { // XML 대상 비교 제외는 오류가 아님
		errSt = tuiStGray
	} else if s.Err != "" {
		plain = tuiStRed
	}
	note := s.Err
	if note != "" {
		note = lineNote(ResultLine{Note: note, HTTP: s.HTTP, HostError: true})
	} else {
		note, errSt = rebootSummary(s.Reboot, s.NoJob), tuiStYellow
	}
	return []tuiSeg{
		{tuiDash(s.Host), plain}, {tuiDash(s.IP), plain}, {tuiDash(s.Model), plain}, {tuiDash(s.Mgmt), plain},
		num(s.OK, tuiStGreen), num(s.Diff, tuiStYellow), num(s.NA, tuiStGray),
		{note, errSt},
	}
}

// tuiTable 은 머리 줄과 행들을 칸 너비(표시 폭)에 맞춰 줄로 만듭니다 (칸 사이 2칸, 머리 줄은 굵게).
// width>0 이면 칸 너비 상한을 줄여 가며(최소 6칸, 넘는 값은 …) 폭 안에 맞추고 그래도 넘치면 줄 끝을 자른다.
// width<=0 이면 자르지 않는다 (평문 출력).
func tuiTable(color bool, width int, head []string, rows [][]tuiSeg, keepLast bool) []string {
	cw := tuiColWidths(width, head, rows, keepLast)
	hs := make([]tuiSeg, len(head))
	for c, h := range fitHead(head, cw) {
		hs[c] = tuiSeg{h, tuiStBold}
	}
	out := []string{tuiTableRow(color, width, cw, hs)}
	for _, r := range rows {
		out = append(out, tuiTableRow(color, width, cw, r))
	}
	return out
}

// fitHead 는 칸이 좁아 "기준값(svr…" 처럼 잘릴 머리를 "기준값" 으로 줄입니다 (전체 이름은 제목 줄에 있음).
func fitHead(head []string, cw []int) []string {
	out := append([]string(nil), head...)
	for c, h := range out {
		if i := strings.Index(h, "("); i > 0 && c < len(cw) && tuiStrWidth(h) > cw[c] {
			out[c] = h[:i]
		}
	}
	return out
}

// tuiColWidths 는 tuiTable 의 칸 너비입니다 (TUI 는 이것만 미리 구해 두고 보이는 줄만 tuiTableRow 로 그린다).
// keepLast 면 마지막 칸(비고)을 폭의 1/4 까지 먼저 확보한다 — 재부팅하면 바뀔 값이 잘려 안 보이지 않게, 그런 줄이 있을 때만.
func tuiColWidths(width int, head []string, rows [][]tuiSeg, keepLast bool) []int {
	n := len(head)
	cw := make([]int, n)
	for c, h := range head {
		cw[c] = tuiStrWidth(h)
	}
	for _, r := range rows {
		for c := 0; c < n && c < len(r); c++ {
			cw[c] = tuiMaxInt(cw[c], tuiStrWidth(tuiClean(r[c].t)))
		}
	}
	if width > 0 {
		capOf := func(c, limit int) int {
			if c == n-1 && keepLast {
				limit = tuiMaxInt(limit, width/4)
			}
			return tuiMinInt(cw[c], limit)
		}
		total := func(limit int) int {
			t := 2 * (n - 1)
			for c := range cw {
				t += capOf(c, limit)
			}
			return t
		}
		limit := 0
		for _, w := range cw {
			limit = tuiMaxInt(limit, w)
		}
		for limit > 6 && total(limit) > width {
			limit--
		}
		for c := range cw {
			cw[c] = capOf(c, limit)
		}
	}
	return cw
}

// tuiTableRow 는 칸 너비 cw 에 맞춘 표 한 줄입니다.
func tuiTableRow(color bool, width int, cw []int, cells []tuiSeg) string {
	n := len(cw)
	segs := make([]tuiSeg, 0, 2*n)
	for c := 0; c < n; c++ {
		var cell tuiSeg
		if c < len(cells) {
			cell = cells[c]
		}
		t := tuiPadR(cell.t, cw[c])
		if c == n-1 { // 마지막 칸은 뒤 공백을 채우지 않는다
			t = strings.TrimRight(t, " ")
		}
		if c > 0 {
			segs = append(segs, tuiSeg{"  ", ""})
		}
		segs = append(segs, tuiSeg{t, cell.st})
	}
	return strings.TrimRight(tuiSegLine(color, width, segs...), " ")
}

// tuiLineTable 은 결과 줄 표(머리 줄 + 줄들)입니다.
func tuiLineTable(color bool, width int, lines []ResultLine) []string {
	rows := make([][]tuiSeg, len(lines))
	for i, l := range lines {
		rows[i] = tuiLineRow(l)
	}
	ch, nj := tuiCountReboot(lines...)
	return tuiTable(color, width, tuiLineHead(lines), rows, ch+nj > 0)
}

// tuiSummaryTable 은 호스트별 요약 표(머리 줄 + 호스트들)입니다.
func tuiSummaryTable(color bool, width int, g LineGroup) []string {
	sums := tuiSummarize(g)
	rows := make([][]tuiSeg, len(sums))
	for i, s := range sums {
		rows[i] = tuiSummaryRow(s)
	}
	ch, nj := tuiCountReboot(g.Lines...)
	return tuiTable(color, width, tuiSummaryHead(), rows, ch+nj > 0)
}

// tuiCountSegs 는 "OK 3  difference 1  N/A 0" 조각입니다.
func tuiCountSegs(ok, diff, na int) []tuiSeg {
	return []tuiSeg{
		{uiName(TagOK) + " " + strconv.Itoa(ok), tuiStGreen}, {"  ", ""},
		{uiName(TagDiff) + " " + strconv.Itoa(diff), tuiStYellow}, {"  ", ""},
		{uiName(TagNA) + " " + strconv.Itoa(na), tuiStGray},
	}
}

// ---- 탭·키 안내 ----

// tuiTabsLine 은 "   벤더  [HPE] [DELL]" 같은 탭 줄입니다. cur 면 지금 ←→ 로 움직이는 줄이라 앞에 ">>" 를 붙이고
// 이름을 청록으로 칠한다. 선택 탭은 색이 있으면 cur 줄은 반전·아니면 굵은 밑줄, 색이 없으면 앞에 '>'.
func tuiTabsLine(color bool, width int, label string, names []string, sel int, tail string, cur bool) string {
	lead, lst, selSt := "   ", tuiStBold, tuiStUnder
	if cur {
		lead, lst, selSt = ">> ", tuiStCyan, tuiStRev
	}
	segs := []tuiSeg{{lead + label + "  ", lst}}
	for i, n := range names {
		if i > 0 {
			segs = append(segs, tuiSeg{" ", ""})
		}
		t := "[" + n + "]"
		switch {
		case i == sel && color:
			segs = append(segs, tuiSeg{t, selSt})
		case i == sel:
			segs = append(segs, tuiSeg{">" + t, ""})
		default:
			segs = append(segs, tuiSeg{t, ""})
		}
	}
	if tail != "" {
		segs = append(segs, tuiSeg{"   " + tail, tuiStGray})
	}
	return tuiSegLine(color, width, segs...)
}

// tuiStages 는 맨 위 단계 줄의 단계 이름입니다 (TUI.SetStage 의 1~5).
var tuiStages = []string{"대상", "프로파일", "조회", "결과", "수정"}

// tuiStageLine 은 " 대상 › 프로파일 › 조회 › 결과 › 수정" 입니다. 지금 단계(1부터)는 색이 있으면 굵게 반전, 없으면 [결과] 처럼
// 대괄호로 싸고 나머지는 회색입니다.
func tuiStageLine(color bool, width, stage int) string {
	segs := []tuiSeg{{" ", ""}}
	for i, n := range tuiStages {
		if i > 0 {
			segs = append(segs, tuiSeg{" › ", tuiStGray})
		}
		switch {
		case i+1 != stage:
			segs = append(segs, tuiSeg{n, tuiStGray})
		case color:
			segs = append(segs, tuiSeg{n, tuiStStage})
		default:
			segs = append(segs, tuiSeg{"[" + n + "]", ""})
		}
	}
	return tuiSegLine(color, width, segs...)
}

// tuiRule 은 본문과 키 안내 사이의 가는 구분선입니다 (색이 없으면 ASCII '-': 색을 끈 터미널·시험은 선 문자를 못 쓸 수 있다).
func tuiRule(color bool, width int) string {
	ch := "-"
	if color {
		ch = "─"
	}
	return tuiSegLine(color, width, tuiSeg{strings.Repeat(ch, tuiMaxInt(width, 1)), tuiStGray})
}

// tuiIsHintLabel 은 키 안내 항목이 "[이동]" 처럼 그룹 이름 표시인지 봅니다 (대괄호로 싼 공백 없는 글).
func tuiIsHintLabel(it string) bool {
	return len(it) > 2 && it[0] == '[' && it[len(it)-1] == ']' && !strings.Contains(it, " ")
}

// tuiWrapItems 는 키 안내 항목("q 종료" 처럼 첫 단어가 키)을 두 칸 간격으로 이어 폭에 맞춰 줄바꿈합니다.
// 키 부분은 청록 굵게, 설명은 회색. "[이동]" 같은 그룹 이름 항목은 흐리게 그리고 안내 개수에 세지 않으며, 앞 그룹과는
// " │ " 로 나눈다. 그룹 이름은 줄 끝에 혼자 남지 않게 그 그룹의 첫 안내와 함께 다음 줄로 넘긴다. 한 항목이 폭보다 길면 그 줄에서 잘린다.
func tuiWrapItems(color bool, width int, items []string) []string {
	gsep := " | "
	if color {
		gsep = " │ "
	}
	var out []string
	var cur []tuiSeg
	used := 0
	label := "" // 아직 줄에 내지 못한 그룹 이름
	for _, it := range items {
		if tuiIsHintLabel(it) {
			label = it
			continue
		}
		w := tuiStrWidth(it)
		// 이 항목 앞에 붙는 조각 (줄 첫머리면 한 칸, 이어 붙이면 두 칸 간격 / 새 그룹이면 구분선 + 그룹 이름)
		pre := func(first bool) (segs []tuiSeg, pw int) {
			sep := " "
			switch {
			case label != "" && !first:
				segs = append(segs, tuiSeg{gsep, tuiStGray})
				pw = tuiStrWidth(gsep)
			case label != "":
				segs = append(segs, tuiSeg{sep, ""})
				pw = 1
			case first:
				segs = append(segs, tuiSeg{sep, ""})
				pw = 1
			default:
				segs = append(segs, tuiSeg{"  ", ""})
				pw = 2
			}
			if label != "" {
				segs = append(segs, tuiSeg{label, tuiStDim}, tuiSeg{" ", ""})
				pw += tuiStrWidth(label) + 1
			}
			return
		}
		first := len(cur) == 0
		segs, pw := pre(first)
		if !first && used+pw+w > width {
			out = append(out, tuiSegLine(color, width, cur...))
			cur, used, first = nil, 0, true
			segs, pw = pre(true)
		}
		key, rest := it, ""
		if i := strings.IndexByte(it, ' '); i > 0 {
			key, rest = it[:i], it[i:]
		}
		cur = append(cur, segs...)
		cur = append(cur, tuiSeg{key, tuiStCyan}, tuiSeg{rest, tuiStGray})
		used += pw + w
		label = ""
	}
	if len(cur) > 0 {
		out = append(out, tuiSegLine(color, width, cur...))
	}
	return out
}

// ---- 도움말 ----

func tuiHelpLines() []string {
	ls := []string{
		" BIOS 점검 결과 화면 — 도움말",
		"",
		"   Tab / Shift+Tab  화면 전환 (프로파일 점검 ↔ 전체 설정 비교, 처음이면 기준 고르고 비교)",
		"   맨 위 줄       단계 줄: 대상 › 프로파일 › 조회 › 결과 › 수정 (지금 단계 반전, 색 없으면 [ ])",
		"   ← →           벤더 이동 ('>>' 줄이 지금 움직이는 줄, 화면마다 위치·필터 유지)",
		"   Enter         벤더 안으로 — ← → 로 관리망·태그 그룹 이동 (벤더가 하나뿐이면 Enter 없이 바로 ← →)",
		"   q             한 단계 뒤로: 관리망 그룹 → 벤더 줄, 미리보기·설정 결과 → 결과 화면",
		"   q q           벤더 줄(맨 위)에서 두 번 — 종료 (설정할 항목이 있으면 먼저 수정 단계, 거기서 취소하면 결과 화면으로)",
		"   Esc           q 와 같이 뒤로, 벤더 줄에서는 종료 확인만 취소 (끝내지 않음)",
		"   r             전체 설정 비교 기준 다시 선택 (전체 설정 비교 화면에서)",
		"   x / c         (전체 설정 비교 화면) x 모델이 다른 대상 참고용 비교 CSV / c 대표서버 자동 지정 뒤 묶음별 대표 다시 고르기",
		"   ↑ ↓ (k j)     한 줄 위/아래",
		"   PgUp / PgDn   한 페이지 위/아래",
		"   Home / End (g G)  맨 위 / 맨 아래",
		"   a o f n s     보기: 전체 / OK 만 / difference 만 / N/A 만(접속·조회 실패 포함) / 요약(호스트마다 한 줄 건수)",
		"   e / p         e 수정 메뉴 (어디서든, 취소하면 결과 화면으로) / p (프로파일 점검 화면) 프로파일에 태그·모델별 설정 행 추가",
		"   Ctrl+X / + -  진행 중에: 작업 취소 (결과 화면은 끝내지 않음) / 동시 실행 수 늘리기·줄이기 (숫자+Enter 로 지정, 1~300)",
		"   ?             이 도움말   (Ctrl+C / Ctrl+Z 는 무시됩니다)",
		"",
		" 색: [OK] 초록 / [difference] 노랑 / [N/A] 회색 / 접속·조회 실패 빨강. 기준값은 항상 초록. (NO_COLOR 면 색 없음)",
		" 전체 설정 비교에서 기준 서버 자신은 자기 값을 기준값·현재값으로 [OK] (비고 " + uiName("REFERENCE") + ") 로 보입니다.",
		" 그룹: 같은 벤더 안에서 관리 컨트롤러 모델별로 나누되 BIOS 속성 이름 목록이 같으면 하나로 합칩니다 (예: iLO 4+iLO 5).",
		"",
	}
	if uiKO {
		for i, l := range ls {
			l = strings.NewReplacer("OK 만 / difference 만 / N/A 만", "정상만 / 다름만 / 확인 불가만", "[OK]", "[정상]", "[difference]", "[다름]", "[N/A]", "[확인 불가]").Replace(l)
			ls[i] = uitext.Line(l, uiName)
		}
		ls = append(ls, " HTTP 코드의 뜻 (화면 오른쪽 아래에는 지금 화면에 나온 것만 보입니다)")
		for _, l := range uitext.HTTPTable() {
			ls = append(ls, "   "+l)
		}
		ls = append(ls, "", " 결과 파일의 영어 코드와 화면의 한글")
		ls = append(ls, codeTableLines()...)
		ls = append(ls, "")
	}
	return append(ls, " 닫기: q, Esc, Enter")
}

// codeTableLines 는 "코드  한글" 표입니다 (이름순).
func codeTableLines() []string {
	var ks []string
	for k := range uitext.Names {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	out := make([]string, len(ks))
	for i, k := range ks {
		out[i] = "   " + tuiPadR(k, 26) + uitext.Names[k]
	}
	return out
}

// ---- 체크 목록 (ChooseMulti) ----

// tuiMultiView 는 체크 목록 화면 한 장을 그리는 데 필요한 모든 것입니다 (순수 함수 입력).
type tuiMultiView struct {
	Title string
	Help  []string // 제목·상태 줄 아래 회색 안내
	Rows  []TUIMultiRow
	Cur   int      // 커서 줄
	Top   int      // 본문 첫 줄 (커서가 보이게 tuiMultiFrame 이 조정해 돌려줌)
	Hints []string // 키 안내 항목 (tuiWrapItems 형식)
	Msg   string   // 맨 아래 안내 줄 (이미 그려진 한 줄, 없으면 "")
}

// tuiMultiStats 는 체크한 수 · 후보(고를 수 있는 줄) 수 · 자동 제외(Disabled) 수입니다. 묶음 머리 줄은 세지 않는다.
func tuiMultiStats(rows []TUIMultiRow) (checked, cand, excluded int) {
	for _, r := range rows {
		switch {
		case r.Group:
		case r.Disabled:
			excluded++
		default:
			cand++
			if r.Checked {
				checked++
			}
		}
	}
	return
}

// tuiMultiStatusLine 은 늘 보이는 맨 위 상태 줄 " 고른 항목 3 / 후보 41 · 자동 제외 17" 입니다.
func tuiMultiStatusLine(color bool, width int, rows []TUIMultiRow) string {
	c, n, x := tuiMultiStats(rows)
	return tuiSegLine(color, width,
		tuiSeg{" 고른 항목 ", ""}, tuiSeg{strconv.Itoa(c), tuiStGreen + ";1"},
		tuiSeg{fmt.Sprintf(" / 후보 %d · 자동 제외 %d", n, x), ""})
}

// tuiMultiRowLine 은 체크 목록 한 줄입니다: "[ ] 이름" · "[x] 이름" · "[-] 이름 (제외: 사유)" · 묶음 머리 "== 이름 ==".
// cur 면 색이 있을 땐 반전, 없으면 앞에 '>' (Choose 와 같은 방식).
func tuiMultiRowLine(color bool, width int, r TUIMultiRow, cur bool) string {
	var text, st string
	switch {
	case r.Group:
		text, st = "== "+r.Label+" ==", tuiStCyan
	case r.Disabled:
		text, st = "[-] "+r.Label, tuiStGray
		if r.Reason != "" {
			text += " (제외: " + r.Reason + ")"
		} else {
			text += " (제외)"
		}
	case r.Checked:
		text, st = "[x] "+r.Label, tuiStGreen
	default:
		text = "[ ] " + r.Label
	}
	switch {
	case cur && color:
		return tuiSegLine(color, width, tuiSeg{"   ", ""}, tuiSeg{text, tuiStRev})
	case cur:
		return tuiSegLine(color, width, tuiSeg{" > " + text, ""})
	}
	return tuiSegLine(color, width, tuiSeg{"   ", ""}, tuiSeg{text, st})
}

// tuiMultiFrame 은 체크 목록 화면 한 장(줄 목록, 높이 h 이하)과 본문 높이·조정된 첫 줄을 돌려줍니다:
// 제목 줄(오른쪽에 줄 위치) · 상태 줄 · 안내 · 본문(스크롤) · 구분선 · 키 안내 · 안내 줄.
func tuiMultiFrame(color bool, w, h int, v tuiMultiView) (lines []string, bodyH, top int) {
	var help []string
	for _, l := range v.Help {
		help = append(help, tuiSegLine(color, w, tuiSeg{"   " + l, tuiStGray}))
	}
	foot := append([]string{tuiRule(color, w)}, tuiWrapItems(color, w, v.Hints)...)
	foot = append(foot, tuiMaxStr(v.Msg, " "))
	n := len(v.Rows)
	bodyH = tuiMaxInt(h-2-len(help)-len(foot), 1)
	top = tuiMaxInt(tuiMinInt(v.Top, n-bodyH), 0)
	if v.Cur < top {
		top = v.Cur
	}
	if v.Cur >= top+bodyH {
		top = v.Cur - bodyH + 1
	}
	top = tuiMaxInt(top, 0)
	end := tuiMinInt(top+bodyH, n)
	title := []tuiSeg{{" " + v.Title, tuiStBold}}
	if n > 0 {
		title = append(title, tuiSeg{fmt.Sprintf("   줄 %d-%d/%d", top+1, end, n), tuiStGray})
	}
	lines = append(lines, tuiSegLine(color, w, title...), tuiMultiStatusLine(color, w, v.Rows))
	lines = append(lines, help...)
	for i := top; i < end; i++ {
		lines = append(lines, tuiMultiRowLine(color, w, v.Rows[i], i == v.Cur))
	}
	for i := end - top; i < bodyH; i++ {
		lines = append(lines, "")
	}
	lines = append(lines, foot...)
	if len(lines) > h {
		lines = lines[:h]
	}
	return lines, bodyH, top
}

func tuiMaxStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// ---- 비 tty 평문 ----

// tuiWritePlain 은 TUI 를 열 수 없을 때(tty 아님 등) 같은 내용을 평문으로 씁니다:
// 제목과 전체 건수, 그리고 벤더/그룹마다 머리 줄 · 호스트 요약표 · 모든 결과 줄. color 가 false 면 ANSI 없음.
func tuiWritePlain(w io.Writer, title string, vgs []VendorGroups, color bool) {
	var all []ResultLine
	for _, vg := range vgs {
		for _, g := range vg.Groups {
			all = append(all, g.Lines...)
		}
	}
	ok, diff, na := tuiCount(all)
	fmt.Fprintln(w, tuiSegLine(color, 0, tuiSeg{title, tuiStBold}))
	fmt.Fprintln(w, tuiSegLine(color, 0, append([]tuiSeg{{"전체: ", ""}}, tuiCountSegs(ok, diff, na)...)...))
	for _, vg := range vgs {
		for _, g := range vg.Groups {
			ok, diff, na := tuiCount(g.Lines)
			head := fmt.Sprintf("== %s / %s (호스트 %d대) ", tuiDash(vg.Vendor), tuiDash(g.Name), len(g.Hosts))
			segs := append([]tuiSeg{{head, tuiStBold}}, tuiCountSegs(ok, diff, na)...)
			fmt.Fprintln(w)
			fmt.Fprintln(w, tuiSegLine(color, 0, append(segs, tuiSeg{" ==", tuiStBold})...))
			fmt.Fprintln(w, "[요약]")
			for _, l := range tuiSummaryTable(color, 0, g) {
				fmt.Fprintln(w, l)
			}
			fmt.Fprintln(w, "[결과]")
			for _, l := range tuiLineTable(color, 0, g.Lines) {
				fmt.Fprintln(w, l)
			}
		}
	}
}
