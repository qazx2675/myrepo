package shell

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"gosh/internal/width"
)

func unixAccessW(p string) bool { return unix.Access(p, unix.W_OK) == nil }

// ---------------- lk 바로가기 ----------------
//
//	lk -s 이름 [경로]   지금 폴더(또는 경로)를 바로가기로 등록 (같은 이름이면 바꿈)
//	lk 이름             그 폴더로 이동 (csh 에 cd 를 보냄)
//	lk                  목록
//	lk -d 이름...       지우기
//
// 등록한 이름은 상태줄 바로 아래 줄에 나열한다 (화면 너비에 맞춰 여러 줄, 최대 3줄).
// 저장: 명령 기록과 같은 폴더의 lk.<사용자> (NFS 설치면 모든 서버에서 같은 목록), 안 되면 ~/.gosh/lk

type lkItem struct {
	name, path string
}

type lkState struct {
	shown []lkItem // 화면에 마지막으로 그린 목록
	items []lkItem
	file  string
	mtime time.Time
	size  int64
}

const lkMaxRows = 3

func (s *Session) lkFile() string {
	if s.lk.file != "" {
		return s.lk.file
	}
	u := s.user
	if u == "" {
		u = "user"
	}
	var cands []string
	if s.cfg.HistPath != "" {
		cands = append(cands, filepath.Join(filepath.Dir(s.cfg.HistPath), "lk."+u))
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		cands = append(cands, filepath.Join(h, ".gosh", "lk"))
	}
	for _, c := range cands {
		if lkWritable(c) {
			s.lk.file = c
			return c
		}
	}
	return ""
}

func lkWritable(p string) bool {
	if fi, err := os.Stat(p); err == nil {
		return !fi.IsDir() && unixAccessW(p)
	}
	d := filepath.Dir(p)
	if err := os.MkdirAll(d, 0700); err != nil {
		return false
	}
	return unixAccessW(d)
}

// lkLoad 는 파일이 바뀌었으면 다시 읽는다 (다른 창·다른 서버에서 고친 것도 반영). 바뀌었으면 true.
func (s *Session) lkLoad() bool {
	f := s.lkFile()
	if f == "" {
		return false
	}
	fi, err := statFresh(f)
	if err != nil {
		if len(s.lk.items) > 0 && os.IsNotExist(err) {
			s.lk.items = nil
			return true
		}
		return false
	}
	if fi.ModTime().Equal(s.lk.mtime) && fi.Size() == s.lk.size {
		return false
	}
	s.lk.mtime, s.lk.size = fi.ModTime(), fi.Size()
	r, err := os.Open(f)
	if err != nil {
		return false
	}
	defer r.Close()
	var items []lkItem
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		l := strings.TrimRight(sc.Text(), "\r")
		i := strings.IndexByte(l, '\t')
		if i <= 0 || strings.HasPrefix(l, "#") {
			continue
		}
		items = append(items, lkItem{l[:i], l[i+1:]})
	}
	s.lk.items = items
	return true
}

func (s *Session) lkSave() error {
	f := s.lkFile()
	if f == "" {
		return fmt.Errorf("바로가기를 저장할 곳이 없습니다 (설치 폴더 var/ 와 ~/.gosh 모두 쓸 수 없음)")
	}
	var b strings.Builder
	b.WriteString("# gosh lk 바로가기 (이름<탭>경로). lk -s 이름 / lk -d 이름 으로 고치십시오\n")
	for _, it := range s.lk.items {
		b.WriteString(it.name + "\t" + it.path + "\n")
	}
	tmp := fmt.Sprintf("%s.tmp.%d", f, os.Getpid())
	if err := os.WriteFile(tmp, []byte(b.String()), 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, f); err != nil {
		os.Remove(tmp)
		return err
	}
	if fi, err := os.Stat(f); err == nil {
		s.lk.mtime, s.lk.size = fi.ModTime(), fi.Size()
	}
	return nil
}

func (s *Session) lkFind(name string) int {
	for i, it := range s.lk.items {
		if it.name == name {
			return i
		}
	}
	return -1
}

