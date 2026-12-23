package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// testdata/coverage/cases.txt 한 줄 = 시험 1건. 원격 grep 프리필터부터 판정까지 실제 경로로 돌린다.
type covCase struct {
	n      int
	level  string // C=크리티컬, W=경고, N=표시 없음
	repeat int
	tag    string
	src    string
	text   string
}

func loadCases(t *testing.T) []covCase {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "coverage", "cases.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var out []covCase
	for i, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.SplitN(l, "|", 5)
		if len(f) != 5 {
			t.Fatalf("cases.txt %d번째 줄 형식 오류: %q", i+1, l)
		}
		rep, err := strconv.Atoi(f[1])
		if err != nil {
			t.Fatalf("cases.txt %d번째 줄 반복 수 오류: %q", i+1, l)
		}
		out = append(out, covCase{i + 1, f[0], rep, f[2], f[3], f[4]})
	}
	return out
}

// hostWithLog는 messages 내용을 그대로 가진 가짜 호스트 설정을 만든다(덤프 디렉터리도 시험용).
func hostWithLog(t *testing.T, content string) *Config {
	t.Helper()
	dir := t.TempDir()
	cfg := defaultConfig()
	cfg.RunnerMode = "per_host"
	cfg.Runner = []string{"bash", "-c", "{cmd}"}
	cfg.MessagesPath = filepath.Join(dir, "messages")
	cfg.InstallDatePaths = []string{filepath.Join(dir, "none")}
	cfg.CrashDir = filepath.Join(dir, "crash")
	cfg.LastCmd = "true"
	cfg.TimeoutSec = 60
	cfg.nowCmd = "echo '2026-12-23 12:00:00'"
	if err := os.WriteFile(cfg.MessagesPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if err := cfg.compile(); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func critTags(r *HostReport) []string {
	var tags []string
	for _, c := range r.Criticals {
		tags = append(tags, c.Tag)
	}
	return tags
}

func warnTags(r *HostReport) []string {
	var tags []string
	for _, w := range r.Warnings {
		tags = append(tags, w.Tag)
	}
	return tags
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if t == want {
			return true
		}
	}
	return false
}

func findWarn(r *HostReport, tag string) *WarnIncident {
	for i := range r.Warnings {
		if r.Warnings[i].Tag == tag {
			return &r.Warnings[i]
		}
	}
	return nil
}

func TestCoverage_Cases(t *testing.T) {
	for _, c := range loadCases(t) {
		c := c
		t.Run(fmt.Sprintf("L%d_%s_%s", c.n, c.level, c.tag), func(t *testing.T) {
			t.Parallel()
			var b strings.Builder
			for i := 0; i < c.repeat; i++ {
				fmt.Fprintf(&b, "Dec 20 03:%02d:22 node01 %s\n", 10+i, c.text)
			}
			r := runHost(t, hostWithLog(t, b.String()), Options{Rotated: -1})
			crit, warn := critTags(r), warnTags(r)
			switch c.level {
			case "C":
				if len(crit) != 1 || crit[0] != c.tag {
					t.Errorf("크리티컬 %v, 원하는 것 [%s] (경고 %v)\n%s", crit, c.tag, warn, c.text)
				}
				if len(warn) != 0 {
					t.Errorf("크리티컬이 경고에도 겹쳐 나옴: %v", warn)
				}
			case "W":
				if len(crit) != 0 {
					t.Errorf("경고여야 할 줄이 크리티컬 %v 로 나옴\n%s", crit, c.text)
				}
				if len(warn) != 1 || warn[0] != c.tag {
					t.Errorf("경고 %v, 원하는 것 [%s]\n%s", warn, c.tag, c.text)
				}
			case "N":
				if len(crit)+len(warn) != 0 {
					t.Errorf("정상 줄인데 크리티컬 %v 경고 %v\n%s", crit, warn, c.text)
				}
			}
		})
	}
}

// RHEL 9·10의 ISO 시각과 printk 시각이 붙은 줄도 같은 판정이어야 한다.
func TestCoverage_OtherHeaders(t *testing.T) {
	for _, hdr := range []string{"2026-12-20T03:11:22.123456+09:00 node01 ", "Dec 20 03:11:22 node01 "} {
		for _, body := range []string{
			"kernel: [ 8123.551020] BUG: Bad rss-counter state mm:00000000a1b2c3d4 type:MM_ANONPAGES val:1",
			"kernel: BUG: Bad rss-counter state mm:00000000a1b2c3d4 type:MM_ANONPAGES val:1",
		} {
			r := runHost(t, hostWithLog(t, hdr+body+"\n"), Options{Rotated: -1})
			if !hasTag(critTags(r), "OS:커널BUG") {
				t.Errorf("%q: 크리티컬 %v", hdr+body, critTags(r))
			}
		}
	}
}

const p0 = "Dec 20 03:11:22 node01 "

// 전원이 갑자기 꺼지면 로그 파일에 NUL 바이트 덩어리가 남는다. 그 뒤의 재부팅·장애를 놓치면 안 된다.
func TestNulBytesInLog(t *testing.T) {
	var b strings.Builder
	b.WriteString(p0 + "systemd[1]: Started A.\n")
	b.WriteString(strings.Repeat("\x00", 40000))
	b.WriteString("Dec 20 03:15:01 node01 kernel: Linux version 5.14.0\n")
	b.WriteString("Dec 20 03:15:09 node01 kernel: NVRM: Xid (PCI:0000:3b:00): 79, GPU has fallen off the bus.\n")
	cfg := hostWithLog(t, b.String())
	r := runHost(t, cfg, Options{Rotated: -1, Date: "2026-12-20"})
	if !hasTag(critTags(r), "HW:GPU-Xid") {
		t.Errorf("NUL 뒤 Xid를 놓침: %v", critTags(r))
	}
	if len(r.Reboots) != 1 || r.Reboots[0].Time.IsZero() {
		t.Fatalf("NUL 뒤 재부팅을 놓침: %+v", r.Reboots)
	}
	if len(r.Reboots[0].Context) < 3 {
		t.Errorf("재부팅 전후 문맥이 비어 있음: %d줄", len(r.Reboots[0].Context))
	}
	if r.Date == nil || !r.Date.Present || len(r.Date.Criticals) == 0 {
		t.Errorf("-date 검사가 NUL 뒤 줄을 놓침: %+v", r.Date)
	}
	rep := RenderReport([]*HostReport{r}, Options{Rotated: -1, NoSar: true, AllReboots: true})
	if strings.Contains(rep, `\x00`) || strings.Contains(rep, "\x00") {
		t.Error("리포트에 NUL이 남음")
	}
}

// 같은 로그가 수천 줄 쏟아져도 뒤에 나온 다른 장애가 밀려나면 안 되고, 줄인 만큼 횟수에 더해야 한다.
func TestFloodDoesNotHideLaterFault(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 6000; i++ {
		fmt.Fprintf(&b, "%skernel: pcieport 0000:80:01.0: AER: Corrected error received: 0000:82:00.0\n", p0)
	}
	for i := 0; i < 7000; i++ {
		fmt.Fprintf(&b, "%skernel: NVRM: Xid (PCI:0000:3b:00): 48, pid=%d, DBE\n", p0, 20000+i)
	}
	b.WriteString("Dec 21 09:00:00 node01 kernel: NVRM: Xid (PCI:0000:3b:00): 79, GPU has fallen off the bus.\n")
	b.WriteString("Dec 21 09:00:01 node01 kernel: Kernel panic - not syncing: Fatal exception\n")
	r := runHost(t, hostWithLog(t, b.String()), Options{Rotated: -1})
	if !hasTag(critTags(r), "OS:커널패닉") {
		t.Errorf("폭주 뒤 패닉을 놓침: %v", critTags(r))
	}
	for _, c := range r.Criticals {
		if c.Tag == "HW:GPU-Xid" {
			if c.TotalCount != 7001 {
				t.Errorf("Xid 횟수=%d, 7001이어야 함", c.TotalCount)
			}
			if c.LastTime != "Dec 21 09:00:00" {
				t.Errorf("Xid 마지막 시각=%q", c.LastTime)
			}
		}
	}
	w := findWarn(r, "HW:PCIe-AER(보정)")
	if w == nil || w.Count != 6000 {
		t.Errorf("보정 AER 경고 횟수 틀림: %+v", w)
	}
}

func rebootLog(before, after string) string {
	var b strings.Builder
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&b, "%sapp[1]: work %d\n", p0, i)
	}
	b.WriteString(before)
	b.WriteString("Dec 20 03:15:01 node01 kernel: Linux version 5.14.0\n")
	b.WriteString(after)
	b.WriteString("Dec 20 03:15:09 node01 systemd[1]: Startup finished in 3s\n")
	return b.String()
}

