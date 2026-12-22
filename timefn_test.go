package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestShiftFormula(t *testing.T) {
	cases := []struct{ in, want string }{
		{`=XLOOKUP(D3,기준표!B:B,기준표!D:D)`, `=XLOOKUP(D7,기준표!B:B,기준표!D:D)`},
		{`=INDEX(기준표!D2:D90,MATCH(D3,기준표!B2:B90,0))`, `=INDEX(기준표!D2:D90,MATCH(D7,기준표!B2:B90,0))`},
		{`=VLOOKUP(D3,'기준 표'!$B$2:$D$90,3,0)`, `=VLOOKUP(D7,'기준 표'!$B$2:$D$90,3,0)`},
		{`=IF(D3="F3",$F$1,F$2)`, `=IF(D7="F3",$F$1,F$2)`},
		{`=LOG10(F3)`, `=LOG10(F7)`},
		// 소문자는 글자를 그대로 두고 행만 바꾼다
		{`=lookup(d3,e3)`, `=lookup(d7,e7)`},
		// 열 앞의 $ 만 있으면 행은 바뀐다
		{`=$D3+D$3`, `=$D7+D$3`},
		// 이름(정의된 이름, 밑줄 이름)은 그대로
		{`=TAXES2026+_x1+A1`, `=TAXES2026+_x1+A7`},
		// 시트 이름이 있는 범위의 뒤쪽 절반도 그대로
		{`=SUM(Sheet1!A1:B5)+A1`, `=SUM(Sheet1!A1:B5)+A7`},
		{`=SUM('내 시트'!A1:B5,B2:C3)`, `=SUM('내 시트'!A1:B5,B7:C7)`},
		{`='it''s'!A1+A1`, `='it''s'!A1+A7`},
		// 열 전체·행 전체는 그대로
		{`=SUM(B:B,3:5)`, `=SUM(B:B,3:5)`},
		// 범위 밖: 열은 XFD 까지, 행은 1048576 까지
		{`=XFE3+XFD3+A1048577+A1048576`, `=XFE3+XFD7+A1048577+A7`},
		// 숫자·지수는 그대로
		{`=1E5+1.5+A1`, `=1E5+1.5+A7`},
		// 문자열 안은 그대로, 따옴표 두 개는 문자열 안의 따옴표
		{`=A1&"x""A1"&A2`, `=A7&"x""A1"&A7`},
		// 구조적 참조는 그대로
		{`=SUM(Table1[Col1])+A1`, `=SUM(Table1[Col1])+A7`},
		{``, ``},
	}
	for _, c := range cases {
		if got := ShiftFormula(c.in, 7); got != c.want {
			t.Errorf("ShiftFormula(%q)\n got  %q\n want %q", c.in, got, c.want)
		}
	}
}

func TestCheckFormula(t *testing.T) {
	ok := []string{
		``,
		`  `,
		`=XLOOKUP(D3,기준표!B:B,기준표!D:D)`,
		`=IF(D3="WEBSERVICE(",1,0)`,
		`=IF(D3="[x]|",1,0)`,
		`='기준 표'!D3`,
		`=_xlfn.XLOOKUP(D3,B:B,D:D)`,
	}
	for _, f := range ok {
		if err := CheckFormula(f); err != nil {
			t.Errorf("CheckFormula(%q) = %v, want nil", f, err)
		}
	}
	bad := map[string]string{
		"=가 아님":      `SUM(A1)`,
		"괄호":         `=SUM(A1`,
		"닫는 괄호":      `=SUM(A1))`,
		"따옴표":        `=IF(A1="x,1)`,
		"시트 따옴표":     `='기준 표!A1`,
		"1000자":      "=" + strings.Repeat("1+", 600) + "1",
		"대괄호":        `=SUM(Table1[Col])`,
		"WEBSERVICE": `=WEBSERVICE("http://x")`,
		"소문자":        `=webservice(A1)`,
		"HYPERLINK":  `=HYPERLINK("http://x")`,
		"RTD":        `=RTD("a","b","c")`,
		"CALL":       `=CALL("a")`,
		"REGISTER":   `=REGISTER("a")`,
		"IMAGE":      `=IMAGE("http://x")`,
		"FILTERXML":  `=FILTERXML(A1,"//a")`,
		"EXEC":       `=EXEC("calc")`,
		"EVALUATE":   `=EVALUATE(A1)`,
		"접두사":        `=_xlfn.IMAGE("x")`,
		"DDE":        `=cmd|'/c calc'!A1`,
	}
	for name, f := range bad {
		err := CheckFormula(f)
		if err == nil {
			t.Errorf("%s: CheckFormula(%q) = nil, want error", name, f)
			continue
		}
		// 사용자가 보는 메시지는 한글이어야 한다
		if !strings.ContainsFunc(err.Error(), func(r rune) bool { return r >= '가' && r <= '힣' }) {
			t.Errorf("%s: 오류 메시지에 한글이 없음: %v", name, err)
		}
	}
}

