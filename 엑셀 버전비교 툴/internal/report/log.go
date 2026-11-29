package report

import (
	"fmt"

	"github.com/xuri/excelize/v2"

	"excel-diff/internal/describe"
)

var (
	logHeader = []string{"번호", "시트", "구분", "위치(이전)", "위치(최신)", "이전값", "최신값", "한글 설명", "바로가기"}
	logWidths = []float64{8, 20, 10, 15, 15, 35, 35, 80, 12}
)

// logRow 는 변경내역의 행 하나이다.
type logRow struct {
	item              *describe.Item
	old, new, explain string
}

// logRows 는 항목을 행으로 바꾼다. XML 표기 때문에 셀 한도를 넘게 된 값은 잘라내지 않고 여러 행으로 나눈다.
func (w *writer) logRows() []logRow {
	rows := make([]logRow, 0, len(w.src.Items))
	w.itemRow = make([]int, len(w.src.Items))
	split := 0
	for i := range w.src.Items {
		it := &w.src.Items[i]
		w.itemRow[i] = len(rows)
		old, new, explain := chunks(xmlSafe(it.OldValue)), chunks(xmlSafe(it.NewValue)), chunks(xmlSafe(it.Text))
		n := max(len(old), len(new), len(explain))
		if n > 1 {
			split++
		}
		at := func(s []string, i int) string {
			if i < len(s) {
				return s[i]
			}
			return ""
		}
		for k := range n {
			rows = append(rows, logRow{it, at(old, k), at(new, k), at(explain, k)})
		}
	}
	if split > 0 {
		w.notes = append(w.notes, fmt.Sprintf("셀 글자 수 한도를 넘는 변경내역 %d건은 같은 번호의 여러 행으로 나눴습니다", split))
	}
	return rows
}

func kindFill(k describe.Kind) fill {
	switch k {
	case describe.KindModified:
		return fillModified
	case describe.KindAdded:
		return fillAdded
	case describe.KindDeleted:
		return fillDeleted
	case describe.KindMoved:
		return fillMoved
	case describe.KindUnknown:
		return fillUnknown
	}
	return fillHeader
}

// target 은 항목의 바로가기 위치(변경표시 시트의 칸)이다. 결과 시트가 없는 시트면 "" 이다.
// 최신 쪽 행이 있으면 최신 쪽, 없으면 이전 쪽 행을 가리키고, 열이 없으면 상태 칸, 행이 없는 열 항목은 열 머리를 가리킨다.
func (w *writer) target(it *describe.Item) (sheet, cell string, err error) {
	if it.SheetIndex < 0 {
		return "", "", nil
	}
	p := w.sheets[it.SheetIndex]
	if len(p.marked) == 0 {
		return "", "", nil
	}
	side, ref := 1, it.New
	if it.New.Row == 0 && (it.Old.Row > 0 || it.New.Col == 0) {
		side, ref = 0, it.Old
	}
	if ref == (describe.Ref{}) { // 시트 항목
		return p.marked[0], "A1", nil
	}
	r, k := -1, -1
	if i, ok := p.rows[side][ref.Row]; ok {
		r = i
	}
	if i, ok := p.cols[side][ref.Col]; ok {
		k = i
	}
	sheet, col, row := p.markedAt(r, k)
	cell, err = excelize.CoordinatesToCellName(col, row)
	return sheet, cell, err
}

// 변경내역 행 높이. 긴 값 때문에 행이 화면보다 커지지 않게 이 줄 수까지만 보인다(값은 그대로).
const (
	logMaxLines  = 6
	logLineHight = 16.5
)

// lines 는 너비 width 인 칸에서 s 가 줄바꿈되어 차지하는 줄 수의 어림값이며 limit 를 넘으면 멈춘다.
func lines(s string, width float64, limit int) int {
	per := max(1, int(width)-1)
	n, w := 1, 0
	for _, r := range s {
		if r == '\n' {
			n, w = n+1, 0
		} else {
			if r >= 0x1100 {
				w += 2
			} else {
				w++
			}
			if w > per {
				n, w = n+1, w-per
			}
		}
		if n > limit {
			break
		}
	}
	return n
}

func (w *writer) writeLog(rows []logRow) error {
	per := maxRows - 1
	unlinked := 0
	for part, name := range w.logs {
		chunk := rows[min(part*per, len(rows)):min((part+1)*per, len(rows))]
		sw, err := w.stream(name, 1, 0, logWidths)
		if err != nil {
			return err
		}
		values := make([]any, len(logHeader))
		for i, h := range logHeader {
			values[i] = w.text(name, i+1, 1, h, styleKey{fill: fillHeader, bold: true})
		}
		if err := setRow(sw, 1, values); err != nil {
			return err
		}
		links := 0
		for i, row := range chunk {
			it, num := row.item, i+2
			plain := styleKey{wrap: true}
			text := func(col int, s string, k styleKey) { values[col-1] = w.text(name, col, num, s, k) }
			clear(values)
			values[0] = excelize.Cell{StyleID: w.style(plain), Value: it.No}
			text(2, it.Sheet, plain)
			text(3, it.Kind.String(), styleKey{fill: kindFill(it.Kind), wrap: true})
			text(4, it.OldPos, plain)
			text(5, it.NewPos, plain)
			text(6, row.old, plain)
			text(7, row.new, plain)
			text(8, row.explain, plain)
			sheet, cell, err := w.target(it)
			if err != nil {
				return err
			}
			switch {
			case sheet == "":
			case links < maxLinks:
				links++
				col, row, err := excelize.CellNameToCoordinates(cell)
				if err != nil {
					return err
				}
				if err := w.link(name, len(logHeader), num, sheet, col, row); err != nil {
					return err
				}
				text(9, "바로가기", styleKey{link: true, wrap: true})
			default:
				unlinked++
				text(9, sheet+" "+cell, plain)
			}
			var opts []excelize.RowOpts
			for i, s := range []string{row.old, row.new, row.explain} {
				if lines(s, logWidths[5+i], logMaxLines) > logMaxLines {
					opts = []excelize.RowOpts{{Height: logMaxLines * logLineHight}}
					break
				}
			}
			if err := setRow(sw, num, values, opts...); err != nil {
				return err
			}
			w.step()
		}
		end, err := excelize.CoordinatesToCellName(len(logHeader), len(chunk)+1)
		if err != nil {
			return err
		}
		if err := w.f.AutoFilter(name, "A1:"+end, nil); err != nil {
			return err
		}
		if err := sw.Flush(); err != nil {
			return err
		}
	}
	if unlinked > 0 {
		w.notes = append(w.notes, fmt.Sprintf("시트당 하이퍼링크 한도(%d개)를 넘은 변경내역 %d행은 바로가기 대신 위치를 글자로 적었습니다", maxLinks, unlinked))
	}
	return nil
}
