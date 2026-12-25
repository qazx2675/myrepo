// newhost_shared.go - 신규 설치 양식의 공용 템플릿: <conf 디렉터리>/newhost_templates.txt (`이름|nic disk 용량 os boot`).
// 인프라는 파일에 두지 않고 고를 때 선택한다(conf newhost_infra). conf·user 템플릿(n.tpls)과 따로 두어
// 기존 번호·별칭·이력 추천에는 영향이 없다. `?` 검색 화면은 검색 → 번호 선택 순서.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const (
	newhostSharedName  = "newhost_templates.txt"
	newhostInfraDef    = "SEC SLSI MSOL MDP"
	nhSharedProblemMax = 3
)

// nhShared: 공용 템플릿 하나 (T.Infra 는 비어 있음)
type nhShared struct {
	Name string
	T    NewhostTpl
}

// newhostSharedPath: auto_setup.conf 를 읽은 디렉터리의 newhost_templates.txt
func newhostSharedPath() string { return filepath.Join(changeConfDir(), newhostSharedName) }

// newhostInfraList: conf newhost_infra (공백·쉼표 구분), 비어 있으면 기본값
func newhostInfraList() []string {
	v := newhost_infra
	if strings.TrimSpace(v) == "" {
		v = newhostInfraDef
	}
	return strings.FieldsFunc(v, func(c rune) bool { return unicode.IsSpace(c) || c == ',' })
}

// nhPartsKey: `_` 로 나눈 이름 조각을 순서 무관하게 비교하기 위한 키
func nhPartsKey(parts []string) string {
	p := make([]string, len(parts))
	for i, s := range parts {
		p[i] = strings.ToLower(s)
	}
	sort.Strings(p)
	return strings.Join(p, "_")
}

// loadNewhostShared: 공용 템플릿 파일 읽기 (파일이 없으면 아무것도 없음). 잘못된 줄·겹치는 줄은 빼고 사유를 problems 로.
func loadNewhostShared(path string) (list []nhShared, problems []string) {
	f, err := os.Open(path)
	if err != nil {
		if !os.IsNotExist(err) {
			problems = append(problems, fmt.Sprintf("%s: %v", newhostSharedName, err))
		}
		return nil, problems
	}
	defer f.Close()
	seen := map[string]bool{}
	bad := 0
	sc := bufio.NewScanner(f)
	for line := 1; sc.Scan(); line++ {
		s := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		e, err := parseNewhostShared(s)
		if err == nil {
			k := nhPartsKey(strings.Split(e.Name, "_"))
			if seen[k] {
				err = errors.New("같은 이름이 이미 있음")
			}
			seen[k] = true
		}
		if err != nil {
			if bad++; bad <= nhSharedProblemMax {
				problems = append(problems, fmt.Sprintf("%s %d행: %v", newhostSharedName, line, err))
			}
			continue
		}
		list = append(list, e)
	}
	if err := sc.Err(); err != nil {
		problems = append(problems, fmt.Sprintf("%s: %v", newhostSharedName, err))
	}
	if bad > nhSharedProblemMax {
		problems = append(problems, fmt.Sprintf("%s: 그 밖에 %d행 오류", newhostSharedName, bad-nhSharedProblemMax))
	}
	return list, problems
}

// parseNewhostShared: `이름|nic disk 용량 os boot` — 값 검사는 parseNewhostTpl 과 같음
func parseNewhostShared(s string) (nhShared, error) {
	i := strings.IndexByte(s, '|')
	if i < 0 {
		return nhShared{}, errors.New("형식: 이름|nic disk 용량 os boot")
	}
	name, f := strings.TrimSpace(s[:i]), strings.Fields(s[i+1:])
	if len(f) != 5 {
		return nhShared{}, errors.New("값은 nic disk 용량 os boot 5개")
	}
	t, err := parseNewhostTpl(name + "|x " + strings.Join(f, " "))
	if err != nil {
		return nhShared{}, err
	}
	if t.Alias == "" {
		return nhShared{}, errors.New("이름이 비어 있음")
	}
	t.Infra, t.Alias, t.No = "", "", 0
	return nhShared{Name: name, T: t}, nil
}

// nhFindShared: 이름 조각이 순서와 상관없이 모두 같은 공용 템플릿. 조각 중 하나가 인프라 이름이면 인프라로 뗀다
// (예전 이름 SEC_sda_7.9_480_eth0 그대로 사용 가능).
func nhFindShared(list []nhShared, infras []string, ref string) (idx int, infra string, ok bool) {
	parts := strings.Split(ref, "_")
	for i, p := range parts {
		for _, in := range infras {
			if infra == "" && strings.EqualFold(p, in) {
				infra = in
				parts = append(append([]string{}, parts[:i]...), parts[i+1:]...)
			}
		}
		if infra != "" {
			break
		}
	}
	key := nhPartsKey(parts)
	for i, e := range list {
		if nhPartsKey(strings.Split(e.Name, "_")) == key {
			return i, infra, true
		}
	}
	return 0, "", false
}

