// config.go - 명령행 인자 파싱
package main

import (
	"fmt"
	"os"
	"strconv"
	"sync"
)

// Config 는 실행 인자다. bash 래퍼(gpu_install.sh)가 값을 채워 넘긴다.
type Config struct {
	AutofsPath string    // GPU 설치파일(.run)이 있는 디렉토리
	ListFile   string    // 대상 목록 파일
	Parallel   int       // 동시 처리 대수 (최대 maxParallel)
	MountUser  string    // 마운트 판정용 계정 (/user/<MountUser>)
	Gossh      string    // gossh 경로 (비우면 PATH 에서 찾음)
	Goscp      string    // goscp 경로 (비우면 실행 파일 옆, PATH 순서로 찾음)
	SkipDcgm   bool      // DCGM 을 설치하지 않는다 (--skip-dcgm)
	User       string    // 실행한 user (이력에 적음)
	History    string    // 이력 파일 (비우면 남기지 않음)
	Security   *Security // 보안 조치 버전 (nil 이면 판정하지 않음)
	LogDir     string    // 호스트별 로그 디렉토리 (실행할 때 logs/<날짜시각> 로 정함)

	rpms  memo[[]string]  // 저장소의 DCGM rpm 검색 결과
	repos memo[repoIndex] // 저장소 repodata
	fmx   memo[string]    // 로컬 저장소 rpm 에서 꺼낸 FM rpm

	tmpMu sync.Mutex
	tmps  []string // 끝날 때 지울 임시 디렉토리
}

func (c *Config) addTmp(d string) {
	c.tmpMu.Lock()
	defer c.tmpMu.Unlock()
	c.tmps = append(c.tmps, d)
}

func (c *Config) removeTmp() {
	for _, d := range c.tmps {
		os.RemoveAll(d)
	}
}

const (
	defaultList     = "./list"
	defaultParallel = 100
	maxParallel     = 450 // gossh 가 autofs 보호를 위해 쓰는 /user/ 동시 접속 제한과 같은 값
)

// ParseArgs 는 `[autofs경로] [list파일] [-p N] [--skip-dcgm] [-mount-user 계정] [-gossh 경로] [-goscp 경로] [-user 이름] [-history 파일] [-security-fixed 버전들] [-security-note 공지]` 를 읽는다.
// 위치 인자는 순서대로 autofs경로, list파일이고 옵션은 어느 위치에나 올 수 있다.
func ParseArgs(args []string) (*Config, error) {
	cfg := &Config{ListFile: defaultList, Parallel: defaultParallel}
	var pos []string
	var fixed, note string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "-h", "--help":
			return nil, errHelp
		case "--skip-dcgm":
			cfg.SkipDcgm = true
		case "-p", "-mount-user", "-gossh", "-goscp", "-user", "-history", "-security-fixed", "-security-note":
			if i+1 >= len(args) {
				return nil, fmt.Errorf("%s 옵션에 값이 필요합니다", a)
			}
			i++
			v := args[i]
			switch a {
			case "-p":
				n, err := strconv.Atoi(v)
				if err != nil || n < 1 {
					return nil, fmt.Errorf("-p 는 1 이상의 정수여야 합니다: %q", v)
				}
				cfg.Parallel = min(n, maxParallel)
			case "-mount-user":
				cfg.MountUser = v
			case "-gossh":
				cfg.Gossh = v
			case "-goscp":
				cfg.Goscp = v
			case "-user":
				cfg.User = v
			case "-history":
				cfg.History = v
			case "-security-fixed":
				fixed = v
			case "-security-note":
				note = v
			}
		default:
			if len(a) > 1 && a[0] == '-' {
				return nil, fmt.Errorf("알 수 없는 옵션: %s", a)
			}
			pos = append(pos, a)
		}
	}
	if len(pos) > 2 {
		return nil, fmt.Errorf("위치 인자가 너무 많습니다: %v", pos)
	}
	if len(pos) >= 1 && pos[0] != "" {
		cfg.AutofsPath = pos[0]
	}
	if len(pos) == 2 && pos[1] != "" {
		cfg.ListFile = pos[1]
	}
	if cfg.AutofsPath == "" {
		return nil, fmt.Errorf("autofs 경로가 필요합니다 (인자 또는 gpu_install.sh 의 AUTOFS_PATH)")
	}
	var err error
	if cfg.Security, err = ParseSecurity(fixed, note); err != nil {
		return nil, err
	}
	return cfg, nil
}
