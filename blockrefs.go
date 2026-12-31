package main

// 블록 모양 기준표를 읽는다. "구분", "세부내용", "작업내용" 만 적힌 줄이 차례로 있는 시트다. 그 칸은 어느 열이어도 된다.
//
//	구분        아래로 구분 이름
//	세부내용    다음 줄에 구분 이름이 옆으로, 그 아래 열마다 그 구분의 세부내용
//	작업내용    다음 줄에 세부내용 이름이 옆으로, 그 아래 열마다 그 세부내용의 작업내용 선택지
//
// 작업내용 아래의 모든 줄(빈 줄 뒤 포함)이 선택지다.

import (
	"fmt"
	"slices"
	"strings"
)

const (
	maxBlockRows = 5000
	maxBlockCols = 500
)

// blockMarker 는 줄에 찬 칸이 하나뿐이고 그 글이 name 인지 본다.
func blockMarker(line []string, name string) bool {
	return normHeader(strings.Join(line, "")) == name
}

// findBlocks 는 세 제목 줄의 자리다. 블록 모양이 아니면 ok 가 거짓이다.
func findBlocks(grid [][]string) (sub, work int, ok bool) {
	at := 0
	found := [3]int{}
	for i, line := range grid {
		if at < 3 && blockMarker(line, []string{colGubun, colDetail, colWork}[at]) {
			found[at] = i
			at++
		}
	}
	return found[1], found[2], at == 3
}

// blockRefs 는 블록 모양의 기준표를 행으로 바꾼다. 블록 모양이 아니면 ok 가 거짓이다.
func blockRefs(grid [][]string) (out []RefRow, ok bool, err error) {
	subAt, workAt, ok := findBlocks(grid)
	if !ok {
		// 제목 줄이 둘 이상 있는데 블록이 다 갖춰지지 않았으면, 다른 모양으로 잘못 읽지 말고 알려 준다
		var has, missing []string
		for _, name := range []string{colGubun, colDetail, colWork} {
			if slices.ContainsFunc(grid, func(line []string) bool { return blockMarker(line, name) }) {
				has = append(has, name)
			} else {
				missing = append(missing, name)
			}
		}
		if len(has) < 2 {
			return nil, false, nil
		}
		if len(missing) > 0 {
			return nil, true, fmt.Errorf("'%s' 만 적힌 줄이 없습니다. 그 줄의 다른 칸은 비워 두세요", strings.Join(missing, "', '"))
		}
		return nil, true, fmt.Errorf("제목 줄이 구분, 세부내용, 작업내용 차례가 아닙니다")
	}
	cell := func(r, c int) string { return strings.TrimSpace(cellAt(grid[r], c)) }
	blank := func(r int) bool { return strings.TrimSpace(strings.Join(grid[r], "")) == "" }

	head := subAt + 1
	for head < workAt && blank(head) {
		head++
	}
	if head == workAt {
		return nil, true, fmt.Errorf("'세부내용' 아래에 구분 이름 줄이 없습니다")
	}
	type pair struct{ gubun, detail string }
	var subs []pair
	byName := map[string][]int{}
	for c := range grid[head] {
		gubun := cell(head, c)
		if gubun == "" {
			continue
		}
		for r := head + 1; r < workAt; r++ {
			if d := cell(r, c); d != "" {
				byName[squash(d)] = append(byName[squash(d)], len(subs))
				subs = append(subs, pair{gubun, d})
			}
		}
	}
	if len(subs) == 0 {
		return nil, true, fmt.Errorf("'세부내용' 아래에 세부내용이 없습니다")
	}

	names := workAt + 1
	for names < len(grid) && blank(names) {
		names++
	}
	if names == len(grid) {
		return nil, true, fmt.Errorf("'작업내용' 아래에 세부내용 이름 줄이 없습니다")
	}
	// 열마다 어느 세부내용인지 정한다. 이름이 같은 열이 여럿이면 구분 차례로, 하나면 그 이름 모두에 준다
	column := map[int][]int{}
	count, used := map[string]int{}, map[string]int{}
	for c := range grid[names] {
		if name := squash(cell(names, c)); name != "" {
			count[name]++
		}
	}
	for c := range grid[names] {
		name := squash(cell(names, c))
		if name == "" {
			continue
		}
		list := byName[name]
		if len(list) == 0 {
			return nil, true, fmt.Errorf("작업내용의 %s%d 칸 '%s' 는 세부내용에 없는 이름입니다. '작업내용' 바로 아래 줄에는 세부내용 이름을 적습니다", colName(c+1), names+1, cell(names, c))
		}
		switch i := used[name]; {
		case count[name] == 1:
			column[c] = list
		case i < len(list):
			column[c] = list[i : i+1]
		default:
			return nil, true, fmt.Errorf("작업내용의 %s%d 칸 '%s' 열이 그 이름의 세부내용보다 많습니다", colName(c+1), names+1, cell(names, c))
		}
		used[name]++
	}

	works := make([][]string, len(subs))
	for r := names + 1; r < len(grid); r++ {
		for c := range grid[r] {
			v := cell(r, c)
			if v == "" {
				continue
			}
			list, has := column[c]
			if !has {
				return nil, true, fmt.Errorf("작업내용의 %s%d 칸 위에 세부내용 이름이 없습니다", colName(c+1), r+1)
			}
			for _, i := range list {
				works[i] = append(works[i], v)
			}
		}
	}
	seen := map[refKey]bool{}
	for i, s := range subs {
		if len(works[i]) == 0 {
			works[i] = []string{""} // 작업내용이 없어도 고를 수 있게 둔다
		}
		for _, w := range works[i] {
			row := RefRow{Gubun: s.gubun, Detail: s.detail, Template: w}
			if !seen[row.Key()] {
				seen[row.Key()] = true
				out = append(out, row)
			}
		}
	}
	return out, true, nil
}
