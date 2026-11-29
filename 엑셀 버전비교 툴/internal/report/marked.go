package report

import (
	"fmt"

	"github.com/xuri/excelize/v2"

	"excel-diff/internal/describe"
	"excel-diff/internal/diff"
	"excel-diff/internal/reader"
)

const (
	markSuffix   = "_변경표시"
	markFixed    = 3 // 상태 | 이전 행 | 최신 행
	markMaxWidth = 50.0
	markTab      = "FFC000" // 변경표시 시트 탭 색
	arrow        = " → "
	freezeMax    = 10 // 원본 머리글 행까지 함께 고정하는 최대 행 수(머리 행 제외)
)

// richMax 는 취소선·굵게(서식 있는 글자)로 쓰는 변경 칸의 최대 수이다. 서식 있는 글자는 칸마다
// XML 을 따로 만들어 느리므로(100만 칸에 10초 이상) 넘는 칸은 같은 글자를 서식 없이 쓴다.
var richMax = 100000

// 상태 열의 문자열. 필터로 고르기 쉽게 짧게 둔다.
const (
	stateModified  = "수정"
	stateAdded     = "추가"
	stateDeleted   = "삭제"
	stateMoved     = "이동"
	stateMovedEdit = "이동+수정"
	stateUnknown   = "확인 불가"
)

// runFonts 는 "이전 → 최신" 칸의 글꼴이다. 칸마다 만들지 않고 함께 쓴다. plain 은 nil(칸 서식)이다.
type runFonts struct{ old, plain, new *excelize.Font }

var markFonts = func() (out [2]runFonts) {
	for i, hidden := range []bool{false, true} {
		color := ""
		if hidden {
			color = "6B6B6B"
		}
		// 글꼴 이름·크기는 기본값을 쓴다(칸마다 XML 이 커지고 느려진다). plain 은 칸 서식을 따른다.
		out[i] = runFonts{
			old: &excelize.Font{Strike: true, Color: "808080", Italic: hidden},
			new: &excelize.Font{Bold: true, Color: color, Italic: hidden},
		}
	}
	return out
}()

// state 는 행 첨자 r 의 상태 문자열과 색이다. 추가·삭제 열의 셀만 바뀐 행은 빈칸이다.
func (p *sheetPlan) state(r int) (string, fill) {
	pair := p.sd.Rows[r]
	switch pair.Status {
	case diff.StatusAdded:
		return stateAdded, fillAdded
	case diff.StatusDeleted:
		return stateDeleted, fillDeleted
	case diff.StatusMoved:
		if pair.Changed {
			return stateMovedEdit, fillMoved
		}
		return stateMoved, fillMoved
	case diff.StatusModified:
		for _, ch := range p.sd.Changes[p.changeAt[r]:p.changeAt[r+1]] {
			if c := p.sd.Cols[ch.Col]; c.Old > 0 && c.New > 0 && ch.Kind != diff.CellUnknown {
				return stateModified, fillModified
			}
		}
		return stateUnknown, fillUnknown
	}
	return "", fillNone
}

// markedAt 은 행 첨자 r, 열 첨자 k 의 변경표시 시트 위치이다. r 이 음수면 머리 행, k 가 음수면 상태 열이다.
func (p *sheetPlan) markedAt(r, k int) (sheet string, col, row int) {
	colPart, rowPart := max(k, 0)/p.markPerCols, max(r, 0)/p.markPerRows
	col, row = 1, 1
	if k >= 0 {
		col = markFixed + 1 + k - colPart*p.markPerCols
	}
	if r >= 0 {
		row = 2 + r - rowPart*p.markPerRows
	}
	return p.marked[colPart*p.markRowParts+rowPart], col, row
}

// headerAt 은 원본 머리글 행의 행 첨자이며 없으면 -1 이다.
func (p *sheetPlan) headerAt() int {
	side, s := 1, p.sd.New
	if s == nil {
		side, s = 0, p.sd.Old
	}
	h := describe.HeaderRow(s)
	if h == nil {
		return -1
	}
	if r, ok := p.rows[side][h.Num]; ok {
		return r
	}
	return -1
}

