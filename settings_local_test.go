package main

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// keywordServer 는 시나리오마다 인시던트 하나를 넣은 서버다. nos[i] 가 keywordCases[i] 의 번호다.
func keywordServer(t *testing.T) (s *Server, st *Store, nos []string) {
	t.Helper()
	s, st, _ = newTestServer(t)
	refs := keywordRefs()
	st.Update(func(d *Data) {
		d.Refs = refs
		d.Learned = []Learned{{Work: "ldap 접속 장애 점검", Gubun: refs[6].Gubun, Detail: refs[6].Detail, Template: refs[6].Template}}
	})
	s.startPast(func() ([]HistRow, string) { return keywordPast(refs), "" })
	var lines []string
	for i, c := range keywordCases {
		nos = append(nos, fmt.Sprintf("REQ11122%02d", i))
		lines = append(lines, nos[i]+"|홍길동/개발1팀|"+c.text)
	}
	upload(t, s, "a.csv", csvBody(lines...), 200)
	return s, st, nos
}

// 한 상세 내용에 맞춰 가중치를 아무리 바꿔도 다른 행의 선택, 추정 표시, 후보, 점수는 그대로다.
func TestLocalWeightsChangeOnlyThatDetail(t *testing.T) {
	s, st, nos := keywordServer(t)
	refs := keywordRefs()
	all := strings.Join(nos, "\n")
	base := rowsOf(t, s, all).Rows
	if len(base) != len(keywordCases) {
		t.Fatalf("행 %d개", len(base))
	}
	changed := 0
	for i, c := range keywordCases {
		for _, v := range []float64{0.1, 3, 10} {
			var ws []Weight
			for _, w := range append([]Weight{{"확인", v}, {"LDAP", v}}, c.weights...) {
				if len(ws) < 2 || w.Word != "LDAP" {
					ws = append(ws, Weight{w.Word, v})
				}
			}
			cfg := map[string]any{"target": 450, "local": []LocalWeights{{detailKey(base[i].Detail), ws, "2026-12-23"}}}
			pre := post(t, s, "/api/settings/test", map[string]any{"text": base[i].Detail, "settings": cfg}, 200)
			saveSettings(t, s, cfg)
			for j, row := range rowsOf(t, s, all).Rows {
				if j != i && !reflect.DeepEqual(row, base[j]) {
					t.Errorf("%q 를 조정했는데 %q 가 바뀜\n전 %+v\n후 %+v", c.name, keywordCases[j].name, base[j], row)
				}
				if j == i {
					if !reflect.DeepEqual(row.Candidates, base[j].Candidates) {
						changed++
					}
					if g := pre["suggestion"].(map[string]any); g["row"] != float64(row.Suggestion.Row) || g["unsure"] != row.Suggestion.Unsure {
						t.Errorf("%s: 시험 %v, 표 %+v", c.name, g, row.Suggestion)
					}
				}
			}
		}
	}
	if changed < 15 { // 대상 글에는 실제로 적용되어야 한다
		t.Errorf("대상 글의 점수가 바뀐 경우가 %d번뿐", changed)
	}

	// 본문은 저장하지 않는다
	b, err := os.ReadFile(st.path)
	if err != nil || strings.Contains(string(b), "회신 부탁") {
		t.Errorf("설정 파일에 상세 내용이 들어감 (%v)", err)
	}

	// 디스크 글은 전체 가중치 없이도 이 방법으로 추정이 풀린다
	i := 3
	saveSettings(t, s, map[string]any{"target": 450, "local": []LocalWeights{{detailKey(base[i].Detail), []Weight{{"디스크", 3}}, ""}}})
	row := rowsOf(t, s, nos[i]).Rows[0]
	if !base[i].Suggestion.Unsure || row.Suggestion.Unsure || refs[row.Suggestion.Row].Detail != "디스크 증설" {
		t.Errorf("전 %+v, 후 %+v", base[i].Suggestion, row.Suggestion)
	}
}

