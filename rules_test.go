package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func mixRefs() []RefRow {
	return []RefRow{
		{"서비스 요청관리", "OS 패치", "OO 등 OO대 OO인프라 OS 패치 적용", "", false},
		{"서비스 요청관리", "LDAP 변경", "OO 등 OO대 OO인프라 LDAP 설정 변경", "", false},
		{"인시던트관리", "장애 점검", "OO 등 OO대 OO인프라 장애 점검", "", false},
		{"인시던트관리", "하드웨어 교체", "OO 등 OO대 OO인프라 하드웨어 교체 (OO)", "", false},
	}
}

const (
	rowPatch = iota
	rowLDAP
	rowCheck
	rowHW
)

const equalMix = "안녕하세요.\nweb01 서버 OS 패치 요청드립니다.\nweb01 서버 LDAP 변경 요청드립니다.\n감사합니다."

func TestRank(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		name, text string
		row        int
		unsure     *bool
	}{
		{"패치가 많음", "OS 패치 요청드립니다.\n패치 대상은 web01 입니다.\nOS 패치 후 재기동 필요합니다.\nLDAP 도 확인 부탁드립니다.", rowPatch, &no},
		{"LDAP 가 많음", "LDAP 변경 요청드립니다.\nLDAP 서버 주소 변경 건입니다.\nLDAP 설정 변경 후 로그인 확인 바랍니다.\n패치 여부도 알려 주세요.", rowLDAP, &no},
		{"똑같이 섞임", equalMix, rowPatch, &yes},
		{"한 문장에 섞임", "web01 OS 패치 및 LDAP 변경 요청", rowPatch, &yes},
		{"인사말과 서명", "안녕하세요. LDAP 운영팀 홍길동입니다.\n감사합니다.\nOS 패치 담당 홍길동 책임 드림\nTel. 010-1234-5678", -1, nil},
		{"닫는 인사 뒤의 서명", "장애 점검 요청드립니다.\n감사합니다.\nLDAP 변경 파트\n홍길동", rowCheck, &no},
		{"닫는 인사 뒤의 추가 요청", "잘 지내시죠.\nweb01 상태 문의드립니다.\n감사합니다.\n추가로 LDAP 변경 부탁드립니다.", rowLDAP, &no},
		{"식별자", "REQ1112222\nldap01.example.com\nldap-change@example.com\n10.0.0.5\npatch_01", -1, nil},
		{"같은 말의 반복은 이기지 못함", strings.Repeat("패치 패치 패치 확인\n", 30) + "패치 여부, 패치 일정, 패치 목록\nLDAP 변경 요청", rowLDAP, nil},
		{"조사가 붙은 영문", "LDAP를 변경해 주세요", rowLDAP, &no},
		{"다른 영문 낱말 안", "LDAPSEARCH 문의드립니다", -1, nil},
	} {
		s, _ := NewMatcher(mixRefs(), nil, nil).Suggest(c.text)
		if s.Row != c.row || c.unsure != nil && s.Unsure != *c.unsure {
			t.Errorf("%s: %+v, 기대 행 %d", c.name, s, c.row)
		}
	}

	m := NewMatcher(mixRefs(), nil, nil)
	got := m.Rank(equalMix)
	if len(got) < 2 || got[0].Row != rowPatch || got[1].Row != rowLDAP {
		t.Fatalf("후보 = %+v", got)
	}
	for i, c := range got {
		if c.Points < 0 || c.Points > 100 || c.Base != c.Points || c.Why == nil || i > 0 && c.Points > got[i-1].Points {
			t.Errorf("점수 = %+v", got)
		}
	}
	if got := m.Rank(""); got == nil || len(got) != 0 {
		t.Errorf("빈 글 = %#v", got)
	}
	many := make([]RefRow, 12)
	for i := range many {
		many[i] = RefRow{"구분", fmt.Sprintf("장애 점검 %c", '가'+i), "OO 장애 점검", "", false}
	}
	if n := len(NewMatcher(many, nil, nil).Rank("장애 점검 요청")); n != maxCandidates {
		t.Errorf("후보 %d개", n)
	}
}

