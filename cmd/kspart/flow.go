package main

// 화면 흐름: 메뉴 → 서버 → 호스트 파일 → 스캔 → 대상 → 그룹 편집 → 미리보기 → 적용 → 결과, 그리고 원복.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"gosh/internal/kspart"
	"gosh/internal/width"
)

type app struct {
	*ui
	servers []string
	tftp    string
	file    string // 호스트 파일 경로

	server string
	ssh    *kspart.SSH
	client *kspart.Client
	notice string // 경유 접속 안내
}

func (a *app) title(s string) []line {
	h := []line{{"kspart · " + s + " · PXE " + a.server, bold}}
	if a.notice != "" {
		h = append(h, line{a.notice, yellow})
	}
	return h
}

// call 은 PXE 서버를 쓰는 작업을 돌린다.
func (a *app) call(title string, f func(context.Context) error) (err error, canceled bool) {
	canceled = a.run(a.title(title), func(ctx context.Context) {
		err = f(ctx)
		a.notice = a.ssh.Notice() // ping 을 할 수 있어 여기서 부른다
	})
	return err, canceled
}

// koreanWords 는 운영체제·ssh·PXE 서버 명령이 영어로 내는 말이다. 화면에 낼 때만 바꾼다.
var koreanWords = strings.NewReplacer(
	"no such file or directory", "파일이나 폴더가 없음",
	"No such file or directory", "파일이나 폴더가 없음",
	"permission denied", "권한 없음",
	"Permission denied", "권한 없음",
	"Operation not permitted", "허용되지 않는 작업",
	"Read-only file system", "읽기 전용 파일 시스템",
	"No space left on device", "저장 공간이 없음",
	"Disk quota exceeded", "디스크 할당량 초과",
	"Input/output error", "입출력 오류",
	"is a directory", "폴더임",
	"Is a directory", "폴더임",
	"File exists", "파일이 이미 있음",
	"command not found", "명령이 없음",
	"Connection refused", "연결 거부",
	"Connection timed out", "연결 시간 초과",
	"Connection closed", "연결이 닫힘",
	"Connection reset by peer", "상대가 연결을 끊음",
	"No route to host", "서버까지 가는 경로가 없음",
	"Could not resolve hostname", "서버 이름을 찾을 수 없음",
	"Name or service not known", "이름을 찾을 수 없음",
	"Host key verification failed", "호스트 키 확인 실패",
	"context canceled", "취소됨",
	"context deadline exceeded", "시간 초과",
	"exit status ", "종료 코드 ",
	"signal: killed", "강제 종료됨",
	"strconv.ParseFloat: parsing ", "숫자를 읽지 못함 ",
	"value out of range", "범위를 넘음",
)

func korean(s string) string { return koreanWords.Replace(s) }

func errLines(err error) []line {
	var out []line
	for _, s := range strings.Split(korean(err.Error()), "\n") {
		out = append(out, line{s, red})
	}
	return out
}

func (a *app) fail(title string, err error) {
	a.page([]keyTip{goTip("Enter", "돌아가기"), tip("ESC · F7", "뒤로")}, a.title(title), errLines(err))
}

func (a *app) menu() {
	items := []string{"1) 파티션 변경   F3", "2) 원복          F4", "3) 종료          F7"}
	l := &list{keys: []keyTip{tip("↑↓", "이동"), goTip("Enter", "선택"), tip("1-3 · F3 F4", "바로 선택"), tip("F7 · ESC · q", "종료")},
		head: []line{{"kspart — PXE kickstart 파티션 변경", bold}}, items: func() [][]line {
			return [][]line{plain(items[0]), plain(items[1]), plain(items[2])}
		}}
	for {
		k := a.choose(l)
		pick := -1
		switch {
		case k.ok():
			pick = l.cur
		case k.f(3), k.f(4):
			pick = int(k.r - 3)
			l.cur = pick
		case k.kind == kRune && k.r >= '1' && k.r <= '3':
			pick = int(k.r - '1')
			l.cur = pick
		case k.kind == kEsc || (k.kind == kRune && k.r == 'q'):
			return
		}
		switch pick {
		case 0:
			a.change()
		case 1:
			a.restore()
		case 2:
			return
		}
	}
}

