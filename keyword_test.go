package main

import (
	"fmt"
	"reflect"
	"testing"
)

// 비슷한 항목이 여럿인 기준표
func keywordRefs() []RefRow {
	return []RefRow{
		{"서비스 요청관리", "OS 패치", "OO 등 OO대 OO인프라 OS 패치 적용", "", false},
		{"서비스 요청관리", "OS 재설치", "OO 등 OO대 OO인프라 OS 재설치", "", false},
		{"서비스 요청관리", "LDAP 변경", "OO 등 OO대 OO인프라 LDAP 설정 변경", "", false},
		{"서비스 요청관리", "계정 생성", "OO 등 OO대 OO인프라 계정 생성", "", false},
		{"서비스 요청관리", "디스크 증설", "OO 등 OO대 OO인프라 디스크 증설", "", false},
		{"서비스 요청관리", "방화벽 정책 변경", "OO 등 OO대 OO인프라 방화벽 정책 변경", "", false},
		{"인시던트관리", "장애 점검", "OO 등 OO대 OO인프라 장애 점검", "", false},
		{"인시던트관리", "하드웨어 교체", "OO 등 OO대 OO인프라 하드웨어 교체 (OO)", "", false},
		{"인시던트관리", "메모리 교체", "OO 등 OO대 OO인프라 메모리 교체", "", false},
		{"인시던트관리", "네트워크 점검", "OO 등 OO대 OO인프라 네트워크 점검", "", false},
	}
}

// 모호하거나 잡음이 많은 상세 내용에 핵심 낱말 하나만 있는 경우. 설정이 없을 때(before)와
// 가중치·점수 조건을 넣었을 때(after)의 1위를 본다.
var keywordCases = []struct {
	name, text string
	before     string // 설정 없이 1위여야 하는 세부내용. 비어 있으면 제안이 없어야 한다
	after      string // 설정을 넣은 뒤 추정 없이 골라야 하는 세부내용
	weights    []Weight
	rules      []Rule
}{
	{"인사말과 모호한 요청 속 LDAP",
		"안녕하세요.\n지난번에 말씀드린 건 관련하여 다시 문의드립니다.\n담당자 확인 후 처리 부탁드립니다.\nLDAP 쪽인 것 같습니다.\n급하지는 않으나 이번 주 안에 회신 바랍니다.\n감사합니다.",
		"LDAP 변경", "LDAP 변경", []Weight{{"LDAP", 3}}, nil},
	{"다른 항목의 낱말이 섞인 패치",
		"web01 서버 관련 요청입니다.\n변경 일정은 추후 공유드리겠습니다.\n점검 시간에 맞춰 패치 부탁드립니다.\n계정 관련 문의는 별도로 드리겠습니다.",
		"OS 패치", "OS 패치", []Weight{{"패치", 3}}, nil},
	{"긴 로그 뒤의 메모리",
		"시스템 메시지 전달드립니다.\n2026-12-01 03:12:44 kernel: error count 3 threshold 10\n2026-12-01 03:12:45 kernel: page 0x3fa21 offset 0x0\n위 내용 확인되어 메모리 이상으로 보입니다.\n조치 부탁드립니다.",
		"메모리 교체", "메모리 교체", []Weight{{"메모리", 3}}, nil},
	{"한 줄에 잡음과 디스크",
		"어제부터 뭔가 느리고 알람도 계속 오는데 디스크 문제인지 잘 모르겠습니다 한번 봐주세요",
		"디스크 증설", "디스크 증설", []Weight{{"디스크", 3}}, nil},
	{"조사가 붙은 방화벽",
		"업무 시스템 접속이 간헐적으로 안 됩니다.\n방화벽에서 막힌 것 같다고 합니다.\n확인 후 회신 부탁드립니다.",
		"방화벽 정책 변경", "방화벽 정책 변경", []Weight{{"방화벽", 3}}, nil},
	{"영문 소문자와 기호",
		"[문의] web01/web02 관련\n(ldap) 접속 안됨..... 확인요망!!\n담당: 홍길동 책임\nTel. 010-1234-5678",
		"LDAP 변경", "LDAP 변경", []Weight{{"LDAP", 3}}, nil},
	{"서명에 다른 항목이 있음",
		"문의드립니다.\n서버 재설치가 필요할 것 같습니다.\n감사합니다.\n네트워크 점검 파트\n홍길동 드림",
		"OS 재설치", "OS 재설치", []Weight{{"재설치", 3}}, nil},
	{"기준표에 없는 말은 조건으로",
		"안녕하세요.\nweb01 에서 ECC 오류가 계속 올라옵니다.\n확인 부탁드립니다.\n감사합니다.",
		"", "메모리 교체", nil, []Rule{rule(70, ruleAny, "인시던트관리", "메모리 교체", "ECC")}},
	{"더 강한 다른 항목을 조건으로 내림",
		"OS 패치 이후 접속이 안 됩니다.\nLDAP 확인이 필요해 보입니다.",
		"OS 패치", "LDAP 변경", []Weight{{"LDAP", 3}}, []Rule{rule(-40, ruleAll, "서비스 요청관리", "OS 패치", "이후", "LDAP")}},
	{"핵심 낱말이 없으면 고르지 않음",
		"안녕하세요.\n지난번 건 다시 문의드립니다.\n확인 후 회신 부탁드립니다.\n감사합니다.",
		"", "", []Weight{{"LDAP", 3}, {"패치", 3}}, []Rule{rule(30, ruleAny, "서비스 요청관리", "LDAP 변경", "LDAP")}},
}

