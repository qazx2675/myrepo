package main

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"

	"biostool/internal/mockbmc"
)

// 진행 줄은 창 폭을 넘지 않고(한글 2칸), 줄바꿈은 단계 끝에 한 번만 나온다. 여러 워커가 함께 세어도 된다.
func TestAcctProgressLine(t *testing.T) {
	for _, width := range []int{200, 80, 50, 30, 12} {
		var buf bytes.Buffer
		a := newAcctProgressTo(&buf, func() int { return width })
		clock := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
		a.p.now = func() time.Time { return clock }
		a.p.Stage(1, "점검", 3200) // 시계를 고정하려고 갱신 고루틴 없이
		a.okText, a.badText = "접속", "안 됨"
		clock = clock.Add(83 * time.Second)
		var wg sync.WaitGroup
		for w := 0; w < 100; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				for i := 0; i < 16; i++ {
					if w == 0 {
						a.add(acctTagFail)
					} else {
						a.add(acctTagOK)
					}
				}
			}(w)
		}
		wg.Wait()
		if strings.Count(buf.String(), "\r") != 1 {
			t.Errorf("Add 가 화면에 씀: %q", buf.String())
		}
		a.p.tick()
		a.p.HostLine("srv01", "안내") // 위에 찍는 줄
		a.stop()
		out := buf.String()
		if width >= 80 && (!strings.Contains(out, "1600/3200 50% | 접속 1584 안 됨 16 | 01:23") || !strings.Contains(out, "#-")) {
			t.Errorf("폭 %d: %q", width, out)
		}
		if strings.Count(out, "\n") != 2 || !strings.Contains(out, "\r\x1b[Ksrv01: 안내\n\r") || !strings.HasSuffix(out, "\n") {
			t.Errorf("폭 %d 줄바꿈: %q", width, out)
		}
		for _, l := range strings.FieldsFunc(out, func(r rune) bool { return r == '\r' || r == '\n' }) {
			l = strings.ReplaceAll(l, "\x1b[K", "")
			if strings.HasPrefix(l, "[") && tuiStrWidth(l) >= width {
				t.Errorf("폭 %d 를 넘음 (%d): %q", width, tuiStrWidth(l), l)
			}
		}
	}
	var none *acctProgress // 터미널이 아니면 nil
	none.start(1, "점검", 1, "", "")
	none.add(acctTagOK)
	none.stop()
}

// 표준출력이 터미널이 아니면 진행 줄이 출력·결과 파일에 없다.
func TestAcctProgressNotPiped(t *testing.T) {
	out, res := runCreateHosts(t, 2, false, owServers(t, 3, mockbmc.Account{UserName: "keep", Password: "k", RoleID: "ReadOnly", Enabled: true}))
	if strings.ContainsAny(out+res, "\r\x1b") || strings.Contains(out+res, "100% |") {
		t.Errorf("진행 줄이 섞임:\n%q", out+res)
	}
}