// textWidth 는 열 너비 단위로 어림한 글자 폭이다(한글 등은 2). limit 를 넘으면 세기를 멈춘다.
func textWidth(s string, limit int) int {
	n := 0
	for _, r := range s {
		if r == '\n' {
			break
		}
		if r >= 0x1100 {
			n += 2
		} else {
			n++
		}
		if n > limit {
			break
		}
	}
	return n
}

// markWidths 는 열 첨자별 너비이다. 원본 너비를 쓰고, 값이 바뀐 열은 "이전 → 최신" 이 보이게 넓힌다.
func (p *sheetPlan) markWidths() []float64 {
	sd := p.sd
	out := make([]float64, len(sd.Cols))
	for k, c := range sd.Cols {
		if c.New > 0 {
			out[k] = width(sd.New, c.New)
		} else {
			out[k] = width(sd.Old, c.Old)
		}
	}
	// key 는 실제값을 병기하는지이다(describe.Marked 와 같은 조건을 어림한다).
	cell := func(c *reader.Cell, key bool) int {
		switch {
		case c == nil:
			return 7 // (빈 값)
		case c.Unknown:
			return 12
		case c.Display == "" || key:
			return textWidth(c.Display, int(markMaxWidth)) + 10 + textWidth(c.Key, int(markMaxWidth))
		}
		return textWidth(c.Display, int(markMaxWidth))
	}
	// 원본 머리글 행과 그 위(제목 행 등)의 변경은 옆 빈칸으로 넘쳐 보이므로 너비에 넣지 않는다.
	top := p.headerAt()
	for _, ch := range sd.Changes {
		c, pair := sd.Cols[ch.Col], sd.Rows[ch.Row]
		if c.Old == 0 || c.New == 0 || pair.Old == nil || pair.New == nil || ch.Row <= top || out[ch.Col] >= markMaxWidth {
			continue
		}
		key := ch.Old != nil && ch.New != nil && ch.Old.Display == ch.New.Display
		need := float64(cell(ch.Old, key)+cell(ch.New, key)+3)*1.1 + 2
		out[ch.Col] = max(out[ch.Col], min(need, markMaxWidth))
	}
	return out
}

func (w *writer) writeMarkedSheets(p *sheetPlan) error {
	if !p.changed {
		return nil
	}
	widths := p.markWidths()
	for i, name := range p.marked {
		c0 := i / p.markRowParts * p.markPerCols
		r0 := i % p.markRowParts * p.markPerRows
		if err := w.writeMarked(p, name, widths, c0, min(c0+p.markPerCols, len(p.sd.Cols)), r0, min(r0+p.markPerRows, len(p.sd.Rows)),
			i < p.markRowParts); err != nil { // 진행률은 첫 열 조각만 센다
			return err
		}
	}
	return nil
}

