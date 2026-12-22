//go:build excel

package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	ole "github.com/go-ole/go-ole"
)

func putCells(t *testing.T, ws *ole.IDispatch, top, left int, grid [][]any) {
	t.Helper()
	must(t, putBlock(ws, addr(top, left, top+len(grid)-1, left+len(grid[0])-1), "Value2", grid))
}

var testRefSheet = &RefSheet{Name: "기준표", Top: 1, Left: 1, Cells: [][]string{
	{"구분", "세부내용", "작업내용", "처리시간"},
	{"서비스 요청관리", "OS 재설치", "OO 재설치", "60"},
	{"인시던트관리", "장애 점검", "OO 점검", "30"},
}}

const (
	fnLookup = `=XLOOKUP(D3,기준표!B:B,기준표!D:D)`
	fnIndex  = `=INDEX(기준표!D:D,MATCH(D3,기준표!B:B,0))`
)

// num 은 칸의 값이 숫자면 그 값을, 아니면 -1 을 준다.
func num(ws *ole.IDispatch, a string) float64 {
	var v any
	with(ws, "Range", func(r *ole.IDispatch) error { v = getVal(r, "Value2"); return nil }, a)
	if f, ok := v.(float64); ok {
		return f
	}
	return -1
}

func timeRows() []OutRow {
	return []OutRow{
		{Date: "2026-12-18", Gubun: "서비스 요청관리", Detail: "OS 재설치", Work: "w1", No: "REQ1112221", Time: "30"},
		{Date: "2026-12-18", Gubun: "서비스 요청관리", Detail: "OS 재설치", Work: "w2", No: "REQ1112222", Time: fnLookup},
		{Date: "2026-12-20", Gubun: "인시던트관리", Detail: "장애 점검", Work: "w3", No: "REQ1112223", Time: fnIndex},
		{Date: "2026-12-20", Gubun: "인시던트관리", Detail: "없는 항목", Work: "w4", No: "REQ1112224", Time: fnIndex}, // #N/A
		{Date: "", Gubun: "인시던트관리", Detail: "장애 점검", Work: "w5", No: "REQ1112225", Time: "20"},              // 글 날짜
	}
}

