package main

// 블록 모양 기준표를 읽는다. A열에 "구분", "세부내용", "작업내용" 만 적힌 줄이 차례로 있는 시트다.
//
//	구분        아래로 구분 이름
//	세부내용    다음 줄에 구분 이름이 옆으로, 그 아래 열마다 그 구분의 세부내용
//	작업내용    세부내용과 같은 배치. 같은 열, 같은 순번의 칸이 그 세부내용의 작업내용이다
//
// 작업내용은 빈 줄로 덩어리를 나눈다. 덩어리마다 첫 줄이 첫 번째 세부내용이라 한 세부내용에 작업내용이 여럿 생긴다.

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
	first := head + 1
	for first < workAt && blank(first) {
		first++
	}
	type pair struct{ gubun, detail string }
	var subs []pair
	at := map[[2]int]int{} // [열, 세부내용 줄의 순번] → subs 의 자리
	for c := range grid[head] {
		gubun := cell(head, c)
		if gubun == "" {
			continue
		}
		for r := first; r < workAt; r++ {
			if d := cell(r, c); d != "" {
				at[[2]int{c, r - first}] = len(subs)
				subs = append(subs, pair{gubun, d})
			}
		}
	}
	if len(subs) == 0 {
		return nil, true, fmt.Errorf("'세부내용' 아래에 세부내용이 없습니다")
	}

	works := make([][]string, len(subs))
	n := 0 // 덩어리 안에서의 줄 순번. 빈 줄이 덩어리를 나눈다
	for r := workAt + 1; r < len(grid); r++ {
		if blank(r) {
			n = 0
			continue
		}
		for c := range grid[r] {
			v := cell(r, c)
			if v == "" {
				continue
			}
			i, has := at[[2]int{c, n}]
			if !has {
				return nil, true, fmt.Errorf("작업내용 %s%d 칸에 맞는 세부내용이 없습니다. 세부내용과 같은 열, 같은 순번(덩어리의 %d번째 줄)에 세부내용이 있어야 합니다", colName(c+1), r+1, n+1)
			}
			works[i] = append(works[i], v)
		}
		n++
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