// writeMarked 는 열 첨자 [c0,c1), 행 첨자 [r0,r1) 의 변경표시 시트를 쓴다.
// 열 배치: 상태 | 이전 행 | 최신 행 | 열들(최신 순서, 삭제된 열은 원래 자리)
func (w *writer) writeMarked(p *sheetPlan, name string, colWidths []float64, c0, c1, r0, r1 int, count bool) error {
	sd := p.sd
	n := c1 - c0
	widths := make([]float64, markFixed+n)
	widths[0], widths[1], widths[2] = 10, 8, 8
	for r := r0; r < r1; r++ {
		if pair := sd.Rows[r]; pair.Old != nil && pair.Old.Hidden || pair.New != nil && pair.New.Hidden {
			widths[1], widths[2] = rowNumWidth, rowNumWidth
			break
		}
	}
	copy(widths[markFixed:], colWidths[c0:c1])

	// 맨 위 머리 행과, 원본 머리글 행이 위쪽에 있으면 그 행까지 고정한다. 필터도 그 행부터 건다.
	freeze := 1
	if r0 == 0 {
		if h := p.headerAt(); h >= 0 && h < min(freezeMax, r1) {
			freeze = h + 2
		}
	}
	tab := markTab
	if err := w.f.SetSheetProps(name, &excelize.SheetPropsOptions{TabColorRGB: &tab}); err != nil {
		return err
	}
	sw, err := w.stream(name, freeze, markFixed, widths)
	if err != nil {
		return err
	}

	values := make([]any, len(widths))
	header := styleKey{fill: fillHeader, bold: true}
	for i, s := range []string{"상태", "이전 행", "최신 행"} {
		values[i] = w.text(name, i+1, 1, s, header)
	}
	for i, c := range sd.Cols[c0:c1] {
		col, hidden := c.New, c.NewHidden
		if col == 0 {
			col, hidden = c.Old, c.OldHidden
		}
		label, err := excelize.ColumnNumberToName(col)
		if err != nil {
			return err
		}
		k := header
		var marks []string
		switch c.Status {
		case diff.StatusAdded:
			marks, k.fill = append(marks, "추가"), fillAdded
		case diff.StatusDeleted:
			marks, k.fill = append(marks, "삭제"), fillDeleted
		case diff.StatusMoved:
			marks, k.fill = append(marks, "이동"), fillMoved
		}
		if hidden {
			marks, k.hidden = append(marks, "숨김"), true
		}
		for j, m := range marks {
			sep := "·"
			if j == 0 {
				sep = " ("
			}
			label += sep + m
		}
		if len(marks) > 0 {
			label += ")"
		}
		values[markFixed+i] = w.text(name, markFixed+1+i, 1, label, k)
	}
	if err := setRow(sw, 1, values); err != nil {
		return err
	}

	data := p.newRowData()
	links, unlinked := 0, 0
	for r := r0; r < r1; r++ {
		pair := sd.Rows[r]
		data.load(p, r)
		clear(values)
		w.runs = w.runs[:0]
		num := r - r0 + 2
		state, sf := p.state(r)
		rowHidden := pair.Old != nil && pair.Old.Hidden || pair.New != nil && pair.New.Hidden
		k := styleKey{fill: sf}
		if it := p.rowItem[r]; state != "" && it > 0 {
			if links < maxLinks {
				links++
				log, row := w.logAt(int(it) - 1)
				if err := w.link(name, 1, num, log, 1, row); err != nil {
					return err
				}
				k.link = true
			} else {
				unlinked++
			}
		}
		values[0] = w.text(name, 1, num, state, k)
		for s, row := range []*reader.Row{pair.Old, pair.New} {
			if row == nil {
				values[1+s] = w.text(name, 2+s, num, "", styleKey{fill: sf})
				continue
			}
			k := styleKey{fill: sf, hidden: row.Hidden}
			if row.Hidden {
				values[1+s] = w.text(name, 2+s, num, fmt.Sprintf("%d (숨김)", row.Num), k)
			} else {
				values[1+s] = excelize.Cell{StyleID: w.style(k), Value: row.Num}
			}
		}
		for i, c := range sd.Cols[c0:c1] {
			at := markFixed + 1 + i
			values[at-1] = w.markCell(p, name, at, num, r, c0+i, c, data, widths[at-1], rowHidden)
		}
		if err := setRow(sw, num, values); err != nil {
			return err
		}
		if count {
			w.step()
		}
	}
	if unlinked > 0 {
		w.notes = append(w.notes, fmt.Sprintf("'%s': 시트당 하이퍼링크 한도(%d개)를 넘은 %d행의 상태 칸에는 바로가기를 달지 않았습니다", name, maxLinks, unlinked))
	}
	first, err := excelize.CoordinatesToCellName(1, freeze)
	if err != nil {
		return err
	}
	last, err := excelize.CoordinatesToCellName(len(widths), max(r1-r0+1, freeze))
	if err != nil {
		return err
	}
	if err := w.f.AutoFilter(name, first+":"+last, nil); err != nil {
		return err
	}
	return sw.Flush()
}