// 점수가 앞서는 순서: 학습 > 과거 > 낱말. 많이 나온 행이라고 이기지 않는다.
func TestRankSources(t *testing.T) {
	refs := mixRefs()
	text := "공유 폴더 권한 부여 요청"
	past := HistRow{Gubun: "인시던트관리", Detail: "장애 점검", Work: text}
	learned := Learned{Work: normalize(text), Gubun: refs[rowHW].Gubun, Detail: refs[rowHW].Detail, Template: refs[rowHW].Template}
	p := NewMatcher(refs, []HistRow{past}, nil).Rank(text)
	l := NewMatcher(refs, []HistRow{past}, []Learned{learned}).Rank(text)
	word := NewMatcher(refs, nil, nil).Rank("장애 점검")
	if len(p) == 0 || p[0].Row != rowCheck || len(l) != 2 || l[0].Row != rowHW || word[0].Points >= p[0].Points || p[0].Points >= l[0].Points {
		t.Errorf("낱말 %+v\n과거 %+v\n학습 %+v", word, p, l)
	}

	var hist []HistRow
	for i := range 3000 {
		hist = append(hist, HistRow{Gubun: "인시던트관리", Detail: "하드웨어 교체", Work: fmt.Sprintf("서버 %c%c 부품 교체 작업 요청 처리", '가'+i%60, '나'+i/60)})
	}
	hist = append(hist, HistRow{Gubun: "서비스 요청관리", Detail: "LDAP 변경", Work: "인증 서버 주소 수정"})
	m := NewMatcher(refs, hist, nil)
	for _, text := range []string{"LDAP 변경 작업 요청", "인증 서버 주소 수정 요청", "장애 점검 작업 요청"} {
		if s, _ := m.Suggest(text); s.Row == rowHW || s.Row < 0 {
			t.Errorf("%s: 많이 나온 행이 이김 %+v", text, m.Rank(text))
		}
	}
	// 같은 문장의 이름표가 서로 다르면 그 문장에 많이 붙은 쪽이 먼저다. 다른 문장의 수는 세지 않는다
	hist = []HistRow{past}
	for i := range 20 {
		hist = append(hist, HistRow{Gubun: "인시던트관리", Detail: "하드웨어 교체", Work: text},
			HistRow{Gubun: "인시던트관리", Detail: "장애 점검", Work: fmt.Sprintf("다른 작업 %c", '가'+i)}, HistRow{Gubun: "인시던트관리", Detail: "장애 점검", Work: fmt.Sprintf("또 다른 작업 %c", '가'+i)})
	}
	if s, _ := NewMatcher(refs, hist, nil).Suggest(text); s.Row != rowHW {
		t.Errorf("이름표가 섞인 문장: %+v", s)
	}
	// 한쪽만 학습했어도 똑같이 섞인 인시던트는 추정이다
	if s, _ := NewMatcher(refs, nil, []Learned{{Work: normalize("web01 서버 OS 패치 요청드립니다"), Gubun: refs[rowPatch].Gubun, Detail: refs[rowPatch].Detail, Template: refs[rowPatch].Template}}).Suggest(equalMix); s.Row != rowPatch || !s.Unsure {
		t.Errorf("한쪽만 학습: %+v", s)
	}
	// 띄어쓰기가 다른 구분·세부내용도 같은 행으로 본다
	hist = []HistRow{{Gubun: "서비스요청관리", Detail: "ldap변경", Work: text}}
	if s, _ := NewMatcher(refs, hist, nil).Suggest(text); s.Row != rowLDAP {
		t.Errorf("띄어쓰기: %+v", s)
	}
}