// selectServer 는 PXE 서버를 고르고 연결 준비를 한다. 접속은 하지 않는다.
func (a *app) selectServer() bool {
	const manual = "직접 입력"
	a.server, a.notice = "", ""
	for {
		name, ok := manual, true
		if len(a.servers) > 0 {
			name, ok = a.pickString([]line{{"PXE 서버 선택 (" + kspart.EnvServers + ")", bold}},
				append(append([]string(nil), a.servers...), manual))
			if !ok {
				return false
			}
		}
		if name == manual {
			if name, ok = a.input([]line{{"PXE 서버 이름", bold}}, "", "ssh root@서버 가 SSH 키로 되어야 합니다",
				hint{"PXE 서버 이름 또는 IP 를 입력", []string{"예) pxe01", "목록을 미리 두려면: setenv " + kspart.EnvServers + " pxe01,pxe02"}}); !ok {
				if len(a.servers) > 0 {
					continue
				}
				return false
			}
		}
		ssh, err := kspart.NewSSH(name)
		if err == nil {
			a.client, err = kspart.NewClient(ssh, a.tftp)
		}
		if err != nil {
			a.fail("PXE 서버", err)
			continue
		}
		a.ssh, a.server = ssh, name
		return true
	}
}

func readHosts(p string) ([]kspart.Host, error) {
	info, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("보통 파일이 아닙니다: " + p)
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	hs, err := kspart.ParseHosts(f)
	if err == nil && len(hs) == 0 {
		err = errors.New("호스트가 없습니다: " + p)
	}
	return hs, err
}

// pickBoot 는 이번에 볼 PXE 파일을 고른다. 앞에 고른 것에 커서를 두지는 않는다.
func (a *app) pickBoot() (string, bool) {
	const uefi, legacy, both = "UEFI    (grub.cfg-HEX 만)", "Legacy  (pxelinux.cfg/HEX 만)", "둘 다   (있는 파일 모두)"
	v, ok := a.pickString(a.title("부팅 방식: 바꿀 PXE 파일"), []string{legacy, uefi, both})
	switch v {
	case uefi:
		return "UEFI", ok
	case legacy:
		return "Legacy", ok
	}
	return "", ok
}

// change 는 파티션 변경 흐름이다. 각 단계에서 ESC 는 앞 단계로 간다.
func (a *app) change() {
	for a.selectServer() {
		msg := ""
		for {
			p, ok := a.input(append(a.title("호스트 파일"), plain("한 줄에 `호스트 [태그]`. # 는 주석. node[01-05] 같은 범위식 가능.")...), a.file, msg,
				hint{"작업할 서버 이름이 한 줄에 하나씩 적힌 파일 경로를 입력", []string{
					"예) /user/work/hosts",
					"\"서버이름 태그\" 로 적으면 태그별로 파티션을 따로 정합니다",
				}})
			if !ok {
				break
			}
			a.file = p
			hs, err := readHosts(p)
			if err != nil {
				msg = korean(err.Error())
				continue
			}
			boot, ok := a.pickBoot()
			if !ok {
				msg = ""
				continue
			}
			a.client.Boot = boot
			var scan *kspart.Scan
			err, canceled := a.call("스캔", func(ctx context.Context) (err error) {
				scan, err = a.client.Scan(ctx, hs)
				return err
			})
			msg = ""
			switch {
			case canceled:
				msg = "스캔을 취소했습니다"
			case err != nil:
				a.fail("스캔 실패", err)
			default:
				if a.afterScan(scan) {
					return
				}
			}
		}
		if len(a.servers) == 0 {
			return
		}
	}
}

// pad 는 표시 폭 w 까지 빈칸을 채운다. 한글은 두 칸이라 %-Ns 를 쓸 수 없다.
func pad(s string, w int) string {
	if n := w - width.String(s); n > 0 {
		s += strings.Repeat(" ", n)
	}
	return s
}

