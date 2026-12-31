package main

import (
	"fmt"
	"testing"
)

func TestReplaceHostsAndLike(t *testing.T) {
	hr := newHostCfg(Settings{})
	for _, c := range []struct {
		work  string
		hosts []string
		want  string
	}{
		{"S2SBR0003 서버 디스크 교체", []string{"S2SBR0007"}, "S2SBR0007 서버 디스크 교체"},
		{"SBR,SPR 서버 패치(4대)", []string{"H0001", "H0002"}, "H 서버 패치(2대)"},
		{"OO 서버 점검", []string{"S0001", "P0002"}, "S,P 서버 점검"},
		{"S0001, S0002 로그 확인", []string{"L0009"}, "L0009 로그 확인"},
		{"S0001 서버 점검", nil, "OO 서버 점검"},
		{"주간 회의", []string{"S0001"}, "주간 회의"},
	} {
		if got := hr.replaceHosts(c.work, c.hosts); got != c.want {
			t.Errorf("%q %v: got %q want %q", c.work, c.hosts, got, c.want)
		}
	}
	rows := []likeRow{
		{Gubun: "장애", Detail: "디스크", Work: "S0003 서버 디스크 교체", Minutes: 90},
		{Gubun: "OS", Detail: "설치", Work: "S0004 서버 OS 재설치", Minutes: 60},
	}
	if b, ok := bestLike(rows, "S0007 디스크 장애로 교체 요청", "", "", ""); !ok || b.Detail != "디스크" {
		t.Errorf("상세 내용으로: %v %v", b, ok)
	}
	if b, ok := bestLike(rows, "", "재설", "", ""); !ok || b.Detail != "설치" {
		t.Errorf("친 글로: %v %v", b, ok)
	}
	if _, ok := bestLike(rows, "회의 참석 안내", "", "", ""); ok {
		t.Error("비슷하지 않으면 없어야 한다")
	}
}

func TestLikeAndJudgeAPI(t *testing.T) {
	s, st, _ := newTestServer(t)
	st.Update(func(d *Data) {
		d.Refs = []RefRow{{Gubun: "장애", Detail: "디스크 장애", Template: "OO 서버 디스크 교체"}}
	})
	out := post(t, s, "/api/like", map[string]any{"detail": "S0007 디스크 교체 요청", "table": []likeRow{{Gubun: "장애", Detail: "디스크 장애", Work: "S0003 서버 디스크 교체", Infra: "개발", Minutes: 90}}}, 200)
	like, _ := out["like"].(map[string]any)
	if like == nil || like["work"] != "S0007 서버 디스크 교체" || like["infra"] != "Cloud" { // 호스트 이름 규칙이 지난 값보다 먼저다
		t.Fatalf("지난번처럼: %v", out)
	}
	out = post(t, s, "/api/judge", map[string]any{"mode": "host", "selection": "SBR0001\nSBR0002", "work": "OO 서버 디스크 교체"}, 200)
	if out["work"] != "SBR 서버 2대 디스크 교체" {
		t.Errorf("호스트 판단: %v", out)
	}
	out = post(t, s, "/api/judge", map[string]any{"mode": "item", "selection": "서버 디스크 교체 요청", "work": "x"}, 200)
	if out["ref"] == nil || out["work"] != "OO 서버 디스크 교체" {
		t.Errorf("항목 판단: %v", out)
	}
	post(t, s, "/api/judge", map[string]any{"mode": "x", "selection": "a"}, 400)
}

func TestWithCount(t *testing.T) {
	for _, c := range []struct {
		work, want string
		n          int
	}{
		{"SBR,SPR 서버 디스크 교체", "SBR,SPR 서버 3대 디스크 교체", 3},
		{"OO 서버 OO대 재부팅", "OO 서버 2대 재부팅", 2},
		{"개발 등 2대 서버 계정 생성", "개발 등 5대 서버 계정 생성", 5},
		{"재부팅", "재부팅 2대", 2},
	} {
		if got := withCount(c.work, c.n); got != c.want {
			t.Errorf("%q %d = %q, want %q", c.work, c.n, got, c.want)
		}
	}
}

func TestJudgeCountAndKeep(t *testing.T) {
	s, st, _ := newTestServer(t)
	st.Update(func(d *Data) {
		d.Refs = []RefRow{{Gubun: "장애", Detail: "디스크 장애", Template: "OO 서버 디스크 교체"}}
	})
	out := post(t, s, "/api/judge", map[string]any{"mode": "count", "selection": "a\nb\nc", "count": 3, "work": "SBR 서버 디스크 교체"}, 200)
	if out["work"] != "SBR 서버 3대 디스크 교체" {
		t.Errorf("대수: %v", out)
	}
	// 항목을 바꿔도 앞서 끈 호스트와 대수는 남는다
	out = post(t, s, "/api/judge", map[string]any{"mode": "item", "selection": "디스크 교체 요청", "work": "x", "host": "SBR0001 SPR0002", "count": 4}, 200)
	if out["work"] != "SBR,SPR 서버 4대 디스크 교체" {
		t.Errorf("남은 표시: %v", out)
	}
}

func TestTeachUnteach(t *testing.T) {
	s, st, _ := newTestServer(t)
	body := map[string]any{"words": []string{"gpu"}, "gubun": "g", "item": "d"}
	if out := post(t, s, "/api/teach", body, 200); out["added"] != true {
		t.Fatalf("%v", out)
	}
	if out := post(t, s, "/api/teach", body, 200); out["added"] != false {
		t.Fatalf("두 번째: %v", out)
	}
	post(t, s, "/api/unteach", body, 200)
	if n := len(st.Snapshot().Cfg().Rules); n != 0 {
		t.Fatalf("남은 규칙 %d", n)
	}
}

func TestShareLearnedAndFeatures(t *testing.T) {
	s, st, _ := newTestServer(t)
	st.Update(func(d *Data) {
		d.Learned = []Learned{{Work: "w", Gubun: "g", Detail: "d"}}
		d.UI.Off = []string{"learn"}
	})
	out := post(t, s, "/api/settings/export", map[string]any{"parts": []string{"learned", "features", "local"}}, 200)
	s2, st2, _ := newTestServer(t)
	st2.Update(func(d *Data) { d.UI.Off = []string{"ghost"} })
	w := do(s2, "POST", "/api/settings/import/apply?how=merge&rev=0", out["content"].(string), nil)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	d := st2.Snapshot()
	if len(d.Learned) != 1 || len(d.UI.Off) != 2 {
		t.Fatalf("learned %v off %v", d.Learned, d.UI.Off)
	}
	w = do(s2, "POST", "/api/settings/import/undo", fmt.Sprintf(`{"rev":%d}`, d.SettingsRev), nil)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if d = st2.Snapshot(); len(d.Learned) != 0 || len(d.UI.Off) != 1 {
		t.Fatalf("되돌리기: learned %v off %v", d.Learned, d.UI.Off)
	}
}
