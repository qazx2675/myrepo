package shell

import (
	"strings"

	"gosh/internal/width"
)

// 도구 명령을 칠 때 보이는 회색 안내 (시안: plan-hint/gosh_hint_시안.html).
// 그리기만 하는 글자이고 입력줄·s.ghost 에는 절대 넣지 않는다.
// 도구를 새로 넣으면 toolHints 에 항목을 더해야 한다 (TestToolHintsCoverBundledTools).

type hintOpt struct {
	name string
	arg  string // 옵션이 받는 값 ("" = 없음, "[x]" 처럼 적으면 그대로 보임)
	desc string
}

type toolHint struct {
	usage    string // 이름만 다 쳤을 때 아래 줄
	first    string // 이름만 다 쳤을 때 커서 뒤 [값]
	after    string // "-w 파일" 다음에 넣을 값
	note     string // 화면형 명령의 덧붙임 줄
	tui      bool   // 인자 없이 치면 화면(TUI)이 열림
	noArgs   bool   // 인자가 있으면 안내하지 않음
	dashOnly bool   // 첫 인자가 옵션이 아니면 안내하지 않음
	screen   bool   // 인자 없이 치면 화면(TUI)이지만 옵션 안내도 보임 (confHints)
	rec      string // "권장" 줄, 보여 주기만 함 (confHints)
	opts     []hintOpt
}

const (
	hintTUIInline = "⏎ 화면(TUI)에서 진행"
	hintTUIUsage  = "화면이 열리고, 무엇을 넣을지는 화면 안에서 안내합니다"
	hintAccept    = "   → 완성"
	hintMaxRows   = 2 // 옵션 설명 줄 수
)

