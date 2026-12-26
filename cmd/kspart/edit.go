package main

// 크기·스왑의 읽기와 표시, 루트 통짜, df -h 붙여넣기. 파티션 화면은 parts.go 에 있다.

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"gosh/internal/kspart"
)

func itoa(n int) string { return strconv.Itoa(n) }

var sizeInputRe = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*(?:([MmGgTt])i?)?$`)

// parseSize 는 파티션 크기를 읽는다. 단위가 없으면 G 이고, M 은 뒤에 M 을 적는다.
func parseSize(s string) (int64, error) {
	bad := errors.New("크기를 읽지 못했습니다. 예: 20, 20G, 500M, 1T (단위가 없으면 G)")
	m := sizeInputRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, bad
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, bad
	}
	switch strings.ToUpper(m[2]) {
	case "", "G":
		v *= 1 << 10
	case "T":
		v *= 1 << 20
	}
	if v < 1 || v > 1<<40 {
		return 0, bad
	}
	return int64(math.Round(v)), nil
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

// sizeText 는 파티션 크기의 표시 글이다. 항상 단위가 붙고, parseSize 로 다시 읽으면 같은 값이다.
func sizeText(mib int64) string {
	if mib >= 1024 && mib%1024 == 0 {
		return fmt.Sprintf("%dG", mib/1024)
	}
	return fmt.Sprintf("%dM", mib)
}

// sizeNote 는 단위 없이 친 크기 옆에 보일 해석값이다. 단위가 있거나 읽을 수 없으면 "" 이다.
func sizeNote(s string) string {
	s = strings.TrimSpace(s)
	if m := sizeInputRe.FindStringSubmatch(s); m == nil || m[2] != "" {
		return ""
	}
	n, err := parseSize(s)
	if err != nil {
		return ""
	}
	return "= " + sizeText(n) + " · M 은 뒤에 M 을 적으세요. 예: 500M"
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

// swapInput 은 스왑 칸에 보일 글이다. ParseSwap 으로 다시 읽으면 같은 값이다.
func swapInput(s kspart.Swap) string {
	switch s.Mode {
	case kspart.SwapRemove:
		return "0"
	case kspart.SwapSet:
		return fmt.Sprintf("%dG", s.SizeMiB/1024)
	}
	return ""
}

func tagName(tag string) string {
	if tag == "" {
		return "(태그 없음)"
	}
	return tag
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

// pasteDF 는 df -h 붙여넣기로 표를 채우고 안내를 돌려준다.
func (u *ui) pasteDF(un *unit) string {
	msg := ""
	for {
		text, ok := u.block([]line{
			{"다른 서버의 df -h 출력을 그대로 붙여넣고, 빈 줄에서 Enter 를 누르세요.", bold},
		}, msg, hint{"기준이 될 서버에서 df -h 를 실행해 결과를 그대로 붙여 넣으세요", []string{
			"예) /dev/sda2  50G  10G  40G  20% /",
			"붙여 넣은 뒤 빈 줄에서 Enter (또는 F12) · F7 취소",
		}})
		if !ok || strings.TrimSpace(text) == "" {
			return "표를 바꾸지 않았습니다"
		}
		target := strings.TrimSpace(un.opts[optDisk])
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
		un.rows = newRows(df.Parts)
		out := fmt.Sprintf("df %s 로 표를 채웠습니다 (제외 %d행)", df.Disk, len(df.Ignored))
		if len(df.Mapper) > 0 {
			out += "\n주의: /dev/mapper 행은 읽지 않았습니다: " + brief(df.Mapper, 3)
		}
		if len(df.BadMounts) > 0 {
			out += "\n주의: kickstart 에 쓸 수 없는 마운트를 뺐습니다: " + brief(df.BadMounts, 3)
		}
		if out != "" && (len(df.Mapper) > 0 || len(df.BadMounts) > 0) {
			u.page([]keyTip{goTip("Enter · F12", "계속")}, []line{{"df -h 확인", bold}}, plain(strings.Split(out, "\n")...))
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
	}, keys: []keyTip{tip("↑↓", "이동"), goTip("Enter · F12", "선택"), tip("ESC · F7", "취소")}}
	for {
		switch k := u.choose(l); {
		case k.ok():
			return items[l.cur], true
		case k.kind == kEsc:
			return "", false
		}
	}
}

var diskNameRe = regexp.MustCompile(`^(?:(?:sd|hd|vd)[a-z]+|nvme[0-9]+n[0-9]+)$`)
