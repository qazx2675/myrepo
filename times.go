package main

// 시간 데이터 엑셀(A열 세부내용, B열 시간)과 화면 모양 값.
// 시간 데이터의 세부내용이 기준표의 세부내용과 같으면 그 시간이 기준표 D열보다 먼저다.

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	ole "github.com/go-ole/go-ole"
)

const (
	maxTimeRows = 5000
	maxTimeCols = 30
)

// TimeRow 는 시간 데이터 한 줄이다. Time 은 분이다.
type TimeRow struct {
	Detail string `json:"detail"`
	Time   string `json:"time"`
}

// UIPrefs 는 화면 모양이다. 프로그램을 다시 켜면 주소(포트)가 바뀌어 브라우저에는 남지 않아 여기에 둔다.
type UIPrefs struct {
	Panel       int  `json:"panel"`       // 상세 내용 칸의 너비(px). 0 이면 기본
	Font        int  `json:"font"`        // 상세 내용 글자 크기(px). 0 이면 기본
	Lock        bool `json:"lock"`        // 3번 화면 고정
	DetailTop   bool `json:"detailTop"`   // 인시던트 분리 창을 맨 위에
	DetailAlpha int  `json:"detailAlpha"` // 분리 창 밖에 있을 때 불투명도(%). 0 이면 그대로

	Off []string `json:"off"` // 3번 화면에서 끈 자동 기능
}

// parseTimeRows 는 A, B열 값을 시간 데이터로 바꾼다. 분으로 읽을 수 없는 줄은 세어서 알린다(첫 줄은 제목으로 보고 세지 않는다).
// 엑셀의 시간 서식(0:30)은 하루의 비율이라 분으로 바꾼다. 같은 세부내용이 또 나오면 처음 것을 쓴다.
func parseTimeRows(grid [][]string) (rows []TimeRow, skipped int) {
	seen := map[string]bool{}
	dc, tc := timeColumns(grid)
	for i, line := range grid {
		detail, v := strings.TrimSpace(cellAt(line, dc)), strings.TrimSpace(cellAt(line, tc))
		if detail == "" && v == "" {
			continue
		}
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 && f < 1 {
			v = strconv.Itoa(int(math.Round(f * 1440)))
		}
		n, ok := ParseMinutes(v)
		if detail == "" || !ok {
			if i > 0 {
				skipped++
			}
			continue
		}
		if k := timeKey(detail); k != "" && !seen[k] {
			seen[k] = true
			rows = append(rows, TimeRow{detail, strconv.Itoa(n)})
		}
	}
	return rows, skipped
}

// timeColumns 는 세부내용과 시간 열의 자리다. 처음 20줄에서 "세부내용" 칸과 그 오른쪽의 "시간"이 든 칸을 찾고, 없으면 A, B 열이다.
func timeColumns(grid [][]string) (detail, minutes int) {
	for _, line := range grid[:min(len(grid), 20)] {
		for c := range line {
			if normHeader(line[c]) != colDetail {
				continue
			}
			for d := c + 1; d < len(line); d++ {
				if strings.Contains(normHeader(line[d]), "시간") {
					return c, d
				}
			}
		}
	}
	return 0, 1
}

// timeKey 는 시간표와 기준표의 세부내용을 맞출 때 쓴다. 띄어쓰기, 기호, 대소문자는 보지 않는다.
func timeKey(s string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, s))
}

// timeNames 는 시간표의 세부내용 이름이다. 화면에서 기준표와 비교해 보여 준다.
func timeNames(rows []TimeRow) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Detail)
	}
	return out
}

// timeMap 은 다듬은 세부내용마다의 분이다.
func timeMap(rows []TimeRow) map[string]string {
	m := map[string]string{}
	for _, r := range rows {
		m[timeKey(r.Detail)] = r.Time
	}
	return m
}

// applyTimes 는 refs 의 처리시간을 시간 데이터의 값으로 바꾼다. refs 는 고쳐도 되는 복사본이어야 한다.
func applyTimes(refs []RefRow, rows []TimeRow) {
	m := timeMap(rows)
	for i := range refs {
		if t, ok := m[timeKey(refs[i].Detail)]; ok {
			refs[i].Time, refs[i].Timed = t, true
		}
	}
}

// ReadTimes 는 시간 데이터 엑셀의 A, B열을 읽는다. 값이 나온 첫 시트를 쓴다.
func ReadTimes(path string) ([]TimeRow, error) {
	abs, err := checkFile(path)
	if err != nil {
		return nil, err
	}
	var out []TimeRow
	err = withExcel(func(_, books *ole.IDispatch) error {
		return withSource(books, abs, func(wb *ole.IDispatch) error {
			return with(wb, "Worksheets", func(sheets *ole.IDispatch) error {
				for i, n := 1, int(getNum(sheets, "Count")); i <= n && out == nil; i++ {
					err := with(sheets, "Item", func(ws *ole.IDispatch) error {
						last, _, err := usedEnd(ws)
						if err != nil || last < 1 {
							return err
						}
						grid, err := readBlock(ws, "Value2", addr(1, 1, min(last, maxTimeRows), maxTimeCols))
						if err != nil {
							return err
						}
						out, _ = parseTimeRows(grid)
						return nil
					}, i)
					if err != nil {
						return err
					}
				}
				return nil
			})
		})
	})
	if err != nil {
		return nil, readError(abs, err)
	}
	if len(out) == 0 {
		return nil, timesError(abs)
	}
	return out, nil
}

// handleTimesClear 는 시간 데이터를 쓰지 않게 한다.
func (s *Server) handleTimesClear(w http.ResponseWriter, _ *http.Request) {
	if err := s.st.Update(func(d *Data) { d.TimePath, d.TimeRead, d.Times = "", "", nil }); err != nil {
		fail(w, http.StatusInternalServerError, saveFailed)
		return
	}
	reply(w, http.StatusOK, s.state())
}

// handleUI 는 화면 모양 값을 기억한다. 범위를 벗어난 값은 버린다.
func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) {
	var req UIPrefs
	if !readBody(w, r, &req) {
		return
	}
	if req.Panel < 220 || req.Panel > 4000 {
		req.Panel = 0
	}
	if req.Font < 12 || req.Font > 26 {
		req.Font = 0
	}
	if req.DetailAlpha < 30 || req.DetailAlpha > 100 {
		req.DetailAlpha = 0
	}
	if len(req.Off) > 20 {
		req.Off = nil
	}
	if err := s.st.Update(func(d *Data) { d.UI = req }); err != nil {
		fail(w, http.StatusInternalServerError, saveFailed)
		return
	}
	reply(w, http.StatusOK, req)
}