// 분, 기준표 함수, 공통 함수, #N/A, 날짜별 통계, 기준표 시트, 링크와 이름이 없음.
func TestExcelTimeAndStats(t *testing.T) {
	hist := pastBook(t, "past.xlsx", 51, 3, nil)
	rep, err := WriteResult(hist, t.TempDir(), timeRows(), WriteOptions{Target: 450, Ref: testRefSheet}, fixedNow)
	must(t, err)
	if len(rep.Warnings) != 1 || !strings.Contains(rep.Warnings[0], "4번째 행(REQ1112224)") {
		t.Errorf("경고 = %q", rep.Warnings)
	}
	inspect(t, rep.Path, func(wb, ws *ole.IDispatch) {
		if got := getStr(ws, "Name"); got != "업무량" {
			t.Errorf("활성 시트 = %q", got)
		}
		for i, want := range []float64{30, 60, 30, -1, 20} {
			if got := num(ws, fmt.Sprintf("F%d", 5+i)); got != want {
				t.Errorf("F%d = %v, want %v", 5+i, got, want)
			}
		}
		if got := rangeStr(ws, "F8", "Text"); got != "#N/A" {
			t.Errorf("F8 = %q", got)
		}
		if got := rangeStr(ws, "F5", "NumberFormat"); got != "General" && got != "G/표준" {
			t.Errorf("서식 = %q", got)
		}
		if f := rangeStr(ws, "F6", "Formula"); f != `=XLOOKUP(D6,기준표!B:B,기준표!D:D)` {
			t.Errorf("F6 함수 = %q", f)
		}
		if f := rangeStr(ws, "F8", "Formula"); f != `=INDEX(기준표!D:D,MATCH(D8,기준표!B:B,0))` {
			t.Errorf("F8 함수 = %q", f)
		}
		if fill(ws, "F8") != yellow || fill(ws, "F5") == yellow {
			t.Errorf("노란색: F8 %x F5 %x", fill(ws, "F8"), fill(ws, "F5"))
		}

		// 통계는 제목 줄(4행)의 K 부터. J 는 비어 있다
		heads, err := readBlock(ws, "Value2", "K4:O4")
		must(t, err)
		if fmt.Sprint(heads) != "[[날짜 건수 합계(분) 부족(분) 시간 없음]]" {
			t.Errorf("제목 = %v", heads)
		}
		if rangeStr(ws, "J4", "Formula") != "" || rangeStr(ws, "Q4", "Value2") != "목표(분)" || num(ws, "R4") != 450 {
			t.Errorf("목표 칸 = %q %v", rangeStr(ws, "Q4", "Value2"), num(ws, "R4"))
		}
		stats, err := readBlock(ws, "Value2", "K5:O7")
		must(t, err)
		if fmt.Sprint(stats) != "[[46374 2 90 360 0] [46376 2 30 420 1] [    ]]" {
			t.Errorf("통계 = %v", stats)
		}
		if got := rangeStr(ws, "K5", "Text"); got != "2026-12-18" {
			t.Errorf("날짜 서식 = %q", got)
		}
		if rangeStr(ws, "K5", "Formula2") == "" || strings.Contains(rangeStr(ws, "K5", "Formula2"), "@") {
			t.Errorf("통계 함수 = %q", rangeStr(ws, "K5", "Formula2"))
		}

		// 기준표 시트: 같은 이름, 같은 칸, 값만
		with(wb, "Worksheets", func(sheets *ole.IDispatch) error {
			if n := int(getNum(sheets, "Count")); n != 2 {
				t.Errorf("시트 수 = %d", n)
			}
			return with(sheets, "Item", func(rs *ole.IDispatch) error {
				if getStr(rs, "Name") != "기준표" || rangeStr(rs, "B2", "Value2") != "OS 재설치" || num(rs, "D2") != 60 || num(rs, "D3") != 30 || rangeStr(rs, "D2", "Formula") != "60" {
					t.Errorf("기준표 시트 = %q %q %v", getStr(rs, "Name"), rangeStr(rs, "B2", "Value2"), num(rs, "D2"))
				}
				return nil
			}, "기준표")
		})
		// 다른 파일 링크와 이름이 없다
		for kind := 1; kind <= 2; kind++ {
			if l := linkSources(wb, kind); len(l) != 0 {
				t.Errorf("링크 %d: %v", kind, l)
			}
		}
		with(wb, "Names", func(l *ole.IDispatch) error {
			for i, n := 1, int(getNum(l, "Count")); i <= n; i++ {
				with(l, "Item", func(d *ole.IDispatch) error {
					// _xlfn.XLOOKUP, _xlpm.d 같은 이름은 엑셀이 새 함수를 쓰는 파일에 스스로 만드는 숨은 이름이다. 그 밖의 이름은 없어야 한다.
					name := getStr(d, "Name")
					if !(strings.HasPrefix(name, "_xlfn.") || strings.HasPrefix(name, "_xlpm.")) || getBool(d, "Visible") || strings.Contains(getStr(d, "RefersTo"), "[") {
						t.Errorf("이름 %q -> %q", name, getStr(d, "RefersTo"))
					}
					return nil
				}, i)
			}
			return nil
		})

		// 표 아래에 행을 더하면 통계가 늘어난다. 함수는 그대로다
		set(t, ws, "A10", 46374)
		set(t, ws, "F10", 100)
		set(t, ws, "A11", 46380)
		set(t, ws, "F11", 500)
		call(ws, "Calculate")
		grown, err := readBlock(ws, "Value2", "K5:O8")
		must(t, err)
		if fmt.Sprint(grown) != "[[46374 3 190 260 0] [46376 2 30 420 1] [46380 1 500 0 0] [    ]]" {
			t.Errorf("늘어난 통계 = %v", grown)
		}
		if got := rangeStr(ws, "N5", "Text"); got != "260" {
			t.Errorf("부족 = %q", got)
		}
		// 부족한 날은 빨간 글자, 아닌 날은 그대로
		red := func(a string) (c float64) {
			with(ws, "Range", func(r *ole.IDispatch) error {
				return with(r, "DisplayFormat", func(d *ole.IDispatch) error {
					return with(d, "Font", func(f *ole.IDispatch) error { c = getNum(f, "Color"); return nil })
				})
			}, a)
			return
		}
		if red("N5") != redFont || red("N7") == redFont {
			t.Errorf("빨간 글자: N5 %v N7 %v", red("N5"), red("N7"))
		}
	})
	names, text := partsText(t, rep.Path)
	for _, bad := range []string{"externalLink", "_xlfn.SINGLE", "past.xlsx", "과거"} {
		if strings.Contains(names, bad) || strings.Contains(text, bad) {
			t.Errorf("결과 파일에 %q 가 있음", bad)
		}
	}
	// 보호된 보기에서도 값이 보이도록 계산한 값이 파일에 들어 있다
	for cell, v := range map[string]string{"F6": "60", "F7": "30", "K5": "46374", "L5": "2", "M5": "90", "N5": "360", "M6": "30"} {
		if !regexp.MustCompile(`<c r="` + cell + `"[^>]*>(?:<f[^>]*>[^<]*</f>|<f[^>]*/>)?<v>` + v + `</v>`).MatchString(text) {
			t.Errorf("%s 의 계산된 값 %s 이 파일에 없음", cell, v)
		}
	}
	if !strings.Contains(text, `t="array"`) {
		t.Error("동적 배열 함수가 배열로 저장되지 않음")
	}
}