// lookupTpl: 템플릿 참조(번호·별칭·이름) → 지정할 값. conf·user 템플릿이 먼저이고 없으면 공용 템플릿.
func (n *newhostState) lookupTpl(ref string) (v nhVals, title string, ok bool) {
	if i, ok := nhFindTpl(n.tpls, ref); ok {
		t := n.tpls[i].NewhostTpl
		t.Alias, t.No = "", 0
		label := nhTplLabel(i, n.tpls[i])
		return nhVals{T: t, Label: label, Src: nhSrcTpl}, fmt.Sprintf("%s (%s)", label, n.tpls[i].Name()), true
	}
	i, infra, ok := nhFindShared(n.shared, n.infras, ref)
	if !ok {
		return nhVals{}, "", false
	}
	v = n.sharedVals(i, infra)
	title = v.Label
	if infra == "" {
		title += " (인프라는 다음 단계에서 지정)"
	}
	return v, title, true
}

func (n *newhostState) sharedVals(i int, infra string) nhVals {
	e := n.shared[i]
	t, label := e.T, e.Name
	t.Infra = infra
	if infra != "" {
		label = infra + "_" + label
	}
	return nhVals{T: t, Label: label, Src: nhSrcTpl}
}

// ---------------------------------------------------------------- 검색 (포스트잇 메모 "설치양식" 검색과 같은 규칙)

// nhSplitQuery: 따옴표는 벗기고 공백으로 나눈 단어(모두 포함) 안에서 | 는 그중 하나. 소문자.
func nhSplitQuery(q string) [][]string {
	q = strings.NewReplacer(`"`, " ", "\u201c", " ", "\u201d", " ").Replace(q)
	var res [][]string
	for _, w := range strings.Fields(q) {
		var alt []string
		for _, a := range strings.Split(strings.ToLower(w), "|") {
			if a != "" {
				alt = append(alt, a)
			}
		}
		if len(alt) > 0 {
			res = append(res, alt)
		}
	}
	return res
}

// nhSearchShared: 검색어에 맞는 공용 템플릿 위치(원래 순서). 인프라 이름만으로 된 단어는 검색에서 빼고 infra 로 돌려준다
// (하나뿐일 때).
func nhSearchShared(list []nhShared, infras []string, query string) (out []int, infra string) {
	var words [][]string
	var picked []string
	for _, alt := range nhSplitQuery(query) {
		var hit []string
		for _, a := range alt {
			for _, in := range infras {
				if strings.EqualFold(a, in) {
					hit = append(hit, in)
				}
			}
		}
		if len(hit) == len(alt) {
			picked = append(picked, hit...)
			continue
		}
		words = append(words, alt)
	}
	if len(picked) == 1 {
		infra = picked[0]
	}
	for i, e := range list {
		t := e.T
		hay := strings.ToLower(strings.Join([]string{e.Name, t.NIC, t.Disk, t.Part, t.Size, t.OS, t.Boot}, " "))
		match := true
		for _, alt := range words {
			any := false
			for _, a := range alt {
				if strings.Contains(hay, a) {
					any = true
					break
				}
			}
			if !any {
				match = false
				break
			}
		}
		if match {
			out = append(out, i)
		}
	}
	return out, infra
}

// ---------------------------------------------------------------- `?` 검색 화면

type nhPickState struct {
	rows  []int // 적용 대상 행
	query []rune
	cur   int  // 검색 결과 안의 커서
	infra bool // 인프라 고르는 중
	sel   int  // 고른 공용 템플릿
	in    []rune
}

// openPick: `[대상 …] ?[검색어]` — 대상이 없으면 전체
func (n *newhostState) openPick(line string) {
	fail := func(m string) {
		n.in = []rune(line)
		n.setErr("[X] " + m)
	}
	if len(n.shared) == 0 {
		fail("공용 템플릿이 없습니다 (" + newhostSharedPath() + ")")
		return
	}
	i := strings.Index(line, "?")
	targets := strings.Fields(line[:i])
	if len(targets) == 0 {
		targets = []string{"*"}
	}
	p := &nhPickState{query: []rune(strings.TrimSpace(line[i+1:]))}
	seen := map[int]bool{}
	for _, t := range targets {
		idx, err := nhTargets(n.rows, t)
		if err != nil {
			fail(err.Error())
			return
		}
		for _, ri := range idx {
			if !seen[ri] {
				seen[ri] = true
				p.rows = append(p.rows, ri)
			}
		}
	}
	n.pick, n.sc = p, flowScroll{}
	n.setMsg("")
}

// nhIsPick: 지정 입력이 검색 명령인지 — ? 로 시작하는 단어가 있고 = 가 없음
func nhIsPick(line string) bool {
	if strings.Contains(line, "=") {
		return false
	}
	for _, f := range strings.Fields(line) {
		if strings.HasPrefix(f, "?") {
			return true
		}
	}
	return false
}

