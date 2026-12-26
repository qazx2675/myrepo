// Package sess 는 실행 중인 gosh 세션을 /proc 에서 읽어 모은다 (gosh -doctor).
// 읽기만 한다: 다른 프로그램을 실행하지 않고, 파일을 지우지 않는다.
// 예외는 둘이다: 세션이 자기 표지를 쓰는 WriteMarker (marker.go), 확인을 거친 세션에 신호를 보내는 act.go.
package sess

import (
	"gosh/internal/rundir"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

// hz 는 /proc 의 시간 단위(USER_HZ). 리눅스 사용자 공간에서는 항상 100 이다.
const hz = 100

type proc struct {
	PID, PPID, PGrp, SID, TTYNr, TPGID int
	Comm                               string
	CPU, Start                         uint64 // 틱
	RSS                                int64  // 바이트
	UID                                int
	Exe                                string // "" = 읽을 수 없음
	Argv0                              string // 파일 이름만
	NArgs                              int
	Env                                map[string]string // 아래 envKeys 만
}

var envKeys = map[string]bool{"GOSH_PID": true, "GOSH_ACTIVE": true, "GOSH_HOME": true, "TMPDIR": true, rundir.Env: true}

// parseStat 은 /proc/<pid>/stat 한 줄을 읽는다. comm 에는 공백·괄호가 들어갈 수 있어 마지막 ")" 로 나눈다.
func parseStat(s string) (p proc, ok bool) {
	i, j := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if i < 0 || j < i {
		return p, false
	}
	p.PID, _ = strconv.Atoi(strings.TrimSpace(s[:i]))
	p.Comm = s[i+1 : j]
	f := strings.Fields(s[j+1:]) // f[0] = 3번째 항목(state)
	if len(f) < 22 || p.PID <= 0 {
		return p, false
	}
	num := func(n int) int { v, _ := strconv.Atoi(f[n-3]); return v }
	u := func(n int) uint64 { v, _ := strconv.ParseUint(f[n-3], 10, 64); return v }
	p.PPID, p.PGrp, p.SID, p.TTYNr, p.TPGID = num(4), num(5), num(6), num(7), num(8)
	p.CPU = u(14) + u(15)
	p.Start = u(22)
	p.RSS = int64(num(24)) * int64(os.Getpagesize())
	return p, true
}

// ttyName 은 stat 의 tty_nr 을 /dev 아래 이름으로 바꾼다. 모르면 "".
func ttyName(nr int) string {
	major := (nr >> 8) & 0xfff
	minor := (nr & 0xff) | ((nr >> 12) & 0xfff00)
	switch {
	case major >= 136 && major <= 143:
		return "pts/" + strconv.Itoa((major-136)*256+minor)
	case major == 4 && minor < 64:
		return "tty" + strconv.Itoa(minor)
	case major == 4:
		return "ttyS" + strconv.Itoa(minor-64)
	}
	return ""
}

// readSmall 은 /proc 파일을 읽는다 (너무 크면 자른다).
func readSmall(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
	return string(b)
}

func readStat(root string, pid int) (proc, bool) {
	return parseStat(readSmall(filepath.Join(root, strconv.Itoa(pid), "stat")))
}

// readProcs 는 프로세스 표를 읽는다. 읽는 동안 끝난 것은 빠진다.
func readProcs(root string) map[int]*proc {
	m := map[int]*proc{}
	ents, err := os.ReadDir(root)
	if err != nil {
		return m
	}
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		dir := filepath.Join(root, e.Name())
		p, ok := readStat(root, pid)
		if !ok {
			continue
		}
		p.UID = -1
		for _, l := range strings.Split(readSmall(filepath.Join(dir, "status")), "\n") {
			if f := strings.Fields(l); len(f) > 1 && f[0] == "Uid:" {
				p.UID, _ = strconv.Atoi(f[1])
				break
			}
		}
		if p.UID < 0 {
			if fi, err := os.Stat(dir); err == nil {
				if st, ok := fi.Sys().(*syscall.Stat_t); ok {
					p.UID = int(st.Uid)
				}
			}
		}
		p.Exe, _ = os.Readlink(filepath.Join(dir, "exe"))
		if args := strings.Split(strings.TrimRight(readSmall(filepath.Join(dir, "cmdline")), "\x00"), "\x00"); args[0] != "" {
			p.NArgs, p.Argv0 = len(args), filepath.Base(args[0])
		}
		p.Env = map[string]string{}
		for _, kv := range strings.Split(readSmall(filepath.Join(dir, "environ")), "\x00") {
			if i := strings.IndexByte(kv, '='); i > 0 && envKeys[kv[:i]] {
				p.Env[kv[:i]] = kv[i+1:]
			}
		}
		m[pid] = &p
	}
	return m
}

// exeBase 는 실행 파일 이름이다 (" (deleted)" 제외).
func exeBase(exe string) string {
	return filepath.Base(strings.TrimSuffix(exe, " (deleted)"))
}

// isGoshExe: install.sh 가 옆으로 옮긴 .gosh.old.<시각> 도 gosh 다. gossh·goscp 는 아니다.
func isGoshExe(exe string) bool {
	b := exeBase(exe)
	return exe != "" && (strings.HasPrefix(b, "gosh") || strings.HasPrefix(b, ".gosh.old."))
}

// Clean 은 /proc 이나 파일에서 읽은 글자에서 제어 문자·방향 바꿈 문자를 없앤다 (화면에 찍기 전).
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == utf8.RuneError || unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, s)
}