// 쓸 수 없는 함수와 엑셀이 거절하는 함수는 칸을 비우고 알린다. 나머지는 맞다.
func TestExcelTimeFormulaRefused(t *testing.T) {
	hist := pastBook(t, "past.xlsx", 51, 2, nil)
	rows := []OutRow{
		{Date: "2026-12-18", Detail: "OS 재설치", No: "REQ1112221", Time: "=SUM("},
		{Date: "2026-12-18", Detail: "OS 재설치", No: "REQ1112222", Time: "=Nope!A1"},
		{Date: "2026-12-18", Detail: "OS 재설치", No: "REQ1112223", Time: "=1+*2"},
		{Date: "2026-12-18", Detail: "OS 재설치", No: "REQ1112224", Time: "45"},
		{Date: "2026-12-18", Detail: "OS 재설치", No: "REQ1112225", Time: fnLookup},
		{Date: "2026-12-18", Detail: "OS 재설치", No: "REQ1112226", Time: "=WEBSERVICE(\"http://x\")"},
		{Date: "2026-12-18", Detail: "OS 재설치", No: "REQ1112227", Time: "1시간"},
		{Date: "2026-12-18", Detail: "OS 재설치", No: "REQ1112228", Time: ""},
	}
	rep, err := WriteResult(hist, t.TempDir(), rows, WriteOptions{Target: 450, Ref: testRefSheet}, fixedNow)
	must(t, err)
	if len(rep.Warnings) != 5 {
		t.Fatalf("경고 = %q", rep.Warnings)
	}
	for i, w := range rep.Warnings {
		n := []int{1, 2, 3, 6, 7}[i]
		if !strings.HasPrefix(w, fmt.Sprintf("%d번째 행(REQ111222%d)", n, n)) || strings.Contains(w, "Nope!A1\"") {
			t.Errorf("경고 %d = %q", i, w)
		}
	}
	inspect(t, rep.Path, func(wb, ws *ole.IDispatch) {
		for _, r := range []int{5, 6, 7, 10, 11, 12} { // 비운 칸은 노랗다. 시간을 주지 않은 칸도 그렇다
			if rangeStr(ws, fmt.Sprintf("F%d", r), "Formula") != "" || fill(ws, fmt.Sprintf("F%d", r)) != yellow {
				t.Errorf("F%d = %q %x", r, rangeStr(ws, fmt.Sprintf("F%d", r), "Formula"), fill(ws, fmt.Sprintf("F%d", r)))
			}
		}
		if num(ws, "F8") != 45 || num(ws, "F9") != 60 || fill(ws, "F8") == yellow || fill(ws, "F9") == yellow {
			t.Errorf("나머지 = %v %v", num(ws, "F8"), num(ws, "F9"))
		}
		// 합계에는 맞는 두 행만 든다
		if num(ws, "M5") != 105 {
			t.Errorf("합계 = %v", num(ws, "M5"))
		}
	})
}