func TestWeights(t *testing.T) {
	refs := mixRefs()
	rank := func(hist []HistRow, text string, w ...Weight) Suggestion {
		s, _ := NewMatcher(refs, hist, nil, w...).Suggest(text)
		return s
	}
	for _, w := range []string{"LDAP", "ldap", " Ldap "} {
		if s := rank(nil, equalMix, Weight{w, 3}); s.Row != rowLDAP || s.Unsure {
			t.Errorf("%q 3: %+v", w, s)
		}
	}
	if s := rank(nil, equalMix, Weight{"패치", 3}); s.Row != rowPatch || s.Unsure {
		t.Errorf("패치 3: %+v", s)
	}
	if s := rank(nil, "LDAP를 변경, OS 패치 요청", Weight{"LDAP", 3}); s.Row != rowLDAP {
		t.Errorf("조사가 붙은 낱말: %+v", s)
	}
	if s := rank(nil, "LDAP 문의드립니다", Weight{"LDAP", 0}); s.Row != -1 {
		t.Errorf("LDAP 0: %+v", s)
	}
	if s := rank(nil, equalMix, Weight{"패치", 0}, Weight{"OS", 0}); s.Row != rowLDAP {
		t.Errorf("패치 0: %+v", s)
	}
	// 과거와 비슷한 정도에도 곱한다
	hist := []HistRow{
		{Gubun: "인시던트관리", Detail: "장애 점검", Work: "방화벽 정책 등록 처리"},
		{Gubun: "인시던트관리", Detail: "하드웨어 교체", Work: "백업 정책 등록 처리"},
	}
	text := "방화벽 백업 정책 등록 처리"
	if s := rank(hist, text, Weight{"백업", 4}); s.Row != rowHW {
		t.Errorf("백업 4: %+v", s)
	}
	if s := rank(hist, text, Weight{"방화벽", 4}); s.Row != rowCheck {
		t.Errorf("방화벽 4: %+v", s)
	}
	// AD 는 ADD, LOAD 와 맞지 않는다
	adRefs := []RefRow{{"가", "AD 변경", "OO AD 변경", "", false}, {"가", "디스크 증설", "OO 디스크 증설", "", false}}
	m := NewMatcher(adRefs, nil, nil, Weight{"AD", 10})
	if s, _ := m.Suggest("ADD 디스크 증설, LOAD 확인 요청"); s.Row != 1 {
		t.Errorf("AD 와 ADD: %+v", s)
	}
	if s, _ := m.Suggest("AD를 변경하고 디스크 증설 요청"); s.Row != 0 {
		t.Errorf("AD를: %+v", s)
	}
}

func rule(points int, mode, gubun, detail string, words ...string) Rule {
	return Rule{On: true, Words: words, Mode: mode, Gubun: gubun, Detail: detail, Points: points}
}

