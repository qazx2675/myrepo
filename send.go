// send.go - goscp 로 scp 서버에 파일 전송, 크기별 동시 전송 제한, 서버끼리 같이 쓰는 조회 결과
package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// findGoscp 는 goscp 를 -goscp 값, 실행 파일과 같은 폴더, PATH 순서로 찾는다.
func findGoscp(cfg *Config) (string, error) {
	if cfg.Goscp != "" {
		return exec.LookPath(cfg.Goscp)
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "goscp")
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			if st.Mode()&0o111 == 0 { // zip·Windows 복사로 실행 권한이 빠진 경우
				os.Chmod(p, 0o755)
			}
			return exec.LookPath(p)
		}
	}
	return exec.LookPath("goscp")
}

// sendLimit 은 파일 크기별 동시 전송 대수다. goscp 의 -w 모드 기준(guard.go)과 같다.
// 여기서는 goscp 를 서버마다 따로 실행해 goscp 의 제한이 걸리지 않으므로 직접 지킨다.
func sendLimit(size int64) int {
	switch {
	case size < 1<<20:
		return 200
	case size < 50<<20:
		return 50
	case size < 500<<20:
		return 10
	}
	return 3
}

// sendSlots 는 크기 구간(sendLimit 값)마다 하나씩 둔 전송 자리다.
var sendSlots = map[int]chan struct{}{
	200: make(chan struct{}, 200),
	50:  make(chan struct{}, 50),
	10:  make(chan struct{}, 10),
	3:   make(chan struct{}, 3),
}

// goscpFile 은 관리 서버의 local 파일을 goscp 로 root@host:dir/ 에 보낸다.
// 자리를 기다리는 시간은 timeout 에 넣지 않는다.
func goscpFile(cfg *Config, local, host, dir string, timeout time.Duration) error {
	st, err := os.Stat(local)
	if err != nil {
		return err
	}
	slot := sendSlots[sendLimit(st.Size())]
	slot <- struct{}{}
	defer func() { <-slot }()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// -script: 비밀번호·디렉토리 생성 질문을 하지 않는다
	c := exec.CommandContext(ctx, cfg.Goscp, "-script", "-u", "root", "-no-bak", local, "root@"+host+":"+dir+"/")
	c.WaitDelay = 5 * time.Second
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	if err := runHostChild(c, host); err != nil {
		return fmt.Errorf("%v %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

// memo 는 키마다 한 번만 계산해 여러 서버가 결과를 같이 쓰게 한다(결과는 읽기만 한다).
type memo[T any] struct {
	mu sync.Mutex
	m  map[string]func() (T, error)
}

func (c *memo[T]) get(key string, f func() (T, error)) (T, error) {
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]func() (T, error){}
	}
	g, ok := c.m[key]
	if !ok {
		g = sync.OnceValues(f)
		c.m[key] = g
	}
	c.mu.Unlock()
	return g()
}
