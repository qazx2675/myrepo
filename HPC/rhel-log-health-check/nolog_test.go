package main

import (
	"os"
	"strings"
	"testing"
)

// 로그를 읽지 못한 서버가 OK로 나오면 이상이 없다고 잘못 믿게 된다.
func TestUnreadableLogIsNotOK(t *testing.T) {
	line := "Dec 20 03:11:22 node01 systemd[1]: Started Session 1 of user root.\n"
	for _, c := range []struct {
		name   string
		setup  func(msg string) // messages 상태를 만든다
		noLog  bool
		reason string
	}{
		{"정상", func(string) {}, false, ""},
		{"파일없음", func(m string) { os.Remove(m) }, true, "찾을 수 없어"},
		{"빈파일", func(m string) { os.WriteFile(m, nil, 0644) }, true, "비어 있어"},
		// 로테이션 직후에는 현재 파일이 비어 있는 것이 정상이다
		{"로테이션직후", func(m string) { os.WriteFile(m, nil, 0644); os.WriteFile(m+"-20261220", []byte(line), 0644) }, false, ""},
		// 현재 파일이 없으면 보관 파일만으로는 최근 상태를 모른다
		{"보관파일만", func(m string) { os.Remove(m); os.WriteFile(m+"-20261220", []byte(line), 0644) }, true, "찾을 수 없어"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := hostWithLog(t, line)
			c.setup(cfg.MessagesPath)
			for _, noWarn := range []bool{false, true} {
				opt := Options{Rotated: -1, RebootDepth: 10, NoWarn: noWarn}
				r := runHost(t, cfg, opt)
				opt.NoSar = true
				rep := RenderReport([]*HostReport{r}, opt)
				if got := strings.Contains(rep, "[NO_LOG]"); got != c.noLog {
					t.Errorf("NO_LOG=%v, 원하는 것 %v\n%s", got, c.noLog, rep)
				}
				if c.noLog && (strings.Contains(rep, "[OK]") || strings.Contains(rep, "없음 (경고/오탐") || !strings.Contains(rep, "OK 0대") ||
					!strings.Contains(rep, "로그 못 읽음 1대") || !strings.Contains(rep, c.reason)) {
					t.Errorf("이상 없음처럼 보이거나 이유가 없음\n%s", rep)
				}
				if !c.noLog && strings.Contains(rep, "로그 못 읽음") {
					t.Errorf("읽은 서버인데 못 읽었다고 나옴\n%s", rep)
				}
			}
		})
	}
}

// 권한이 없는 서버도 OK가 아니다. 다른 곳(dmesg)에서 장애를 찾았으면 CRITICAL이 먼저다.
func TestNoLogStatusPriority(t *testing.T) {
	opt := Options{Rotated: -1, NoSar: true}
	r := &HostReport{Host: "h1", MsgNoRead: true, LoginUser: "opsuser", Warnings: []WarnIncident{{Tag: "OS:앱크래시", Count: 1}}}
	if rep := RenderReport([]*HostReport{r}, opt); !strings.Contains(rep, "[NO_LOG]") || !strings.Contains(rep, "WARN 0대") {
		t.Errorf("권한 없는 서버가 NO_LOG가 아님\n%s", rep)
	}
	r.UnlinkedDmesg = []DmesgIncident{{Tag: "HW:CPU-MCE", Group: "hardware", TotalCount: 1, Lines: []string{"mce: x"}}}
	if rep := RenderReport([]*HostReport{r}, opt); !strings.Contains(rep, "[CRITICAL]") || !strings.Contains(rep, "읽을 권한이 없어") {
		t.Errorf("CRITICAL이 먼저이고 권한 안내도 나와야 함\n%s", rep)
	}
}

// 복구 흔적 줄에는 부팅 줄이 아니라 그 줄 자신의 번호가 붙어야 원문을 찾을 수 있다.
func TestUncleanRebootLineNumber(t *testing.T) {
	log := rebootLog("", "Dec 20 03:15:03 node01 kernel: XFS (dm-0): Starting recovery (logdev: internal)\n")
	want := 0
	for i, l := range strings.Split(log, "\n") {
		if strings.Contains(l, "Starting recovery") {
			want = i + 1
		}
	}
	r := runHost(t, hostWithLog(t, log), Options{Rotated: -1, RebootDepth: 1000, AllReboots: true})
	for _, c := range r.Criticals {
		if c.Tag == tagUnclean {
			if got := c.Lines[1]; got.Line != want || got.Line == c.Lines[0].Line {
				t.Errorf("복구 줄 번호 %d, 원하는 것 %d", got.Line, want)
			}
			return
		}
	}
	t.Fatal("비정상 종료를 못 찾음")
}