func TestLocalWeightsRules(t *testing.T) {
	m := NewMatcher(keywordRefs(), nil, nil)
	text := keywordCases[3].text
	want := RankWith(m, Settings{Weights: []Weight{{"디스크", 3}}}, text)
	local := func(key string) Settings {
		return Settings{Weights: []Weight{{"디스크", 0.1}}, Local: []LocalWeights{{key, []Weight{{"디스크", 3}}, ""}}}
	}
	if got := RankWith(m, local(detailKey(text)), text); !reflect.DeepEqual(got, want) {
		t.Error("한 글의 값이 전체 값을 이기지 못함")
	}
	if detailKey(" 가 나\r\n다 ") != detailKey("가 나\n다") || detailKey("가 나") == detailKey("가 너") || detailKey(" \n") != "" {
		t.Error("지문")
	}
	ok := detailKey("가")
	for name, in := range map[string][]LocalWeights{
		"지문 아님": {{"abc", []Weight{{"LDAP", 2}}, ""}}, "대문자": {{strings.ToUpper(ok), []Weight{{"LDAP", 2}}, ""}},
		"같은 지문": {{ok, []Weight{{"LDAP", 2}}, ""}, {ok, []Weight{{"LDAP", 3}}, ""}}, "값": {{ok, []Weight{{"LDAP", 99}}, ""}},
		"너무 많음": func() (out []LocalWeights) {
			for i := range maxLocal + 1 {
				out = append(out, LocalWeights{detailKey(fmt.Sprint(i)), []Weight{{"LDAP", 2}}, ""})
			}
			return out
		}(),
	} {
		if _, err := NormalizeSettings(Settings{Target: 450, Local: in}); fieldOf(err) != "weights" {
			t.Errorf("%s: %v", name, err)
		}
	}
	got, err := NormalizeSettings(Settings{Target: 450, Local: []LocalWeights{{ok, nil, ""}, {detailKey("나"), []Weight{{" LDAP ", 2}}, "<b>"}}})
	if err != nil || !reflect.DeepEqual(got.Local, []LocalWeights{{detailKey("나"), []Weight{{"LDAP", 2}}, ""}}) {
		t.Errorf("%+v %v", got.Local, err)
	}
}

// 가져오기는 한 글에만 쓰는 가중치를 지우지 않고, 내보낸 파일에는 들어가지 않는다.
func TestLocalWeightsStayOutOfSharing(t *testing.T) {
	s, st, _ := newTestServer(t)
	key := detailKey("web01 디스크")
	saveSettings(t, s, map[string]any{"target": 450, "weights": []Weight{{"LDAP", 2}}, "local": []LocalWeights{{key, []Weight{{"디스크", 3}}, "2026-12-23"}}})
	content := post(t, s, "/api/settings/export", map[string]any{"parts": []string{"weights"}}, 200)["content"].(string)
	if strings.Contains(content, key) || strings.Contains(content, "디스크") {
		t.Error("내보낸 파일에 들어감: " + content)
	}
	decode(t, rawPost(s, fmt.Sprintf("/api/settings/import/apply?how=replace&rev=%d", int64(settingsRev(t, s))), []byte(content)), 200)
	if l := st.Snapshot().Cfg().Local; len(l) != 1 || l[0].Key != key {
		t.Errorf("가져온 뒤 = %+v", l)
	}
}