// keywordPast 는 한 항목(장애 점검)에 쏠린 과거 기록이다. 요청에 흔한 말도 들어 있다.
func keywordPast(refs []RefRow) []HistRow {
	var out []HistRow
	for i := range 3000 {
		r := refs[6]
		if i%4 == 0 {
			r = refs[i/4%len(refs)]
		}
		out = append(out, HistRow{Gubun: r.Gubun, Detail: r.Detail, Work: fmt.Sprintf("web%02d 등 %d대 개발 %s 요청 확인 후 처리", i%90, i%7+1, r.Detail)})
	}
	return out
}

func TestKeywordInNoise(t *testing.T) {
	refs := keywordRefs()
	name := func(row int) string {
		if row < 0 {
			return ""
		}
		return refs[row].Detail
	}
	for _, past := range [][]HistRow{nil, keywordPast(refs)} {
		m := NewMatcher(refs, past, nil)
		for _, c := range keywordCases {
			show := func(a Analysis) (out []any) {
				for _, k := range a.Candidates {
					out = append(out, name(k.Row), k.Points)
				}
				return append(out, "추정", a.Suggestion.Unsure)
			}
			b := m.Analyze(c.text)
			a := RankWith(m, Settings{Weights: c.weights, Rules: c.rules}, c.text)
			t.Logf("%s (과거 %d건)\n   전 %v\n   후 %v", c.name, len(past), show(b), show(a))
			if got := name(b.Suggestion.Row); got != c.before {
				t.Errorf("%s (과거 %d건): 설정 전 %q, 기대 %q", c.name, len(past), got, c.before)
			}
			if got := name(a.Suggestion.Row); got != c.after || a.Suggestion.Unsure {
				t.Errorf("%s (과거 %d건): 설정 후 %q 추정 %v, 기대 %q", c.name, len(past), got, a.Suggestion.Unsure, c.after)
			}
		}
	}
}

// 실제로는 모든 가중치와 조건을 함께 켜 둔다. 다른 항목의 설정이 있어도 고르는 항목은 같다.
func TestKeywordAllSettingsTogether(t *testing.T) {
	refs := keywordRefs()
	var all Settings
	seen := map[string]bool{}
	for _, c := range keywordCases {
		for _, w := range c.weights {
			if !seen[w.Word] {
				all.Weights = append(all.Weights, w)
				seen[w.Word] = true
			}
		}
		all.Rules = append(all.Rules, c.rules...)
	}
	if _, err := NormalizeSettings(Settings{Target: 450, Weights: all.Weights, Rules: all.Rules}); err != nil {
		t.Fatal(err)
	}
	m := NewMatcher(refs, keywordPast(refs), nil)
	for _, c := range keywordCases {
		a := RankWith(m, all, c.text)
		got := ""
		if r := a.Suggestion.Row; r >= 0 {
			got = refs[r].Detail
		}
		t.Logf("%s: %q %+v", c.name, got, a.Candidates)
		if got != c.after || a.Suggestion.Unsure {
			t.Errorf("%s: %q 추정 %v, 기대 %q", c.name, got, a.Suggestion.Unsure, c.after)
		}
	}
}

// 설정 화면의 점수 시험은 저장하지 않고도, 저장한 뒤 표에 나올 제안과 점수를 그대로 보여 준다.
func TestKeywordPreviewMatchesRows(t *testing.T) {
	refs := keywordRefs()
	for _, c := range keywordCases {
		s, st, f := newTestServer(t)
		f.hist = keywordPast(refs)
		st.Update(func(d *Data) { d.Refs = refs })
		upload(t, s, "a.csv", csvBody("REQ1112222|홍길동/개발1팀|"+c.text), 200)
		cfg := map[string]any{"target": 450, "weights": c.weights, "rules": c.rules}
		before := rowsOf(t, s, "REQ1112222").Rows[0]
		pre := post(t, s, "/api/settings/test", map[string]any{"text": before.Detail, "settings": cfg}, 200)
		if st.Snapshot().Settings != nil || !reflect.DeepEqual(rowsOf(t, s, "REQ1112222").Rows[0], before) {
			t.Errorf("%s: 시험이 표를 바꿈", c.name)
		}
		saveSettings(t, s, cfg)
		row := rowsOf(t, s, "REQ1112222").Rows[0]
		cands := pre["candidates"].([]any)
		if len(cands) != len(row.Candidates) || pre["ready"] != true {
			t.Fatalf("%s: 후보 수가 다름\n시험 %v\n표 %+v", c.name, pre, row.Candidates)
		}
		for i, k := range row.Candidates {
			p := cands[i].(map[string]any)
			if p["row"] != float64(k.Row) || p["points"] != float64(k.Points) || p["base"] != float64(k.Base) || p["detail"] != refs[k.Row].Detail {
				t.Errorf("%s: %d위가 다름: 시험 %v, 표 %+v", c.name, i+1, p, k)
			}
		}
		if g := pre["suggestion"].(map[string]any); g["row"] != float64(row.Suggestion.Row) || g["unsure"] != row.Suggestion.Unsure {
			t.Errorf("%s: 제안이 다름: 시험 %v, 표 %+v", c.name, g, row.Suggestion)
		}
	}
}
