package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestIsDateLike(t *testing.T) {
	for s, want := range map[string]bool{
		"46000": true, "46000.5": true, "2026-12-18": true, "2026.12.18": true, "2026.12.18.": true, "26/12/18": true,
		"12/18": true, "12-18": true, "12월 18일": true, "2026년 12월 18일": true, "2026-12-18 (금)": true,
		"2026-12-18 09:30": true, "2026-12-18T09:30": true, "12/18 금요일": true, "2026년 12월 18일 금요일": true,
		"2026년 업무량": false, "날짜": false, "": false, "구분": false, "1월": false, "x86": false, "1": false, "350": false, "20261218": false,
	} {
		if got := isDateLike(s); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
}

func TestFindHeader(t *testing.T) {
	names := []string{"A", "B", "C", "D", "E", "F", "G", "H", "I"} // 우리 제목과 전혀 다른 이름
	grid := [][]string{
		{"2026년 업무량", "", "", "", "", "", "", "", ""},
		{"건수", "4", "", "", "", "", "", "", ""},
		append([]string{}, names...),
		{"46000", "x86", "인시던트관리", "세부", "작업", "", "사람", "부서", "REQ-1"},
	}
	if got := findHeader(grid); got != 2 {
		t.Fatalf("제목 이름이 달라도 행을 찾아야 함: %d", got)
	}
	// 9칸 중 7칸만 차 있어도 제목이다. 줄바꿈이 있어도 된다.
	grid[2] = []string{"일\n자", "인프라", "구분", "세부", "작업", "", "", "부서", "번호"}
	if got := findHeader(grid); got != 2 {
		t.Fatalf("7칸: %d", got)
	}
	grid[2] = []string{"일자", "인프라", "구분", "세부", "작업", "", "", "", "번호"} // 6칸
	if got := findHeader(grid); got != -1 {
		t.Fatalf("6칸을 제목으로 받음: %d", got)
	}
	grid[2] = []string{"", "인프라", "구분", "세부", "작업", "시간", "사람", "부서", "번호"} // A 비어 있음
	if got := findHeader(grid); got != -1 {
		t.Fatalf("A 가 빈 행을 제목으로 받음: %d", got)
	}
	// 20행 밖은 보지 않는다.
	far := make([][]string, 25)
	for i := range far {
		far[i] = make([]string, 9)
	}
	far[22] = append([]string{}, names...)
	if got := findHeader(far); got != -1 {
		t.Fatalf("20행 밖: %d", got)
	}
	// 좁은 줄이 섞여도 멈추지 않는다.
	if got := findHeader([][]string{{"x"}, {}, append([]string{}, names...)}); got != 2 {
		t.Fatalf("좁은 줄: %d", got)
	}
}

func TestFindHeaderRejectsData(t *testing.T) {
	for _, a := range []string{"46000", "2026-12-18", "2026.12.18", "12월 18일", "2026년 12월 18일 (금)"} {
		grid := [][]string{{a, "x86", "인시던트관리", "세부", "작업", "0:30", "사람", "부서", "REQ-1"}}
		if got := findHeader(grid); got != -1 {
			t.Errorf("자료 행을 제목으로 받음 %q", a)
		}
	}
}

func TestWorklogBelow(t *testing.T) {
	row := func(a string, rest ...string) []string {
		return append([]string{a}, append(rest, make([]string, 8-len(rest))...)...)
	}
	for name, c := range map[string]struct {
		below          [][]string
		wantOK, wantHD bool
	}{
		"자료 없음":     {nil, true, false},
		"빈 줄만":      {[][]string{row(""), row("")}, true, false},
		"날짜 숫자":     {[][]string{row("46000", "x")}, true, true},
		"날짜 글":      {[][]string{row("서버"), row("2026-12-18", "x")}, true, true},
		"통계 시트":     {[][]string{row("서버", "3", "4"), row("DB", "1", "2")}, false, true},
		"A 밖의 칸만 참": {[][]string{row("", "3")}, false, true},
	} {
		ok, hd := worklogBelow(c.below)
		if ok != c.wantOK || hd != c.wantHD {
			t.Errorf("%s: ok=%v hasData=%v", name, ok, hd)
		}
	}
}

func TestHeaderErrorsHideFolder(t *testing.T) {
	msg := headerError(`C:\비밀폴더\과거.xlsx`).Error()
	if strings.Contains(msg, "비밀폴더") || !strings.Contains(msg, "과거.xlsx") || !strings.Contains(msg, "업무량 표를 찾지 못했습니다") || !strings.Contains(msg, "제목 이름은 달라도 됩니다") {
		t.Fatal(msg)
	}
	msg = refError(`C:\비밀폴더\기준.xlsx`).Error()
	if strings.Contains(msg, "비밀폴더") || !strings.Contains(msg, "기준.xlsx") || !strings.Contains(msg, "기준표를 찾지 못했습니다") || !strings.Contains(msg, "제목 이름은 달라도 됩니다") {
		t.Fatal(msg)
	}
}

func TestSameHeader(t *testing.T) {
	head := []string{normHeader("날 짜"), normHeader("구분\n(인시던트)"), ""}
	if !sameHeader([]string{"날짜", "구분（인시던트）", ""}, head) || !sameHeader([]string{"날짜", "구분(인시던트)"}, head) {
		t.Error("반복된 제목을 못 알아봄")
	}
	if sameHeader([]string{"날짜", "구분(인시던트)", "x"}, head) || sameHeader([]string{"날짜"}, head) {
		t.Error("다른 줄을 제목으로 봄")
	}
}

func TestRefRows(t *testing.T) {
	// 제목 이름이 달라도 첫 줄이 제목이고, 같은 제목이 중간에 또 나오면 뺀다.
	got := refRows([][]string{
		{"기준표", "", ""},
		{"분류", "내용", "작업"},
		{"인시던트관리", "하드웨어 교체", "OO 교체"},
		{"", "", ""},
		{"", "장애 점검", "OO 점검"},
		{"", "", "OO 재점검"},
		{"분류", "내용", "작업"},
		{"서비스 요청관리", "", ""},
		{"", "OS 재설치", "OO 재설치"},
		{"서비스 요청관리", "OS 재설치 ", "OO 재설치"},
	})
	want := []RefRow{
		{"인시던트관리", "하드웨어 교체", "OO 교체", "", false},
		{"인시던트관리", "장애 점검", "OO 점검", "", false},
		{"인시던트관리", "장애 점검", "OO 재점검", "", false},
		{"서비스 요청관리", "OS 재설치", "OO 재설치", "", false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	// 첫 줄의 C 에 칸이 있으면 제목이 없는 표다. 그 줄이 첫 자료다.
	got = refRows([][]string{
		{"인시던트관리", "하드웨어 교체", "OO 등 OO대 교체"},
		{"", "장애 점검", "OO 점검"},
	})
	want = []RefRow{{"인시던트관리", "하드웨어 교체", "OO 등 OO대 교체", "", false}, {"인시던트관리", "장애 점검", "OO 점검", "", false}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("제목 없음: got %v", got)
	}
	// A, B, C 가 모두 찬 줄이 처음 20행에 없으면 표가 없다.
	if got := refRows([][]string{{"안내", "", ""}, {"", "설명", ""}}); len(got) != 0 {
		t.Fatalf("표가 없는데 %v", got)
	}
}

func TestIsDateFormat(t *testing.T) {
	for f, want := range map[string]bool{
		"yyyy-mm-dd": true, "m/d/yyyy": true, `yyyy"년" m"월" d"일"`: true, "[$-412]yyyy-mm-dd (aaa)": true, "m/d": true,
		"General": false, "@": false, "0.00": false, "#,##0": false, `0"day"`: false, "[Red]0": false, "h:mm": false, "": false,
	} {
		if got := isDateFormat(f); got != want {
			t.Errorf("%q: %v", f, got)
		}
	}
}

func TestDateSerial(t *testing.T) {
	if v, ok := dateSerial("2026-12-18", false); !ok || v != 46374 {
		t.Fatal(v, ok)
	}
	if v, ok := dateSerial("2026-12-18", true); !ok || v != 46374-1462 {
		t.Fatal(v, ok)
	}
	for _, s := range []string{"", "확인 필요", "2026-02-31", "12/18", "0001-01-01"} {
		if _, ok := dateSerial(s, false); ok {
			t.Errorf("%q 를 날짜로 받음", s)
		}
	}
}

func TestNeedsYellow(t *testing.T) {
	for s, want := range map[string]bool{
		"OO": true, "web01 등 OO대": true, "확인 필요": true, "ㅇㅇ 점검": true,
		"Rocky O.O 재설치": true, "vO.O": true, "v8.10": false, "BOOT 설정": false, "OOM 조치": false, "web01": false, "": false,
	} {
		if got := needsYellow(s); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
}

func TestOutputPath(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 22, 9, 8, 7, 0, time.Local)
	for _, want := range []string{"업무량_20261222_090807.xlsx", "업무량_20261222_090807_2.xlsx", "업무량_20261222_090807_3.xlsx"} {
		p := outputPath(dir, now)
		if filepath.Base(p) != want {
			t.Fatalf("%s, want %s", p, want)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAddr(t *testing.T) {
	for c, want := range map[int]string{1: "A", 26: "Z", 27: "AA", 702: "ZZ", 703: "AAA", 16384: "XFD"} {
		if got := colName(c); got != want {
			t.Errorf("%d: %s", c, got)
		}
	}
	if got := addr(2, 3, 4, 28); got != "C2:AB4" {
		t.Error(got)
	}
}

func TestCheckFileMissing(t *testing.T) {
	_, err := ReadHistory(filepath.Join(t.TempDir(), "없는파일.xlsx"))
	if err == nil || !strings.Contains(err.Error(), "없는파일.xlsx") || strings.Contains(err.Error(), `\`) {
		t.Fatal(err)
	}
	if _, err := WriteResult("", t.TempDir(), nil, WriteOptions{}, time.Now()); err == nil {
		t.Fatal("빈 행을 받음")
	}
}

// 맨 앞에 번호 열이 있으면 한 칸씩 밀려 읽지 않고 거절한다.
func TestWorklogBelowRejectsNumberColumn(t *testing.T) {
	if ok, _ := worklogBelow([][]string{{"1", "46000", "x86", "구분", "세부", "작업", "", "사람", "부서"}, {"2", "46001"}}); ok {
		t.Fatal("번호 열이 있는 표를 받음")
	}
}

// 기준표 4번째 칸은 처리시간이다. 없는 표도 그대로 읽는다.
func TestRefRowsTime(t *testing.T) {
	got := refRows([][]string{
		{"분류", "내용", "작업", "처리시간"},
		{"인시던트관리", "하드웨어 교체", "OO 교체", "30"},
		{"", "장애 점검", "OO 점검", "=XLOOKUP(F3,기준표!B:B,기준표!D:D)"},
		{"", "", "OO 재점검", ""},
		{"서비스 요청관리", "OS 재설치", "OO 재설치"},     // 줄이 짧아도 된다
		{"인시던트관리", "하드웨어 교체", "OO 교체", "45"}, // 같은 행이 또 나오면 처음 값을 둔다
	})
	want := []RefRow{
		{"인시던트관리", "하드웨어 교체", "OO 교체", "30", false},
		{"인시던트관리", "장애 점검", "OO 점검", "=XLOOKUP(F3,기준표!B:B,기준표!D:D)", false},
		{"인시던트관리", "장애 점검", "OO 재점검", "", false},
		{"서비스 요청관리", "OS 재설치", "OO 재설치", "", false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	// 같은 행이 앞에는 시간이 없고 뒤에는 있으면 있는 쪽을 쓴다
	got = refRows([][]string{{"가", "나", "OO 다", ""}, {"가", "나", "OO 다", "20"}})
	if len(got) != 1 || got[0].Time != "20" {
		t.Fatalf("got %+v", got)
	}
	// 3열 표 (v0.2.0 형식)
	got = refRows([][]string{{"가", "나", "OO 다"}})
	if len(got) != 1 || got[0].Time != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestRefKeyIgnoresTime(t *testing.T) {
	a, b := RefRow{"가", "나", "OO", "30", false}, RefRow{"가", "나", "OO", "", false}
	if a.Key() != b.Key() {
		t.Fatal("시간이 다르면 다른 행으로 봄")
	}
}
