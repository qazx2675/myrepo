package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// Config는 점검 패턴, 경로, 원격 실행 방식을 담는다. 환경에 맞게 JSON으로 덮어쓸 수 있다.
type Config struct {
	// Runner는 원격 호스트에서 명령을 실행하는 커맨드 템플릿이다.
	// {host} 는 대상 호스트, {cmd} 는 실행할 셸 명령으로 치환된다.
	// 기본값은 사용자가 만든 gossh: ["gossh","{host}","{cmd}"]
	Runner []string `json:"runner"`

	MessagesPath string `json:"messages_path"` // 예: /var/log/messages
	SaDir        string `json:"sa_dir"`        // 예: /var/log/sa

	// Patterns는 그룹명 -> ERE 조각 목록. 그룹명은 리포트 분류에 쓰인다.
	Patterns map[string][]string `json:"patterns"`
	// HardwareKey는 Patterns 중 하드웨어 장애 그룹명. dmesg와 교차확인에 쓰인다.
	HardwareKey string `json:"hardware_key"`
	// BootMarkers는 재부팅을 식별하는 로그 패턴(ERE 조각).
	BootMarkers []string `json:"boot_markers"`

	TimeoutSec int `json:"-"`

	// 컴파일된 정규식 (내부용)
	groupRE map[string]*regexp.Regexp `json:"-"`
	probRE  string                    `json:"-"`
	hwRE    string                    `json:"-"`
	bootRE  string                    `json:"-"`
}

func defaultConfig() *Config {
	return &Config{
		Runner:       []string{"gossh", "{host}", "{cmd}"},
		MessagesPath: "/var/log/messages",
		SaDir:        "/var/log/sa",
		HardwareKey:  "hardware",
		Patterns: map[string][]string{
			// 커널/OS 크리티컬
			"critical_os": {
				"kernel panic",
				"Kernel panic",
				"BUG:",
				"Oops",
				"general protection fault",
				"[Cc]all [Tt]race",
				"soft lockup",
				"hard LOCKUP",
				"watchdog: BUG",
				"Out of memory",
				"oom-killer",
				"segfault",
				"unable to handle kernel",
			},
			// 하드웨어 장애 (dmesg와 교차확인 대상)
			"hardware": {
				"Machine [Cc]heck",
				"mce:",
				"MCE ",
				"[Hh]ardware [Ee]rror",
				"EDAC",
				"[Cc]orrected error",
				"[Uu]ncorrected error",
				"[Cc]orrectable [Ee]rror",
				"temperature above threshold",
				"[Tt]hermal.*(throttl|critical|trip)",
				"Critical temperature",
				"CPU[0-9]+: (Core|Package) temperature",
				"I/O error",
				"medium error",
				"unrecovered read error",
				"ata[0-9]+.*error",
				"scsi.*error",
				"end_request",
				"critical medium error",
				"link is down",
				"Buffer I/O error",
			},
			// 파일시스템
			"filesystem": {
				"EXT4-fs error",
				"EXT4-fs.*(warning|corrupt)",
				"XFS.*([Ee]rror|[Cc]orrupt|[Ii]nternal error)",
				"Remounting filesystem read-only",
				"remounting filesystem read-only",
			},
		},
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
	if len(c.Runner) == 0 {
		c.Runner = def.Runner
	}
	if c.MessagesPath == "" {
		c.MessagesPath = def.MessagesPath
	}
	if c.SaDir == "" {
		c.SaDir = def.SaDir
	}
	if len(c.Patterns) == 0 {
		c.Patterns = def.Patterns
	}
	if c.HardwareKey == "" {
		c.HardwareKey = def.HardwareKey
	}
	if len(c.BootMarkers) == 0 {
		c.BootMarkers = def.BootMarkers
	}
	return &c, nil
}

// compile은 그룹별 ERE 결합 문자열과 Go 정규식을 만든다.
func (c *Config) compile() error {
	c.groupRE = map[string]*regexp.Regexp{}
	var all []string
	// 그룹명 정렬된 순서로 결합 (일관된 출력)
	for name, frags := range c.Patterns {
		joined := strings.Join(frags, "|")
		re, err := regexp.Compile("(?i)" + joined)
		if err != nil {
			return fmt.Errorf("그룹 %q: %w", name, err)
		}
		c.groupRE[name] = re
		all = append(all, frags...)
	}
	c.probRE = strings.Join(all, "|")
	if hw, ok := c.Patterns[c.HardwareKey]; ok {
		c.hwRE = strings.Join(hw, "|")
	}
	c.bootRE = strings.Join(c.BootMarkers, "|")
	return nil
}

// classify는 한 줄이 어떤 그룹에 속하는지 반환(복수 가능).
func (c *Config) classify(line string) []string {
	var hit []string
	for name, re := range c.groupRE {
		if re.MatchString(line) {
			hit = append(hit, name)
		}
	}
	return hit
}

// Options는 실행 시점의 선택지.
type Options struct {
	Date        string
	RebootDepth int
	AllReboots  bool
	From        string
	To          string
	Threshold   float64
	NoSar       bool

	DateT  time.Time
	FromT  time.Time
	ToT    time.Time
	hasDate bool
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
		if line != "" {
			hosts = append(hosts, line)
		}
	}
	return hosts, sc.Err()
}

// shellQuote는 문자열을 셸 작은따옴표로 안전하게 감싼다.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// syslogDatePrefix는 YYYY-MM-DD를 rsyslog 기본 포맷의 줄머리("Mon  D" / "Mon DD")로 바꾼다.
// 기본 rsyslog는 연도가 없고 일(day)은 공백 패딩됨: "Dec  1", "Dec 11".
func syslogDatePrefix(t time.Time) string {
	mon := t.Format("Jan")
	return fmt.Sprintf("%s %2d ", mon, t.Day())
}