func bootName(b string) string {
	if b == "" {
		return "둘 다"
	}
	return b
}

func scanLines(s *kspart.Scan) []line {
	var out []line
	has := func(h *kspart.HostScan, kind string) string {
		for _, f := range h.Files {
			if f.Kind == kind && f.Exists {
				return "있음"
			}
		}
		for _, f := range h.Files {
			if f.Kind == kind {
				return "-"
			}
		}
		return "안 봄"
	}
	for i := range s.Hosts {
		h := &s.Hosts[i]
		state, style := "대상", ""
		if !h.OK() {
			state, style = "제외", dim
		}
		out = append(out, line{fmt.Sprintf("%-16s %-15s %-8s UEFI %s · Legacy %s · %s",
			h.Host.Name, orDash(h.IP), orDash(h.Hex), has(h, "UEFI"), has(h, "Legacy"), state), style})
		seen := map[string]bool{}
		for _, f := range h.Files {
			if f.Exists && f.Kickstart != "" && !seen[f.Kickstart] {
				seen[f.Kickstart] = true
				out = append(out, line{"    " + f.Kickstart, dim})
			}
		}
		if !h.OK() {
			reason := h.Reason
			for p := range seen { // 바로 윗줄에 보인 경로는 빼서 줄 번호가 앞에 오게 한다
				reason = strings.Replace(reason, "kickstart "+p+": ", "kickstart ", 1)
			}
			out = append(out, line{"    " + reason, red})
		}
		for _, w := range h.Warnings {
			out = append(out, line{"    주의: " + w, yellow})
		}
	}
	return out
}

// afterScan 은 스캔 결과부터 적용까지다. 적용까지 끝났으면 true 다.
func (a *app) afterScan(scan *kspart.Scan) bool {
	ok := 0
	for i := range scan.Hosts {
		if scan.Hosts[i].OK() {
			ok++
		}
	}
	chosen := map[string]bool{}
	for i := range scan.Hosts {
		chosen[scan.Hosts[i].Host.Name] = scan.Hosts[i].OK()
	}
	units := map[string]*unit{}
	for {
		keys := []keyTip{goTip("F12 · Enter", "대상 선택"), tip("↑↓ PgUp PgDn", "스크롤"), tip("F7 · ESC", "뒤로")}
		head := append(a.title("스캔 결과"), line{fmt.Sprintf("대상 %d/%d · 부팅 %s", ok, len(scan.Hosts), bootName(a.client.Boot)), bold})
		var paths []string
		for _, h := range scan.Hosts {
			for _, f := range h.Files {
				paths = append(paths, f.Kickstart, f.Original)
			}
		}
		if n := kspart.PathNote(paths...); n != "" {
			head = append(head, line{n, yellow})
		}
		k := a.page(keys, head, scanLines(scan))
		if k.kind == kEsc {
			return false
		}
		if !k.ok() || ok == 0 {
			continue
		}
		if a.selectTargets(scan, chosen, units) {
			return true
		}
	}
}

