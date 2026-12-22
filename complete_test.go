package main

import (
	"strings"
	"testing"
)

func TestComplete(t *testing.T) {
	hist := []HistRow{
		{Work: "OS 패치 완료", User: "홍길동", Dept: "개발1팀", Infra: "x86"},
		{Work: "OS 패치 완료", User: "홍길순", Dept: "개발2팀", Infra: "Storage"},
		{Work: "OS 패치 연기", User: "홍길순", Dept: "개발2팀", Infra: "Storage"},
		{Work: "OS 점검 가", User: "김철수", Dept: "운영팀", Infra: "x86"},
		{Work: "OS 점검 나", User: "김철수", Dept: "운영팀"},
		{Work: "LDAP 서버 REQ1112222 관련 변경"},
		{Work: "DNS 변경 (web01 등 12대)"},
		{Work: "web03 등 12대 서버인프라 펌웨어 업데이트 진행 (Rocky 8.10)"},
		{Work: "방화벽 정책 적용. 로그 확인"},
		{Work: "재기동 후 10.0.0.5 확인"},
		{Work: "총 3대 증설"},
		{Work: "인증서 갱신 CHG-1001 처리"},
		{Work: "볼륨 확장 web_01 db01.example.com"},
		{Work: "콘솔 접속 확인 INFRA-77 건", No: "INFRA-77"},
	}
	learned := []Learned{{Work: "하드웨어교체", Gubun: "인시던트관리", Detail: "하드웨어 교체", Template: "OO 등 OO대 OO인프라 하드웨어 교체 (OO)"}}
	cfg := defaultSettings()
	cfg.Phrases = []string{"OS 패치 진행", "계정 생성 완료", "콘솔 연결 (web99)"}
	cfg.Infra = []string{"서버", "Storage-A", "네트워크"}
	noPhrase, noHist := cfg, cfg
	noPhrase.UsePhrases, noHist.UseHistory = false, false
	both, onlyPhrase, onlyHist := NewCompleter(cfg, hist, learned), NewCompleter(noHist, hist, learned), NewCompleter(noPhrase, hist, learned)

	for _, c := range []struct {
		name        string
		c           *Completer
		field, text string
		want        string
	}{
		{"문구가 기록보다 먼저", both, "work", "OS 패", "치 진행"},
		{"대소문자 무시", both, "work", "os 패", "치 진행"},
		{"문구 끔: 많이 쓴 문장", onlyHist, "work", "OS 패", "치 완료"},
		{"횟수가 같으면 최근", onlyHist, "work", "OS 점", "검 나"},
		{"기록 끔", onlyPhrase, "work", "OS 점", ""},
		{"기록 끔: 문구는 나옴", onlyPhrase, "work", "OS 패", "치 진행"},
		{"뒤 공백", both, "work", "OS 패치 ", ""},
		{"빈 글", both, "work", "", ""},
		{"공백만", both, "work", "  ", ""},
		{"정확히 같음", both, "work", "OS 패치 진행", ""},
		{"기록과 정확히 같음", onlyHist, "work", "OS 패치 연기", ""},
		{"없는 글", both, "work", "쿠버네", ""},
		{"문장 끝 뒤", both, "work", "작업 완료. OS 패", "치 진행"},
		{"괄호 뒤", both, "work", "작업 (OS 패", "치 진행"},
		{"호스트와 대수 뒤", both, "work", "web07 등 2대 서버인프라 펌", "웨어 업데이트 진행 (Rocky 8.10)"},
		{"마지막 낱말: 문구는 한 글자부터", both, "work", "web07 계", "정 생성 완료"},
		{"마지막 낱말: 기록은 두 글자부터", both, "work", "신규 재기", "동"},
		{"마지막 낱말: 기록 한 글자는 안 됨", both, "work", "신규 재", ""},
		{"마지막 낱말: 학습한 낱말", both, "work", "신규 하드", "웨어"},
		{"문장의 나머지", both, "work", "방화벽 정", "책 적용. 로그 확인"},
		{"인시던트번호 앞에서 자름", both, "work", "LDAP", " 서버"},
		{"호스트 앞에서 자르고 괄호 정리", both, "work", "DNS", " 변경"},
		{"IP 앞에서 자름", both, "work", "재기동", " 후"},
		{"다른 번호 앞에서 자름", both, "work", "인증서", " 갱신"},
		{"밑줄 호스트 앞에서 자름", both, "work", "볼륨", " 확장"},
		{"그 줄의 번호 앞에서 자름", both, "work", "콘솔 접", "속 확인"},
		{"문구는 사용자가 적은 그대로", both, "work", "콘솔 연", "결 (web99)"},
		{"인프라: 설정 목록 먼저", both, "infra", "st", "orage-A"},
		{"인프라: 과거 값", both, "infra", "x", "86"},
		{"인프라: 기록 끔", onlyPhrase, "infra", "x", ""},
		{"인프라: 정확히 같음", both, "infra", "서버", ""},
		{"요청자", both, "user", "홍길", "순"},
		{"부서", both, "dept", "개발", "2팀"},
		{"요청자는 낱말로 나누지 않음", both, "user", "담당 홍길", ""},
		{"요청자: 기록 끔", onlyPhrase, "user", "홍", ""},
		{"모르는 칸", both, "date", "20", ""},
	} {
		if got := c.c.Complete(c.field, c.text); got != c.want {
			t.Errorf("%s: %q → %q, 기대 %q", c.name, c.text, got, c.want)
		}
	}
	if got := NewCompleter(Settings{UsePhrases: true, UseHistory: true}, nil, nil).Complete("work", "가"); got != "" {
		t.Errorf("자료 없음 = %q", got)
	}
}