func TestRules(t *testing.T) {
	refs := mixRefs()
	m := NewMatcher(refs, nil, nil)
	const svc = "서비스 요청관리"
	base := map[int]int{}
	for _, c := range m.Rank(equalMix) {
		base[c.Row] = c.Points
	}
	run := func(text string, cfg Settings) (Analysis, map[int]Candidate) {
		a := RankWith(m, cfg, text)
		by := map[int]Candidate{}
		for i, c := range a.Candidates {
			by[c.Row] = c
			if i > 0 && c.Points > a.Candidates[i-1].Points {
				t.Errorf("순서가 틀림: %+v", a.Candidates)
			}
		}
		if a.Suggestion.Row >= 0 && a.Suggestion.Row != a.Candidates[0].Row {
			t.Errorf("1위와 제안이 다름: %+v", a)
		}
		return a, by
	}

	// 내리면 순위가 바뀌고, 이유가 남는다
	a, by := run(equalMix, Settings{Rules: []Rule{rule(-30, ruleAny, svc, "OS 패치", "없는말", "ldap")}})
	want := Candidate{Row: rowPatch, Points: base[rowPatch] - 30, Base: base[rowPatch], Why: []RuleHit{{[]string{"ldap"}, -30}}}
	if a.Suggestion.Row != rowLDAP || a.Suggestion.Unsure || !reflect.DeepEqual(by[rowPatch], want) || len(by[rowLDAP].Why) != 0 || by[rowLDAP].Why == nil {
		t.Errorf("감소 = %+v", a)
	}
	// 올리면 앞선다. 낱말 근거가 없던 항목도 후보가 된다
	if a, _ := run(equalMix, Settings{Rules: []Rule{rule(15, ruleAny, svc, "LDAP 변경", "web01")}}); a.Suggestion.Row != rowLDAP || a.Suggestion.Unsure {
		t.Errorf("증가 = %+v", a)
	}
	if a, by := run(equalMix, Settings{Rules: []Rule{rule(90, ruleAny, "인시던트관리", "하드웨어 교체", "web01")}}); a.Suggestion.Row != rowHW || by[rowHW].Base != 0 || by[rowHW].Points != 90 {
		t.Errorf("근거 없는 항목 증가 = %+v", a)
	}
	// 가까워지면 추정이 된다
	if a, _ := run("LDAP 변경 요청", Settings{Rules: []Rule{rule(m.Rank("LDAP 변경 요청")[0].Points-2, ruleAny, svc, "OS 패치", "LDAP")}}); a.Suggestion.Row != rowLDAP || !a.Suggestion.Unsure {
		t.Errorf("비슷한 점수 = %+v", a)
	}
	// 하나라도 / 모두, 끈 조건
	for _, c := range []struct {
		name  string
		r     Rule
		moved bool
	}{
		{"any 하나", rule(-30, ruleAny, svc, "OS 패치", "없음", "LDAP"), true},
		{"all 하나만", rule(-30, ruleAll, svc, "OS 패치", "없음", "LDAP"), false},
		{"all 모두", rule(-30, ruleAll, svc, "OS 패치", "web01", "LDAP"), true},
		{"끔", Rule{Words: []string{"LDAP"}, Mode: ruleAny, Gubun: svc, Detail: "OS 패치", Points: -30}, false},
		{"없는 항목", rule(-30, ruleAny, svc, "없는 세부", "LDAP"), false},
		{"없는 구분", rule(-30, ruleAny, "없는 구분", "", "LDAP"), false},
		{"낱말 가운데의 문자열", rule(-30, ruleAny, svc, "OS 패치", "DA"), true}, // 가중치와 달리 단순한 문자열 찾기다
		{"원문의 식별자", rule(-30, ruleAny, svc, "OS 패치", "eb01 서"), true},
	} {
		_, by := run(equalMix, Settings{Rules: []Rule{c.r}})
		if got := by[rowPatch].Points != base[rowPatch]; got != c.moved {
			t.Errorf("%s: %+v", c.name, by[rowPatch])
		}
	}
	// 구분 전체, 여러 조건의 합
	_, by = run(equalMix, Settings{Rules: []Rule{rule(-10, ruleAny, svc, "", "web01"), rule(-5, ruleAny, svc, "LDAP 변경", "LDAP")}})
	if by[rowPatch].Points != base[rowPatch]-10 || by[rowLDAP].Points != base[rowLDAP]-15 || len(by[rowLDAP].Why) != 2 {
		t.Errorf("구분 전체와 합 = %+v", by)
	}
	// 0~100 을 넘지 않는다
	a, by = run(equalMix, Settings{Rules: []Rule{rule(100, ruleAny, svc, "OS 패치", "web01"), rule(100, ruleAny, svc, "LDAP 변경", "web01")}})
	if by[rowPatch].Points != 100 || by[rowLDAP].Points != 100 || !a.Suggestion.Unsure {
		t.Errorf("최대 = %+v", a)
	}
	// 크게 내려간 항목도 이유와 함께 목록에 남는다. 모두 내려가면 고르지 않는다
	if a, by := run(equalMix, Settings{Rules: []Rule{rule(-70, ruleAny, svc, "OS 패치", "LDAP")}}); a.Suggestion.Row != rowLDAP || len(by[rowPatch].Why) != 1 || by[rowPatch].Base != base[rowPatch] {
		t.Errorf("크게 내림 = %+v", a)
	}
	if a, _ := run(equalMix, Settings{Rules: []Rule{rule(-100, ruleAny, svc, "", "web01")}}); a.Suggestion.Row != -1 || len(a.Candidates) != 2 || a.Work != "" {
		t.Errorf("모두 내림 = %+v", a)
	}
	// 저장하지 않은 설정으로 시험해도 원래 제안기는 그대로다
	if !reflect.DeepEqual(m.Rank(equalMix), NewMatcher(refs, nil, nil).Rank(equalMix)) {
		t.Error("RankWith 가 제안기를 바꿈")
	}
}