func lkNameOK(n string) string {
	switch {
	case n == "" || strings.HasPrefix(n, "-"):
		return "이름이 비었거나 - 로 시작합니다"
	case strings.ContainsAny(n, " \t/\\'\"`$!*?[]{}()<>|&;~"):
		return "이름에는 공백이나 / ' \" $ ! * 같은 특수문자를 쓸 수 없습니다"
	case utf8.RuneCountInString(n) > 24:
		return "이름이 너무 깁니다 (24자 이하, 짧을수록 좋습니다)"
	}
	return ""
}

// cshQuote 는 경로를 csh 작은따옴표 인자로 만든다 (! 는 따옴표 안에서도 풀리므로 \! 로).
func cshQuote(p string) string {
	p = strings.ReplaceAll(p, "'", `'\''`)
	p = strings.ReplaceAll(p, "!", `\!`)
	return "'" + p + "'"
}

// lkCommand 는 lk 내장 명령이다. csh 로 보낼 줄(cd ...)이 있으면 돌려준다.
func (s *Session) lkCommand(args []string) string {
	s.lkLoad()
	dim := func(t string) { s.out.WriteString("\x1b[2m" + t + "\x1b[0m\r\n") }
	errf := func(t string) { s.out.WriteString("\x1b[33m[lk] " + t + "\x1b[0m\r\n") }
	switch {
	case len(args) == 0:
		s.lkList()
		return ""
	case args[0] == "-h" || args[0] == "--help":
		dim("lk -s 이름 [경로]   지금 폴더(또는 경로)를 바로가기로 등록 — 이름은 짧게 (예: lk -s as)")
		dim("lk 이름             그 폴더로 이동")
		dim("lk                  목록        lk -d 이름...  지우기")
		dim("lk -n 이름 칸       칸 바꾸기 (1~9, 그다음 A~Z. 예: lk -n as 1 → as 가 1번, 나머지는 한 칸씩 밀림)")
		dim("빈 줄에서 Esc 누르고 번호(1~9)나 대문자(A~Z) → 아래 줄 그 칸 폴더로 이동")
		dim("등록한 이름은 상태줄 아래 줄에 보입니다")
		return ""
	case args[0] == "-s":
		if len(args) < 2 || len(args) > 3 {
			errf("사용법: lk -s 이름 [경로]")
			return ""
		}
		name := args[1]
		if why := lkNameOK(name); why != "" {
			errf(why)
			return ""
		}
		dir := s.shellCwd()
		if len(args) == 3 {
			dir = s.expandTilde(args[2])
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(s.shellCwd(), dir)
			}
			dir = filepath.Clean(dir)
		}
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			errf("폴더가 아닙니다: " + dir)
			return ""
		}
		if i := s.lkFind(name); i >= 0 {
			old := s.lk.items[i].path
			s.lk.items[i].path = dir
			if old != dir {
				dim("[lk] " + name + " 을(를) 바꿨습니다: " + old + " → " + dir)
			}
		} else {
			s.lk.items = append(s.lk.items, lkItem{name, dir})
			dim("[lk] " + name + " → " + dir + "   (이동: lk " + name + ")")
		}
		if utf8.RuneCountInString(name) > 8 {
			dim("[lk] 이름은 짧을수록 아래 줄에 많이 보입니다 (8자 이하 권장)")
		}
		if err := s.lkSave(); err != nil {
			errf("저장 실패: " + err.Error())
		}
		s.lkRelayout()
		return ""
	case args[0] == "-d":
		if len(args) < 2 {
			errf("사용법: lk -d 이름...")
			return ""
		}
		for _, n := range args[1:] {
			if i := s.lkFind(n); i >= 0 {
				s.lk.items = append(s.lk.items[:i], s.lk.items[i+1:]...)
				dim("[lk] " + n + " 을(를) 지웠습니다")
			} else {
				errf("없는 이름: " + n)
			}
		}
		if err := s.lkSave(); err != nil {
			errf("저장 실패: " + err.Error())
		}
		s.lkRelayout()
		return ""
	case args[0] == "-n":
		// 번호 지정: lk -n 이름 번호 → 그 이름을 그 번호 자리로 옮기고 나머지는 한 칸씩 밀림
		if len(args) != 3 {
			errf("사용법: lk -n 이름 칸   (칸은 1~9 또는 A~Z, 예: lk -n as 1 · lk -n logs B)")
			return ""
		}
		i := s.lkFind(args[1])
		if i < 0 {
			errf("없는 이름: " + args[1])
			return ""
		}
		n := 0
		if r := []rune(args[2]); len(r) == 1 && lkSlotIndex(r[0]) >= 0 {
			n = lkSlotIndex(r[0]) + 1
		} else if v, err := strconv.Atoi(args[2]); err == nil && v >= 1 {
			n = v
		} else {
			errf("칸은 1~9 또는 A~Z 로 적으십시오: " + args[2])
			return ""
		}
		if n > len(s.lk.items) {
			n = len(s.lk.items)
		}
		it := s.lk.items[i]
		s.lk.items = append(s.lk.items[:i], s.lk.items[i+1:]...)
		s.lk.items = append(s.lk.items[:n-1], append([]lkItem{it}, s.lk.items[n-1:]...)...)
		lab := lkSlotLabel(n - 1)
		dim(fmt.Sprintf("[lk] %s 을(를) %s 칸으로 옮겼습니다 (빈 줄에서 Esc 누르고 %s)", it.name, lab, lab))
		if err := s.lkSave(); err != nil {
			errf("저장 실패: " + err.Error())
		}
		s.lkRelayout()
		return ""
	case strings.HasPrefix(args[0], "-"):
		errf("모르는 옵션: " + args[0] + " (lk -h)")
		return ""
	}
	name := args[0]
	i := s.lkFind(name)
	if i < 0 {
		errf("없는 바로가기: " + name)
		s.lkList()
		return ""
	}
	return "cd " + cshQuote(s.lk.items[i].path)
}

