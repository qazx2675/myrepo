package report

import (
	"fmt"
	"strings"

	"github.com/xuri/excelize/v2"

	"excel-diff/internal/describe"
	"excel-diff/internal/diff"
	"excel-diff/internal/reader"
)

// scope 는 비교 범위와 비교하지 않는 항목이다(계획서 3장).
var scope = []string{
	"비교 대상은 셀에 보이는 계산된 값입니다. 숫자 1000과 텍스트 \"1000\"은 같고, 유효숫자 15자리 밖의 오차는 무시합니다.",
	"날짜는 내부 값으로 비교합니다(날짜 표시형식만 바뀌면 동일).",
	"앞뒤 공백, 대소문자, 줄바꿈 차이는 변경입니다.",
	"병합 셀은 값이 있는 첫 셀만 비교합니다.",
	"숨김 행·열·시트(필터로 가려진 행 포함)도 비교합니다.",
	"저장된 계산값이 없고 계산할 수 없는 수식은 \"값 확인 불가\"로 표시합니다.",
	"비교하지 않음: 수식 내용, 색·글꼴·테두리·병합 모양, 메모, 그림·차트",
	"결과에는 값과 열 너비만 옮기며 원본 서식은 복제하지 않습니다.",
}

var legend = []struct {
	k    styleKey
	name string
	text string
}{
	{styleKey{fill: fillModified}, "노랑", "수정. 변경표시 시트의 칸에는 '이전 → 최신' (이전은 회색 취소선, 최신은 굵게)"},
	{styleKey{fill: fillAdded}, "초록", "추가된 행·열"},
	{styleKey{fill: fillDeleted, strike: true}, "빨강", "삭제된 행·열 (변경표시 시트에서는 원래 자리에 취소선으로 표시)"},
	{styleKey{fill: fillMoved}, "파랑", "이동한 행 (그 행에서 값이 바뀐 칸은 노랑)"},
	{styleKey{fill: fillUnknown}, "주황", "값 확인 불가"},
	{styleKey{hidden: true}, "회색 기울임", "원본에서 숨김인 행·열 (결과에서는 숨기지 않음)"},
}

// sheetLabel 은 요약에 적는 시트 이름이다.
func sheetLabel(s *reader.Sheet) string {
	switch {
	case s == nil:
		return "(없음)"
	case s.Hidden:
		return s.Name + " (숨김)"
	}
	return s.Name
}

// sentence 는 시트 하나의 변화를 한 문장으로 적는다.
func sentence(p *sheetPlan) string {
	sd := p.sd
	s := sd.Summary
	var parts []string
	add := func(n int, format string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf(format, n))
		}
	}
	switch {
	case sd.Old == nil:
		parts = append(parts, fmt.Sprintf("시트 추가 (%d행)", len(sd.Rows)))
	case sd.New == nil:
		parts = append(parts, fmt.Sprintf("시트 삭제 (%d행)", len(sd.Rows)))
	default:
		if sd.Renamed() {
			parts = append(parts, fmt.Sprintf("시트 이름 변경 '%s' → '%s'", sd.Old.Name, sd.New.Name))
		}
		unknown := 0 // 확인 불가 셀만 있는 행은 변경표시 시트의 상태처럼 따로 센다
		for r, pair := range sd.Rows {
			if pair.Status == diff.StatusModified {
				if state, _ := p.state(r); state == stateUnknown {
					unknown++
				}
			}
		}
		add(s.RowsModified-unknown, "수정 %d행")
		add(unknown, stateUnknown+" %d행")
		add(s.RowsAdded, "추가 %d행")
		add(s.RowsDeleted, "삭제 %d행")
		if s.RowsMoved > 0 {
			moved := fmt.Sprintf("이동 %d행", s.RowsMoved)
			if s.RowsMovedModified > 0 {
				moved += fmt.Sprintf("(그중 값 변경 %d행)", s.RowsMovedModified)
			}
			parts = append(parts, moved)
		}
		add(s.ColsAdded, "열 추가 %d")
		add(s.ColsDeleted, "열 삭제 %d")
		add(s.ColsMoved, "열 이동 %d")
	}
	add(s.UnknownCells, "값 확인 불가 셀 %d")
	switch {
	case len(parts) == 0:
		return "변경 없음"
	case !p.changed && sd.Old != nil && sd.New != nil:
		parts = append(parts, "내용 변경 없음")
	}
	return strings.Join(parts, " · ")
}