func TestIgnore(t *testing.T) {
	m := NewMatcher(mixRefs(), nil, nil)
	text := "OS 패치 요청\nhttp 접속 주소 portal.LDAP.example 참고\nLDAP 운영 센터 공지"
	r := []Rule{rule(-50, ruleAny, "서비스 요청관리", "OS 패치", "ldap")}
	if a := RankWith(m, Settings{Rules: r}, text); len(a.Candidates) > 0 && a.Candidates[0].Row == rowPatch {
		t.Fatalf("도메인의 LDAP 로 감소해야 함: %+v", a)
	}
	// 긴 것부터 지운다. ".example" 을 먼저 지우면 도메인이 남는다
	cfg := Settings{Rules: r, Ignore: []string{".example", "ldap 운영 센터 공지", "Portal.ldap.EXAMPLE"}}
	if a := RankWith(m, cfg, text); a.Suggestion.Row != rowPatch || len(a.Candidates[0].Why) != 0 || strings.Contains(a.Work, "ldap") {
		t.Errorf("무시 뒤 = %+v", a)
	}
	for _, c := range []struct{ in, out string }{
		{"가AbC나abc", "가 나 "}, {"abcabc", "  "}, {"İabcİ", "İ İ"}, {"없음", "없음"}, {"", ""},
	} {
		if got := removeWords(c.in, foldedByLength([]string{"ABC", ""})); got != c.out {
			t.Errorf("%q: %q", c.in, got)
		}
	}
}

