// Package history 는 gosh 격리 히스토리이다.
// NFS 에서도 안전하도록 잠금(flock/fcntl)을 쓰지 않고, 명령을 실행할 때 O_APPEND 로 한 줄씩만 쓴다.
package history

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// MaxLoadBytes 는 시작할 때 파일 끝에서 읽는 최대 크기이다.
const MaxLoadBytes = 2 << 20

// MaxEntries 는 메모리에 두는 최대 개수이다.
const MaxEntries = 20000

// History 는 메모리 목록과 저장 경로를 가진다.
type History struct {
	Path    string
	Entries []string // 오래된 것 → 최근 것, 중복 없음

	// Archive 는 Ctrl+R 검색용 전체 기록이다 (기록 파일 전체 + tcsh ~/.history 등). 오래된 것 → 최근 것.
	Archive []string
	arcSig  string
}

// MaxArchive 는 검색용으로 읽는 최대 줄 수이다.
const MaxArchive = 300000

// LoadArchive 는 paths 의 파일을 처음부터 끝까지 읽어 검색용 전체 기록을 만든다.
// 파일 크기·시각이 그대로면 다시 읽지 않는다. tcsh 기록 파일의 "#+시각" 줄은 건너뛴다.
func (h *History) LoadArchive(paths []string) {
	var sig strings.Builder
	var ok []string
	for _, p := range paths {
		if p == "" {
			continue
		}
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() {
			continue
		}
		fmt.Fprintf(&sig, "%s:%d:%d;", p, fi.Size(), fi.ModTime().UnixNano())
		ok = append(ok, p)
	}
	if sig.String() == h.arcSig {
		return
	}
	h.arcSig = sig.String()
	seen := map[string]bool{}
	var all []string
	for _, p := range ok {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(data), "\n") {
			l = strings.TrimRight(l, "\r")
			if strings.TrimSpace(l) == "" || strings.HasPrefix(l, "#+") {
				continue
			}
			all = append(all, l)
		}
	}
	// 같은 명령은 가장 최근 것만 남긴다
	var out []string
	for i := len(all) - 1; i >= 0 && len(out) < MaxArchive; i-- {
		if !seen[all[i]] {
			seen[all[i]] = true
			out = append(out, all[i])
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	h.Archive = out
}

// Load 는 path 의 끝부분을 읽는다. 파일이 없어도 오류가 아니다.
func Load(path string) *History {
	h := &History{Path: path}
	f, err := os.Open(path)
	if err != nil {
		return h
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return h
	}
	off := int64(0)
	if st.Size() > MaxLoadBytes {
		off = st.Size() - MaxLoadBytes
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return h
	}
	data, _ := io.ReadAll(io.LimitReader(f, MaxLoadBytes))
	lines := strings.Split(string(data), "\n")
	if off > 0 && len(lines) > 0 {
		lines = lines[1:] // 잘린 첫 줄 버림
	}
	for _, l := range lines {
		h.add(l)
	}
	return h
}

func (h *History) add(l string) {
	l = strings.TrimRight(l, "\r")
	if strings.TrimSpace(l) == "" {
		return
	}
	n := len(h.Entries)
	if n > 0 && h.Entries[n-1] == l {
		return
	}
	// 이미 있으면 뒤로 옮긴다 (최근 사용 우선)
	for i := n - 1; i >= 0 && i >= n-2000; i-- {
		if h.Entries[i] == l {
			copy(h.Entries[i:], h.Entries[i+1:])
			h.Entries[n-1] = l
			return
		}
	}
	h.Entries = append(h.Entries, l)
	if len(h.Entries) > MaxEntries {
		h.Entries = append([]string(nil), h.Entries[len(h.Entries)-MaxEntries/2:]...)
	}
}

// Add 는 메모리에 넣고 파일에 한 줄 덧붙인다. 공백으로 시작하는 명령은 기록하지 않는다.
func (h *History) Add(l string) error {
	if strings.HasPrefix(l, " ") || strings.TrimSpace(l) == "" || hasCtl(l) {
		return nil
	}
	h.add(l)
	if h.Path == "" {
		return nil
	}
	f, err := os.OpenFile(h.Path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write([]byte(l + "\n")) // 한 번의 write 로 끝낸다
	cerr := f.Close()
	if err != nil {
		return err
	}
	return cerr
}

// hasCtl 은 탭을 뺀 제어문자가 있는지 본다. 그런 줄은 기록하지 않는다.
func hasCtl(s string) bool {
	for _, r := range s {
		if (r < 0x20 && r != '\t') || r == 0x7f {
			return true
		}
	}
	return false
}

// Suggest 는 prefix 로 시작하는 가장 최근 항목을 돌려준다 (고스트 자동완성).
func (h *History) Suggest(prefix string) string {
	if prefix == "" {
		return ""
	}
	for i := len(h.Entries) - 1; i >= 0; i-- {
		e := h.Entries[i]
		if len(e) > len(prefix) && strings.HasPrefix(e, prefix) {
			return e
		}
	}
	return ""
}

// Match 는 퍼지 검색 결과 하나이다.
type Match struct {
	Text  string
	Score int
	Pos   []int // 일치한 룬 위치
}

// Fuzzy 는 query 의 글자가 순서대로 들어 있는 항목을 점수순(최근 우선)으로 돌려준다.
func (h *History) Fuzzy(query string, limit int) []Match {
	var out []Match
	q := []rune(strings.ToLower(query))
	// 메모리 목록(최근) 다음에 전체 기록(Archive)까지 본다. 화면 표시만 limit 개로 자른다.
	seen := make(map[string]bool, len(h.Entries))
	total := len(h.Entries) + len(h.Archive)
	try := func(e string, rank int) {
		if seen[e] {
			return
		}
		seen[e] = true
		sc, pos, ok := score([]rune(e), q)
		if !ok {
			return
		}
		// 최근일수록 가점
		sc += (rank * 10) / (total + 1)
		out = append(out, Match{e, sc, pos})
	}
	for i := len(h.Entries) - 1; i >= 0 && len(out) < 50000; i-- {
		try(h.Entries[i], len(h.Archive)+i)
	}
	for i := len(h.Archive) - 1; i >= 0 && len(out) < 50000; i-- {
		try(h.Archive[i], i)
	}
	// 안정 정렬(삽입 정렬은 느리므로 간단한 병합 대신 sort 사용)
	sortMatches(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func score(s, q []rune) (int, []int, bool) {
	if len(q) == 0 {
		return 0, nil, true
	}
	lower := []rune(strings.ToLower(string(s)))
	if len(lower) != len(s) {
		lower = s
	}
	// 연속 부분 문자열이면 큰 가점
	if idx := indexRunes(lower, q); idx >= 0 {
		pos := make([]int, len(q))
		for i := range q {
			pos[i] = idx + i
		}
		sc := 1000 - idx
		if idx == 0 {
			sc += 200
		}
		return sc, pos, true
	}
	pos := make([]int, 0, len(q))
	j := 0
	gaps := 0
	last := -1
	for i, r := range lower {
		if j < len(q) && r == q[j] {
			if last >= 0 {
				gaps += i - last - 1
			}
			pos = append(pos, i)
			last = i
			j++
		}
	}
	if j < len(q) {
		return 0, nil, false
	}
	return 500 - gaps, pos, true
}

func indexRunes(s, q []rune) int {
	for i := 0; i+len(q) <= len(s); i++ {
		ok := true
		for k := range q {
			if s[i+k] != q[k] {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}