// markCell 은 행 첨자 r, 열 첨자 k 의 칸이다.
func (w *writer) markCell(p *sheetPlan, sheet string, col, row, r, k int, c diff.ColPair, d *rowData, width float64, rowHidden bool) any {
	pair := p.sd.Rows[r]
	hidden := rowHidden || c.New > 0 && c.NewHidden || c.New == 0 && c.OldHidden
	ch := d.changes[k]
	whole := func(cell *reader.Cell, f fill, strike bool) any {
		if ch != nil && ch.Kind == diff.CellUnknown {
			f = fillUnknown
		}
		return w.value(sheet, col, row, cell, ch, width, styleKey{fill: f, hidden: hidden, strike: strike})
	}
	switch {
	case pair.Old == nil:
		return whole(d.cells[1][k], fillAdded, false)
	case pair.New == nil:
		return whole(d.cells[0][k], fillDeleted, true)
	case c.Old == 0:
		return whole(d.cells[1][k], fillAdded, false)
	case c.New == 0:
		return whole(d.cells[0][k], fillDeleted, true)
	case ch != nil:
		return w.changeCell(p, sheet, col, row, r, *ch, hidden)
	}
	f := fillNone
	if pair.Status == diff.StatusMoved {
		f = fillMoved
	}
	return w.value(sheet, col, row, d.cells[1][k], nil, width, styleKey{fill: f, hidden: hidden})
}

// changeCell 은 값이 바뀐 칸 "이전 → 최신" 이다. 이전은 회색 취소선, 최신은 굵게 쓴다.
// 셀 글자 수 한도를 넘으면 양쪽을 줄이고 변경내역 번호를 적는다.
func (w *writer) changeCell(p *sheetPlan, sheet string, col, row, r int, ch diff.CellChange, hidden bool) any {
	before, after := describe.Marked(ch)
	before, after = xmlSafe(before), xmlSafe(after)
	f := fillModified
	if ch.Kind == diff.CellUnknown {
		f = fillUnknown
	}
	fonts := markFonts[0]
	if hidden {
		fonts = markFonts[1]
	}
	note := ""
	if lb, la := length(before), length(after); lb+la+length(arrow) > describe.Limit {
		no := 0
		for i := p.changeAt[r]; i < p.changeAt[r+1]; i++ {
			if p.sd.Changes[i].Col == ch.Col && p.changeItem[i] > 0 {
				no = w.src.Items[p.changeItem[i]-1].No
			}
		}
		note = fmt.Sprintf(" %s 전체 값은 변경내역 %d번", cutMark, no)
		budget := describe.Limit - length(arrow) - length(note)
		keep := min(lb, max(budget/2, budget-la))
		before, after = before[:head(before, keep)], after[:head(after, budget-keep)]
		if w.cut++; w.cut <= cutListMax {
			name, _ := excelize.CoordinatesToCellName(col, row)
			w.cutAt = append(w.cutAt, sheet+" "+name)
		}
	}
	k := styleKey{fill: f, hidden: hidden}
	if w.rich >= richMax {
		w.plain++
		return excelize.Cell{StyleID: w.style(k), Value: before + arrow + after + note}
	}
	w.rich++
	start := len(w.runs)
	w.runs = append(w.runs,
		excelize.RichTextRun{Text: before, Font: fonts.old},
		excelize.RichTextRun{Text: arrow, Font: fonts.plain},
		excelize.RichTextRun{Text: after, Font: fonts.new})
	if note != "" {
		w.runs = append(w.runs, excelize.RichTextRun{Text: note, Font: fonts.plain})
	}
	return excelize.Cell{StyleID: w.style(k), Value: w.runs[start:len(w.runs):len(w.runs)]}
}
