package main

import "testing"

// allcheck -ref "a b": 공백 뒤를 태그로 읽어 b 를 말없이 버리던 문제 (bios.sh 의 -ref 는 공백도 구분자).
func TestRefArgEntriesSpaceSeparated(t *testing.T) {
	es, err := refArgEntries("a b,c; d")
	must(t, err)
	if len(es) != 4 {
		t.Fatalf("비교서버 %+v (기대 4대)", es)
	}
	for i, want := range []string{"a", "b", "c", "d"} {
		if es[i].Input != want || es[i].Tag != "" {
			t.Errorf("비교서버 %+v", es)
		}
	}
}

// -ref 로 비교했는데 "기준이 diff.txt 에 없음" 이라고 적던 문제.
func TestClassifyNoReferenceNamesSource(t *testing.T) {
	e := tagEnv(false, tagRef(tagSnap("r", "", "DL360Gen11", "1.0"), ""))
	e.refLabel = refLabelFor(true)
	h := &allHost{Target: Target{Hostname: "t2", IP: "t2"}, Snap: tagSnap("t2", "", "DL360Gen10", "1.0")}
	e.classify(h)
	if h.Status != StatusNoReference || h.Detail != "모델 키 "+h.Snap.Key+" 의 기준이 비교서버 입력 에 없음" {
		t.Errorf("문구 = %q", h.Detail)
	}
}
