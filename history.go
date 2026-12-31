package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
)

// ---------- 과거 기록 파일 ----------

const (
	histTimeFormat = "2006-01-02 15:04" // 글자 순서가 시각 순서와 같다

	histBroken  = "과거 기록 파일이 깨져 있어 옆으로 옮겨 두었습니다. 과거 업무량 파일을 다시 읽으세요"
	histMissing = "과거 기록 파일이 없습니다. 과거 업무량 파일을 다시 읽으세요"
	histLocked  = "과거 기록 파일을 읽지 못했습니다. 다른 프로그램이 쓰고 있는지 확인한 뒤 다시 실행하세요"
	histNotMade = "과거 기록 파일을 만들지 못했습니다. 프로그램 폴더에 쓸 수 있는지 확인하세요. 이번에는 전에 읽은 기록을 씁니다"
	histFailed  = "과거 기록을 준비하지 못했습니다. 과거 업무량 파일을 다시 읽으세요"
)

// histFile 은 worklog-history.json 의 내용이다. 과거 파일을 읽을 때만 쓴다.
type histFile struct {
	Path string    `json:"path"`
	Time string    `json:"time"`
	Rows []HistRow `json:"rows"`
}

func (s *Store) histPath() string { return filepath.Join(filepath.Dir(s.path), "worklog-history.json") }

func writeHistFile(path string, f histFile) error {
	b, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("과거 기록을 만들지 못했습니다: %w", err)
	}
	if err := writeFileAtomic(path, b); err != nil {
		return fmt.Errorf("과거 기록 파일을 저장하지 못했습니다: %w", err)
	}
	return nil
}

// SaveHistory 는 새로 읽은 과거 기록으로 바꾼다. 기록 파일을 먼저 쓰고, 그 경로와 시각을 자료 파일에 적는다.
func (s *Store) SaveHistory(path, now string, rows []HistRow) error {
	s.histMu.Lock()
	defer s.histMu.Unlock()
	if err := writeHistFile(s.histPath(), histFile{path, now, rows}); err != nil {
		return err
	}
	return s.Update(func(d *Data) { d.HistPath, d.HistTime, d.HistCount, d.OldHist = path, now, len(rows), nil })
}

// LoadHistory 는 과거 기록을 읽는다. v0.2.0 의 자료 파일에 있던 기록은 여기서 새 파일로 옮긴다.
// 새 파일을 다 쓴 뒤에 옛 것을 지우므로 도중에 꺼져도 기록이 남는다. notice 는 사용자에게 보일 문제다.
func (s *Store) LoadHistory() (rows []HistRow, notice string) {
	s.histMu.Lock()
	defer s.histMu.Unlock()
	d := s.Snapshot()
	var f *histFile
	b, err := os.ReadFile(s.histPath())
	switch {
	case err == nil:
		if json.Unmarshal(b, &f) != nil || f == nil {
			f, notice = nil, histBroken
			if moveBroken(s.histPath()) != nil {
				return d.OldHist, histLocked
			}
		}
	case !errors.Is(err, os.ErrNotExist):
		return d.OldHist, histLocked
	}
	// 두 곳에 모두 있으면 나중에 읽은 것을 쓴다. 옮기다 꺼진 경우에는 시각이 같다.
	if len(d.OldHist) > 0 && (f == nil || d.HistTime > f.Time) {
		f, notice = &histFile{d.HistPath, d.HistTime, d.OldHist}, ""
		if writeHistFile(s.histPath(), *f) != nil {
			return d.OldHist, histNotMade
		}
	}
	if f == nil {
		if notice == "" && d.HistCount > 0 {
			notice = histMissing
		}
		f = &histFile{Path: d.HistPath, Time: d.HistTime}
	}
	if len(d.OldHist) > 0 || d.HistPath != f.Path || d.HistTime != f.Time || d.HistCount != len(f.Rows) {
		// 저장하지 못해도 기록은 쓸 수 있고, 다음에 켤 때 다시 맞춘다
		s.Update(func(cur *Data) {
			if cur.HistTime <= f.Time { // 그사이 다른 창이 새로 읽었으면 그대로 둔다
				cur.HistPath, cur.HistTime, cur.HistCount, cur.OldHist = f.Path, f.Time, len(f.Rows), nil
			}
		})
	}
	return f.Rows, notice
}

