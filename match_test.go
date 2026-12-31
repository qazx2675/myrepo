package main

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func testRefs() []RefRow {
	return []RefRow{
		{"인시던트관리", "하드웨어 교체", "OO 등 OO대 OO인프라 하드웨어 교체 (OO)", "", false},
		{"인시던트관리", "장애 점검", "OO 등 OO대 OO인프라 장애 점검 (OO)", "", false},
		{"서비스 요청관리", "OS 재설치", "OO 등 OO대 OO인프라 OS재설치 (OO)", "", false},
		{"서비스 요청관리", "계정 생성", "OO 등 OO대 OO인프라 계정 생성 (OO)", "", false},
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
			hist: []HistRow{{Gubun: "인시던트관리", Detail: "장애 점검", Work: "web01 메모리 교체 완료", No: "REQ-1"}}, wantRow: 1},
		{name: "이력에 없는 행은 무시", work: "방화벽 정책 적용 완료",
			hist: []HistRow{{Gubun: "없는구분", Detail: "없음", Work: "방화벽 정책 적용 완료", No: "REQ-1"}}, wantRow: -1},
		{name: "학습이 이력보다 우선", work: "메모리 교체 완료",
			hist:    []HistRow{{Gubun: "인시던트관리", Detail: "장애 점검", Work: "메모리 교체 완료", No: "REQ-1"}},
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
		{"구분A", "서버 점검", "OO 서버 점검", "", false},
		{"구분B", "서버 점검", "OO 서버 점검", "", false},
	}
	got := Suggest("서버 점검 완료", refs, nil, nil)
	if got.Unsure != true || got.Row < 0 {
		t.Fatalf("동점은 추정 표시: %+v", got)
	}
	hist := []HistRow{
		{Gubun: "구분B", Detail: "서버 점검", Work: "무관한 글", No: "REQ-1"},
		{Gubun: "구분B", Detail: "서버 점검", Work: "다른 글", No: "REQ-2"},
		{Gubun: "구분A", Detail: "서버 점검", Work: "또 다른 글", No: "REQ-3"},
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
		{"인시던트관리", "하드웨어 교체", "OO 등 OO대 OO인프라 하드웨어 교체 (OO)", "", false},
		{"인시던트관리", "장애 점검", "OO 등 OO대 OO인프라 장애 점검", "", false},
		{"서비스 요청관리", "OS 재설치", "OO 등 OO대 OO인프라 OS재설치 (OO)", "", false},
		{"서비스 요청관리", "계정 생성", "OO 등 OO대 OO인프라 계정 생성", "", false},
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

func TestNormalizeIdempotent(t *testing.T) {
	for _, in := range []string{
		"web01 등 12대 Rocky 8.10 재설치 완료", "ㅇ,ㅇ 점검", "ㅇ OO ㅇ 점검", "O.O vO.O 패치", "REQ1112222 관련 web01 점검",
		"10.0.0.5 점검 BOOT 설정", "", "ㅇ ㅇㅇ ㅇ", "○ 점검 ○", "OO ㅇ,ㅇ",
	} {
		once := normalize(in)
		if twice := normalize(once); twice != once {
			t.Errorf("%q: %q 다시 정규화하면 %q", in, once, twice)
		}
	}
}

func TestNormalizeIncidentNumber(t *testing.T) {
	for _, in := range []string{"REQ1112222 관련 web01 서버 재기동 요청", "REQ1112222 관련 요청", "REQ1112222건 처리", "REQ-1001 건 처리", "req1112222의 점검"} {
		if got := normalize(in); strings.Contains(got, "req") {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestMatcherLongText(t *testing.T) {
	refs := testRefs()
	line := "web01 서버 OS 재설치 요청드립니다."
	long := "안녕하세요.\nREQ1112222 관련 요청입니다.\n" + line + "\n감사합니다.\n수고하세요"
	want, _ := NewMatcher(refs, nil, nil).Suggest(line)
	got, text := NewMatcher(refs, nil, nil).Suggest(long)
	if want.Row < 0 || got.Row != want.Row {
		t.Fatalf("긴 글 %+v, 한 줄 %+v", got, want)
	}
	if strings.Contains(text, "req") || !strings.Contains(text, "재설치") {
		t.Errorf("이긴 줄의 정규화한 글: %q", text)
	}
	if s, text := NewMatcher(refs, nil, nil).Suggest("안녕하세요.\n감사합니다."); s.Row != -1 || text != "" {
		t.Errorf("인사말만: %+v %q", s, text)
	}
	if s, _ := NewMatcher(refs, nil, nil).Suggest(""); s.Row != -1 {
		t.Errorf("빈 글: %+v", s)
	}
}

func TestMatcherShortSegmentCannotWin(t *testing.T) {
	refs := []RefRow{{"가", "교체", "OO 교체", "", false}, {"나", "재설치", "OO 재설치 완료", "", false}}
	// "교체" 한 줄은 글자쌍이 1개라 이길 수 없다
	s, _ := NewMatcher(refs, nil, nil).Suggest("교체\nweb01 서버 재설치 완료 요청")
	if s.Row != 1 {
		t.Errorf("%+v", s)
	}
}

func TestMatcherDifferentRowsUnsure(t *testing.T) {
	refs := testRefs()
	s, _ := NewMatcher(refs, nil, nil).Suggest("web01 서버 OS 재설치 요청\n계정 생성 요청")
	if s.Row < 0 || !s.Unsure {
		t.Errorf("다른 행을 비슷하게 가리키면 추정: %+v", s)
	}
}

func TestSplitSegments(t *testing.T) {
	got := splitSegments("Rocky 8.10 설치.완료\r\n10.0.0.5 점검! 끝? 네.")
	want := []string{"Rocky 8.10 설치", "완료", "10.0.0.5 점검", "끝", "네"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%q", got)
	}
	if n := len(splitSegments(strings.Repeat("가나다.\n", 300))); n != maxSegments {
		t.Errorf("최대 %d줄: %d", maxSegments, n)
	}
	if got := splitSegments("LDAP 변경 요청드립니다 OS 패치도 해 주세요 감사합니다"); len(got) != 3 {
		t.Errorf("마침표 없는 글: %q", got)
	}
}

func TestMatcherConcurrent(t *testing.T) {
	m := NewMatcher(testRefs(), []HistRow{{Gubun: "인시던트관리", Detail: "장애 점검", Work: "web01 메모리 교체 완료", No: "REQ1112222"}}, nil)
	want, wt := m.Suggest("안녕하세요.\nweb02 서버 OS 재설치 요청\n감사합니다")
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if s, tx := m.Suggest("안녕하세요.\nweb02 서버 OS 재설치 요청\n감사합니다"); s != want || tx != wt {
					t.Errorf("결과가 달라짐: %+v %q", s, tx)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func BenchmarkMatcher(b *testing.B) {
	refs := make([]RefRow, 100)
	for i := range refs {
		refs[i] = RefRow{fmt.Sprintf("구분%d", i%5), fmt.Sprintf("작업%d 점검 교체 설치", i), fmt.Sprintf("OO 등 OO대 작업%d 점검 (OO)", i), "", false}
	}
	hist := make([]HistRow, 5000)
	for i := range hist {
		r := refs[i%100]
		hist[i] = HistRow{Gubun: r.Gubun, Detail: r.Detail, Work: fmt.Sprintf("web%02d 서버 작업%d 점검 후 교체 완료 %d", i%90, i%100, i), No: "REQ1112222"}
	}
	details := make([]string, 50)
	for i := range details {
		details[i] = fmt.Sprintf("안녕하세요.\nREQ11122%02d 관련 요청입니다.\nweb%02d 서버 작업%d 점검 및 교체 부탁드립니다.\n다음 주 월요일 오전 작업 가능한지 확인 부탁드립니다.\n감사합니다.", i, i, i*2)
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		m := NewMatcher(refs, hist, nil)
		for _, d := range details {
			m.Suggest(d)
		}
	}
}