// 기준표 시트 이름이 과거 업무량 시트 이름과 같으면 함수는 쓰지 않고 알린다. 숫자는 쓴다.
func TestExcelTimeNameCollision(t *testing.T) {
	hist := pastBook(t, "past.xlsx", 51, 1, nil) // 시트 이름 업무량
	ref := &RefSheet{Name: "업무량", Top: 1, Left: 1, Cells: [][]string{{"a", "b"}}}
	rows := []OutRow{
		{Date: "2026-12-18", No: "REQ1112221", Time: "30"},
		{Date: "2026-12-18", No: "REQ1112222", Time: `=INDEX(업무량!A:A,1)`},
	}
	rep, err := WriteResult(hist, t.TempDir(), rows, WriteOptions{Target: 450, Ref: ref}, fixedNow)
	must(t, err)
	if len(rep.Warnings) != 1 || !strings.Contains(rep.Warnings[0], "2번째 행") || !strings.Contains(rep.Warnings[0], "이름") {
		t.Errorf("경고 = %q", rep.Warnings)
	}
	inspect(t, rep.Path, func(wb, ws *ole.IDispatch) {
		with(wb, "Worksheets", func(s *ole.IDispatch) error {
			if n := getNum(s, "Count"); n != 1 {
				t.Errorf("시트 수 = %v", n)
			}
			return nil
		})
		if num(ws, "F5") != 30 || rangeStr(ws, "F6", "Formula") != "" {
			t.Errorf("F5 %v F6 %q", num(ws, "F5"), rangeStr(ws, "F6", "Formula"))
		}
	})
	// 기준표 시트를 읽지 못한 옛 자료: 기준표를 참조하는 함수는 쓰지 않는다
	rows[1].Time = `=INDEX(기준표!D:D,1)`
	rep, err = WriteResult(hist, t.TempDir(), rows[1:], WriteOptions{Target: 450}, fixedNow)
	must(t, err)
	if len(rep.Warnings) != 1 || !strings.Contains(rep.Warnings[0], "다시 읽") {
		t.Errorf("옛 자료 경고 = %q", rep.Warnings)
	}
}

// 날짜가 하나도 없어도 통계 자리는 오류 없이 비어 있다. 표 오른쪽의 다른 내용은 그대로이고 통계는 그 오른쪽에 쓴다.
func TestExcelStatsNoDateAndRightContent(t *testing.T) {
	hist := pastBook(t, "past.xlsx", 51, 2, func(wb, ws *ole.IDispatch) {
		set(t, ws, "L2", "메모")
		set(t, ws, "N3", "다른 표")
		set(t, ws, "M9", 7)
	})
	rows := []OutRow{{Date: "", No: "REQ1112221", Time: "30"}, {Date: "x", No: "REQ1112222", Time: ""}}
	rep, err := WriteResult(hist, t.TempDir(), rows, WriteOptions{Target: 450}, fixedNow)
	must(t, err)
	if len(rep.Warnings) != 0 {
		t.Errorf("경고 = %q", rep.Warnings)
	}
	inspect(t, rep.Path, func(wb, ws *ole.IDispatch) {
		if rangeStr(ws, "L2", "Value2") != "메모" || rangeStr(ws, "N3", "Value2") != "다른 표" {
			t.Error("오른쪽 내용이 바뀜")
		}
		// 쓰인 마지막 열 N(14) 다음에 빈 열 O 를 두고 P(16)부터
		if rangeStr(ws, "P4", "Value2") != "날짜" || rangeStr(ws, "O4", "Value2") != "" || rangeStr(ws, "K4", "Value2") != "" {
			t.Errorf("통계 자리 P4 %q K4 %q", rangeStr(ws, "P4", "Value2"), rangeStr(ws, "K4", "Value2"))
		}
		if got := rangeStr(ws, "P5", "Text"); got != "" {
			t.Errorf("날짜 없는 통계 = %q", got)
		}
		for _, a := range []string{"P5", "Q5", "R5", "S5", "T5"} {
			if s := rangeStr(ws, a, "Text"); strings.HasPrefix(s, "#") {
				t.Errorf("%s = %s", a, s)
			}
		}
	})
}

