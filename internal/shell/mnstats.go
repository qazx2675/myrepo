package shell

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"gosh/internal/guide"
)

// lk 의 Esc+번호·대문자 이동을 mn(toolhub) "자주 검색됨" 횟수에 더한다 (v1.9.0).
// toolhub 와 같은 파일(mn_stats.log)에 같은 형식("<시각>\t<dir.conf 의 이름>")으로 한 줄을 붙인다.
//   - dir.conf 에 있는 폴더만 센다 (없는 폴더는 mn 에 보이지도 않음).
//   - 파일은 만들지 않는다. 없거나 쓸 수 없으면 조용히 건너뛴다 (toolhub 와 같음).
//   - 이동과 입력을 기다리게 하지 않도록 따로 돌리고, 앞 기록이 아직 안 끝났으면(NFS 지연 등) 이번 것은 건너뛴다.
//   - 끄기: setenv GOSH_MN_STATS off

var mnStatBusy atomic.Bool

// mnStatOpen 은 시험에서 느린 파일시스템을 흉내 낼 때 바꾼다.
var mnStatOpen = func(p string) (*os.File, error) {
	return os.OpenFile(p, os.O_WRONLY|os.O_APPEND|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

// recordMnMove 는 바로 돌아온다. 실제 기록은 뒤에서 한다.
func (s *Session) recordMnMove(dir string) {
	if strings.EqualFold(os.Getenv("GOSH_MN_STATS"), "off") || dir == "" {
		return
	}
	if !mnStatBusy.CompareAndSwap(false, true) {
		return
	}
	home, hist := s.cfg.Home, s.cfg.HistPath
	go func() {
		defer mnStatBusy.Store(false)
		defer func() { _ = recover() }()
		conf := guide.Locate(home, hist).DirConf
		if conf == "" {
			return
		}
		key := mnKeyFor(conf, dir)
		if key == "" {
			return
		}
		stats := os.Getenv("MN_STATS")
		if stats == "" {
			stats = filepath.Join(filepath.Dir(conf), "mn_stats.log")
		}
		appendMnStat(stats, key)
	}()
}

// mnKeyFor 는 dir.conf 에서 dir 과 같은 폴더 줄의 이름(toolhub 가 횟수를 세는 키)을 찾는다. 없으면 "".
// 이름이 같은 글자이거나, 링크를 따라가 같은 폴더면 같은 것으로 본다.
func mnKeyFor(conf, dir string) string {
	f, err := os.Open(conf)
	if err != nil {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
	f.Close()
	home := os.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	want := filepath.Clean(dir)
	type ent struct{ key, path string }
	var ents []ent
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSuffix(line, "\r")
		t := strings.TrimSpace(line)
		if t == "" || line[0] == '#' || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		if len(t) >= 2 && t[0] == '[' && t[len(t)-1] == ']' {
			continue
		}
		name := t
		if k := strings.IndexByte(t, '|'); k >= 0 {
			name = t[:k]
		}
		name = strings.TrimSpace(name)
		var p string
		switch {
		case strings.HasPrefix(name, "/"):
			p = name
		case strings.HasPrefix(name, "~") && home != "":
			p = home + name[1:]
		default:
			continue
		}
		if filepath.Clean(p) == want {
			return name
		}
		ents = append(ents, ent{name, p})
	}
	wfi, err := os.Stat(want)
	if err != nil {
		return ""
	}
	for _, e := range ents {
		if fi, err := os.Stat(e.path); err == nil && os.SameFile(fi, wfi) {
			return e.key
		}
	}
	return ""
}

// appendMnStat 은 toolhub 의 RecordMove 와 같은 한 줄을 한 번에 붙인다. 파일을 만들지 않고 모든 오류를 무시한다.
func appendMnStat(path, key string) {
	f, err := mnStatOpen(path)
	if err != nil {
		return
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return
	}
	key = strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(key)
	_, _ = f.WriteString(time.Now().Format("2006-01-02T15:04") + "\t" + key + "\n")
}