// writeSummary 는 요약 시트를 쓴다. 행 한도를 넘으면 "요약2" 시트를 뒤에 더 만든다.
func (w *writer) writeSummary(names namer) error {
	res := w.src.Result
	var rows [][]any
	type link struct {
		row, col int
		sheet    string
	}
	var links []link
	name, part := summaryName, 1
	widths := []float64{24, 40, 16, 12, 12, 12, 12, 14, 12, 12, 12, 12, 12, 12, 14, 40}
	bold, header := styleKey{bold: true}, styleKey{fill: fillHeader, bold: true}

	// add 는 한 행을 붙인다. 값은 문자열 또는 int 이다.
	add := func(k styleKey, values ...any) {
		num := len(rows) + 1
		for i, v := range values {
			if s, ok := v.(string); ok {
				values[i] = w.text(name, i+1, num, s, k)
			}
		}
		rows = append(rows, values)
	}
	// addLink 는 마지막 행의 col 열에 sheet 로 가는 바로가기를 단다.
	addLink := func(col int, text, sheet string) {
		row := &rows[len(rows)-1]
		for len(*row) < col {
			*row = append(*row, nil)
		}
		(*row)[col-1] = w.text(name, col, len(rows), text, styleKey{link: true})
		links = append(links, link{len(rows), col, sheet})
	}
	section := func(title string) {
		add(styleKey{})
		add(bold, title)
	}

	add(bold, "엑셀 버전비교 결과")
	add(styleKey{}, "이전 파일", w.src.OldName)
	add(styleKey{}, "최신 파일", w.src.NewName)
	add(styleKey{}, "생성 시각", w.src.Created.Format("2006-01-02 15:04:05"))
	add(styleKey{}, "변경내역 항목 수", fmt.Sprintf("%d건", len(w.src.Items)))
	if len(w.src.Items) == 0 {
		add(bold, "변경 사항이 없습니다.")
	}

	section("여기부터 보세요")
	add(styleKey{}, "바뀐 시트마다 '시트명_변경표시' 시트가 있습니다. 원본 모양 그대로 바뀐 칸에 색과 '이전 → 최신'을 표시합니다.")
	add(styleKey{}, "변경표시 시트의 '상태' 열 필터로 수정·추가·삭제·이동 행만 골라 볼 수 있고, 상태 칸을 누르면 변경내역의 해당 줄로 갑니다.")
	add(header, "시트", "바뀐 내용", "바로가기")
	for _, p := range w.sheets {
		sd := p.sd
		label := sheetLabel(sd.New)
		if sd.New == nil {
			label = sheetLabel(sd.Old)
		}
		text := sentence(p)
		widths[1] = max(widths[1], min(float64(textWidth(text, 120))*1.05+2, 120))
		add(styleKey{}, label, text)
		if len(p.marked) > 0 {
			addLink(3, "변경표시 보기", p.marked[0])
		}
	}
	for _, side := range []struct {
		label string
		names []string
	}{{"이전", res.ExcludedOld}, {"최신", res.ExcludedNew}} {
		for _, n := range side.names {
			add(styleKey{}, n, side.label+" 파일의 시트: 비교에서 제외(내용 비교 안 함)")
		}
	}
	add(bold, "전체 변경내역", fmt.Sprintf("%d건 (번호·위치·이전값·최신값·한글 설명)", len(w.src.Items)))
	addLink(3, "변경내역 보기", w.logs[0])

	section("색 범례")
	for _, l := range legend {
		num := len(rows) + 1
		rows = append(rows, []any{w.text(name, 1, num, l.name, l.k), w.text(name, 2, num, l.text, styleKey{})})
	}

	section("시트별 건수")
	add(header, "이전 시트", "최신 시트", "상태", "추가 행", "삭제 행", "수정 행", "이동 행", "이동 중 값 변경",
		"추가 열", "삭제 열", "이동 열", "수정 셀", "추가 셀", "삭제 셀", "확인 불가 셀", "결과 시트")
	counts := func(s diff.Summary) []any {
		return []any{s.RowsAdded, s.RowsDeleted, s.RowsModified, s.RowsMoved, s.RowsMovedModified,
			s.ColsAdded, s.ColsDeleted, s.ColsMoved, s.ModifiedCells, s.AddedCells, s.DeletedCells, s.UnknownCells}
	}
	for _, p := range w.sheets {
		sd := p.sd
		state := "비교"
		switch {
		case sd.Old == nil:
			state = "시트 추가"
		case sd.New == nil:
			state = "시트 삭제"
		case sd.Renamed():
			state = "시트 이름 변경"
		case !p.changed:
			state = "변경 없음"
		}
		sheets := strings.Join(append(append([]string(nil), p.marked...), p.names()...), ", ")
		if sheets == "" {
			sheets = "(내용 변경이 없어 만들지 않음)"
			if sd.Old == nil || sd.New == nil {
				sheets = "(빈 시트라 만들지 않음)"
			}
		}
		values := append([]any{sheetLabel(sd.Old), sheetLabel(sd.New), state}, counts(sd.Summary)...)
		add(styleKey{}, append(values, sheets)...)
	}
	s := res.Summary
	add(bold, append([]any{"합계", "",
		fmt.Sprintf("추가 %d · 삭제 %d · 이름 변경 %d", s.SheetsAdded, s.SheetsDeleted, s.SheetsRenamed)}, counts(s)...)...)

	section("시트·열 변화")
	none := true
	// 추가·삭제 시트는 행이 있으면 시트 항목이 없으므로 시트 목록에서 직접 적는다.
	whole := func(sd *diff.SheetDiff) bool { return sd.Old == nil || sd.New == nil }
	for _, p := range w.sheets {
		sd := p.sd
		if !whole(sd) {
			continue
		}
		sh, verb := sd.New, "추가"
		if sh == nil {
			sh, verb = sd.Old, "삭제"
		}
		text := fmt.Sprintf("시트 '%s' %s (%d개 행)", sh.Name, verb, len(sd.Rows))
		if sh.Hidden {
			text += " [시트(숨김)]"
		}
		add(styleKey{}, sh.Name, text)
		none = false
	}
	for _, it := range w.src.Items {
		if it.Kind == describe.KindStructure && it.SheetIndex >= 0 && !whole(w.sheets[it.SheetIndex].sd) {
			add(styleKey{}, it.Sheet, it.Text)
			none = false
		}
	}
	if none {
		add(styleKey{}, "없음")
	}

	section("비교에서 제외한 시트")
	for _, n := range res.ExcludedOld {
		add(styleKey{}, "이전 파일", n)
	}
	for _, n := range res.ExcludedNew {
		add(styleKey{}, "최신 파일", n)
	}
	if len(res.ExcludedOld)+len(res.ExcludedNew) == 0 {
		add(styleKey{}, "없음")
	}

	section(fmt.Sprintf("경고 (%d건)", len(res.Warnings)))
	if len(res.Warnings) == 0 {
		add(styleKey{}, "없음")
	} else {
		add(header, "시트", "셀", "내용")
		for _, warn := range res.Warnings {
			add(styleKey{}, warn.Sheet, warn.Cell, warn.Message)
		}
	}

	section("비교 범위")
	for _, line := range scope {
		add(styleKey{}, line)
	}

	section("Excel 한계로 분할·축약한 내용")
	notes := w.notes
	if w.plain > 0 {
		notes = append(notes, fmt.Sprintf("변경 칸이 많아(%d개 초과) 변경표시 시트의 나머지 %d칸은 취소선·굵게 없이 '이전 → 최신' 글자만 적었습니다", richMax, w.plain))
	}
	if len(rows)+len(notes)+2 > maxRows {
		notes = append(notes, "요약이 행 한도를 넘어 '요약2' 이후 시트에 이어집니다")
	}
	if w.cut > 0 {
		notes = append(notes, fmt.Sprintf("셀 글자 수 한도(%d자)를 넘어 끝에 '%s'을 붙이고 줄인 셀 %d개(처음 %d개 위치: %s)",
			describe.Limit, cutMark, w.cut, len(w.cutAt), strings.Join(w.cutAt, ", ")))
	}
	if len(notes) == 0 {
		notes = []string{"없음"}
	}
	for _, n := range notes {
		add(styleKey{}, n)
	}

	for start := 0; start < len(rows); start += maxRows {
		if start > 0 {
			part++
			name = names.name(summaryName, fmt.Sprint(part))
			if _, err := w.f.NewSheet(name); err != nil {
				return err
			}
		}
		sw, err := w.stream(name, 0, 0, widths)
		if err != nil {
			return err
		}
		for i, values := range rows[start:min(start+maxRows, len(rows))] {
			for j, v := range values {
				if n, ok := v.(int); ok {
					values[j] = excelize.Cell{Value: n}
				}
			}
			if err := setRow(sw, i+1, values); err != nil {
				return err
			}
		}
		for _, l := range links {
			if l.row > start && l.row <= start+maxRows {
				if err := w.link(name, l.col, l.row-start, l.sheet, 1, 1); err != nil {
					return err
				}
			}
		}
		if err := sw.Flush(); err != nil {
			return err
		}
	}
	return nil
}