var toolHints = map[string]toolHint{
	"ipinfo": {usage: "ipinfo 호스트... | -w 호스트파일", first: "호스트... 또는 -w 호스트파일", opts: []hintOpt{
		{"-w", "호스트파일", "파일의 호스트 전부 조회"},
		{"-mac", "", "DHCP 파일에서 MAC 도"},
		{"-all", "", "모든 IP 출력"},
		{"-c", "개수", "동시 조회 (32)"},
		{"-t", "시간", "조회 제한 시간 (3s)"},
		{"-dhcp-root", "폴더", "DHCP 파일 폴더"},
	}},
	"unzi": {usage: "unzi [옵션] 파일...", first: "파일...", opts: []hintOpt{
		{"-C", "폴더", "이 폴더에 풀기"},
		{"-l", "", "목록만 보기"},
		{"-o", "", "있는 파일 덮어쓰기"},
		{"-v", "", "파일 이름 출력"},
		{"-q", "", "요약도 출력 안 함"},
	}},
	"gossh": {usage: `gossh -w 호스트파일 [옵션] "명령"`, first: "-w 호스트파일", after: `"명령"`, opts: []hintOpt{
		{"-w", "호스트파일", "대상 목록 (필수)"},
		{"-J", "경유서버", "경유 서버를 거쳐 접속"},
		{"-b", "", "같은 결과 묶기"},
		{"-u", "계정", "접속 계정 (root)"},
		{"-t", "초", "접속 제한시간 (15)"},
		{"-sv", "", "조사 → 표로 저장"},
		{"-spec", "[글자]", "서버 사양 조사"},
		{"-lu", "", "접속 user 조회"},
		{"-p", "비밀번호", "키 인증 실패 때만"},
		{"-i", "키파일|호스트", "키 지정 · 대화형 접속"},
		{"-P", "포트", "SSH 포트 (22)"},
		{"-c", "개수", "동시 접속 (1000)"},
		{"-m", "", "오래 걸리는 호스트 보기"},
		{"-script", "", "결과만 출력"},
		{"-rpm", "", "rpm 패키지 비교"},
		{"-limit", "", "limits.conf 복사"},
		{"-tmp", "", "/tmp 정리 시간 변경"},
		{"-tl", "", "-tmp 와 -limit 함께"},
		{"-pm", "", "설치중·autofs 점검"},
		{"-cf", "개수", "동시 접속 강제 지정"},
		{"-Jc", "개수", "경유 동시 접속 (50)"},
	}},
	"goscp": {usage: "goscp -w 호스트파일 [옵션] 로컬파일 원격경로", first: "-w 호스트파일", after: "로컬파일 원격경로", opts: []hintOpt{
		{"-w", "호스트파일", "대상 목록"},
		{"-r", "", "폴더째 복사"},
		{"-mkdir", "", "원격 폴더 없으면 생성"},
		{"-no-bak", "", ".bak 백업 생략"},
		{"-u", "계정", "접속 계정 (root)"},
		{"-b", "", "같은 결과 묶기"},
		{"-t", "초", "접속 제한시간 (15)"},
		{"-p", "비밀번호", "키 인증 실패 때만"},
		{"-askpass", "", "비밀번호 가려서 입력"},
		{"-i", "키파일", "SSH 개인키"},
		{"-P", "포트", "SSH 포트 (22)"},
		{"-c", "개수", "동시 전송 (200)"},
		{"-cf", "개수", "동시 전송 강제 지정"},
		{"-allow-empty", "", "빈 파일 전송 허용"},
		{"-m", "", "오래 걸리는 호스트 보기"},
		{"-pm", "", "설치중·autofs 점검"},
		{"-script", "", "결과만 출력"},
	}},
	"hl": {usage: "hl 이름... (그 폴더에서 이름 강조)", first: "이름...", opts: []hintOpt{
		{"-d", "이름", "강조 해제"},
		{"-c", "", "전체 해제"},
	}},
	"lk": {usage: "lk 이름 (그 폴더로 이동) · lk 만 치면 목록", first: "이름", opts: []hintOpt{
		{"-s", "이름 [경로]", "지금 폴더 등록"},
		{"-d", "이름", "지우기"},
		{"-n", "이름 칸", "칸 바꾸기"},
		{"-h", "", "도움말"},
	}},
	"mn": {usage: "mn 번호 | mn 낱말 | mn (화면에서 고르기)", first: "번호 또는 낱말", tui: true,
		note: "바로 이동하려면: mn 번호 · mn 낱말", opts: []hintOpt{
			{"-r", "[도구]", "추천 작업 보기"},
			{"-q", `"질문"`, "질문으로 찾기"},
			{"--no-mouse", "", "마우스 없이 화면 열기"},
		}},
	"mnc": {usage: "mnc (전체 목록) · mnc 번호", first: "번호", opts: []hintOpt{
		{"-l", "", "전체 목록 출력"},
	}},
	"cmdpick": {usage: "cmdpick '명령' | cmdpick (결과 붙여넣기)", first: "'명령'", tui: true, noArgs: true},
	"ghist": {usage: "ghist (지난 명령 검색 화면)", first: "낱말", tui: true, dashOnly: true,
		note: "화면 없이 목록만 보려면: ghist -l [낱말]", opts: []hintOpt{
			{"-l", "[낱말]", "화면 없이 목록만 출력"},
		}},
	"kspart": {usage: "kspart [호스트파일] (비우면 화면에서 입력)", first: "호스트파일", tui: true, noArgs: true, opts: []hintOpt{
		{"-h", "", "도움말"},
		{"-version", "", "버전"},
	}},
	"srv_handover": {usage: "srv_handover (서비스 이관 점검·기록 화면)", first: "check 또는 cron", tui: true,
		note: "화면 없이: srv_handover check (점검 1회) · cron install|remove (자동 점검)", opts: []hintOpt{
			{"check", "", "점검 1회 (화면 없음)"},
			{"--auto", "", "화면 + 2시간마다 HW장애 재조사"},
			{"--reset", "", "점검 상태만 초기화"},
			{"cron install", "", "자동 점검 등록 (crontab 백업)"},
			{"cron remove", "", "자동 점검 해제"},
			{"-v", "", "버전"},
			{"-h", "", "도움말"},
		}},
	// 옵션 두 줄까지 보이므로 색인 안내는 usage 한 줄에 같이 적는다 (안내는 모두 3줄)
	"fastfind": {usage: "fastfind '검색어' [경로] · 색인 먼저: fastfind daemon|index -roots", first: "'검색어'", opts: []hintOpt{
			{"-i", "", "대소문자 무시"},
			{"-E", "", "정규식"},
			{"-l", "", "파일 경로만"},
			{"-c", "", "건수만"},
			{"-n", "'*.conf'", "파일명 필터"},
			{"-C", "N", "전후 N줄"},
			{"-a", "", "색인 전체에서"},
			{"-F", "", "글자 그대로"},
			{"-A", "N", "이후 N줄"},
			{"-B", "N", "이전 N줄"},
			{"daemon", "", "상주 데몬"},
			{"status", "", "데몬 상태"},
			{"reindex", "", "지금 다시 색인"},
			{"index", "", "1회 색인"},
		}},
	// 두 낱말 안내: 하위 명령은 옵션이 검색과 다르다 (hintLookup)
	"fastfind daemon": {usage: "fastfind daemon -roots 계정폴더 (매일 00:00 색인)", first: "옵션", opts: []hintOpt{
		{"-roots", "폴더,폴더", "색인할 곳 (필수)"},
		{"-at", "00:00", "매일 색인 시각"},
		{"-interval", "0", "추가 반복 (끔)"},
		{"-no-nfs", "", "NFS 제외"},
		{"-xdev", "", "한 파일시스템만"},
		{"-exclude-dirs", "목록", "제외 폴더"},
		{"-exclude-exts", "목록", "제외 확장자"},
		{"-max-size-mb", "N", "파일 크기 한도 (20)"},
		{"-idx", "파일", "색인 파일"},
		{"-sock", "파일", "소켓"},
		{"-v", "", "동작 로그"},
	}},
	"fastfind status": {usage: "fastfind status (데몬 상태)", first: "-sock", opts: []hintOpt{
		{"-sock", "파일", "소켓"},
	}},
	"fastfind reindex": {usage: "fastfind reindex (지금 다시 색인)", first: "-wait", opts: []hintOpt{
		{"-wait", "", "끝날 때까지 기다림"},
		{"-sock", "파일", "소켓"},
	}},
	"fastfind index": {usage: "fastfind index -roots 폴더 (데몬 없이 1회 색인)", first: "옵션", opts: []hintOpt{
		{"-roots", "폴더,폴더", "색인할 곳 (.)"},
		{"-out", "파일", "색인 파일"},
		{"-no-nfs", "", "NFS 제외"},
		{"-xdev", "", "한 파일시스템만"},
		{"-max-size-mb", "N", "파일 크기 한도 (20)"},
	}},
}