func TestUncleanReboot(t *testing.T) {
	recovery := "Dec 20 03:15:03 node01 kernel: XFS (dm-0): Starting recovery (logdev: internal)\n"
	clean := p0 + "rsyslogd[1455]: [origin software=\"rsyslogd\" swVersion=\"8.2102.0\"] exiting on signal 15.\n"
	cases := []struct {
		name, log  string
		crit, warn bool
	}{
		{"종료기록없음+복구흔적", rebootLog("", recovery), true, false},
		{"종료기록없음", rebootLog("", ""), false, true},
		{"정상종료", rebootLog(clean, ""), false, false},
		{"정상종료_logind", rebootLog(p0+"systemd-logind[1]: System is rebooting.\n", ""), false, false},
		{"정상종료_RHEL7", rebootLog(p0+"systemd: Stopped target Multi-User System.\n"+p0+"systemd: Reached target Shutdown.\n", ""), false, false},
		// 로그가 부팅 줄부터 시작하면(로테이션 직후) 판단하지 않는다
		{"앞부분없음", "Dec 20 03:15:01 node01 kernel: Linux version 5.14.0\n" + recovery, false, false},
		// 앞선 정상 재부팅의 종료 기록을 두 번째 비정상 재부팅의 것으로 착각하면 안 된다
		{"정상뒤비정상", rebootLog(clean, "") + strings.Repeat("Dec 20 04:00:00 node01 app[1]: x\n", 6000) + "Dec 20 05:15:01 node01 kernel: Linux version 5.14.0\n" + recovery, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := runHost(t, hostWithLog(t, c.log), Options{Rotated: -1, RebootDepth: 1000, AllReboots: true})
			if got := hasTag(critTags(r), "OS:비정상종료"); got != c.crit {
				t.Errorf("크리티컬=%v, 원하는 것 %v (%v)", got, c.crit, critTags(r))
			}
			if got := hasTag(warnTags(r), "OS:비정상종료(의심)"); got != c.warn {
				t.Errorf("경고=%v, 원하는 것 %v (%v)", got, c.warn, warnTags(r))
			}
		})
	}
}