// 저장하기 전에 알려 준 변화는 저장한 뒤 표에서 실제로 달라진 행과 같다.
func TestImpactMatchesRealChange(t *testing.T) {
	s, st, nos := keywordServer(t)
	all := strings.Join(nos, "\n")
	base := rowsOf(t, s, all).Rows
	picks, scores := 0, 0
	for name, cfg := range map[string]map[string]any{
		"가중치":   {"target": 450, "weights": []Weight{{"LDAP", 10}}},
		"낮춤":    {"target": 450, "weights": []Weight{{"패치", 0.1}, {"메모리", 0.1}}},
		"규칙":    {"target": 450, "rules": []Rule{rule(-100, ruleAny, "서비스 요청관리", "", "LDAP", "디스크")}},
		"제외 단어": {"target": 450, "ignore": []string{"방화벽"}},
		"관계없음":  {"target": 450, "weights": []Weight{{"쿠버네티스", 5}}},
	} {
		out := post(t, s, "/api/settings/impact", map[string]any{"settings": cfg, "text": "", "numbers": nos}, 200)
		if st.Snapshot().Settings != nil {
			t.Fatal("저장됨")
		}
		told := map[string]bool{}
		for _, p := range out["picks"].([]any) {
			if p := p.(map[string]any); p["from"] == "row" {
				told[p["name"].(string)] = true
			}
		}
		saveSettings(t, s, cfg)
		rowScores := 0
		for i, row := range rowsOf(t, s, all).Rows {
			moved := row.Suggestion.Row != base[i].Suggestion.Row || row.Suggestion.Unsure != base[i].Suggestion.Unsure
			if moved != told[nos[i]] {
				t.Errorf("%s: %s 실제 변화 %v, 알림 %v", name, keywordCases[i].name, moved, told[nos[i]])
			}
			if moved {
				picks++
			} else if !reflect.DeepEqual(row.Candidates, base[i].Candidates) {
				rowScores++
			}
		}
		if got := int(out["scoreOnly"].(float64)); got < rowScores || name == "관계없음" && (got != 0 || out["pickCount"] != 0.0) {
			t.Errorf("%s: 점수만 바뀜 %d, 표에서는 %d", name, got, rowScores)
		}
		scores += rowScores
		st.Update(func(d *Data) { d.Settings, d.SettingsRev = nil, 0 })
	}
	if picks < 4 || scores < 1 {
		t.Errorf("시험이 변화를 만들지 못함: 선택 %d, 점수 %d", picks, scores)
	}

	// 시험 중인 글 자신의 변화는 세지 않는다
	i := 3
	cfg := map[string]any{"target": 450, "weights": []Weight{{"디스크", 3}}}
	count := func(text string) float64 {
		return post(t, s, "/api/settings/impact", map[string]any{"settings": cfg, "text": text, "numbers": []string{nos[i], "REQ0000000"}}, 200)["pickCount"].(float64)
	}
	if a, b := count(""), count(base[i].Detail); a != b+1 {
		t.Errorf("전체 %v, 시험 글을 뺀 값 %v", a, b)
	}
	post(t, s, "/api/settings/impact", map[string]any{"settings": map[string]any{"target": 0}}, 400)
}

// 과거 기록이 수만 줄이어도 저장 전 확인이 오래 걸리지 않는다.
func TestImpactManyPast(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	refs := keywordRefs()
	var hist []HistRow
	for i := range 40000 {
		r := refs[i%len(refs)]
		hist = append(hist, HistRow{Gubun: r.Gubun, Detail: r.Detail, Work: fmt.Sprintf("web%c%c%c 등 개발인프라 %s %c%c 진행", 'a'+i%26, 'a'+i/26%26, 'a'+i/676%26, r.Detail, '가'+rune(i%700), '나'+rune(i/700))})
	}
	past := NewPast(hist)
	m := newMatcher(refs, past, nil, Settings{})
	var texts []impactText
	for _, x := range past.texts {
		texts = append(texts, impactText{"past", "", x})
	}
	at := time.Now()
	out, ok := impactOf(m, m.With(Settings{Weights: []Weight{{"LDAP", 3}}}), texts)
	d := time.Since(at)
	t.Logf("서로 다른 과거 %d줄, %v, %+v", len(texts), d, out)
	if !ok || len(texts) < 30000 || out.Skipped == 0 || d > 20*time.Second {
		t.Errorf("ok %v, %d줄, 못 본 %d, %v", ok, len(texts), out.Skipped, d)
	}
}