func (a *app) selectTargets(scan *kspart.Scan, chosen map[string]bool, units map[string]*unit) bool {
	l := &list{keys: []keyTip{tip("Space", "켜고 끄기"), tip("F3", "전체 선택"), tip("F4", "전체 해제"), goTip("F12 · Enter", "다음"), tip("F7 · ESC", "뒤로")}}
	var selected func() []string
	l.items = func() [][]line {
		l.head = append(a.title("대상 선택"), line{fmt.Sprintf("선택 %d대", len(selected())), bold})
		var out [][]line
		for i := range scan.Hosts {
			h := &scan.Hosts[i]
			box, style, note := "[ ]", "", ""
			switch {
			case !h.OK():
				box, style, note = " - ", dim, "선택 불가: "+h.Reason
			case chosen[h.Host.Name]:
				box = "[x]"
			}
			if h.OK() {
				for _, f := range h.Files {
					if f.Exists {
						note = f.Original
						break
					}
				}
			}
			out = append(out, []line{{fmt.Sprintf("%s %-16s %s %s", box, h.Host.Name, pad(tagName(h.Host.Tag), 11), note), style}})
		}
		return out
	}
	selected = func() []string {
		var out []string
		for i := range scan.Hosts {
			if h := &scan.Hosts[i]; h.OK() && chosen[h.Host.Name] {
				out = append(out, h.Host.Name)
			}
		}
		return out
	}
	for {
		k := a.choose(l)
		switch {
		case k.kind == kEsc:
			return false
		case k.kind == kRune && k.r == ' ':
			if h := &scan.Hosts[l.cur]; h.OK() {
				chosen[h.Host.Name] = !chosen[h.Host.Name]
				l.cur++
			}
		case k.f(keyAll), k.f(keyNone):
			for i := range scan.Hosts {
				chosen[scan.Hosts[i].Host.Name] = k.f(keyAll) && scan.Hosts[i].OK()
			}
		case k.ok():
			sel := selected()
			if len(sel) == 0 {
				l.msg = "고른 호스트가 없습니다"
				continue
			}
			if a.editGroups(scan, sel, units) {
				return true
			}
		}
	}
}

// copyNotes 는 그룹이 만들 사본 이름이다.
func copyNotes(scan *kspart.Scan, sel []string) map[string][]string {
	want := map[string]bool{}
	for _, n := range sel {
		want[n] = true
	}
	var targets []kspart.Target
	for _, h := range scan.Hosts {
		for _, f := range h.Files {
			if want[h.Host.Name] && f.Exists {
				targets = append(targets, kspart.Target{Host: h.Host, Kickstart: f.Original})
			}
		}
	}
	out := map[string][]string{}
	copies, err := kspart.PlanCopies(targets)
	if err != nil {
		return out // 미리보기가 같은 오류를 보여 준다
	}
	for _, c := range copies {
		out[c.Tag] = append(out[c.Tag], "사본 "+c.Dest)
	}
	return out
}

func (a *app) editGroups(scan *kspart.Scan, sel []string, units map[string]*unit) bool {
	groups, err := scan.Groups(sel)
	if err != nil {
		a.fail("대상", err)
		return false
	}
	notes := copyNotes(scan, sel)
	list := make([]*unit, len(groups))
	for i, g := range groups {
		ks := scan.Kickstarts[g.Originals[0]]
		un := units[g.Tag]
		if un == nil || un.ks != ks {
			un = &unit{group: g, ks: ks, rows: newRows(ks.Parts)}
			units[g.Tag] = un
		}
		un.group, un.copies = g, notes[g.Tag]
		list[i] = un
	}
	i := 0
	for {
		for i < len(list) {
			if i += a.editUnit(list[i], i, len(list)); i < 0 {
				return false
			}
		}
		edits := map[string]kspart.GroupEdit{}
		for _, un := range list {
			edits[un.group.Tag] = un.ready
		}
		var plan *kspart.Plan
		err, canceled := a.call("미리보기", func(ctx context.Context) (err error) {
			plan, err = a.client.Preview(ctx, scan, sel, edits)
			return err
		})
		i = len(list) - 1
		switch {
		case canceled:
		case err != nil:
			for j, un := range list { // 오류가 난 그룹으로 돌아간다
				if strings.Contains(err.Error(), fmt.Sprintf("태그 %q", un.group.Tag)) {
					i = j
					break
				}
			}
			a.fail("미리보기 실패", err)
		case a.preview(plan):
			return true
		}
	}
}

// hunk 는 미리보기의 한 묶음이다. del 만 있으면 삭제, add 만 있으면 추가, 둘 다면 바뀜이다.
type hunk struct{ del, add []kspart.DiffLine }