func (s *Session) lkList() {
	if len(s.lk.items) == 0 {
		s.out.WriteString("\x1b[2m[lk] 바로가기가 없습니다. 자주 가는 폴더에서 lk -s 이름 (이름은 짧게, 예: lk -s as)\x1b[0m\r\n")
		return
	}
	w := 0
	for _, it := range s.lk.items {
		if n := width.String(it.name); n > w {
			w = n
		}
	}
	for i, it := range s.lk.items {
		num := "  "
		if l := lkSlotLabel(i); l != "" {
			num = "\x1b[38;5;179m" + l + "\x1b[0m " // Esc+번호/대문자
		}
		mark := ""
		if fi, err := os.Stat(it.path); err != nil || !fi.IsDir() {
			mark = "  \x1b[33m(이 서버에 없음)\x1b[0m"
		}
		fmt.Fprintf(&s.out, "  "+num+"\x1b[1;36m%s\x1b[0m%s  %s%s\r\n", it.name, strings.Repeat(" ", w-width.String(it.name)), it.path, mark)
	}
	if f := s.lkFile(); f != "" {
		s.out.WriteString("\x1b[2m  칸 = 빈 줄에서 Esc 누르고 번호(1~9)·대문자(A~Z)로 이동 · 저장: " + f + "\x1b[0m\r\n")
	}
}

// lkRows 는 상태줄 아래 바로가기 줄들을 만든다 (화면 너비에 맞춰 나눔, 최대 lkMaxRows 줄).
func (s *Session) lkRows() []string {
	s.lk.shown = append(s.lk.shown[:0], s.lk.items...)
	if len(s.lk.items) == 0 || s.rows < 10 {
		return nil
	}
	maxRows := lkMaxRows
	if r := (s.rows - 4) / 5; r < maxRows {
		maxRows = r
	}
	if maxRows < 1 {
		return nil
	}
	cwd := s.lkCwd
	head := " lk› "
	if cols := s.cols; cols >= 70 {
		head = " lk(Esc+번호)› "
	}
	cols := s.cols
	if cols < 20 {
		return nil
	}
	var rows []string
	var cur strings.Builder
	used := 0
	start := func() {
		cur.Reset()
		cur.WriteString("\x1b[0m\x1b[48;5;234m\x1b[38;5;244m" + head)
		used = width.String(head)
	}
	start()
	n := 0
	for i, it := range s.lk.items {
		num := ""
		if l := lkSlotLabel(i); l != "" {
			num = l + " " // Esc+번호/대문자로 바로 이동
		}
		w := width.String(num) + width.String(it.name) + 2
		if used+w > cols && used > width.String(head) {
			if len(rows)+1 == maxRows {
				break
			}
			cur.WriteString(strings.Repeat(" ", cols-used) + "\x1b[0m")
			rows = append(rows, cur.String())
			start()
			cur.Reset()
			pad := strings.Repeat(" ", width.String(head))
			cur.WriteString("\x1b[0m\x1b[48;5;234m" + pad)
		}
		style := "\x1b[1;38;5;117m"
		if it.path == cwd {
			style = "\x1b[1;30;48;5;117m" // 지금 있는 폴더
		} else if fi, err := os.Stat(it.path); err != nil || !fi.IsDir() {
			style = "\x1b[9;38;5;242m" // 이 서버에 없는 폴더
		}
		if num != "" {
			cur.WriteString("\x1b[0;38;5;179m\x1b[48;5;234m" + num + "\x1b[0m\x1b[48;5;234m")
		}
		cur.WriteString(style + it.name + "\x1b[0m\x1b[48;5;234m  ")
		used += w
		n = i + 1
	}
	if n < len(s.lk.items) {
		more := fmt.Sprintf("… +%d (lk 로 목록)", len(s.lk.items)-n)
		if used+width.String(more) <= cols {
			cur.WriteString("\x1b[38;5;244m" + more)
			used += width.String(more)
		}
	}
	if used < cols {
		cur.WriteString(strings.Repeat(" ", cols-used))
	}
	cur.WriteString("\x1b[0m")
	rows = append(rows, cur.String())
	return rows
}

