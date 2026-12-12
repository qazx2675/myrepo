package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Config는 점검 규칙, 경로, 원격 실행 방식을 담는다. 환경에 맞게 JSON으로 덮어쓸 수 있다.
type Config struct {
	// RunnerMode는 "gossh"(기본, -w -script 일괄 실행) 또는 "per_host"(개별 호스트 러너)다.
	RunnerMode string   `json:"runner_mode"`
	GosshBin   string   `json:"gossh_bin"`
	GosshArgs  []string `json:"gossh_args,omitempty"`

	// Runner는 RunnerMode=="per_host"일 때 사용하는 커맨드 템플릿이다.
	// 예: ["ssh","-o","BatchMode=yes","root@{host}","{cmd}"] 또는 ["bash","-c","{cmd}"]
	Runner []string `json:"runner"`

	MessagesPath     string   `json:"messages_path"`
	SaDir            string   `json:"sa_dir"`
	InstallDatePaths []string `json:"install_date_paths"`

	MinScore      int `json:"min_score"`
	ClusterWindow int `json:"cluster_window"`

	Rules        []Rule              `json:"rules,omitempty"`
	ExcludeRules []ExcludeRule       `json:"exclude_rules,omitempty"`
	Patterns     map[string][]string `json:"patterns,omitempty"` // 레거시 설정 호환용
	HardwareKey  string              `json:"hardware_key,omitempty"`
	BootMarkers  []string            `json:"boot_markers"`

	TimeoutSec int `json:"-"`

	// 컴파일된 프리필터 정규식 (POSIX ERE, grep용)
	prefilterRE string `json:"-"`
	hwPrefiltRE string `json:"-"`
	bootRE      string `json:"-"`
}

func defaultConfig() *Config {
	return &Config{
		RunnerMode:   "gossh",
		GosshBin:     "",
		Runner:       []string{"ssh", "-o", "BatchMode=yes", "root@{host}", "{cmd}"},
		MessagesPath: "/var/log/messages",
		SaDir:        "/var/log/sa",
		InstallDatePaths: []string{
			"/var/log/anaconda/anaconda.log",
			"/var/log/anaconda.log",
			"/root/anaconda.log",
			"/root/anaconda-ks.cfg",
			"/root/install.log",
		},
		MinScore:      100,
		ClusterWindow: 30,
		Rules:         defaultRules(),
		ExcludeRules:  defaultExcludeRules(),
		HardwareKey:   "hardware",
		BootMarkers: []string{
			"kernel: Linux version",
			"kernel: Command line:",
			`systemd\[1\]: Startup finished`,
			"Booting Linux",
			"syslogd.*restart",
		},
	}
}

// LoadConfig는 path가 비어 있으면 기본값을, 아니면 JSON을 읽어 비어 있는 필드를 기본값으로 채운다.
func LoadConfig(path string) (*Config, error) {
	def := defaultConfig()
	if path == "" {
		return def, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("JSON 파싱: %w", err)
	}
	if c.RunnerMode == "" {
		// 레거시 config에서 runner만 지정하고 gossh가 아니면 per_host로 호환 처리
		if len(c.Runner) > 0 && filepath.Base(c.Runner[0]) != "gossh" {
			c.RunnerMode = "per_host"
		} else {
			c.RunnerMode = def.RunnerMode
		}
	}
	if len(c.Runner) == 0 {
		c.Runner = def.Runner
	}
	if c.MessagesPath == "" {
		c.MessagesPath = def.MessagesPath
	}
	if c.SaDir == "" {
		c.SaDir = def.SaDir
	}
	if len(c.InstallDatePaths) == 0 {
		c.InstallDatePaths = def.InstallDatePaths
	}
	if c.MinScore <= 0 {
		c.MinScore = def.MinScore
	}
	if c.ClusterWindow <= 0 {
		c.ClusterWindow = def.ClusterWindow
	}
	if len(c.Rules) == 0 {
		if len(c.Patterns) > 0 {
			// 레거시 patterns 필드를 가중치 100 규칙으로 변환
			var keys []string
			for k := range c.Patterns {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, grp := range keys {
				for idx, p := range c.Patterns[grp] {
					c.Rules = append(c.Rules, Rule{
						ID:      fmt.Sprintf("legacy_%s_%d", grp, idx),
						Group:   grp,
						Pattern: p,
						Weight:  100,
						Desc:    fmt.Sprintf("%s 패턴", grp),
					})
				}
			}
		} else {
			c.Rules = def.Rules
		}
	}
	if len(c.ExcludeRules) == 0 {
		c.ExcludeRules = def.ExcludeRules
	}
	if c.HardwareKey == "" {
		c.HardwareKey = def.HardwareKey
	}
	if len(c.BootMarkers) == 0 {
		c.BootMarkers = def.BootMarkers
	}
	return &c, nil
}

// resolveGosshBin은 -gossh-bin -> GOSSH_BIN -> config.gossh_bin -> PATH -> /usr/local/bin/gossh 순으로 경로를 찾는다.
func resolveGosshBin(cfg *Config, opt Options) (string, error) {
	candidates := []string{
		opt.GosshBin,
		os.Getenv("GOSSH_BIN"),
		cfg.GosshBin,
	}
	for _, p := range candidates {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p, nil
		}
		if lp, err := exec.LookPath(p); err == nil {
			return lp, nil
		}
		return "", fmt.Errorf("지정한 gossh 실행 파일을 찾을 수 없습니다: %s", p)
	}
	if lp, err := exec.LookPath("gossh"); err == nil {
		return lp, nil
	}
	if fi, err := os.Stat("/usr/local/bin/gossh"); err == nil && !fi.IsDir() {
		return "/usr/local/bin/gossh", nil
	}
	return "", fmt.Errorf("gossh 실행 파일을 찾을 수 없습니다 (-gossh-bin 또는 GOSSH_BIN 환경변수로 경로를 지정하세요)")
}