// groupDiff 는 바뀐 줄을 번호가 이어지는 묶음으로 나눈다. 모든 줄이 정확히 한 묶음에 들어간다.
// 지움 묶음과 넣음 묶음은 위치가 맞을 때(새 번호 = 옛 번호 + 앞에서 늘어난 줄 수)만 하나로 묶는다.
func groupDiff(d []kspart.DiffLine) []hunk {
	i, grown := 0, 0
	run := func(op byte) []kspart.DiffLine {
		start := i
		for i < len(d) && d[i].Op == op && (i == start || d[i].No == d[i-1].No+1) {
			i++
		}
		return d[start:i]
	}
	var out []hunk
	for i < len(d) {
		var h hunk
		if d[i].Op == '-' {
			h.del = run('-')
			if i < len(d) && d[i].Op == '+' && d[i].No == h.del[0].No+grown {
				h.add = run('+')
			}
		} else {
			h.add = run(d[i].Op)
		}
		grown += len(h.add) - len(h.del)
		out = append(out, h)
	}
	return out
}

// lineRange 는 이어지는 줄 묶음의 번호("3번 줄", "10~11번 줄")다.
func lineRange(l []kspart.DiffLine) string {
	if len(l) == 1 {
		return fmt.Sprintf("%d번 줄", l[0].No)
	}
	return fmt.Sprintf("%d~%d번 줄", l[0].No, l[len(l)-1].No)
}

// diffLines 는 바뀐 줄을 한글 문장으로 보인다. before, after 는 옛 줄 번호와 새 줄 번호가 가리키는 쪽의 이름이다.
func diffLines(d []kspart.DiffLine, before, after string) []line {
	if len(d) == 0 {
		return []line{{"    (바뀌는 줄 없음)", dim}}
	}
	var out []line
	for _, h := range groupDiff(d) {
		switch {
		case len(h.del) == 0:
			out = append(out, line{"  [추가] " + lineRange(h.add) + "에 새로 넣음", bold + ";" + green})
		case len(h.add) == 0:
			out = append(out, line{"  [삭제] " + before + " " + lineRange(h.del) + "을 지움", bold + ";" + red})
		default:
			where := lineRange(h.del)
			if where != lineRange(h.add) {
				where = before + " " + where + " → " + after + " " + lineRange(h.add)
			}
			out = append(out, line{"  [바뀜] " + where, bold + ";" + yellow})
		}
		for _, l := range h.del {
			out = append(out, line{"      지움  " + l.Text, red})
		}
		for _, l := range h.add {
			out = append(out, line{"      넣음  " + l.Text, green})
		}
	}
	return out
}

func warnLines(w []string) []line {
	var out []line
	for _, s := range w {
		out = append(out, line{"  주의: " + s, yellow})
	}
	return out
}

func affectedLines(c *kspart.CopyPlan) []line {
	var out []line
	if len(c.Affected) > 0 {
		out = append(out, line{"  주의: 이번에 바꾸지 않는 다음 PXE 파일도 이 사본을 씁니다", red})
	}
	for _, f := range c.Affected {
		out = append(out, line{"    " + f.Path + "  " + f.Host, red})
	}
	return out
}

func planLines(p *kspart.Plan) []line {
	var out []line
	for _, s := range p.Skipped {
		out = append(out, line{"제외 " + s.Host + ": " + s.Reason, red})
	}
	for i := range p.Copies {
		c := &p.Copies[i]
		state := "새로 만듦"
		switch {
		case c.Same:
			state = "같은 내용이 있어 쓰지 않음"
		case c.Overwrite:
			state = "있는 사본을 덮어씀"
		}
		out = append(out,
			line{"■ 사본 " + c.Dest + " (" + state + ")", bold},
			line{"  원본 " + c.Source + " · 태그 " + tagName(c.Tag) + " · " + brief(c.Hosts, 5), dim})
		out = append(out, affectedLines(c)...)
		out = append(out, warnLines(c.Warnings)...)
		out = append(out, diffLines(c.Diff, "원본", "새")...)
		if len(c.OldDiff) > 0 {
			out = append(out, line{"  ↓ 지금 있는 사본과 달라지는 줄 (이전에 적용한 변경이 없어질 수 있습니다)", yellow})
			out = append(out, diffLines(c.OldDiff, "지금 사본", "새")...)
		}
	}
	for _, f := range p.Files {
		out = append(out, line{"■ " + f.Host + " " + f.Kind + "  " + f.Path, bold})
		out = append(out, warnLines(f.Warnings)...)
		out = append(out, diffLines(f.Diff, "지금", "새")...)
	}
	return out
}