// lkRefresh 는 목록·현재 폴더가 바뀌었으면 아래 줄을 다시 만든다 (프롬프트마다, 가볍게).
func (s *Session) lkRefresh() {
	changed := s.lkLoad()
	if cwd := s.shellCwd(); cwd != s.lkCwd {
		s.lkCwd = cwd
		changed = true
	}
	if changed {
		s.lkRelayout()
	}
}

// bar 는 화면 맨 아래에서 gosh 가 쓰는 줄 수 (상태줄 1 + 바로가기 줄).
func (s *Session) bar() int {
	if !s.statusOn {
		return 0
	}
	return 1 + s.lkN
}

// lkRelayout 은 바로가기 줄 수가 바뀌었으면 화면 아래 영역과 하위 셸 크기를 다시 맞춘다.
func (s *Session) lkRelayout() {
	if !s.statusOn {
		return
	}
	s.lkLines = s.lkRows()
	n := len(s.lkLines)
	if n == s.lkN {
		s.needStatus = true
		return
	}
	old := s.lkN
	if n > old {
		// 늘어나는 줄만큼 스크롤 영역 내용을 위로 밀어 가려지지 않게 한다
		fmt.Fprintf(&s.out, "\x1b[%d;1H", s.rows-s.bar())
		s.out.WriteString(strings.Repeat("\n", n-old))
		fmt.Fprintf(&s.out, "\x1b[%dA", n-old)
	}
	s.lkN = n
	setWinsize(s.ptmFd, s.childRows(), s.cols)
	// 아래 영역을 지우고 다시 그린다
	for r := s.rows - s.bar() + 1 - (old - n); r <= s.rows; r++ {
		if r >= 1 {
			fmt.Fprintf(&s.out, "\x1b7\x1b[%d;1H\x1b[0m\x1b[2K\x1b8", r)
		}
	}
	s.applyRegion()
	s.drawStatus()
}

// ---------------- Esc+번호 바로 이동 ----------------

// lkArmWindow 는 Esc(또는 Alt 만 눌렀다 뗀 것으로 터미널이 보내는 Esc) 뒤 숫자를 기다리는 시간.
const lkArmWindow = 3 * time.Second

const lkArmMsg = "바로가기: 번호(1~9)나 대문자(A~Z)를 누르면 이동 · 다른 키는 그냥 입력"

// lkArm 은 빈 줄에서 Esc 를 누르면 다음 숫자 하나를 바로가기 번호로 받을 준비를 한다.
func (s *Session) lkArm() {
	if len(s.lk.items) == 0 || len(s.buf.r) != 0 {
		return
	}
	s.lkArmAt = time.Now()
	s.setStatusMsg(lkArmMsg, lkArmWindow)
}

// lkDisarm 은 숫자를 기다리던 상태를 끝내고 안내를 지운다.
func (s *Session) lkDisarm() {
	if s.lkArmAt.IsZero() {
		return
	}
	s.lkArmAt = time.Time{}
	if s.statusMsg == lkArmMsg {
		s.statusMsg = ""
		s.statusUntil = time.Time{}
		s.needStatus = true
	}
}