// compile은 Go 규칙/제외 규칙과 원격 grep용 POSIX ERE 프리필터를 준비한다.
func (c *Config) compile() error {
	if err := compileRules(c.Rules, c.ExcludeRules); err != nil {
		return err
	}
	c.prefilterRE = buildPrefilterERE(c.Rules, nil)
	hwGroups := map[string]bool{
		"hardware":       true,
		"storage_hw":     true,
		"storage_san_fs": true,
		"storage_fs":     true,
		"hpc_gpu_ib":     true,
	}
	if c.HardwareKey != "" {
		hwGroups[c.HardwareKey] = true
	}
	c.hwPrefiltRE = buildPrefilterERE(c.Rules, hwGroups)
	c.bootRE = escapeGosshDangerWords(strings.Join(c.BootMarkers, "|"))
	return nil
}

// Options는 실행 시점의 선택지다.
type Options struct {
	Date        string
	RebootDepth int
	AllReboots  bool
	Rotated     int
	AllLogs     bool
	From        string
	To          string
	Threshold   float64
	NoSar       bool
	GosshBin    string
	MinScore    int
	Color       string
	Concurrency int
	BatchSize   int

	DateT    time.Time
	FromT    time.Time
	ToT      time.Time
	hasDate  bool
	useColor bool
}

func (o *Options) resolveDates() error {
	now := time.Now()
	if o.Date != "" {
		t, err := time.ParseInLocation("2006-01-02", o.Date, time.Local)
		if err != nil {
			return fmt.Errorf("-date 형식 오류 (YYYY-MM-DD): %w", err)
		}
		o.DateT = t
		o.hasDate = true
	}
	if o.To != "" {
		t, err := time.ParseInLocation("2006-01-02", o.To, time.Local)
		if err != nil {
			return fmt.Errorf("-to 형식 오류 (YYYY-MM-DD): %w", err)
		}
		o.ToT = t
	} else {
		o.ToT = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	}
	if o.From != "" {
		t, err := time.ParseInLocation("2006-01-02", o.From, time.Local)
		if err != nil {
			return fmt.Errorf("-from 형식 오류 (YYYY-MM-DD): %w", err)
		}
		o.FromT = t
	} else {
		o.FromT = o.ToT.AddDate(0, 0, -30)
	}
	if o.FromT.After(o.ToT) {
		return fmt.Errorf("-from(%s)이 -to(%s)보다 늦습니다", o.FromT.Format("2006-01-02"), o.ToT.Format("2006-01-02"))
	}
	return nil
}

// readHosts는 호스트 목록 파일을 읽어 공백/주석을 제거한다.
func readHosts(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var hosts []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// "host # 주석" 형태도 허용
		if i := strings.Index(line, "#"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line != "" && !seen[line] {
			seen[line] = true
			hosts = append(hosts, line)
		}
	}
	return hosts, sc.Err()
}

// shellQuote는 문자열을 셸 작은따옴표로 안전하게 감싼다.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// syslogDatePrefix는 YYYY-MM-DD를 rsyslog 전통 포맷("Mon DD") 및 RHEL 9 ISO-8601("YYYY-MM-DDT") ERE로 바꾼다.
func syslogDatePrefix(t time.Time) string {
	mon := t.Format("Jan")
	return fmt.Sprintf("(%s[[:space:]]+0?%d[[:space:]]|%s[T ])", mon, t.Day(), t.Format("2006-01-02"))
}
