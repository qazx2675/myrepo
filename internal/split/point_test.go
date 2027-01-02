package split

import (
	"testing"

	"gosh/internal/xclip"
)

// 지금 바로 보이는 창만 세 번 깜빡이고, 나머지와 자리를 모르는 창은 길게 깜빡인다.
func TestFar(t *testing.T) {
	for _, c := range []struct {
		s    xclip.Spot
		ok   bool
		want bool
	}{
		{xclip.Spot{Desk: 0, Now: 0}, true, false},
		{xclip.Spot{Desk: 2, Now: 0}, true, true},
		{xclip.Spot{Desk: 0, Now: 0, Hidden: true}, true, true},
		{xclip.Spot{Desk: 0, Now: 0, Same: true}, true, true},
		{xclip.Spot{Desk: 0, Now: 0, Min: true}, true, true},
		{xclip.Spot{Desk: -1, Now: 0}, true, true},
		{xclip.Spot{}, false, true},
	} {
		if g := far(c.s, c.ok); g != c.want {
			t.Errorf("%+v: %v", c, g)
		}
	}
}