func writeDump(t *testing.T, cfg *Config, name, dmesg string, mt time.Time) {
	t.Helper()
	d := filepath.Join(cfg.CrashDir, name)
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	for f, body := range map[string]string{"vmcore": "x", "vmcore-dmesg.txt": dmesg} {
		p := filepath.Join(d, f)
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, mt, mt)
	}
	os.Chtimes(d, mt, mt)
}

// 커널 덤프: 로그 보관 기간 안이면 크리티컬, 그보다 오래됐거나 일부러 낸 덤프면 경고.
func TestCrashDump(t *testing.T) {
	const reason = "[  99.1] BUG: unable to handle page fault for address: 0\n[  99.2] Kernel panic - not syncing: Fatal exception\n"
	log := "Dec 10 00:00:00 node01 app[1]: ok\n" + p0 + "app[1]: ok\n"
	recent := time.Date(2026, 12, 20, 3, 12, 0, 0, time.Local)
	old := time.Date(2025, 3, 1, 0, 0, 0, 0, time.Local)

	cfg := hostWithLog(t, log)
	writeDump(t, cfg, "127.0.0.1-2026-12-20-03:12:01", reason, recent)
	r := runHost(t, cfg, Options{Rotated: -1})
	if len(r.Criticals) != 1 || r.Criticals[0].Tag != "OS:커널덤프" {
		t.Fatalf("최근 덤프: %v", critTags(r))
	}
	rep := RenderReport([]*HostReport{r}, Options{Rotated: -1, NoSar: true})
	if !strings.Contains(rep, "Kernel panic - not syncing") {
		t.Errorf("리포트에 덤프의 패닉 원인 줄이 없음:\n%s", rep)
	}

	cfg = hostWithLog(t, log)
	writeDump(t, cfg, "127.0.0.1-2025-03-01-00:00:00", reason, old)
	r = runHost(t, cfg, Options{Rotated: -1})
	if len(r.Criticals) != 0 || !hasTag(warnTags(r), "OS:커널덤프(지난 것)") {
		t.Errorf("오래된 덤프: 크리티컬 %v 경고 %v", critTags(r), warnTags(r))
	}

	cfg = hostWithLog(t, log)
	writeDump(t, cfg, "127.0.0.1-2026-12-20-03:12:01", "[ 9.1] sysrq: Trigger a crash\n[ 9.2] Kernel panic - not syncing: sysrq triggered crash\n", recent)
	r = runHost(t, cfg, Options{Rotated: -1})
	if len(r.Criticals) != 0 || !hasTag(warnTags(r), "OS:커널덤프(수동 시험)") {
		t.Errorf("수동 시험 덤프: 크리티컬 %v 경고 %v", critTags(r), warnTags(r))
	}
}

