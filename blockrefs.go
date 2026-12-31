package main

// 블록 모양 기준표를 읽는다. A열에 "구분", "세부내용", "작업내용" 만 적힌 줄이 차례로 있는 시트다.
//
//	구분        아래로 구분 이름
//	세부내용    다음 줄에 구분 이름이 옆으로, 그 아래 열마다 그 구분의 세부내용
//	작업내용    열마다 세부내용 하나의 작업내용. 아래 모든 줄(빈 줄 뒤 포함)이 작업내용이다
//
// 작업내용의 첫 줄이 모두 세부내용 이름이면 그 줄을 열 제목으로 쓰고, 아니면 왼쪽 열부터
// 세부내용 차례(첫 구분의 세부내용 위에서 아래로, 다음 구분)와 짝짓는다.

import (
	"fmt"
	"slices"
	"strings"
)

const (
	maxBlockRows = 5000
	maxBlockCols = 500
)

// blockMarker 는 A열만 차 있고 그 글이 name 인 줄인지 본다.
func blockMarker(line []string, name string) bool {
	if normHeader(cellAt(line, 0)) != name {
		return false
	}
	return strings.TrimSpace(strings.Join(line[min(1, len(line)):], "")) == ""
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
			return nil, true, fmt.Errorf("A열에 '%s' 만 적힌 줄이 없습니다. 그 줄의 다른 칸은 비워 두세요", strings.Join(missing, "', '"))
		}
		return nil, true, fmt.Errorf("A열의 제목 줄이 구분, 세부내용, 작업내용 차례가 아닙니다")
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
	for c := range grid[head] {
		gubun := cell(head, c)
		if gubun == "" {
			continue
		}
		for r := head + 1; r < workAt; r++ {
			if d := cell(r, c); d != "" {
				subs = append(subs, pair{gubun, d})
			}
		}
	}
	if len(subs) == 0 {
		return nil, true, fmt.Errorf("'세부내용' 아래에 세부내용이 없습니다")
	}

	start := workAt + 1
	for start < len(grid) && blank(start) {
		start++
	}
	// 열마다 어느 세부내용인지 정한다
	byName := map[string][]int{}
	for i, s := range subs {
		byName[squash(s.detail)] = append(byName[squash(s.detail)], i)
	}
	column := map[int]int{}
	titled := start < len(grid)
	used := map[string]int{}
	if titled {
		for c := range grid[start] {
			name := squash(cell(start, c))
			if name == "" {
				continue
			}
			list := byName[name]
			if used[name] >= len(list) {
				titled = false
				break
			}
			column[c] = list[used[name]]
			used[name]++
		}
	}
	if titled {
		start++
	} else {
		column = map[int]int{}
		for i := range subs {
			column[i] = i
		}
	}

	works := make([][]string, len(subs))
	for r := start; r < len(grid); r++ {
		for c := range grid[r] {
			v := cell(r, c)
			if v == "" {
				continue
			}
			i, has := column[c]
			if !has {
				return nil, true, fmt.Errorf("작업내용 %s열(%d행)에 맞는 세부내용이 없습니다. 작업내용의 열 수를 세부내용 수(%d개)에 맞추세요", colName(c+1), r+1, len(subs))
			}
			works[i] = append(works[i], v)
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