// 과거 파일이 없어도(기본 제목) 같은 위치에 쓴다.
func TestExcelTimePlain(t *testing.T) {
	rep, err := WriteResult("", t.TempDir(), timeRows()[:2], WriteOptions{Target: 480, Ref: testRefSheet}, fixedNow)
	must(t, err)
	inspect(t, rep.Path, func(wb, ws *ole.IDispatch) {
		if num(ws, "F2") != 30 || num(ws, "F3") != 60 {
			t.Errorf("F2 %v F3 %v", num(ws, "F2"), num(ws, "F3"))
		}
		stats, err := readBlock(ws, "Value2", "K1:O2")
		must(t, err)
		if fmt.Sprint(stats) != "[[날짜 건수 합계(분) 부족(분) 시간 없음] [46374 2 90 390 0]]" || num(ws, "R1") != 480 {
			t.Errorf("통계 = %v 목표 %v", stats, num(ws, "R1"))
		}
	})
}

// 200 행을 쓰는 데 칸마다 엑셀을 부르지 않는다.
func TestExcelTime200Rows(t *testing.T) {
	hist := pastBook(t, "past.xlsx", 51, 5, nil)
	rows := make([]OutRow, 200)
	for i := range rows {
		rows[i] = OutRow{Date: fmt.Sprintf("2026-12-%02d", 1+i%28), Infra: "서버", Gubun: "서비스 요청관리", Detail: "OS 재설치", Work: fmt.Sprintf("작업 %d", i), User: "홍길동", Dept: "개발1팀", No: fmt.Sprintf("REQ%07d", i), Time: "30"}
		if i%2 == 1 {
			rows[i].Time = fnLookup
		}
		if i%5 == 0 {
			rows[i].Unsure = true
		}
	}
	start := time.Now()
	rep, err := WriteResult(hist, t.TempDir(), rows, WriteOptions{Target: 450, Ref: testRefSheet}, fixedNow)
	took := time.Since(start)
	must(t, err)
	t.Logf("200행 내보내기 %v", took)
	if len(rep.Warnings) != 0 {
		t.Errorf("경고 = %q", rep.Warnings)
	}
	inspect(t, rep.Path, func(wb, ws *ole.IDispatch) {
		got, err := readBlock(ws, "Value2", "F5:F204")
		must(t, err)
		wantFn := map[bool]string{true: "60", false: "30"}
		for i, line := range got {
			if line[0] != wantFn[i%2 == 1] {
				t.Fatalf("F%d = %q", 5+i, line[0])
			}
		}
		if rangeStr(ws, "E204", "Value2") != "작업 199" || num(ws, "A5") != 46357 || fill(ws, "C5") != yellow || fill(ws, "C6") == yellow {
			t.Error("나머지 열이 다름")
		}
		stats, err := readBlock(ws, "Value2", "K5:K32")
		must(t, err)
		if len(stats) != 28 || stats[0][0] == "" || stats[27][0] == "" {
			t.Errorf("날짜 수 = %d", len(stats))
		}
		if txt := rangeStr(ws, "L5", "Text"); txt != "8" && txt != "7" {
			t.Errorf("12-01 건수 = %q", txt)
		}
	})
	if took > 60*time.Second {
		t.Errorf("너무 느림: %v", took)
	}
}

