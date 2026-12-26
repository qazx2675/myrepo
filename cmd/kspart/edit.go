package main

// 태그 그룹의 파티션 표, 스왑, 블랙리스트 화면.

import (
	"errors"
	"fmt"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"

	"gosh/internal/kspart"
)

func itoa(n int) string { return strconv.Itoa(n) }

var sizeInputRe = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*(?:([MmGgTt])i?)?$`)

// parseSize 는 파티션 크기를 읽는다. 단위가 없으면 M 이다.
func parseSize(s string) (int64, error) {
	bad := errors.New("크기를 읽지 못했습니다. 예: 500, 500M, 20G, 1T")
	m := sizeInputRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, bad
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, bad
	}
	switch strings.ToUpper(m[2]) {
	case "G":
		v *= 1 << 10
	case "T":
		v *= 1 << 20
	}
	if v < 1 || v > 1<<40 {
		return 0, bad
	}
	return int64(math.Round(v)), nil
}

// setRest 는 i 행만 남은 공간을 받게 한다. 남은 공간을 잃는 행은 크기를 물어서 정한다.
// ask 가 false 면 아무것도 바꾸지 않는다.
func setRest(rows []kspart.Part, i int, ask func(kspart.Part) (int64, bool)) ([]kspart.Part, bool) {
	out := append([]kspart.Part(nil), rows...)
	for j := range out {
		if j != i && out[j].Rest {
			size, ok := ask(out[j])
			if !ok {
				return nil, false
			}
			out[j].Rest, out[j].SizeMiB = false, size
		}
	}
	out[i].Rest = true
	return out, true
}

// rootOnly 는 `루트 통짜` 다. /boot, /boot/efi, / 가 표에서 지워졌으면 원본 행을 되살린다.
func rootOnly(cur, orig []kspart.Part) []kspart.Part {
	var rows []kspart.Part
	for _, mount := range []string{"/boot", "/boot/efi", "/"} {
		p, ok := findMount(cur, mount)
		if !ok {
			p, ok = findMount(orig, mount)
		}
		if !ok && mount == "/" {
			p, ok = kspart.Part{Mount: "/"}, true
		}
		if ok {
			p.Rest = false
			rows = append(rows, p)
		}
	}
	return kspart.RootOnly(rows)
}

func findMount(rows []kspart.Part, mount string) (kspart.Part, bool) {
	for _, p := range rows {
		if p.Mount == mount {
			return p, true
		}
	}
	return kspart.Part{}, false
}

// checkRows 는 미리보기로 넘어가도 되는지 본다. "" 이면 된다.
func checkRows(rows []kspart.Part) string {
	rest := 0
	for _, p := range rows {
		if p.Rest {
			rest++
		}
	}
	if _, ok := findMount(rows, "/"); !ok {
		return "/ 행이 필요합니다(F3 으로 추가)"
	}
	if rest != 1 {
		return fmt.Sprintf("남은 공간을 받는 행은 하나여야 합니다(지금 %d개). 행을 고르고 F8 설정에서 나머지 전부를 고르세요", rest)
	}
	return ""
}

// unit 은 태그 그룹 하나의 편집 상태다.
type unit struct {
	group    kspart.Group
	ks       *kspart.Kickstart // 첫 원본
	rows     []kspart.Part
	disk     string // "" 이면 원본 디스크
	swap     kspart.Swap
	black    []string
	copies   []string // "원본 → 사본" 안내
	cur, top int
}

func (un *unit) edit() kspart.GroupEdit {
	parts := append([]kspart.Part(nil), un.rows...)
	for i := range parts {
		parts[i].Disk = "" // 디스크는 Layout.Disk 하나로 정한다
	}
	return kspart.GroupEdit{Layout: kspart.Layout{Parts: parts, Swap: un.swap, Disk: un.disk}, Modules: un.black}
}

func (un *unit) diskText() string {
	switch {
	case un.disk != "":
		return un.disk
	case un.ks.Disk != "":
		return un.ks.Disk + " (원본)"
	}
	return "원본에 지정 없음"
}

func mib(n int64) string {
	if n >= 1024 && n%1024 == 0 {
		return fmt.Sprintf("%dM (%dG)", n, n/1024)
	}
	return fmt.Sprintf("%dM", n)
}

func swapText(s kspart.Swap) string {
	switch s.Mode {
	case kspart.SwapRemove:
		return "제거"
	case kspart.SwapSet:
		return fmt.Sprintf("%dG (줄 %d개)", s.SizeMiB/1024, len(kspart.SplitSwap(s.SizeMiB)))
	}
	return "원본 유지"
}

func tagName(tag string) string {
	if tag == "" {
		return "(태그 없음)"
	}
	return tag
}

// editUnit 은 그룹 하나를 고친다. +1 은 다음 그룹(또는 미리보기), -1 은 뒤로다.
func (u *ui) editUnit(un *unit, n, total int) int {
	orig := "원본 " + un.group.Originals[0]
	if len(un.group.Originals) > 1 {
		orig += fmt.Sprintf(" 외 %d개 (표는 첫 원본 기준 · 구성이 다른 장비는 미리보기에서 건너뜀)", len(un.group.Originals)-1)
	}
	head := []line{
		{fmt.Sprintf("그룹 %d/%d · 태그 %s · 호스트 %d대: %s", n+1, total, tagName(un.group.Tag), len(un.group.Hosts), brief(un.group.Hosts, 5)), bold},
		{orig, ""},
	}
	for i, c := range un.copies {
		if i == 2 {
			head = append(head, line{fmt.Sprintf("  … 사본 %d개 더", len(un.copies)-i), dim})
			break
		}
		head = append(head, line{"  " + c, dim})
	}
	l := &list{cur: un.cur, top: un.top}
	defer func() { un.cur, un.top = l.cur, l.top }()
	l.items = func() [][]line {
		l.head = append(append([]line(nil), head...),
			line{fmt.Sprintf("디스크 %s · 스왑 %s · 블랙리스트 %s", un.diskText(), swapText(un.swap), orDash(strings.Join(un.black, ","))), cyan},
			line{"  마운트                크기", dim})
		var items [][]line
		for _, p := range un.rows {
			size := mib(p.SizeMiB)
			if p.Rest {
				size = "나머지 전부"
			}
			mark := ""
			if _, ok := findMount(un.ks.Parts, p.Mount); !ok {
				mark = "  (새 행)"
			}
			items = append(items, plain(fmt.Sprintf("%-20s  %s%s", p.Mount, size, mark)))
		}
		return items
	}
	next := "미리보기"
	if n+1 < total {
		next = "다음 그룹"
	}
	l.foot = func() []line {
		var notes []string
		if len(un.ks.Kept) > 0 {
			notes = append(notes, "표에 없고 남는 줄 "+itoa(len(un.ks.Kept))+"개")
		}
		if un.ks.SwapAuto && un.swap.Mode == kspart.SwapKeep {
			notes = append(notes, "원본 swap 은 자동 크기")
		}
		return []line{
			{strings.Join(notes, " · "), dim},
			{"Enter 크기  F3 행 추가  F4 행 삭제  F5 루트 통짜  F6 df -h 붙여넣기", dim},
			{"F7 뒤로  F8 설정(나머지 전부·마운트·디스크·스왑·블랙리스트)  F12 " + next, dim},
		}
	}
	for {
		k := u.choose(l)
		has := l.cur < len(un.rows)
		switch {
		case k.kind == kEsc:
			return -1
		case k.kind == kEnter:
			switch {
			case !has:
			case un.rows[l.cur].Rest:
				l.msg = "나머지를 받는 행은 크기를 정하지 않습니다. 다른 행에서 F8 설정의 나머지 전부를 고르세요"
			default:
				if size, ok := u.askSize(un.rows[l.cur], un.rows[l.cur].Mount+" 의 크기"); ok {
					un.rows[l.cur].SizeMiB = size
				}
			}
		case k.f(3):
			l.msg = u.addRow(un)
			l.cur = len(un.rows) - 1
		case k.f(4) && has:
			l.msg = un.rows[l.cur].Mount + " 행을 지웠습니다"
			un.rows = append(un.rows[:l.cur:l.cur], un.rows[l.cur+1:]...)
		case k.f(5):
			un.rows = rootOnly(un.rows, un.ks.Parts)
			l.msg = "루트 통짜: /boot, /boot/efi 를 남기고 / 가 나머지 전부를 받습니다"
		case k.f(6):
			l.msg = u.pasteDF(un)
		case k.f(8):
			u.settings(un, l.cur)
		case k.f(keyNext):
			if l.msg = checkRows(un.rows); l.msg == "" {
				return 1
			}
		}
	}
}

// settings 는 F8 화면이다. 표의 행 동작이 아닌 것들을 고른다. cur 는 표에서 고른 행이다.
func (u *ui) settings(un *unit, cur int) {
	keys := []rune{3, 4, 5}
	if cur < len(un.rows) {
		keys = append(keys, 6, 8)
	}
	l := &list{head: []line{{"설정", bold}}, items: func() [][]line {
		items := [][]line{
			plain("F3 디스크: " + un.diskText()),
			plain("F4 스왑: " + swapText(un.swap)),
			plain("F5 블랙리스트: " + orDash(strings.Join(un.black, ","))),
		}
		if len(keys) > 3 {
			items = append(items, plain("F6 마운트 이름: "+un.rows[cur].Mount),
				plain("F8 나머지 전부: "+un.rows[cur].Mount))
		}
		return items
	}, foot: func() []line { return []line{{"F3-F6 F8 또는 ↑↓ Enter/F12 선택 · F7/ESC 뒤로", dim}} }}
	for {
		k := u.choose(l)
		var pick rune
		switch {
		case k.kind == kEsc:
			return
		case k.ok():
			pick = keys[l.cur]
		case k.kind == kF:
			pick = k.r
		}
		switch {
		case pick == 3:
			u.chooseDisk(un)
		case pick == 4:
			u.askSwap(un)
		case pick == 5:
			u.askBlacklist(un)
		case pick == 6 && len(keys) > 3:
			if m, ok := u.askMount(un, un.rows[cur].Mount); ok {
				un.rows[cur].Mount = m
			}
		case pick == 8 && len(keys) > 3:
			if rows, ok := setRest(un.rows, cur, u.askLost); ok {
				un.rows = rows
			}
		default:
			continue
		}
		return
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// brief 는 앞의 max 개만 보인다.
func brief(s []string, max int) string {
	if len(s) > max {
		return strings.Join(s[:max], ", ") + fmt.Sprintf(" 외 %d", len(s)-max)
	}
	return strings.Join(s, ", ")
}

func (u *ui) askSize(p kspart.Part, title string) (int64, bool) {
	initial, msg := "", "단위가 없으면 M 입니다. 예: 500, 20G, 1T"
	if p.SizeMiB >= 100 {
		initial = strconv.FormatInt(p.SizeMiB, 10)
	}
	for {
		s, ok := u.input([]line{{title, bold}}, initial, msg,
			hint{"크기를 입력", []string{"예) 100G · 500M (단위가 없으면 M)"}})
		if !ok {
			return 0, false
		}
		size, err := parseSize(s)
		if err == nil {
			return size, true
		}
		initial, msg = s, err.Error()
	}
}

func (u *ui) askLost(p kspart.Part) (int64, bool) {
	return u.askSize(p, fmt.Sprintf("%s 는 더 이상 나머지를 받지 않습니다. 크기를 정하세요(ESC 면 바꾸지 않음)", p.Mount))
}

func (u *ui) askMount(un *unit, initial string) (string, bool) {
	msg := ""
	for {
		s, ok := u.input([]line{{"마운트 위치", bold}}, initial, msg,
			hint{"마운트할 폴더 경로를 입력", []string{"예) /data"}})
		if !ok {
			return "", false
		}
		_, dup := findMount(un.rows, s)
		switch {
		case !kspart.ValidMount(s) || path.Clean(s) != s:
			msg = "/ 로 시작하는 경로를 넣으세요(영문·숫자·._+-)"
		case dup && s != initial:
			msg = "이미 있는 마운트입니다"
		default:
			return s, true
		}
		initial = s
	}
}

func (u *ui) addRow(un *unit) string {
	mount, ok := u.askMount(un, "")
	if !ok {
		return ""
	}
	msg := "크기를 넣으세요. 빈칸이면 나머지 전부를 받습니다. 단위가 없으면 M"
	initial := ""
	for {
		s, ok := u.input([]line{{mount + " 의 크기", bold}}, initial, msg,
			hint{"크기를 입력 (비워 두고 Enter 면 나머지 전부)", []string{"예) 100G · 500M"}})
		if !ok {
			return ""
		}
		if s == "" {
			rows := append(append([]kspart.Part(nil), un.rows...), kspart.Part{Mount: mount})
			if rows, ok = setRest(rows, len(rows)-1, u.askLost); ok {
				un.rows = rows
				return mount + " 행을 추가했습니다"
			}
			return ""
		}
		size, err := parseSize(s)
		if err == nil {
			un.rows = append(un.rows, kspart.Part{Mount: mount, SizeMiB: size})
			return mount + " 행을 추가했습니다"
		}
		initial, msg = s, err.Error()
	}
}

// pasteDF 는 df -h 붙여넣기로 표를 채우고 안내를 돌려준다.
func (u *ui) pasteDF(un *unit) string {
	msg := ""
	for {
		text, ok := u.block([]line{
			{"다른 서버의 df -h 출력을 그대로 붙여넣고, 빈 줄에서 Enter 를 누르세요.", bold},
		}, msg, hint{"기준이 될 서버에서 df -h 를 실행해 결과를 그대로 붙여 넣으세요", []string{
			"예) /dev/sda2  50G  10G  40G  20% /",
			"붙여 넣은 뒤 빈 줄에서 Enter (또는 F12) · F7 취소",
		}}, nil)
		if !ok || strings.TrimSpace(text) == "" {
			return "표를 바꾸지 않았습니다"
		}
		target := un.disk
		if target == "" {
			target = un.ks.Disk
		}
		df, err := kspart.ParseDF(text, un.ks.Parts, "", target)
		if err == nil && len(df.Disks) > 1 {
			var disk string
			if disk, ok = u.pickString([]line{{"df 에 디스크가 여러 개입니다. 읽을 디스크를 고르세요(나머지는 데이터 디스크로 보고 쓰지 않음)", bold}}, df.Disks); !ok {
				return "표를 바꾸지 않았습니다"
			}
			df, err = kspart.ParseDF(text, un.ks.Parts, disk, target)
		}
		if err != nil {
			msg = korean(err.Error())
			continue
		}
		un.rows = df.Parts
		out := fmt.Sprintf("df %s 로 표를 채웠습니다 (제외 %d행)", df.Disk, len(df.Ignored))
		if len(df.Mapper) > 0 {
			out += "\n주의: /dev/mapper 행은 읽지 않았습니다: " + brief(df.Mapper, 3)
		}
		if len(df.BadMounts) > 0 {
			out += "\n주의: kickstart 에 쓸 수 없는 마운트를 뺐습니다: " + brief(df.BadMounts, 3)
		}
		if out != "" && (len(df.Mapper) > 0 || len(df.BadMounts) > 0) {
			u.page([]line{{"df -h 확인", bold}}, plain(strings.Split(out, "\n")...), []line{{"Enter · F12 계속", dim}})
		}
		return strings.Split(out, "\n")[0]
	}
}

// pickString 은 목록에서 하나를 고른다.
func (u *ui) pickString(head []line, items []string) (string, bool) {
	l := &list{head: head, items: func() [][]line {
		var out [][]line
		for _, s := range items {
			out = append(out, plain(s))
		}
		return out
	}, foot: func() []line { return []line{{"Enter/F12 선택 · ESC/F7 취소", dim}} }}
	for {
		switch k := u.choose(l); {
		case k.ok():
			return items[l.cur], true
		case k.kind == kEsc:
			return "", false
		}
	}
}

func (u *ui) chooseDisk(un *unit) {
	const keep, manual = "원본 디스크 그대로", "직접 입력"
	s, ok := u.pickString([]line{{"새 kickstart 의 설치 디스크", bold}, {"지금: " + un.diskText(), ""}},
		[]string{keep, "sda", "sdb", "vda", "nvme0n1", "nvme1n1", manual})
	switch {
	case !ok:
	case s == keep:
		un.disk = ""
	case s == manual:
		msg := "예: sda, nvme0n1"
		for {
			s, ok := u.input([]line{{"디스크 이름", bold}}, "", msg,
				hint{"설치할 디스크 이름을 입력", []string{"예) sda · nvme0n1"}})
			if !ok {
				return
			}
			if diskNameRe.MatchString(s) {
				un.disk = s
				return
			}
			msg = "쓸 수 없는 디스크 이름입니다. 예: sda, nvme0n1"
		}
	default:
		un.disk = s
	}
}

var diskNameRe = regexp.MustCompile(`^(?:(?:sd|hd|vd)[a-z]+|nvme[0-9]+n[0-9]+)$`)

func (u *ui) askSwap(un *unit) {
	var total int64
	for _, s := range un.ks.SwapMiB {
		total += s
	}
	msg := ""
	for {
		text, ok := u.block([]line{
			{"얼마나 swap 을 둘까요?", bold},
			{fmt.Sprintf("원본 합계 %dG. 빈칸 Enter 는 원본 줄 유지, 0 은 제거, 숫자는 G (16, 16Gi, 1Ti).", total/1024), ""},
			{"원본 서버의 free -gh 출력을 그대로 붙여넣어도 됩니다(붙여넣은 뒤 빈 줄에서 Enter).", ""},
		}, msg, hint{"swap 크기(G)를 입력하거나 free -gh 출력을 붙여 넣으세요", []string{"예) 16 · 0 은 제거 · 비워 두고 Enter 면 원본 유지"}},
			func(s string) bool { _, err := kspart.ParseSwap(s); return err == nil })
		if !ok {
			return
		}
		sw, err := kspart.ParseSwap(text)
		if err == nil {
			un.swap = sw
			return
		}
		msg = err.Error()
	}
}

func (u *ui) askBlacklist(un *unit) {
	initial, msg := strings.Join(un.black, ","), "빈칸이면 바꾸지 않습니다"
	for {
		s, ok := u.input([]line{{"블랙리스트 모듈 이름(쉼표로 구분). 예: nouveau,ast", bold}}, initial, msg,
			hint{"설치 때 끌 모듈을 쉼표로 입력", []string{"예) nouveau,ast", "없으면 비운 채 F12"}})
		if !ok {
			return
		}
		mods, err := kspart.ParseBlacklist(s)
		if err == nil {
			un.black = mods
			return
		}
		initial, msg = s, err.Error()
	}
}
