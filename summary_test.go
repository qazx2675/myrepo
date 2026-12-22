package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestParseSummarySample(t *testing.T) {
	b, err := os.ReadFile("testdata/summary_v1.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := []Incident{
		{Date: "2026-12-18", No: "REQ-1001", Title: "web01 재설치 요청", User: "홍길동", Dept: "개발1팀",
			Work: "web01 등 12대 Rocky 8.10 재설치 완료", Src: "상세"},
		{No: "REQ-1002", Src: "없음"},
	}
	for _, name := range []string{"LF", "CRLF"} {
		text := string(b)
		if name == "CRLF" {
			text = strings.ReplaceAll(text, "\n", "\r\n")
		}
		items, warns, err := ParseSummary("앞에 붙은 글\n" + text)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(warns) != 0 {
			t.Errorf("%s: 경고가 없어야 함: %v", name, warns)
		}
		if !reflect.DeepEqual(items, want) {
			t.Errorf("%s: got %+v", name, items)
		}
	}
}

func TestParseSummaryCases(t *testing.T) {
	const h = "[업무량요약 v1]\n"
	tests := []struct {
		name      string
		text      string
		wantErr   string
		wantNos   []string
		wantWarns int
		check     func(t *testing.T, items []Incident)
	}{
		{name: "헤더 없음", text: "날짜: 2026-12-18\n인시던트: REQ-1\n", wantErr: "업무량요약 v1 형식이 아닙니다"},
		{name: "빈 입력", text: "", wantErr: "업무량요약 v1 형식이 아닙니다"},
		{name: "번호 없는 블록", text: h + "날짜: 2026-12-18\n작업내용: 점검 완료\n---\n인시던트: REQ-2\n",
			wantNos: []string{"REQ-2"}, wantWarns: 1},
		{name: "번호 값이 확인 필요", text: h + "인시던트: 확인 필요\n", wantWarns: 1},
		{name: "잘못된 날짜", text: h + "날짜: 2026-02-31\n인시던트: REQ-3\n", wantNos: []string{"REQ-3"},
			check: func(t *testing.T, it []Incident) {
				if it[0].Date != "" {
					t.Errorf("날짜가 비어야 함: %q", it[0].Date)
				}
			}},
		{name: "날짜 형식 아님", text: h + "날짜: 12/18\n인시던트: REQ-3\n", wantNos: []string{"REQ-3"},
			check: func(t *testing.T, it []Incident) {
				if it[0].Date != "" {
					t.Errorf("날짜가 비어야 함: %q", it[0].Date)
				}
			}},
		{name: "값 안의 콜론과 공백", text: h + "인시던트:  REQ-4 \n작업내용: 12:30 점검 완료\n", wantNos: []string{"REQ-4"},
			check: func(t *testing.T, it []Incident) {
				if it[0].Work != "12:30 점검 완료" {
					t.Errorf("작업내용: %q", it[0].Work)
				}
			}},
		{name: "빈 블록은 무시", text: h + "---\n\n---\n인시던트: REQ-5\n---\n", wantNos: []string{"REQ-5"}},
		{name: "알 수 없는 줄 무시", text: h + "인시던트: REQ-6\n아무말\n기타: x\n", wantNos: []string{"REQ-6"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			items, warns, err := ParseSummary(tc.text)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("오류 불일치: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var nos []string
			for _, it := range items {
				nos = append(nos, it.No)
			}
			if !reflect.DeepEqual(nos, tc.wantNos) {
				t.Errorf("번호 got %v want %v", nos, tc.wantNos)
			}
			if len(warns) != tc.wantWarns {
				t.Errorf("경고 수 got %d (%v) want %d", len(warns), warns, tc.wantWarns)
			}
			if tc.check != nil {
				tc.check(t, items)
			}
		})
	}
}