// 기준표 4번째 칸: 분, 글, 기준표 시트를 참조하는 함수, 기준표만 계산하는 수식. 시트의 값도 함께 읽는다.
func TestExcelReadReferenceTime(t *testing.T) {
	path := makeBook(t, "ref.xlsx", 51, func(wb, ws *ole.IDispatch) {
		must(t, put(ws, "Name", "기준표"))
		putCells(t, ws, 1, 1, [][]any{
			{"구분", "세부내용", "작업내용", "처리시간", "메모"},
			{"가", "나1", "OO 다1", 30.0, 10.0},
			{"", "나2", "OO 다2", "45분", nil},
			{"", "나3", "OO 다3", nil, nil},
			{"", "나4", "OO 다4", "1시간", nil},
			{"", "나5", "OO 다5", nil, nil},
			{"", "나6", "OO 다6", nil, nil},
			{"", "나7", "OO 다7", nil, nil},
		})
		must(t, rangePut(ws, "D6", "Formula", "=XLOOKUP(B6,기준표!B:B,기준표!E:E)")) // 시트 이름이 있다: 함수
		must(t, rangePut(ws, "D7", "Formula", "=E2*3"))                        // 기준표만 계산: 값 30
		must(t, rangePut(ws, "D8", "Formula", `=IF(F8="",30,60)`))             // 값 30
	})
	rows, sheet, err := ReadReference(path)
	must(t, err)
	want := []string{"30", "45", "", "", "=XLOOKUP(B6,기준표!B:B,기준표!E:E)", "30", "30"}
	var got []string
	for _, r := range rows {
		got = append(got, r.Time)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("처리시간 = %q\nwant %q", got, want)
	}
	if sheet.Name != "기준표" || sheet.Top != 1 || sheet.Left != 1 || len(sheet.Cells) != 8 || len(sheet.Cells[0]) != 5 || sheet.Cells[1][3] != "30" || sheet.Cells[2][3] != "45분" || sheet.Cut {
		t.Errorf("시트 = %+v", sheet)
	}
	// D 열이 없는 표(v0.2.0 형식)
	three := makeBook(t, "three.xlsx", 51, func(wb, ws *ole.IDispatch) {
		putCells(t, ws, 1, 1, [][]any{{"구분", "세부내용", "작업내용"}, {"가", "나", "OO 다"}})
	})
	rows, sheet, err = ReadReference(three)
	must(t, err)
	if len(rows) != 1 || rows[0].Time != "" || len(sheet.Cells[0]) != 3 {
		t.Errorf("3열 표 = %+v %+v", rows, sheet)
	}
}

// 50,000 행 과거 파일로 내보내는 데 걸리는 시간. WORKLOG_BIG_PAST 에 과거 파일, WORKLOG_BIG_REF 에 기준표 파일을 주면 잰다.
func TestExcelBigPastExport(t *testing.T) {
	past, refPath := os.Getenv("WORKLOG_BIG_PAST"), os.Getenv("WORKLOG_BIG_REF")
	if past == "" || refPath == "" {
		t.Skip("WORKLOG_BIG_PAST, WORKLOG_BIG_REF 가 없음")
	}
	start := time.Now()
	refs, sheet, err := ReadReference(refPath)
	must(t, err)
	t.Logf("기준표 읽기 %v (%d행)", time.Since(start), len(refs))
	rows := make([]OutRow, 200)
	for i := range rows {
		r := refs[i%len(refs)]
		rows[i] = OutRow{Date: fmt.Sprintf("2026-12-%02d", 1+i%28), Infra: "서버", Gubun: r.Gubun, Detail: r.Detail, Work: fmt.Sprintf("작업 %d", i), User: "홍길동", Dept: "개발1팀", No: fmt.Sprintf("REQ%07d", i), Time: "30"}
		if i%2 == 1 {
			rows[i].Time = fmt.Sprintf(`=INDEX(%s!D:D,MATCH(D3,%s!B:B,0))`, sheet.Name, sheet.Name)
		}
	}
	for _, n := range []int{1, 200} {
		start = time.Now()
		rep, err := WriteResult(past, t.TempDir(), rows[:n], WriteOptions{Target: 450, Ref: &sheet}, fixedNow)
		must(t, err)
		t.Logf("과거 50,000행 파일, %d행 내보내기 %v, 경고 %q", n, time.Since(start), rep.Warnings)
	}
}