// 과거 문장의 어디까지 입력했든 식별자는 나오지 않는다.
func TestCompleteNeverLeaks(t *testing.T) {
	bad := []string{"web", "db0", "10.0", "REQ", "req", "CHG", "12대", "3대", "example", "@", "010", "7777"}
	works := []string{
		"서버 점검 web01 확인", "서버점검(web-a1,web-a2)", "점검 대상 db01~db09 총 12대 완료", "주소 10.0.0.5/24 변경", "REQ1112222건 처리", "완료req-1112222",
		"CHG-1001 반영", "담당 hong@example.com 전달", "연락 010-1234-5678 통화", "자산 777788 교체", "링크 https://example.com/a 참고", "web_01 재기동", "서버 3 대 증설", "VM 12대를 이관",
	}
	var hist []HistRow
	for _, w := range works {
		hist = append(hist, HistRow{Work: w, No: "REQ1112222"})
	}
	c := NewCompleter(defaultSettings(), hist, nil)
	for _, w := range works {
		rs := []rune(w)
		for a := range rs {
			for b := a + 1; b <= len(rs); b++ {
				typed := string(rs[a:b])
				rest := c.Complete("work", typed)
				for _, x := range bad {
					if strings.Contains(rest, x) {
						t.Fatalf("%q → %q 에 식별자가 있음", typed, rest)
					}
				}
			}
		}
	}
}

func TestServerComplete(t *testing.T) {
	s, st, _ := newTestServer(t)
	st.SaveHistory("a", "2026-12-20 09:00", []HistRow{{Work: "OS 패치 완료", User: "홍길동"}})
	rest := func(field, text string) any {
		return post(t, s, "/api/complete", map[string]string{"field": field, "text": text}, 200)["rest"]
	}
	if rest("work", "OS 패") != "치 완료" || rest("user", "홍") != "길동" || rest("work", "없음") != "" {
		t.Error("완성 결과가 틀림")
	}
	post(t, s, "/api/settings", map[string]any{"target": 450, "phrases": []string{"OS 패치 진행"}, "usePhrases": true, "useHistory": false}, 200)
	if rest("work", "OS 패") != "치 진행" || rest("user", "홍") != "" {
		t.Error("설정이 바로 반영되지 않음")
	}
	post(t, s, "/api/complete", map[string]string{"field": "x", "text": "a"}, 400)
}