// hintLookup 은 첫 낱말이 도구 이름과 똑같을 때 그 안내를 찾는다.
// 파이프·여러 명령이 섞인 줄은 어느 명령의 옵션인지 알 수 없으므로 안내하지 않는다.
// 따옴표가 시작된 뒤의 낱말은 원격 명령 등이라 도구 옵션이 아니므로 역시 안내하지 않는다.
func hintLookup(line string) (t toolHint, words []string, spaced, ok bool) {
	if strings.ContainsAny(line, "|;&<>`\"'") {
		return
	}
	words = strings.Fields(line)
	if len(words) == 0 {
		return
	}
	t, ok = toolHints[words[0]]
	if ok && len(words) > 1 {
		two := words[0] + " " + words[1]
		if sub, found := toolHints[two]; found {
			t, words = sub, append([]string{two}, words[2:]...)
		}
	}
	spaced = strings.HasSuffix(line, " ") || strings.HasSuffix(line, "\t")
	return
}

func (t toolHint) opt(name string) (hintOpt, bool) {
	for _, o := range t.opts {
		if o.name == name {
			return o, true
		}
	}
	return hintOpt{}, false
}

// hintInline 은 커서 바로 뒤에 흐리게 보일 글자다.
func hintInline(line string) string {
	t, w, spaced, ok := hintLookup(line)
	if !ok {
		return ""
	}
	return t.inline(w, spaced)
}

func (t toolHint) inline(w []string, spaced bool) string {
	sp := " "
	if spaced {
		sp = ""
	}
	box := func(v string) string {
		if strings.HasPrefix(v, "[") {
			return sp + v
		}
		return sp + "[" + v + "]"
	}
	if len(w) == 1 {
		if t.tui || t.screen {
			return sp + hintTUIInline
		}
		return box(t.first)
	}
	if o, found := t.opt(w[len(w)-1]); found && o.arg != "" {
		return box(o.arg)
	}
	if spaced && t.after != "" && len(w) > 2 && w[len(w)-2] == "-w" {
		return box(t.after)
	}
	return ""
}

// hintLines 는 입력줄 아래에 보일 줄들이다 (각 줄은 화면 폭 cols 보다 좁다).
func hintLines(line string, cols int) []string {
	t, w, spaced, ok := hintLookup(line)
	if !ok {
		return nil
	}
	return t.lines(w, spaced, cols)
}

func (t toolHint) lines(w []string, spaced bool, cols int) []string {
	const grey, name = "\x1b[90m", "\x1b[37m"
	lim := cols - 1
	var out []string
	add := func(s string) {
		if width.String(width.StripANSI(s)) > lim {
			s = truncANSI(s, lim)
		}
		out = append(out, s+"\x1b[0m")
	}
	if t.tui && len(w) == 1 {
		add(grey + "  " + hintTUIUsage)
		if t.note != "" {
			add(grey + "  " + t.note)
		}
		return out
	}
	if len(w) > 1 && (t.noArgs || t.dashOnly && !strings.HasPrefix(w[1], "-")) {
		return nil
	}

	last := w[len(w)-1]
	var rest []hintOpt
	if o, found := t.opt(last); spaced && found && o.arg != "" {
		rest = []hintOpt{o} // 값을 받는 옵션을 막 쳤으면 그 옵션만
	} else {
		typed := map[string]bool{}
		for _, x := range w {
			typed[x] = true
		}
		for _, o := range t.opts {
			if typed[o.name] && (spaced || o.name != last) {
				continue
			}
			if !spaced && strings.HasPrefix(last, "-") && !strings.HasPrefix(o.name, last) {
				continue
			}
			rest = append(rest, o)
		}
	}
	if len(w) == 1 {
		add(grey + "  " + t.usage)
		if t.note != "" {
			add(grey + "  " + t.note)
		}
	}

	row, used, rows := "", 0, 0
	for _, o := range rest {
		key := o.name
		if o.arg != "" {
			key += " " + o.arg
		}
		n := width.String(key) + width.String(o.desc) + 4
		if used > 0 && used+n > lim {
			add(row)
			rows++
			row, used = "", 0
			if rows == hintMaxRows {
				break
			}
		}
		row += "  " + name + key + grey + " " + o.desc + " "
		used += n
	}
	if row != "" {
		add(strings.TrimRight(row, " "))
	}
	if len(w) == 1 && t.rec != "" {
		add(grey + "  권장 " + t.rec)
	}
	return out
}