// preview 는 바뀔 내용을 보이고 확인을 받아 적용한다. 적용했으면 true, 편집으로 돌아가면 false 다.
func (a *app) preview(p *kspart.Plan) bool {
	body := planLines(p)
	keys := []keyTip{goTip("F12", "적용 (yes 확인)"), tip("↑↓ PgUp PgDn", "스크롤"), tip("F7 · ESC", "뒤로")}
	var foot []line
	if len(p.Files) == 0 {
		keys = keys[1:]
		foot = []line{{"바꿀 호스트가 없습니다", yellow}}
	}
	for {
		k := a.page(keys, a.title("미리보기 (아직 아무것도 바꾸지 않았습니다)"), body, foot...)
		switch {
		case k.kind == kEsc:
			return false
		case !k.f(keyNext) || len(p.Files) == 0:
			continue
		}
		overwrite := false
		if p.NeedOverwrite() {
			var list []line
			for i := range p.Copies {
				if c := &p.Copies[i]; c.Overwrite {
					list = append(list, line{c.Dest, bold})
					list = append(list, affectedLines(c)...)
				}
			}
			if !a.confirm(a.title("이미 있는 kspart 사본을 덮어씁니다"), list, "덮어쓰기를 허용") {
				continue
			}
			overwrite = true
		}
		head := a.title(fmt.Sprintf("적용 확인: 사본 %d개, PXE 파일 %d개", len(p.Copies), len(p.Files)))
		var paths []string
		for _, c := range p.Copies {
			paths = append(paths, c.Dest)
		}
		if n := kspart.PathNote(paths...); n != "" {
			head = append(head, line{n, yellow})
		}
		if !a.confirm(head, body, "적용") {
			continue
		}
		var res *kspart.Result
		err, _ := a.call("적용", func(ctx context.Context) (err error) {
			res, err = a.client.Apply(ctx, p, overwrite)
			return err
		})
		if res == nil {
			a.fail("적용하지 못했습니다. 아무것도 바꾸지 않았습니다", err)
			continue
		}
		a.result("적용 결과", res, err)
		return true
	}
}

// result 는 결과와 되돌리는 방법을 보인다. 같은 글을 끝낼 때 일반 화면에도 남긴다.
func (a *app) result(title string, r *kspart.Result, err error) {
	var out []line
	if err != nil {
		out = append(out, errLines(err)...)
	} else {
		out = append(out, line{"모두 끝났습니다. 다시 읽어서 확인했습니다.", green})
	}
	if r.Uncertain {
		out = append(out, line{"연결이 끊겨 PXE 서버에서 작업이 아직 돌고 있을 수 있습니다. 잠시 뒤 다시 스캔해서 확인하세요.", red})
	}
	add := func(kind string, fs []kspart.FileResult) {
		for _, f := range fs {
			style := ""
			if f.Status != kspart.Changed && f.Status != kspart.Same {
				style = red
			}
			out = append(out, line{fmt.Sprintf("[%s] %s %s", f.Status, kind, kspart.RealPath(f.Path)), style})
			if f.Host != "" {
				out = append(out, line{"    호스트 " + f.Host, dim})
			}
			if f.Backup != "" {
				out = append(out, line{"    백업 " + kspart.RealPath(f.Backup), dim})
			}
		}
	}
	add("사본", r.Copies)
	add("PXE", r.Files)
	cmds := r.RestoreCommands()
	out = append(out, line{"되돌리기: 메뉴의 원복에서 백업을 고릅니다. kickstart 사본은 지우지 않습니다.", bold})
	if len(cmds) > 0 {
		out = append(out, line{"또는 PXE 서버 " + a.server + " 에서:", ""})
		for _, c := range cmds {
			out = append(out, line{c, cyan})
		}
	}
	out = append(out, line{"주의: AWX PXE 작업을 다시 돌리면 PXE 파일이 다시 써져 변경이 사라질 수 있고, AWX 02 파티션 점검은 이 호스트를 비표준으로 봅니다.", yellow})

	a.report = append(a.report, "kspart "+title+" (PXE "+a.server+")")
	for _, l := range out {
		a.report = append(a.report, l.text)
	}
	for {
		k := a.page([]keyTip{goTip("F8 · Enter", "메뉴로"), tip("↑↓ PgUp PgDn", "스크롤")}, a.title(title), out)
		if k.kind == kEnter || k.kind == kEsc || k.f(keyMenu) {
			return
		}
	}
}

