package main

import (
	"fmt"
	"testing"
)

func TestSmart(t *testing.T) {
	refs := []RefRow{
		{Gubun: "보안", Detail: "SSL 취약점 조치", Template: "OO 서버 SSL 취약점 조치"},
		{Gubun: "OS", Detail: "패키지 설치", Template: "OO 서버 패키지 설치"},
		{Gubun: "장애", Detail: "디스크 장애", Template: "OO 서버 디스크 교체"},
	}
	m := newMatcher(refs, NewPast(nil), nil, Settings{})
	if a := m.Analyze("S0001 서버 GPU 취약점 조치 부탁드립니다"); a.Suggestion.Row != 1 {
		t.Errorf("GPU 취약점은 패키지 설치: %+v", a.Candidates)
	}
	if a := m.Analyze("SSL 취약점 조치 부탁드립니다"); a.Suggestion.Row != 0 {
		t.Errorf("GPU 가 없으면 그대로: %+v", a.Candidates)
	}
	if got := teachWords("S2SBR0001 서버 GPU 취약점 조치 부탁드립니다", newHostCfg(Settings{})); len(got) < 2 || got[0] != "GPU" || got[1] != "취약점" {
		t.Errorf("낱말: %v", got)
	}
	var hist []HistRow
	for i := range 100 {
		hist = append(hist, HistRow{Gubun: "장애", Detail: "디스크 장애", Work: fmt.Sprintf("S%04d 서버 디스크 교체", i)},
			HistRow{Gubun: "OS", Detail: "패키지 설치", Work: fmt.Sprintf("S%04d 서버 패키지 설치", i)})
	}
	a := measure(refs, hist, Settings{})
	if a.Tested == 0 || a.Top1 != a.Tested {
		t.Errorf("정확도: %+v", a)
	}
}

func TestTeachAPI(t *testing.T) {
	s, st, _ := newTestServer(t)
	st.Update(func(d *Data) {
		d.Refs = []RefRow{{Gubun: "g", Detail: "d", Template: "OO 작업"}}
	})
	out := post(t, s, "/api/teachWords", map[string]any{"detail": "GPU 취약점 조치", "gubun": "g", "item": "d"}, 200)
	if len(out["words"].([]any)) == 0 {
		t.Fatal(out)
	}
	post(t, s, "/api/teach", map[string]any{"words": []string{"GPU", "취약점"}, "gubun": "g", "item": "d"}, 200)
	if r := st.Snapshot().Cfg().Rules; len(r) != 1 || r[0].Points != 100 {
		t.Errorf("규칙: %+v", r)
	}
	post(t, s, "/api/teach", map[string]any{"words": []string{""}, "item": "d"}, 400)
	post(t, s, "/api/accuracy", map[string]any{}, 200)
}
