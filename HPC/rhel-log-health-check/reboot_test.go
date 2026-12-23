package main

import (
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 재부팅 미탐 3가지 원인(부팅 마커, 로테이션 기본 범위, 점(.) 형식 로테이션)과 last 대조 시험.
// bash -c 러너로 로컬 임시 디렉터리를 원격 호스트처럼 쓴다.

// logFile은 시험용 로그 하나를 messages 계열 파일로 배치하는 정의다.
// age가 클수록 오래된 파일(mtime)로 만들어 실제 로테이션처럼 ls -t 순서가 나오게 한다.
type logFile struct {
	name    string // 예: messages, messages.1, messages.2.gz, messages-20261207.gz
	fixture string // testdata/reboot/ 아래 파일명
	age     time.Duration
}

func setupHost(t *testing.T, files []logFile) *Config {
	t.Helper()
	dir := t.TempDir()
	now := time.Now()
	for _, f := range files {
		src, err := os.ReadFile(filepath.Join("testdata", "reboot", f.fixture))
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(dir, f.name)
		if strings.HasSuffix(f.name, ".gz") {
			out, err := os.Create(dst)
			if err != nil {
				t.Fatal(err)
			}
			zw := gzip.NewWriter(out)
			zw.Write(src)
			zw.Close()
			out.Close()
		} else if err := os.WriteFile(dst, src, 0644); err != nil {
			t.Fatal(err)
		}
		mt := now.Add(-f.age)
		os.Chtimes(dst, mt, mt)
	}
	cfg := defaultConfig()
	cfg.RunnerMode = "per_host"
	cfg.Runner = []string{"bash", "-c", "{cmd}"}
	cfg.MessagesPath = filepath.Join(dir, "messages")
	cfg.InstallDatePaths = []string{filepath.Join(dir, "none")}
	cfg.CrashDir = filepath.Join(dir, "crash")
	cfg.TimeoutSec = 30
	// last·현재 시각은 시험용 고정값(실행 머신의 wtmp·날짜에 영향받지 않게)
	abs, _ := filepath.Abs(filepath.Join("testdata", "reboot", "last_reboot.txt"))
	cfg.LastCmd = "cat " + shellQuote(abs)
	cfg.nowCmd = "echo '2026-12-16 12:00:00'"
	if err := cfg.compile(); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func runHost(t *testing.T, cfg *Config, opt Options) *HostReport {
	t.Helper()
	opt.NoSar = true
	if opt.RebootDepth == 0 {
		opt.RebootDepth = 3
	}
	if err := opt.resolveDates(); err != nil {
		t.Fatal(err)
	}
	r := checkHostPerHost(cfg, opt, "localhost")
	if r.Err != nil {
		t.Fatalf("checkHostPerHost err: %v", r.Err)
	}
	return r
}

func rotationFiles() []logFile {
	return []logFile{
		{"messages", "rot_current.log", 0},
		{"messages.1", "rot_dot1.log", 72 * time.Hour},
		{"messages.2.gz", "rot_dot2.log", 240 * time.Hour},
	}
}

// 원인 1-a: printk 타임스탬프가 붙은 커널 줄 "kernel: [    0.000000] Linux version"
func TestBootMarker_KernelTimestamp(t *testing.T) {
	cfg := setupHost(t, []logFile{{"messages", "kernel_timestamp.log", 0}})
	r := runHost(t, cfg, Options{AllReboots: true, Rotated: -1})
	if len(r.Reboots) != 1 {
		t.Fatalf("Reboots=%d, want 1 (타임스탬프 붙은 Linux version 줄)", len(r.Reboots))
	}
	if !strings.Contains(r.Reboots[0].MarkerText, "Linux version") {
		t.Errorf("MarkerText=%q", r.Reboots[0].MarkerText)
	}
}

// 원인 1-b: RHEL 6~9 rsyslogd 시작 줄 "rsyslogd: [origin ...] start"
func TestBootMarker_RsyslogStart(t *testing.T) {
	cfg := setupHost(t, []logFile{{"messages", "rsyslog_start.log", 0}})
	r := runHost(t, cfg, Options{AllReboots: true, Rotated: -1})
	if len(r.Reboots) != 1 {
		t.Fatalf("Reboots=%d, want 1 (rsyslogd start 줄)", len(r.Reboots))
	}
}

// 한 번의 부팅에 마커가 여러 줄(수백 줄 간격 포함) 있어도 1회로 센다.
func TestBootMarker_OneBootCountedOnce(t *testing.T) {
	cfg := setupHost(t, []logFile{{"messages", "one_boot_many_markers.log", 0}})
	r := runHost(t, cfg, Options{AllReboots: true, Rotated: -1})
	if len(r.Reboots) != 1 {
		t.Fatalf("Reboots=%d, want 1 (한 부팅의 마커 여러 줄)", len(r.Reboots))
	}
}

// 원인 2·3: 현재 messages에는 부팅이 없고 점(.) 형식 로테이션 messages.1 / messages.2.gz에만 있다.
func TestRotated_DotFormatAndGz(t *testing.T) {
	cfg := setupHost(t, rotationFiles())
	r := runHost(t, cfg, Options{AllReboots: true, Rotated: -1})
	if len(r.Reboots) != 2 {
		t.Fatalf("Reboots=%d, want 2 (messages.1, messages.2.gz)", len(r.Reboots))
	}
	// 최근 1회만 볼 때는 messages.1의 12/8 부팅이어야 한다.
	r = runHost(t, cfg, Options{Rotated: -1})
	if len(r.Reboots) != 1 || !strings.Contains(r.Reboots[0].MarkerText, "Linux version") || !strings.HasSuffix(r.Reboots[0].File, "messages.1") {
		t.Fatalf("최근 재부팅 = %+v", r.Reboots)
	}
	// 재부팅 직전 Kernel panic / EXT4 오류가 전후 로그에 잡혀야 한다.
	var probs int
	for _, c := range r.Reboots[0].Context {
		if c.Problem {
			probs++
		}
	}
	if probs < 2 {
		t.Errorf("재부팅 전후 이상=%d, want >=2 (panic, EXT4)", probs)
	}
}

// dateext(dash) + gz 로테이션
func TestRotated_DashGz(t *testing.T) {
	cfg := setupHost(t, []logFile{
		{"messages", "rot_current.log", 0},
		{"messages-20261207.gz", "rot_dot2.log", 240 * time.Hour},
	})
	r := runHost(t, cfg, Options{AllReboots: true, Rotated: -1})
	if len(r.Reboots) != 1 {
		t.Fatalf("Reboots=%d, want 1 (messages-20261207.gz)", len(r.Reboots))
	}
}

// 날짜 지정 검사도 점(.) 형식·gz 로테이션을 읽어야 한다.
func TestDate_RotatedDotGz(t *testing.T) {
	cfg := setupHost(t, rotationFiles())
	r := runHost(t, cfg, Options{Date: "2026-11-30", Rotated: -1})
	if r.Date == nil || !r.Date.Present {
		t.Fatal("11/30 로그(messages.2.gz) 존재 미검출")
	}
	if len(r.Date.Criticals) == 0 {
		t.Error("11/30 mce 이상 미검출")
	}
}

// 원인 2: 옵션을 주지 않으면 보관된 로테이션 전체를 본다(main.go·health_check.sh 기본값).
func TestDefaults_ScanAllRotations(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `flag.Int("rotated", -1,`) {
		t.Error("main.go -rotated 기본값이 전체(-1)가 아님")
	}
	sh, err := os.ReadFile("health_check.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sh), "ALL_LOGS=1") || strings.Contains(string(sh), `ROTATED_CNT="1"`+"\nALL_LOGS=0") {
		t.Error("health_check.sh 기본값이 로테이션 전체가 아님")
	}
}

func statuses(lbs []LastBoot) map[string]string {
	m := map[string]string{}
	for _, lb := range lbs {
		m[lb.Time.Format("2006-01-02 15:04")] = lb.Status
	}
	return m
}

// last(wtmp) 대조: 로그에 있는 부팅 / 로그 기간 안인데 없는 부팅 / 보관 기간 밖을 구분한다.
func TestLast_CompareAllRotations(t *testing.T) {
	cfg := setupHost(t, rotationFiles())
	r := runHost(t, cfg, Options{Rotated: -1})
	want := map[string]string{
		"2026-12-08 09:00": LastMatched,
		"2026-12-03 14:00": LastMissing,
		"2026-11-30 06:00": LastMatched,
		"2026-10-01 07:00": LastExpired,
	}
	got := statuses(r.LastBoots)
	for k, v := range want {
		if got[k] != v {
			t.Errorf("last %s = %q, want %q (전체 %v)", k, got[k], v, got)
		}
	}
	if r.RotScanned != 2 || r.RotTotal != 2 {
		t.Errorf("로테이션 %d/%d, want 2/2", r.RotScanned, r.RotTotal)
	}
	if got := r.LogSince.Format("2006-01-02 15:04:05"); got != "2026-11-29 03:10:01" {
		t.Errorf("LogSince=%s", got)
	}
	rep := RenderReport([]*HostReport{r}, Options{Rotated: -1, NoSar: true, RebootDepth: 3})
	for _, s := range []string{"미탐·유실 의심 1", "2026-12-03 14:00"} {
		if !strings.Contains(rep, s) {
			t.Errorf("리포트에 %q 없음:\n%s", s, rep)
		}
	}
}

// -rotated 1: 최근 로테이션 1개만 보면 그 이전 last 기록은 '검사 범위 밖'으로 따로 표시한다.
func TestLast_RotatedLimit(t *testing.T) {
	cfg := setupHost(t, rotationFiles())
	r := runHost(t, cfg, Options{Rotated: 1, AllReboots: true})
	if len(r.Reboots) != 1 {
		t.Fatalf("Reboots=%d, want 1 (messages.1만 검사)", len(r.Reboots))
	}
	got := statuses(r.LastBoots)
	if got["2026-11-30 06:00"] != LastNotScanned || got["2026-10-01 07:00"] != LastNotScanned {
		t.Errorf("검사 범위 밖 판정 실패: %v", got)
	}
	if got["2026-12-08 09:00"] != LastMatched {
		t.Errorf("12/8 = %q", got["2026-12-08 09:00"])
	}
	rep := RenderReport([]*HostReport{r}, Options{Rotated: 1, NoSar: true, AllReboots: true, RebootDepth: 3})
	for _, s := range []string{"로테이션 1/2", "검사 범위 밖 3"} {
		if !strings.Contains(rep, s) {
			t.Errorf("리포트에 %q 없음:\n%s", s, rep)
		}
	}
}

// rsyslog 시작 줄만 있는 묶음은 '최근 재부팅'으로 고르지 않고, last에 없으면 서비스 재시작으로 표시한다.
func TestWeakMarker_NotChosenAsLatest(t *testing.T) {
	cfg := setupHost(t, []logFile{
		{"messages", "rsyslog_start.log", 0},
		{"messages.1", "kernel_timestamp.log", 72 * time.Hour},
	})
	cfg.LastCmd = "echo 'reb''oot   system boot  3.10.0-1160.el7.x Thu Dec 10 09:01:00 2026   still running'"
	r := runHost(t, cfg, Options{Rotated: -1})
	if len(r.Reboots) != 1 || r.Reboots[0].Weak || !strings.Contains(r.Reboots[0].MarkerText, "Linux version") {
		t.Fatalf("최근 재부팅이 커널 부팅(12/10)이 아님: %+v", r.Reboots)
	}
	r = runHost(t, cfg, Options{Rotated: -1, AllReboots: true})
	if len(r.Reboots) != 2 || !r.Reboots[1].Weak || r.Reboots[1].InLast != "no" {
		t.Fatalf("rsyslog 단독 묶음 판정 실패: %+v", r.Reboots)
	}
	rep := RenderReport([]*HostReport{r}, Options{Rotated: -1, NoSar: true, AllReboots: true, RebootDepth: 3})
	if !strings.Contains(rep, "rsyslog 서비스 재시작으로 보임") {
		t.Errorf("리포트 표시 없음:\n%s", rep)
	}
}

// config.json에 이전 기본 boot_markers가 그대로 있으면 새 기본값으로 바꿔 쓴다.
func TestLoadConfig_LegacyBootMarkersUpgraded(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	js := `{"boot_markers": ["kernel: Linux version","kernel: Command line:","systemd\\[1\\]: Startup finished","Booting Linux","syslogd.*restart"]}`
	os.WriteFile(p, []byte(js), 0644)
	c, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if !sameStrings(c.BootMarkers, defaultConfig().BootMarkers) {
		t.Errorf("BootMarkers=%v", c.BootMarkers)
	}
	if c.LastCmd == "" {
		t.Error("LastCmd 기본값 없음")
	}
}

// last 출력 해석: -F 형식과 짧은 형식, wtmp begins 줄 무시
func TestParseLast(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	lines := []string{
		"reboot   system boot  4.18.0-513.el8.x Tue Dec  8 09:00:20 2026   still running",
		"reboot   system boot  2.6.32-754.el6.x Thu Dec  3 14:00 - 08:59 (4+18:59)",
		"",
		"wtmp begins Thu Oct  1 06:59:00 2026",
	}
	lbs := parseLast(lines, now)
	if len(lbs) != 2 {
		t.Fatalf("len=%d", len(lbs))
	}
	if lbs[0].Time.Format("2006-01-02 15:04:05") != "2026-12-08 09:00:20" || lbs[1].Time.Format("2006-01-02 15:04") != "2026-12-03 14:00" {
		t.Errorf("got %v", lbs)
	}
}

// 큰 서버는 Linux version 줄과 Startup finished 줄 사이에 커널 메시지가 수백 줄 찍힌다. 그래도 1회.
func TestBootMarker_LongBootCountedOnce(t *testing.T) {
	cfg := setupHost(t, []logFile{{"messages", "long_boot.log", 0}})
	r := runHost(t, cfg, Options{AllReboots: true, Rotated: -1})
	if len(r.Reboots) != 1 {
		t.Fatalf("Reboots=%d, want 1 (마커 사이 600줄)", len(r.Reboots))
	}
}

// config.example.json의 boot_markers도 새 기본값과 같아야 한다(예시를 복사해 쓰면 미탐이 다시 생기므로).
func TestExampleConfig_BootMarkersCurrent(t *testing.T) {
	c, err := LoadConfig("config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	if !sameStrings(c.BootMarkers, defaultConfig().BootMarkers) {
		t.Errorf("config.example.json boot_markers=%v", c.BootMarkers)
	}
}