func TestParseMinutes(t *testing.T) {
	yes := map[string]int{
		"30": 30, " 30 ": 30, "30분": 30, "30 분": 30, "30.0": 30, "0": 0, "1440": 1440,
		"３０": 30, "007": 7,
	}
	for in, want := range yes {
		if got, ok := ParseMinutes(in); !ok || got != want {
			t.Errorf("ParseMinutes(%q) = %d,%v want %d,true", in, got, ok, want)
		}
	}
	for _, in := range []string{"1시간", "-5", "", " ", "1441", "30.5", "abc", "3 0", "+5", "분", "99999999999999999999"} {
		if got, ok := ParseMinutes(in); ok {
			t.Errorf("ParseMinutes(%q) = %d,true want false", in, got)
		}
	}
}

func TestFormulaSheets(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{`=XLOOKUP(D3,기준표!B:B,기준표!D:D)`, []string{"기준표"}},
		{`=VLOOKUP(D3,'기준 표'!$B$2:$D$90,3,0)+Sheet2!A1`, []string{"기준 표", "Sheet2"}},
		{`='it''s'!A1+'it''s'!B1`, []string{"it's"}},
		{`=IF(D3="기준표!A1",1,2)`, nil},
		{`=SUM(A1:B2)+F3`, nil},
		{`=SUM(기준표!A1:기준표!B2)`, []string{"기준표"}},
	}
	for _, c := range cases {
		if got := FormulaSheets(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.in, got, c.want)
		}
	}
}

func TestRefTimeCell(t *testing.T) {
	cases := []struct{ name, formula, value, want string }{
		{"숫자", "30", "30", "30"},
		{"소수 0", "30", "30.0", "30"},
		{"글", "30분", "30분", "30"},
		{"빈칸", "", "", ""},
		{"분이 아님", "1시간", "1시간", ""},
		{"범위 밖", "1441", "1441", ""},
		{"시트 이름이 있는 함수", `=XLOOKUP(F3,기준표!B:B,기준표!D:D)`, "#N/A", `=XLOOKUP(F3,기준표!B:B,기준표!D:D)`},
		{"시트 이름이 있고 값이 숫자여도 함수", `=INDEX(기준표!D:D,3)`, "30", `=INDEX(기준표!D:D,3)`},
		{"기준표 안의 계산은 값", `=B2*2`, "60", "60"},
		{"셀 없는 계산은 값", `=30+15`, "45", "45"},
		{"값이 오류인 함수", `=IF(E3="",30,60)`, "", `=IF(E3="",30,60)`},
		{"쓸 수 없는 함수", `=WEBSERVICE("x")`, "", ""},
		{"쓸 수 없는 함수라도 값이 분이면 값", `=WEBSERVICE("x")`, "30", "30"},
		{"괄호가 틀린 함수", `=SUM(A1`, "", ""},
	}
	for _, c := range cases {
		if got := RefTimeCell(c.formula, c.value); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestNormalizeTime(t *testing.T) {
	ok := map[string]string{"": "", "  ": "", "30": "30", " 30분 ": "30", "30.0": "30", "0": "0", "=INDEX(A1:A3,1)": "=INDEX(A1:A3,1)", " =A1+1 ": "=A1+1"}
	for in, want := range ok {
		if got, err := NormalizeTime(in); err != nil || got != want {
			t.Errorf("%q: got %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"1시간", "-5", "1441", "30.5", "abc", "=SUM(A1", `=WEBSERVICE("x")`, "='[a.xlsx]S'!A1", "=" + strings.Repeat("1+", 600) + "1"} {
		if got, err := NormalizeTime(in); err == nil {
			t.Errorf("%q: 오류가 아님 (%q)", in, got)
		}
	}
}

func TestChooseTime(t *testing.T) {
	past := func(min int, ok bool) func() (int, bool) { return func() (int, bool) { return min, ok } }
	ref := func(time string) *RefRow { return &RefRow{Gubun: "가", Detail: "나", Template: "OO", Time: time} }
	cases := []struct {
		name         string
		ref          *RefRow
		common       string
		past         func() (int, bool)
		want, wantBy string
	}{
		{"기준표 숫자", ref("30"), "=F3", past(45, true), "30", "ref"},
		{"기준표 함수", ref("=A1"), "", past(45, true), "=A1", "ref"},
		{"기준표에 없으면 공통 함수", ref(""), "=F3", past(45, true), "=F3", "common"},
		{"공통 함수도 없으면 과거", ref(""), "", past(45, true), "45", "past"},
		{"모두 없음", ref(""), "", past(0, false), "", ""},
		{"행을 고르지 않아도 공통 함수", nil, "=F3", nil, "=F3", "common"},
		{"행이 없고 공통 함수도 없음", nil, "", nil, "", ""},
		{"과거 0분은 쓰지 않음", ref(""), "", past(0, true), "", ""},
	}
	for _, c := range cases {
		got, by := chooseTime(c.ref, c.common, c.past)
		if got != c.want || by != c.wantBy {
			t.Errorf("%s: got %q %q, want %q %q", c.name, got, by, c.want, c.wantBy)
		}
	}
}
