package kspart

import (
	"context"
	"strings"
	"testing"
)

// 화면에 보인 원본과 파티션 표가 다른 원본을 쓰는 호스트에는 적용하지 않는다.
func TestPreviewSkipsDifferentTable(t *testing.T) {
	l := newLab(t)
	other := strings.Replace(ksOrig, "--size=20480", "--size=10240", 1)
	if other == ksOrig {
		t.Fatal("ksOrig 에 --size=20480 이 없음")
	}
	l.put(l.root+l.ksB, other, 0o644)
	s := l.scan(Host{ip(11), "A"}, Host{ip(13), "A"})
	p := l.preview(s, 40960, ip(11), ip(13))
	if len(p.Skipped) != 1 || p.Skipped[0].Host != ip(13) || !strings.Contains(p.Skipped[0].Reason, "파티션 구성이") || len(p.Copies) != 1 {
		t.Fatalf("Plan = %+v", p)
	}
}

// 있는 사본을 덮어쓸 때는 지금 사본과의 차이를 보여 준다.
func TestPreviewShowsDiffFromExistingCopy(t *testing.T) {
	l := newLab(t)
	s := l.scan(Host{ip(11), "A"})
	if _, err := l.c.Apply(context.Background(), l.preview(s, 40960, ip(11)), false); err != nil {
		t.Fatal(err)
	}
	s = l.scan(Host{ip(11), "A"})
	p := l.preview(s, 51200, ip(11))
	if len(p.Copies) != 1 || !p.Copies[0].Overwrite || len(p.Copies[0].OldDiff) == 0 {
		t.Fatalf("Plan = %+v", p.Copies)
	}
}