func TestSettingsScoring(t *testing.T) {
	ok := Settings{Target: 450,
		Weights: []Weight{{" LDAP ", 3}, {"패치", 0.5}, {"", 9}, {"AD", 0}, {"L4", 10}},
		Rules:   []Rule{{On: false, Words: []string{" ldap ", "LDAP", "", "a  b"}, Gubun: " 구분 ", Detail: " ", Points: -100}},
		Ignore:  []string{" example.com ", "", "example.com"},
	}
	got, err := NormalizeSettings(ok)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Weights, []Weight{{"LDAP", 3}, {"패치", 0.5}, {"AD", 0}, {"L4", 10}}) {
		t.Errorf("weights = %+v", got.Weights)
	}
	if !reflect.DeepEqual(got.Rules, []Rule{{Words: []string{"ldap", "a  b"}, Mode: ruleAny, Gubun: "구분", Points: -100}}) {
		t.Errorf("rules = %+v", got.Rules)
	}
	if !reflect.DeepEqual(got.Ignore, []string{"example.com"}) {
		t.Errorf("ignore = %+v", got.Ignore)
	}

	base := rule(-10, ruleAny, "구분", "", "a")
	edit := func(fn func(*Rule)) Settings {
		r := base
		fn(&r)
		return Settings{Target: 450, Rules: []Rule{r}}
	}
	numbered := func(n int) (w []Weight, r []Rule, s []string) {
		for i := range n {
			word := "낱말" + strings.Repeat("가", i%40) + string(rune('나'+i))
			w, r, s = append(w, Weight{word, 1}), append(r, base), append(s, word)
		}
		return
	}
	w201, _, s201 := numbered(201)
	_, r301, _ := numbered(301)
	for name, s := range map[string]Settings{
		"가중치 음수":      {Target: 450, Weights: []Weight{{"a가", -0.1}}},
		"가중치 11":      {Target: 450, Weights: []Weight{{"LDAP", 11}}},
		"가중치 51자":     {Target: 450, Weights: []Weight{{strings.Repeat("가", 51), 1}}},
		"가중치 중복":      {Target: 450, Weights: []Weight{{"LDAP", 1}, {"ldap", 2}}},
		"가중치 201개":    {Target: 450, Weights: w201},
		"가중치 숫자만":     {Target: 450, Weights: []Weight{{"8.10", 1}}},
		"무시 201개":     {Target: 450, Ignore: s201},
		"무시 101자":     {Target: 450, Ignore: []string{strings.Repeat("a", 101)}},
		"조건 301개":     {Target: 450, Rules: r301},
		"조건 점수 0":     edit(func(r *Rule) { r.Points = 0 }),
		"조건 점수 101":   edit(func(r *Rule) { r.Points = 101 }),
		"조건 점수 -101":  edit(func(r *Rule) { r.Points = -101 }),
		"조건 방식":       edit(func(r *Rule) { r.Mode = "none" }),
		"조건 구분 없음":    edit(func(r *Rule) { r.Gubun = " " }),
		"조건 문자열 없음":   edit(func(r *Rule) { r.Words = []string{" "} }),
		"조건 문자열 11개":  edit(func(r *Rule) { r.Words = s201[:11] }),
		"조건 문자열 101자": edit(func(r *Rule) { r.Words = []string{strings.Repeat("a", 101)} }),
	} {
		_, err := NormalizeSettings(s)
		if err == nil || !strings.ContainsFunc(err.Error(), isHangul) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := NormalizeSettings(Settings{Target: 450, Weights: w201[:200], Rules: r301[:300], Ignore: s201[:200]}); err != nil {
		t.Error(err)
	}

	// 옛 파일에는 이 항목들이 없다
	p := filepath.Join(t.TempDir(), "worklog-data.json")
	os.WriteFile(p, []byte(`{"settings":{"target":300,"timeFormula":"","infra":["서버"],"phrases":[],"usePhrases":true,"useHistory":true}}`), 0o600)
	st, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []Settings{st.Snapshot().Cfg(), defaultSettings(), {}} {
		c, _ := json.Marshal(Data{Settings: &c}.Cfg())
		if strings.Contains(string(c), "null") || !strings.Contains(string(c), `"weights":[],"rules":[],"ignore":[]`) {
			t.Errorf("JSON = %s", c)
		}
	}
	if c := st.Snapshot().Cfg(); c.Target != 300 || len(c.Infra) != 1 {
		t.Errorf("옛 설정 = %+v", c)
	}
}

// 설정을 저장하면 다음 행 만들기부터 쓰고, 과거 색인은 다시 만들지 않는다.
func TestServerScoringSettings(t *testing.T) {
	s, st, _ := newTestServer(t)
	st.Update(func(d *Data) { d.Refs = mixRefs() })
	upload(t, s, "a.csv", csvBody("REQ1112222|홍길동/개발1팀|"+equalMix), 200)
	before := rowsOf(t, s, "REQ1112222").Rows[0]
	if len(before.Candidates) != 2 || before.Suggestion.Row != rowPatch || !before.Suggestion.Unsure {
		t.Fatalf("처음 = %+v", before)
	}
	ix, _ := s.index(t.Context())
	saveSettings(t, s, map[string]any{"target": 450,
		"rules": []Rule{rule(-30, ruleAny, "서비스 요청관리", "OS 패치", "LDAP")}, "ignore": []string{"example.com"}, "weights": []Weight{{"LDAP", 2}}})
	row := rowsOf(t, s, "REQ1112222").Rows[0]
	if row.Suggestion.Row != rowLDAP || row.Suggestion.Unsure || row.Candidates[1].Why[0].Points != -30 || row.Detail != equalMix {
		t.Errorf("저장 뒤 = %+v", row)
	}
	if after, _ := s.index(t.Context()); after.past != ix.past || after == ix {
		t.Error("과거 색인을 다시 만들었거나 설정이 반영되지 않음")
	}
	if out := rowsOf(t, s, "REQ1119999"); out.Rows[0].Candidates == nil {
		t.Error("후보가 null")
	}
}
