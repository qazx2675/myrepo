package shell

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gosh/internal/hl"
)

// hl 지정 목록은 exit 뒤에도 남도록 파일에 저장한다 (lk 와 같은 자리).
// <설치경로>/var/hl.<사용자> — 그 폴더에 못 쓰는 계정은 ~/.gosh/hl.
// 한 줄에 "path<탭>절대경로" 또는 "cmd<탭>명령이름". 다른 창에서 바꾼 것도 다음 프롬프트에 반영한다.
type hlStore struct {
	file  string
	mtime time.Time
	size  int64
}

func (s *Session) hlFile() string {
	if s.hls.file != "" {
		return s.hls.file
	}
	u := s.user
	if u == "" {
		u = "user"
	}
	var cands []string
	if s.cfg.HistPath != "" {
		cands = append(cands, filepath.Join(filepath.Dir(s.cfg.HistPath), "hl."+u))
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		cands = append(cands, filepath.Join(h, ".gosh", "hl"))
	}
	for _, c := range cands {
		if lkWritable(c) {
			s.hls.file = c
			return c
		}
	}
	return ""
}

// hlLoadSaved 는 저장 파일이 바뀌었으면 다시 읽는다. 바뀌었으면 true.
func (s *Session) hlLoadSaved() bool {
	f := s.hlFile()
	if f == "" {
		return false
	}
	fi, err := statFresh(f)
	if err != nil {
		return false
	}
	if fi.ModTime().Equal(s.hls.mtime) && fi.Size() == s.hls.size {
		return false
	}
	s.hls.mtime, s.hls.size = fi.ModTime(), fi.Size()
	r, err := os.Open(f)
	if err != nil {
		return false
	}
	defer r.Close()
	var es []hlEntry
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		l := strings.TrimRight(sc.Text(), "\r")
		i := strings.IndexByte(l, '\t')
		if i <= 0 || strings.HasPrefix(l, "#") {
			continue
		}
		var e hlEntry
		switch l[:i] {
		case "cmd":
			e = hlEntry{cmd: l[i+1:], kind: hl.KCommand}
		case "path":
			p := filepath.Clean(l[i+1:])
			if !filepath.IsAbs(p) {
				continue
			}
			e = hlEntry{path: p, kind: hl.Classify(p)}
		default:
			continue
		}
		if !seen[e.key()] {
			seen[e.key()] = true
			es = append(es, e)
		}
	}
	s.hlEntries = es
	return true
}

// hlSaveStore 는 지금 hl 목록을 저장한다 (비었으면 머리줄만 남겨 다른 창도 비운 것을 알게 함).
func (s *Session) hlSaveStore() error {
	f := s.hlFile()
	if f == "" {
		return fmt.Errorf("hl 목록을 저장할 곳이 없습니다 (설치 폴더 var/ 와 ~/.gosh 모두 쓸 수 없음)")
	}
	var b strings.Builder
	b.WriteString("# gosh hl 지정 목록 (path<탭>경로 또는 cmd<탭>명령). hl 이름 / hl -d 이름 / hl -c 로 고치십시오\n")
	for _, e := range s.hlEntries {
		if e.cmd != "" {
			b.WriteString("cmd\t" + e.cmd + "\n")
		} else {
			b.WriteString("path\t" + e.path + "\n")
		}
	}
	tmp := fmt.Sprintf("%s.tmp.%d", f, os.Getpid())
	if err := os.WriteFile(tmp, []byte(b.String()), 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, f); err != nil {
		os.Remove(tmp)
		return err
	}
	if fi, err := os.Stat(f); err == nil {
		s.hls.mtime, s.hls.size = fi.ModTime(), fi.Size()
	}
	return nil
}

// statFresh 는 파일을 열어서 크기·시각을 읽는다. NFS 는 stat 만 하면 최대 수십 초 묵은 값을 주지만
// 열 때는 서버에 다시 물어서(close-to-open), 다른 서버에서 고친 hl·lk 목록이 다음 명령에 바로 보인다.
// 못 열면(권한 등) 예전처럼 stat.
func statFresh(p string) (os.FileInfo, error) {
	f, err := os.Open(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, err
		}
		return os.Stat(p)
	}
	defer f.Close()
	return f.Stat()
}
