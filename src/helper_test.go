package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testList = `서비스일자	모델코드	VENDOR	hostname	job종류	사업부	HT	투입여부	비고
2026-12-12	2026005	DELL	web1	web	A사업부	ON	N	메인보드 교체
2026-12-12	2026005	DELL	web2	web	A사업부	ON	N
2026-12-19	2026012	HPE	db1	db	B사업부	OFF	N
2026-12-19	2026012	HPE	db2	db	B사업부	OFF	Y
2026-12-28	2026012	HPE	new1	db	B사업부	ON	N
`

// 가짜 gossh: 같은 폴더의 up.txt 에 있는 서버만 접속, ht_on.txt 에 있으면 Thread 2.
const fakeGossh = `#!/bin/bash
d=$(dirname "$0")
printf '%s\n' "$@" > "$d/args"
while [ $# -gt 0 ]; do [ "$1" = -w ] && { f=$2; shift; }; shift; done
[ -f "$d/sleep" ] && sleep "$(cat "$d/sleep")"
echo "profile: some warning"
while read -r h; do
  if grep -qx "$h" "$d/up.txt" 2>/dev/null; then
    echo "$h: /etc/profile: line 3: oops"
    echo "$h: __SH_OK__"
    grep -qx "$h" "$d/nothread.txt" 2>/dev/null && continue
    n=1; grep -qx "$h" "$d/ht_on.txt" 2>/dev/null && n=2
    echo "$h: Thread(s) per core:  $n"
  else
    echo "$h: ERROR: SSH fail" >&2
  fi
done < "$f"
echo x > "${f}_res_off"
`

// 마지막 서버를 출력하지 않고 멈춘다. 자식 sleep 도 함께 죽어야 한다.
const hangGossh = `#!/bin/bash
d=$(dirname "$0")
echo "web1: __SH_OK__"
echo "web1: Thread(s) per core:  2"
sleep 60 &
echo $! > "$d/pid"
wait
`

var t0 = time.Date(2026, 12, 26, 8, 12, 0, 0, kst)

type env struct {
	t   *testing.T
	dir string
	cfg Config
	now time.Time
	e   *Engine
}

func (v *env) write(name, content string) {
	v.t.Helper()
	mode := os.FileMode(0o644)
	if strings.HasPrefix(content, "#!") {
		mode = 0o755
	}
	p := filepath.Join(v.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		v.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		v.t.Fatal(err)
	}
}

func (v *env) read(name string) string {
	b, err := os.ReadFile(filepath.Join(v.dir, name))
	if err != nil {
		v.t.Fatal(err)
	}
	return string(b)
}

// open 은 또 한 명의 사용자다.
func (v *env) open(id string) *Engine {
	v.t.Helper()
	e, err := openAt(v.cfg, func() time.Time { return v.now })
	if err != nil {
		v.t.Fatal(err)
	}
	e.ID = id
	return e
}

func newEnv(t *testing.T) *env {
	t.Helper()
	t.Setenv("GOSH_SSH_JUMP", "")
	v := &env{t: t, dir: t.TempDir(), now: t0}
	v.write("servers.txt", testList)
	v.write("gossh", fakeGossh)
	v.write("up.txt", "web1\nnew1\n")
	v.write("ht_on.txt", "web1\nweb2\nnew1\n")
	cfg, err := LoadConfig(v.dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Gossh = filepath.Join(v.dir, "gossh")
	v.cfg = cfg
	v.e = v.open("userA")
	return v
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func host(t *testing.T, e *Engine, name string) Host {
	t.Helper()
	e.Refresh()
	h, ok := e.Snapshot().Host(name)
	if !ok {
		t.Fatalf("%s 없음", name)
	}
	return h
}

func memo(t *testing.T, e *Engine, name, text string) {
	t.Helper()
	l, err := e.LockHosts(name)
	must(t, err)
	defer l.Release()
	must(t, e.SetMemo(l, name, text))
}
