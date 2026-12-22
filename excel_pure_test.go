package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestFindHeader(t *testing.T) {
	grid := [][]string{
		{"2026년 업무량", "", "", ""},
		{" 구분 ", "구분\n(인시던트)", "세부 내용", "구분"},
	}
	row, cols, _ := findHeader(grid, []string{colGubun, colNo, colDetail})
	if row != 1 || !reflect.DeepEqual(cols, map[string]int{colGubun: 0, colNo: 1, colDetail: 2}) {
		t.Fatalf("row=%d cols=%v", row, cols)
	}
	row, _, missing := findHeader(grid, []string{colGubun, colNo, colUser, colDept})
	if row != -1 || !reflect.DeepEqual(missing, []string{colUser, colDept}) {
		t.Fatalf("row=%d missing=%v", row, missing)
	}
	if _, cols, _ := findHeader([][]string{{"구분（인시던트）"}}, []string{colNo}); cols == nil {
		t.Fatal("전각 괄호 제목을 찾지 못함")
	}
}

func TestHeaderErrorHidesFolder(t *testing.T) {
	msg := headerError(`C:\비밀폴더\과거.xlsx`, []string{colUser, colDept}).Error()
	if strings.Contains(msg, "비밀폴더") || !strings.Contains(msg, "과거.xlsx") || !strings.Contains(msg, "요청자, 부서") {
		t.Fatal(msg)
	}
}

func TestRefRows(t *testing.T) {
	got := refRows([][]string{
		{"인시던트관리", "하드웨어 교체", "OO 교체"},
		{"", "", ""},
		{"", "장애 점검", "OO 점검"},
		{"", "", "OO 재점검"},
		{"구분", "세부내용", "작업내용"},
		{"서비스 요청관리", "", ""},
		{"", "OS 재설치", "OO 재설치"},
		{"서비스 요청관리", "OS 재설치 ", "OO 재설치"},
	})
	want := []RefRow{
		{"인시던트관리", "하드웨어 교체", "OO 교체"},
		{"인시던트관리", "장애 점검", "OO 점검"},
		{"인시던트관리", "장애 점검", "OO 재점검"},
		{"서비스 요청관리", "OS 재설치", "OO 재설치"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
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
		"BOOT 설정": false, "OOM 조치": false, "web01": false, "": false,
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
	if _, err := WriteResult("", t.TempDir(), nil, time.Now()); err == nil {
		t.Fatal("빈 행을 받음")
	}
}