// ---------- 과거 색인 ----------

// Past 는 과거 기록으로 만든 색인이다. 과거 파일이 바뀔 때만 다시 만들고, 만든 뒤에는 읽기만 한다.
type Past struct {
	total int              // 줄이기 전의 줄 수
	raw   []HistRow        // 읽은 줄 그대로("지난번처럼 채우기"에 쓴다)
	pairs map[string]int32 // pairKey → 번호
	freq  []int32          // 번호별 줄 수
	times [][]timeCount    // 번호별 처리시간
	rows  labelled         // 같은 줄을 하나로 줄인 색인. 이름표는 pairs 의 번호다
	nums  map[string]struct{}
	comp  pastWords
	texts []string // rows 와 같은 순서의 작업내용. 설정을 바꿀 때 전후를 비교하는 데 쓴다
	// people 은 요청자 이름마다 부서가 나온 횟수다. 부서 추천에 쓴다.
	people map[string]map[string]int
}

// squash 는 띄어쓰기와 대소문자가 다른 이름을 같게 만든다.
func squash(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }

func pairKey(gubun, detail string) string { return squash(gubun) + "\x00" + squash(detail) }

// numbersIn 은 한 칸에 적힌 번호들이다. 여러 개면 전체와 조각을 모두 준다.
func numbersIn(no string) []string {
	return append([]string{incKey(no)}, strings.FieldsFunc(incKey(no), func(r rune) bool { return strings.ContainsRune(" ,;/\t\r\n", r) })...)
}

// pastWorkers 는 과거 색인에 쓰는 작업 수다. 켜자마자 창이 뜨는 동안 만들므로 코어 하나는 남겨 둔다.
func pastWorkers(cpus int) int { return max(1, cpus-1) }

// NewPast 는 색인을 만든다. 글을 다듬는 일이 대부분이라 여러 코어로 나누어 한다.
func NewPast(hist []HistRow) *Past {
	p := &Past{raw: hist, people: map[string]map[string]int{}, total: len(hist), pairs: map[string]int32{}, nums: map[string]struct{}{}}
	norm, units, frags := make([]string, len(hist)), make([][]uint64, len(hist)), make([][]string, len(hist))
	const chunk = 500
	ok := eachLimited(pastWorkers(runtime.NumCPU()), (len(hist)+chunk-1)/chunk, func(c int) {
		for i := c * chunk; i < min((c+1)*chunk, len(hist)); i++ {
			norm[i], units[i] = normalize(blankBuiltin(hist[i].Work)), unitKeys(textItems(blankBuiltin(hist[i].Work)))
			frags[i] = fragments(hist[i].Work, hist[i].No)
		}
	})
	if !ok {
		panic("과거 색인") // 부르는 쪽이 받아서 빈 색인으로 계속한다
	}

	type rowKey struct {
		pair int32
		norm string
	}
	at := map[rowKey]int32{}
	var rows [][]uint64
	for i, h := range hist {
		addPerson(p.people, h.User, h.Dept)
		for _, no := range numbersIn(h.No) {
			if no != "" {
				p.nums[no] = struct{}{}
			}
		}
		k := pairKey(h.Gubun, h.Detail)
		pair, ok := p.pairs[k]
		if !ok {
			pair = int32(len(p.freq))
			p.pairs[k] = pair
			p.freq, p.times = append(p.freq, 0), append(p.times, nil)
		}
		p.freq[pair]++
		if h.Minutes > 0 {
			p.times[pair] = addTime(p.times[pair], h.Minutes, int32(i))
		}
		r, ok := at[rowKey{pair, norm[i]}]
		if !ok {
			r = int32(len(rows))
			at[rowKey{pair, norm[i]}] = r
			rows = append(rows, units[i])
			p.texts = append(p.texts, h.Work)
			p.rows.label, p.rows.count = append(p.rows.label, pair), append(p.rows.count, 0)
		}
		p.rows.count[r]++
	}
	p.rows.idx = newTextIndex(rows)
	p.comp = newPastWords(hist, frags)
	return p
}

