package main

import (
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestParseTimeRows(t *testing.T) {
	rows, skipped := parseTimeRows([][]string{{"세부내용", "시간"}, {" 계정 생성 ", "30"}, {"장애 점검", "1시간"}, {"OS 재설치", "0.0625"}, {"계정생성", "99"}, {"", ""}, {"x", "45분"}})
	want := []TimeRow{{"계정 생성", "30"}, {"OS 재설치", "90"}, {"x", "45"}}
	if !reflect.DeepEqual(rows, want) || skipped != 1 {
		t.Fatalf("%v %d", rows, skipped)
	}
}

func TestServerTimesOverrideRef(t *testing.T) {
	s, st, f := newTestServer(t)
	f.times = []TimeRow{{"계정생성", "25"}}
	s.load(httptest.NewRecorder(), "time", `C:\t.xlsx`)
	refs := testRefs()
	if err := st.Update(func(d *Data) { d.Refs = refs }); err != nil {
		t.Fatal(err)
	}
	var hit bool
	for _, r := range st.Snapshot().Refs {
		if r.Detail == "계정 생성" {
			hit = r.Time == "25" && r.Timed
			if text, from := chooseTime(&r, "=1", nil); text != "25" || from != "times" {
				t.Fatal(text, from)
			}
		} else if r.Timed {
			t.Fatal(r)
		}
	}
	if !hit {
		t.Fatal("시간표가 적용되지 않음")
	}
	got := post(t, s, "/api/ui", map[string]any{"panel": 900, "font": 99}, 200)
	if got["panel"].(float64) != 900 || got["font"].(float64) != 0 {
		t.Fatal(got)
	}
	post(t, s, "/api/times/clear", map[string]any{}, 200)
	if st.Snapshot().Refs[0].Timed || st.Snapshot().TimePath != "" {
		t.Fatal("비워지지 않음")
	}
}

func TestTimeColumnsAndKey(t *testing.T) {
	rows, _ := parseTimeRows([][]string{{"", "", "", "세부내용", "비고", "처리시간"}, {"", "", "", "SSI 취약점(월) 조치", "x", "40분"}})
	if len(rows) != 1 || rows[0].Time != "40" {
		t.Fatal(rows)
	}
	refs := []RefRow{{Detail: "ssi취약점-월-조치"}}
	applyTimes(refs, rows)
	if refs[0].Time != "40" || !refs[0].Timed {
		t.Fatal(refs)
	}
}
