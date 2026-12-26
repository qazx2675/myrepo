package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const confName = "srv_handover.conf"

type Config struct {
	Dir          string // 설치 폴더
	Gossh        string
	List         string
	Data         string
	Jump         string // conf 의 JUMP. 비어 있으면 sharedJump 가 GOSH_SSH_JUMP 를 저장한다
	User         string // gossh -u. 비어 있으면 주지 않는다
	CheckTimeout time.Duration
}

// LoadConfig 는 dir/srv_handover.conf (KEY=value) 를 읽는다. 파일이 없으면 기본값을 쓴다.
func LoadConfig(dir string) (Config, error) {
	c := Config{Dir: dir, Gossh: "/usr/local/bin/gossh", List: "servers.txt", Data: "data", CheckTimeout: 5 * time.Minute}
	b, err := os.ReadFile(filepath.Join(dir, confName))
	if err != nil && !os.IsNotExist(err) {
		return c, err
	}
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return c, fmt.Errorf("%s %d번째 줄: KEY=value 형식이 아닙니다", confName, i+1)
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		if v == "" {
			continue
		}
		switch strings.TrimSpace(k) {
		case "GOSSH":
			c.Gossh = v
		case "LIST":
			c.List = v
		case "DATA":
			c.Data = v
		case "JUMP":
			c.Jump = v
		case "USER":
			c.User = v
		case "CHECK_TIMEOUT":
			d, err := time.ParseDuration(v)
			if err != nil || d <= 0 {
				return c, fmt.Errorf("CHECK_TIMEOUT 값이 잘못되었습니다: %s (예: 5m)", v)
			}
			c.CheckTimeout = d
		}
	}
	abs := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(dir, p)
	}
	c.List, c.Data = abs(c.List), abs(c.Data)
	// 경로 없이 이름만 쓰면 PATH 에서 찾는다. gossh 는 임시 폴더에서 실행되므로 상대 경로는 절대 경로로 바꾼다.
	if strings.Contains(c.Gossh, "/") {
		c.Gossh = abs(c.Gossh)
	}
	return c, nil
}

// sharedJump 는 점검에 쓸 점프 서버다. 모든 화면과 cron 이 같은 값을 쓰도록 conf 를 다시 읽고,
// conf 의 JUMP 가 비어 있고 이 세션에 GOSH_SSH_JUMP 가 있으면 conf 에 저장한다 (saved).
// 저장하지 못하면 err 와 함께 환경변수 값을 돌려준다.
func (c Config) sharedJump() (jump string, saved bool, err error) {
	env := strings.TrimSpace(os.Getenv("GOSH_SSH_JUMP"))
	if err := os.MkdirAll(c.locksDir(), 0o755); err != nil {
		return cmp.Or(c.Jump, env), false, err
	}
	lk, err := tryLock(filepath.Join(c.locksDir(), "conf.lock"), 2*time.Second)
	if err != nil {
		return cmp.Or(c.Jump, env), false, err
	}
	defer lk.Close()
	now, err := LoadConfig(c.Dir)
	if err != nil {
		return cmp.Or(c.Jump, env), false, err
	}
	if now.Jump != "" || env == "" {
		return now.Jump, false, nil
	}
	if err := setConf(c.Dir, "JUMP", env); err != nil {
		return env, false, err
	}
	return env, true, nil
}

func (c Config) statePath() string { return filepath.Join(c.Data, "state.json") }
func (c Config) locksDir() string  { return filepath.Join(c.Data, "locks") }
func (c Config) logPath() string   { return filepath.Join(c.Data, "check.log") }
func (c Config) tmpDir() string    { return filepath.Join(c.Data, "tmp") }