// ---------- 준비 ----------

// index 는 요청이 쓰는 값의 묶음이다. 만든 뒤에는 읽기만 한다.
type index struct {
	rev   int64
	past  *Past
	m     *Matcher
	c     *Completer
	known map[string]bool // 이미 만든 파일의 번호
	// common 은 설정의 공통 처리시간 함수다.
	common string
}

// used 는 과거 업무량이나 이미 만든 파일에 있는 번호인지 본다.
func (x *index) used(no string) bool {
	_, ok := x.past.nums[incKey(no)]
	return ok || x.known[incKey(no)]
}

// pastIndex 는 뒤에서 준비하는 과거 색인과, 그것으로 만든 최근 묶음이다.
type pastIndex struct {
	mu   sync.Mutex
	done chan struct{} // 마지막으로 시작한 준비. 끝나면 닫힌다. nil 이면 시작 전
	past *Past
	msg  string // 과거 기록을 쓰지 못하는 이유

	buildMu sync.Mutex
	last    *index
}

func isClosed(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

func (p *pastIndex) ready() (ok bool, msg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.done != nil && isClosed(p.done), p.msg
}

func (p *pastIndex) running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.done != nil && !isClosed(p.done)
}

// startPast 는 read 가 준 기록으로 색인을 뒤에서 만든다. 패닉이 나도 프로그램은 계속되고, 빈 색인과 알림이 남는다.
func (s *Server) startPast(read func() ([]HistRow, string)) {
	done := make(chan struct{})
	s.past.mu.Lock()
	s.past.done = done
	s.past.mu.Unlock()
	go func() {
		var past *Past
		msg := histFailed
		defer func() {
			if recover() != nil {
				os.Stderr.Write(debug.Stack())
				past, msg = NewPast(nil), histFailed
			}
			s.past.mu.Lock()
			if s.past.done == done { // 그사이 새로 시작했으면 버린다
				s.past.past, s.past.msg = past, msg
			}
			s.past.mu.Unlock()
			close(done)
		}()
		rows, notice := read()
		past, msg = NewPast(rows), notice
	}()
}

// preparePast 는 저장된 과거 기록의 준비를 시작한다. 이미 시작했으면 아무것도 하지 않는다.
func (s *Server) preparePast() {
	s.past.mu.Lock()
	started := s.past.done != nil
	s.past.mu.Unlock()
	if !started {
		s.startPast(s.st.LoadHistory)
	}
}

// waitPast 는 과거 색인이 준비될 때까지 기다린다. 요청이 취소되면 false.
func (s *Server) waitPast(ctx context.Context) (*Past, bool) {
	s.preparePast()
	for {
		s.past.mu.Lock()
		done, past, ok := s.past.done, s.past.past, isClosed(s.past.done)
		s.past.mu.Unlock()
		if ok {
			return past, true
		}
		select {
		case <-done:
		case <-ctx.Done():
			return nil, false
		}
	}
}

// index 는 지금 자료에 맞는 묶음을 준다. 기준표, 학습, 설정이 바뀌면 작은 부분만 다시 만든다.
func (s *Server) index(ctx context.Context) (*index, bool) {
	past, ok := s.waitPast(ctx)
	if !ok {
		return nil, false
	}
	s.past.buildMu.Lock()
	defer s.past.buildMu.Unlock()
	if x := s.past.last; x != nil && x.past == past && x.rev == s.st.Rev() {
		return x, true
	}
	d := s.st.Snapshot()
	cfg := d.Cfg()
	x := &index{rev: d.rev, past: past, m: newMatcher(d.Refs, past, d.Learned, cfg), c: newCompleter(cfg, past.comp, d.Learned), known: map[string]bool{}, common: cfg.TimeFormula}
	for _, no := range d.Known {
		x.known[incKey(no)] = true
	}
	s.past.last = x
	return x, true
}
