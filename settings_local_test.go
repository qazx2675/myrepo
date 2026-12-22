package main

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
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
			cfg := map[string]any{"target": 450, "local": []LocalWeights{{detailKey(base[i].Detail), ws, "2026-12-23", nil}}}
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
	saveSettings(t, s, map[string]any{"target": 450, "local": []LocalWeights{{detailKey(base[i].Detail), []Weight{{"디스크", 3}}, "", nil}}})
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
		return Settings{Weights: []Weight{{"디스크", 0.1}}, Local: []LocalWeights{{key, []Weight{{"디스크", 3}}, "", nil}}}
	}
	if got := RankWith(m, local(detailKey(text)), text); !reflect.DeepEqual(got, want) {
		t.Error("한 글의 값이 전체 값을 이기지 못함")
	}
	if detailKey(" 가 나\r\n다 ") != detailKey("가 나\n다") || detailKey("가 나") == detailKey("가 너") || detailKey(" \n") != "" {
		t.Error("지문")
	}
	ok := detailKey("가")
	for name, in := range map[string][]LocalWeights{
		"지문 아님": {{"abc", []Weight{{"LDAP", 2}}, "", nil}}, "대문자": {{strings.ToUpper(ok), []Weight{{"LDAP", 2}}, "", nil}},
		"같은 지문": {{ok, []Weight{{"LDAP", 2}}, "", nil}, {ok, []Weight{{"LDAP", 3}}, "", nil}}, "값": {{ok, []Weight{{"LDAP", 99}}, "", nil}},
		"너무 많음": func() (out []LocalWeights) {
			for i := range maxLocal + 1 {
				out = append(out, LocalWeights{detailKey(fmt.Sprint(i)), []Weight{{"LDAP", 2}}, "", nil})
			}
			return out
		}(),
	} {
		if _, err := NormalizeSettings(Settings{Target: 450, Local: in}); fieldOf(err) != "weights" {
			t.Errorf("%s: %v", name, err)
		}
	}
	got, err := NormalizeSettings(Settings{Target: 450, Local: []LocalWeights{{ok, nil, "", nil}, {detailKey("나"), []Weight{{" LDAP ", 2}}, "<b>", nil}}})
	if err != nil || !reflect.DeepEqual(got.Local, []LocalWeights{{detailKey("나"), []Weight{{"LDAP", 2}}, "", nil}}) {
		t.Errorf("%+v %v", got.Local, err)
	}
}

// 가져오기는 한 글에만 쓰는 가중치를 지우지 않고, 내보낸 파일에는 들어가지 않는다.
func TestLocalWeightsStayOutOfSharing(t *testing.T) {
	s, st, _ := newTestServer(t)
	key := detailKey("web01 디스크")
	saveSettings(t, s, map[string]any{"target": 450, "weights": []Weight{{"LDAP", 2}}, "local": []LocalWeights{{key, []Weight{{"디스크", 3}}, "2026-12-23", nil}}})
	content := post(t, s, "/api/settings/export", map[string]any{"parts": []string{"weights"}}, 200)["content"].(string)
	if strings.Contains(content, key) || strings.Contains(content, "디스크") {
		t.Error("내보낸 파일에 들어감: " + content)
	}
	decode(t, rawPost(s, fmt.Sprintf("/api/settings/import/apply?how=replace&rev=%d", int64(settingsRev(t, s))), []byte(content)), 200)
	if l := st.Snapshot().Cfg().Local; len(l) != 1 || l[0].Key != key {
		t.Errorf("가져온 뒤 = %+v", l)
	}
}