// lkJumpKey 는 Esc 뒤 숫자(빈 줄에서), 또는 터미널이 보내 주면 Alt+숫자를 바로가기 이동으로 처리한다.
// 처리했으면 true. 숫자가 아니면 기다리던 상태를 바로 끝내고 false(평소처럼 처리).
func (s *Session) lkJumpKey(k key) bool {
	armed := !s.lkArmAt.IsZero() && time.Since(s.lkArmAt) < lkArmWindow
	n := 0
	switch {
	case k.kind == kAlt && k.r >= '1' && k.r <= '9':
		n = int(k.r - '0')
	case k.kind == kAlt && k.r >= 'A' && k.r <= 'Z' && k.r != 'P' && k.r != 'N' && len(s.buf.r) == 0:
		// Esc 와 대문자가 한 번에 들어온 경우 (Alt+P/N 앞부분 검색은 그대로)
		n = lkSlotIndex(k.r) + 1
	case armed && k.kind == kRune && ((k.r >= '1' && k.r <= '9') || (k.r >= 'A' && k.r <= 'Z')):
		n = lkSlotIndex(k.r) + 1
	}
	if k.kind != kEsc {
		s.lkDisarm()
	}
	if n == 0 {
		return false
	}
	s.lkLoad()
	if n > len(s.lk.items) {
		if k.kind == kAlt {
			s.setStatusMsg(fmt.Sprintf("[lk] %s 칸 바로가기가 없습니다 (등록 %d개)", lkSlotLabel(n-1), len(s.lk.items)), 3*time.Second)
			return true
		}
		return false // Esc 뒤 없는 칸: 그냥 글자로 입력
	}
	it := s.lk.items[n-1]
	if len(s.lk.shown) > 0 && (n > len(s.lk.shown) || s.lk.shown[n-1] != it) {
		// 화면에 그린 뒤 다른 창·서버에서 목록이 바뀌었다: 보이는 것과 다른 폴더로 가지 않는다
		s.lkRelayout()
		if !s.statusOn {
			s.lk.shown = nil // 다시 그릴 자리가 없으면 다음 누름은 새 목록으로
		}
		s.setStatusMsg("[lk] 바로가기 목록이 바뀌었습니다. 다시 보고 누르십시오 (이동하지 않음)", 4*time.Second)
		return true
	}
	if fi, err := os.Stat(it.path); err != nil || !fi.IsDir() {
		s.setStatusMsg("[lk] "+it.name+" 폴더가 이 서버에 없습니다: "+it.path, 4*time.Second)
		return true
	}
	if s.ham.Composing() {
		s.buf.insert(s.ham.Flush())
	}
	if cur := s.buf.String(); strings.TrimSpace(cur) != "" {
		s.pending = cur // 치던 줄은 이동 뒤 프롬프트에 그대로 돌려 놓는다
	}
	// 화면에는 "lk 이름" 으로 보이고, csh 에는 cd 를 보낸다
	s.buf.set("lk " + it.name)
	s.ghost = ""
	s.navIdx = -1
	s.finishLine()
	s.mode = mRunning
	s.out.WriteString("\x1b[?2004l")
	s.dispatch("cd " + cshQuote(it.path))
	s.recordMnMove(it.path) // mn "자주 검색됨" 횟수에 더하기 (뒤에서, 실패해도 이동은 그대로)
	return true
}

// lkSlotLabel 은 i 번째(0부터) 바로가기의 칸 이름이다: 1~9, 그다음 A~Z. 그 뒤는 칸 없음("").
func lkSlotLabel(i int) string {
	switch {
	case i >= 0 && i < 9:
		return string(rune('1' + i))
	case i >= 9 && i < 35:
		return string(rune('A' + i - 9))
	}
	return ""
}

// lkSlotIndex 는 칸 이름 한 글자를 0부터의 순번으로 바꾼다 (소문자는 lk -n 에서만 대문자로 봄). 아니면 -1.
func lkSlotIndex(r rune) int {
	switch {
	case r >= '1' && r <= '9':
		return int(r - '1')
	case r >= 'A' && r <= 'Z':
		return int(r-'A') + 9
	case r >= 'a' && r <= 'z':
		return int(r-'a') + 9
	}
	return -1
}