// 경고는 종류별로 묶이고 장치·서비스별 횟수가 보여야 한다.
func TestWarnGroupingAndReport(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 5; i++ {
		b.WriteString(p0 + "kernel: EDAC MC0: 1 CE memory read error on CPU_SrcID#0_MC#0_Chan#1_DIMM#0 (channel:1 slot:0)\n")
	}
	b.WriteString("Dec 21 03:11:22 node01 kernel: EDAC MC1: 1 CE memory read error on CPU_SrcID#1_MC#1_Chan#0_DIMM#1 (channel:0 slot:1)\n")
	b.WriteString(p0 + "systemd[1]: myapp.service: Failed with result 'exit-code'.\n")
	r := runHost(t, hostWithLog(t, b.String()), Options{Rotated: -1})
	w := findWarn(r, "HW:메모리-ECC(CE)")
	if w == nil || w.Count != 6 || w.Keys["CPU_SrcID#0_MC#0_Chan#1_DIMM#0"] != 5 {
		t.Fatalf("CE 묶음 틀림: %+v", w)
	}
	if w.FirstTime != "Dec 20 03:11:22" || w.LastTime != "Dec 21 03:11:22" {
		t.Errorf("CE 기간 틀림: %s ~ %s", w.FirstTime, w.LastTime)
	}
	opt := Options{Rotated: -1, NoSar: true}
	rep := RenderReport([]*HostReport{r}, opt)
	for _, want := range []string{"WARN 1대", "[WARN]", "경고", "HW:메모리-ECC(CE)", "6건", "CPU_SrcID#0_MC#0_Chan#1_DIMM#0", "myapp.service"} {
		if !strings.Contains(rep, want) {
			t.Errorf("리포트에 %q 없음:\n%s", want, rep)
		}
	}
	if strings.Contains(rep, "[CRITICAL]") {
		t.Error("경고만 있는 서버가 CRITICAL로 표시됨")
	}
	opt.NoWarn = true
	r = runHost(t, hostWithLog(t, b.String()), Options{Rotated: -1, NoWarn: true})
	if len(r.Warnings) != 0 {
		t.Errorf("-no-warn 인데 경고가 남음: %v", warnTags(r))
	}
	if rep := RenderReport([]*HostReport{r}, opt); strings.Contains(rep, "WARN") || !strings.Contains(rep, "OK 1대") {
		t.Errorf("-no-warn 리포트가 예전 모양이 아님:\n%s", rep)
	}
}

// SAN 경로가 통째로 끊겨 디스크가 이탈로 찍힌 것은 디스크 고장이 아니다.
func TestSANOutageDoesNotBlameDisk(t *testing.T) {
	r := runHost(t, hostWithLog(t,
		p0+"multipathd[1122]: mpatha: remaining active paths: 0\n"+
			p0+"kernel: sd 3:0:0:1: Device offlined - not ready after error recovery\n"), Options{Rotated: -1})
	if hasConfirmedHW(r) {
		t.Errorf("SAN 단절인데 HW 장애로 나옴: %v", critTags(r))
	}
	if !hasTag(critTags(r), "OS:Multipath단절") {
		t.Errorf("Multipath 단절을 놓침: %v", critTags(r))
	}
}

// 며칠 전 rsyslog 재시작 줄이 뒤에 온 실제 부팅과 한 묶음이 되면 부팅 직전 구간을 엉뚱한 곳에서 찾는다.
func TestSyslogRestartDaysBeforeBootIsNotMerged(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.Parse("2006-01-02 15:04", s); return v }
	mk := func(line int, when, text string) bootMarker {
		return bootMarker{File: "messages", Line: line, Text: text, Time: at(when)}
	}
	const start, kern = "h rsyslogd: [origin software=\"rsyslogd\"] start", "h kernel: Linux version 5.14.0"
	w := clusterReboots([]bootMarker{mk(100, "2026-12-12 04:00", start), mk(900, "2026-12-15 09:00", kern), mk(1400, "2026-12-15 09:01", start)}, true)
	if len(w) != 2 || !w[0].Weak || w[1].Weak || w[1].StartLine != 900 {
		t.Fatalf("rsyslog 재시작과 부팅이 섞임: %+v", w)
	}
	// 재시작이 여러 번 있다가 부팅한 경우: 재시작끼리는 하나로, 부팅은 부팅 첫 줄부터.
	w = clusterReboots([]bootMarker{mk(100, "2026-12-01 04:00", start), mk(500, "2026-12-08 04:00", start), mk(900, "2026-12-15 09:00", start), mk(902, "2026-12-15 09:00", kern)}, true)
	if len(w) != 2 || w[0].Markers != 2 || !w[0].Weak || w[1].StartLine != 900 || w[1].Weak {
		t.Fatalf("부팅 묶음 시작이 틀림: %+v", w)
	}
	// 부팅 때 rsyslog 시작 줄 바로 뒤에 커널 줄이 오고 RTC 차이로 시각이 9시간 어긋난 경우는 한 번의 부팅이다.
	w = clusterReboots([]bootMarker{mk(100, "2026-12-15 09:00", start), mk(102, "2026-12-15 18:00", kern)}, true)
	if len(w) != 1 {
		t.Fatalf("한 번의 부팅이 나뉨: %+v", w)
	}
}