func (n *newhostState) pickKey(ev keyEv) {
	p := n.pick
	if p.infra {
		switch {
		case ev.k == kEsc:
			p.infra, p.in, n.sc = false, nil, flowScroll{}
			n.setMsg("")
		case ev.k == kEnter:
			s := strings.TrimSpace(string(p.in))
			p.in = nil
			if k, err := strconv.Atoi(s); err == nil && k >= 1 && k <= len(n.infras) {
				n.applyPick(n.infras[k-1])
				return
			}
			for _, in := range n.infras {
				if strings.EqualFold(s, in) {
					n.applyPick(in)
					return
				}
			}
			n.setErr(fmt.Sprintf("[X] 1~%d 번호(또는 이름)를 입력하세요", len(n.infras)))
		case ev.k == kRune && ev.r == runeBackspace:
			if len(p.in) > 0 {
				p.in = p.in[:len(p.in)-1]
			}
		case ev.k == kRune && ev.r >= 0x20:
			p.in = append(p.in, ev.r)
		}
		return
	}
	found, infra := nhSearchShared(n.shared, n.infras, string(p.query))
	move := func(d int) { p.cur = rMax(rMin(p.cur+d, len(found)-1), 0) }
	switch {
	case ev.k == kEsc:
		n.pick, n.sc = nil, flowScroll{}
		n.setMsg("")
	case ev.k == kUp:
		move(-1)
	case ev.k == kDown:
		move(1)
	case ev.k == kPgUp:
		move(-10)
	case ev.k == kPgDn:
		move(10)
	case ev.k == kEnter:
		if len(found) == 0 {
			n.setErr("[X] 맞는 템플릿이 없습니다")
			return
		}
		move(0)
		p.sel = found[p.cur]
		if infra != "" {
			n.applyPick(infra)
			return
		}
		p.infra, n.sc = true, flowScroll{}
		n.setMsg("")
	case ev.k == kRune && ev.r == runeBackspace:
		if len(p.query) > 0 {
			p.query, p.cur = p.query[:len(p.query)-1], 0
		}
	case ev.k == kRune && ev.r == '\t':
		p.query, p.cur = append(p.query, ' '), 0
	case ev.k == kRune && ev.r >= 0x20:
		p.query, p.cur = append(p.query, ev.r), 0
		n.setMsg("")
	}
}

// applyPick: 고른 템플릿 + 인프라를 대상 행에 지정
func (n *newhostState) applyPick(infra string) {
	p := n.pick
	v := n.sharedVals(p.sel, infra)
	for _, ri := range p.rows {
		c := v
		n.assign[strings.ToLower(n.rows[ri].Host)] = &c
	}
	n.pick, n.sc = nil, flowScroll{}
	n.recompute()
	n.setMsg(fmt.Sprintf("%d행에 %s 를 지정했습니다", len(p.rows), v.Label))
}

// renderPick: 검색 화면 (커서 줄이 보이도록 스크롤)
func (n *newhostState) renderPick(f *flowFrame, width int, color bool) {
	p := n.pick
	ln := func(st, t string) []string { return wrapSegs(color, width, 1, "   ", seg{" " + t, st}) }
	if p.infra {
		e := n.shared[p.sel]
		f.Head = append(f.Head, ln(stBold, fmt.Sprintf("템플릿 %s — 인프라를 번호로 고르세요 (%d행에 적용)", e.Name, len(p.rows)))...)
		f.Head = append(f.Head, "")
		for i, in := range n.infras {
			f.Body = append(f.Body, ln("", fmt.Sprintf("%3d  %s", i+1, in))...)
		}
		f.Foot = append(f.Foot, inputLines(color, width, "인프라 > "+string(p.in)+"_")...)
		f.Hint = " 번호+Enter 지정  Esc 템플릿 다시 고르기  Ctrl+X 취소"
		return
	}
	found, infra := nhSearchShared(n.shared, n.infras, string(p.query))
	p.cur = rMax(rMin(p.cur, len(found)-1), 0)
	head := fmt.Sprintf("템플릿 검색 — %d / 전체 %d  (%d행에 적용)", len(found), len(n.shared), len(p.rows))
	if infra != "" {
		head += "  인프라: " + infra
	}
	f.Head = append(f.Head, ln(stBold, head)...)
	f.Head = append(f.Head, ln(stGray, "띄어 쓰면 모두 포함(순서 무관), | 는 그중 하나  예) sda 9.6   sda|nvme0n1 eth0   인프라 이름을 쓰면 바로 지정")...)
	at := 0
	for i, si := range found {
		e := n.shared[si]
		mark, st := " ", ""
		if i == p.cur {
			mark, st, at = ">", stBold, len(f.Body)
		}
		f.Body = append(f.Body, wrapSegs(color, width, 1, "       ", seg{fmt.Sprintf(" %s%4d  %s", mark, i+1, e.Name), st},
			seg{fmt.Sprintf("   %s %s %s %s %s %s", e.T.NIC, e.T.Disk, e.T.Part, e.T.Size, e.T.OS, e.T.Boot), stGray})...)
	}
	n.sc.show(at)
	f.Foot = append(f.Foot, inputLines(color, width, "검색 > "+string(p.query)+"_")...)
	f.Hint = " 글자 입력 검색  ↑↓ PgUp/PgDn 고르기  Enter 선택  Esc 닫기  Ctrl+X 취소"
}
