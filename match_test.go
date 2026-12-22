package main

import "testing"

func testRefs() []RefRow {
	return []RefRow{
		{"인시던트관리", "하드웨어 교체", "OO 등 OO대 OO인프라 하드웨어 교체 (OO)"},
		{"인시던트관리", "장애 점검", "OO 등 OO대 OO인프라 장애 점검 (OO)"},
		{"서비스 요청관리", "OS 재설치", "OO 등 OO대 OO인프라 OS재설치 (OO)"},
		{"서비스 요청관리", "계정 생성", "OO 등 OO대 OO인프라 계정 생성 (OO)"},
	}
}

func TestSuggest(t *testing.T) {
	refs := testRefs()
	learnedDisk := []Learned{{Work: "디스크 불량 조치 완료", Gubun: "인시던트관리", Detail: "하드웨어 교체", Template: refs[0].Template}}
	tests := []struct {
		name    string
		work    string
		hist    []HistRow
		learned []Learned
		refs    []RefRow
		wantRow int
		unsure  *bool
	}{
		{name: "기준표 단어로 제안", work: "web01 등 12대 Rocky 8.10 재설치 완료", wantRow: 2},
		{name: "빈 글", work: "", wantRow: -1},
		{name: "공백만", work: "   ", wantRow: -1},
		{name: "무관한 글", work: "감사합니다", wantRow: -1},
		{name: "학습 전에는 제안 없음", work: "디스크 불량 조치", wantRow: -1},
		{name: "학습 후 제안", work: "디스크 불량 조치", learned: learnedDisk, wantRow: 0},
		{name: "기준표에 없는 학습은 무시", work: "디스크 불량 조치",
			learned: []Learned{{Work: "디스크 불량 조치 완료", Gubun: "없는구분", Detail: "없음", Template: "OO"}}, wantRow: -1},
		{name: "양식이 다른 학습은 무시", work: "디스크 불량 조치",
			learned: []Learned{{Work: "디스크 불량 조치 완료", Gubun: "인시던트관리", Detail: "하드웨어 교체", Template: "다른 양식"}}, wantRow: -1},
		{name: "과거 이력으로 제안", work: "web02 메모리 교체 완료",
			hist: []HistRow{{"인시던트관리", "장애 점검", "web01 메모리 교체 완료", "REQ-1"}}, wantRow: 1},
		{name: "이력에 없는 행은 무시", work: "방화벽 정책 적용 완료",
			hist: []HistRow{{"없는구분", "없음", "방화벽 정책 적용 완료", "REQ-1"}}, wantRow: -1},
		{name: "학습이 이력보다 우선", work: "메모리 교체 완료",
			hist:    []HistRow{{"인시던트관리", "장애 점검", "메모리 교체 완료", "REQ-1"}},
			learned: []Learned{{Work: "메모리 교체 완료", Gubun: "인시던트관리", Detail: "하드웨어 교체", Template: refs[0].Template}}, wantRow: 0},
	}
	f := false
	tests[0].unsure = &f
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.refs
			if r == nil {
				r = refs
			}
			got := Suggest(tc.work, r, tc.hist, tc.learned)
			if got.Row != tc.wantRow {
				t.Fatalf("Row got %d (%.2f) want %d", got.Row, got.Score, tc.wantRow)
			}
			if tc.unsure != nil && got.Unsure != *tc.unsure {
				t.Errorf("Unsure got %v", got.Unsure)
			}
			if tc.wantRow >= 0 && got.Score < 0.25 {
				t.Errorf("Score %.2f", got.Score)
			}
		})
	}
}

func TestSuggestTie(t *testing.T) {
	refs := []RefRow{
		{"구분A", "서버 점검", "OO 서버 점검"},
		{"구분B", "서버 점검", "OO 서버 점검"},
	}
	got := Suggest("서버 점검 완료", refs, nil, nil)
	if got.Unsure != true || got.Row < 0 {
		t.Fatalf("동점은 추정 표시: %+v", got)
	}
	hist := []HistRow{
		{"구분B", "서버 점검", "무관한 글", "REQ-1"},
		{"구분B", "서버 점검", "다른 글", "REQ-2"},
		{"구분A", "서버 점검", "또 다른 글", "REQ-3"},
	}
	got = Suggest("서버 점검 완료", refs, hist, nil)
	if got.Row != 1 || !got.Unsure {
		t.Fatalf("이력이 많은 행이 먼저, 그래도 추정: %+v", got)
	}
}

func TestSuggestNoRefs(t *testing.T) {
	if got := Suggest("재설치 완료", nil, nil, nil); got.Row != -1 {
		t.Errorf("%+v", got)
	}
}

func TestNormalize(t *testing.T) {
	tests := []struct{ in, want string }{
		{"web01 등 12대 Rocky 8.10 재설치 완료", "등대rocky재설치완료"},
		{"OO 등 OO대 OS재설치", "등대os재설치"},
		{"10.0.0.5 점검 BOOT 설정", "점검boot설정"},
	}
	for _, tc := range tests {
		if got := normalize(tc.in); got != tc.want {
			t.Errorf("%q: got %q want %q", tc.in, got, tc.want)
		}
	}
}

func TestSuggestShortWork(t *testing.T) {
	refs := []RefRow{
		{"인시던트관리", "하드웨어 교체", "OO 등 OO대 OO인프라 하드웨어 교체 (OO)"},
		{"인시던트관리", "장애 점검", "OO 등 OO대 OO인프라 장애 점검"},
		{"서비스 요청관리", "OS 재설치", "OO 등 OO대 OO인프라 OS재설치 (OO)"},
		{"서비스 요청관리", "계정 생성", "OO 등 OO대 OO인프라 계정 생성"},
	}
	for _, c := range []struct {
		work   string
		row    int
		unsure bool
	}{
		{"web01 재설치 완료", 2, true},
		{"web01 Rocky Linux 8.10 재설치 완료", 2, false},
		{"web01 메모리 교체 완료", 0, true},
		{"web01 디스크 교체하였습니다", 0, true},
		{"web01 점검 완료", 1, true},
		{"계정 생성되었습니다", 3, false},
		{"방화벽 정책 적용 완료", -1, false},
		{"감사합니다", -1, false},
	} {
		if s := Suggest(c.work, refs, nil, nil); s.Row != c.row || s.Unsure != c.unsure {
			t.Errorf("%s: %+v, 기대 행 %d 추정 %v", c.work, s, c.row, c.unsure)
		}
	}
}