func (a *app) restore() {
	if !a.selectServer() {
		return
	}
	var backups []kspart.Backup
	err, canceled := a.call("백업 목록", func(ctx context.Context) (err error) {
		backups, err = a.client.ListBackups(ctx)
		return err
	})
	switch {
	case canceled:
		return
	case err != nil:
		a.fail("원복", err)
		return
	case len(backups) == 0:
		a.fail("원복", errors.New("백업이 없습니다"))
		return
	}
	on := map[int]bool{}
	l := &list{keys: []keyTip{tip("Space", "고르기(PXE 파일마다 하나)"), tip("F4", "전체 해제"), goTip("F12 · Enter", "미리보기"), tip("F7 · ESC", "뒤로")},
		head: append(a.title("원복"), plain("백업을 고르면 PXE 파일을 그 백업으로 되돌립니다. kickstart 사본은 남습니다.")...)}
	l.items = func() [][]line {
		var out [][]line
		for i, b := range backups {
			box := "[ ]"
			if on[i] {
				box = "[x]"
			}
			out = append(out, []line{{fmt.Sprintf("%s %s  %-6s %s", box, b.Time, b.Kind, b.IP), ""}, {"    " + b.Path, dim}})
		}
		return out
	}
	toggle := func(i int) {
		was := on[i]
		for j, b := range backups {
			if b.File == backups[i].File {
				delete(on, j)
			}
		}
		if !was {
			on[i] = true
		}
	}
	for {
		k := a.choose(l)
		switch {
		case k.kind == kEsc:
			return
		case k.kind == kRune && k.r == ' ':
			toggle(l.cur)
			l.cur++
		case k.f(keyNone):
			on = map[int]bool{}
		case k.ok():
			var sel []kspart.Backup
			for i, b := range backups {
				if on[i] {
					sel = append(sel, b)
				}
			}
			if len(sel) == 0 {
				sel = []kspart.Backup{backups[l.cur]}
			}
			if a.restoreSelected(sel) {
				return
			}
		}
	}
}

func (a *app) restoreSelected(sel []kspart.Backup) bool {
	var plan *kspart.RestorePlan
	err, canceled := a.call("원복 미리보기", func(ctx context.Context) (err error) {
		plan, err = a.client.PreviewRestore(ctx, sel)
		return err
	})
	switch {
	case canceled:
		return false
	case err != nil:
		a.fail("원복 미리보기 실패", err)
		return false
	}
	var body []line
	for _, f := range plan.Files {
		body = append(body, line{"■ " + f.Kind + "  " + f.Path, bold}, line{"  백업 " + f.Backup, dim})
		if f.Missing {
			body = append(body, line{"  주의: PXE 파일이 지금 없습니다. 백업으로 새로 만듭니다", yellow})
		}
		body = append(body, diffLines(f.Diff, "지금", "백업")...)
	}
	if !a.confirm(a.title(fmt.Sprintf("원복 확인: PXE 파일 %d개", len(plan.Files))), body, "되돌리기") {
		return false
	}
	var res *kspart.Result
	err, _ = a.call("원복", func(ctx context.Context) (err error) {
		res, err = a.client.Restore(ctx, plan)
		return err
	})
	if res == nil {
		a.fail("되돌리지 못했습니다. 아무것도 바꾸지 않았습니다", err)
		return false
	}
	a.result("원복 결과", res, err)
	return true
}
