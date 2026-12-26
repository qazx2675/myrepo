// 엔진: 목록·상태를 읽고 바꾼다. 화면은 Refresh 와 Snapshot 으로 보고, 나머지 메서드로 바꾼다.
// 모든 메서드는 여러 goroutine 에서 불러도 된다.
package main

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"sort"
	"sync"
	"syscall"
	"time"
)

type Engine struct {
	Cfg Config
	ID  string           // 잠금에 표시하는 사용자
	now func() time.Time // 시험에서 바꾼다

	mu         sync.Mutex
	rows       []Row
	listErrs   []string
	listStamp  stamp
	state      *State
	stateErr   string
	stateStamp stamp
	retryAt    time.Time     // 일시적 오류 뒤 다시 시도할 시각. 비어 있으면 시도하지 않는다
	retryWait  time.Duration // 1초부터 두 배씩 maxRetryWait 까지
	day        string
	missed     []string
	logStamp   stamp // logCache 를 읽은 때의 check.log
	logCache   []time.Time
	checking   *Holder
	editing    map[string]Holder
	rev, seen  uint64      // 바뀔 때마다 rev 가 오른다. Refresh 가 seen 을 맞춘다
	pending    *ListChange // 아직 Refresh 로 알리지 않은 목록 변화
}

// stamp 는 파일이 바뀌었는지 보는 값이다.
type stamp struct {
	mod  int64
	size int64
	ino  uint64
}

func stampOf(path string) stamp {
	fi, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	s := stamp{mod: fi.ModTime().UnixNano(), size: fi.Size()}
	if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
		s.ino = sys.Ino
	}
	return s
}

// Open 은 data 폴더를 만들고 처음 읽는다. state.json 이 깨져 있어도 열린다 (Snapshot.StateErr).
func Open(cfg Config) (*Engine, error) { return openAt(cfg, time.Now) }

func openAt(cfg Config, now func() time.Time) (*Engine, error) {
	for _, d := range []string{cfg.locksDir(), cfg.tmpDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	e := &Engine{Cfg: cfg, ID: identity(), now: now}
	e.Refresh()
	e.pending = nil
	return e, nil
}

func (e *Engine) today() string { return e.now().In(kst).Format("2006-01-02") }
func (e *Engine) stamp() string { return e.now().In(kst).Format("01-02 15:04") }

// loadList 는 목록 파일을 읽는다. 오류가 있으면 이전 목록(없으면 state 에 저장된 목록)을 유지한다.
func (e *Engine) loadList(st *State) ([]Row, bool) {
	s := stampOf(e.Cfg.List)
	b, err := os.ReadFile(e.Cfg.List)
	var rows []Row
	var errs []string
	if err != nil {
		errs = []string{"목록 파일을 읽을 수 없습니다: " + e.Cfg.List}
	} else {
		rows, errs = ParseList(string(b))
	}
	if !slices.Equal(errs, e.listErrs) {
		e.rev++
	}
	e.listStamp, e.listErrs = s, errs
	if len(errs) > 0 {
		if e.rows == nil && st != nil {
			e.rows = st.Rows
			e.rev++
		}
		return nil, false
	}
	if !slices.Equal(rows, e.rows) {
		if e.rows != nil {
			c := diffRows(e.rows, rows)
			if e.pending != nil {
				c.Added, c.Removed, c.Edited = c.Added+e.pending.Added, c.Removed+e.pending.Removed, c.Edited+e.pending.Edited
			}
			e.pending = &c
		}
		e.rows = rows
		e.rev++
	}
	return rows, true
}

// ListChange 는 목록 파일이 바뀌어 다시 읽은 결과다.
type ListChange struct{ Added, Removed, Edited int }

func (c ListChange) Text() string {
	return fmt.Sprintf("파일 반영: 추가 %d 삭제 %d 변경 %d", c.Added, c.Removed, c.Edited)
}

func diffRows(a, b []Row) ListChange {
	var c ListChange
	old := map[string]Row{}
	for _, r := range a {
		old[r.Host] = r
	}
	for _, r := range b {
		o, ok := old[r.Host]
		switch {
		case !ok:
			c.Added++
		case o != r:
			c.Edited++
		}
		delete(old, r.Host)
	}
	c.Removed = len(old)
	return c
}

// Refresh 는 파일의 수정 시각을 보고 바뀐 것만 다시 읽는다. 화면은 1초마다 부르고 changed 일 때만 다시 그린다.
// changed 는 지난 Refresh 뒤에 바뀐 것이 있으면 true 다 (자기가 바꾼 것 포함).
// list 는 그 사이에 목록 파일 내용이 바뀌었을 때만 nil 이 아니다.
func (e *Engine) Refresh() (changed bool, list *ListChange) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sync()
	changed, e.seen = e.rev != e.seen, e.rev
	list, e.pending = e.pending, nil
	return changed, list
}

// sync 는 파일을 읽어 메모리를 맞춘다. e.mu 를 가진 상태에서 부른다.
func (e *Engine) sync() {
	today := e.today()
	retry := !e.retryAt.IsZero() && !e.now().Before(e.retryAt)
	if retry || stampOf(e.Cfg.List) != e.listStamp || stampOf(e.Cfg.statePath()) != e.stateStamp || today != e.day {
		if e.day != today {
			e.rev++
		}
		if err := e.transact(nil); err != nil {
			e.stateStamp = stampOf(e.Cfg.statePath())
			e.loadList(e.state)
		}
		e.day = today
	}
	check, edits := e.heldLocks()
	if !reflect.DeepEqual(check, e.checking) || !reflect.DeepEqual(edits, e.editing) {
		e.checking, e.editing = check, edits
		e.rev++
	}
	if m := e.missedChecks(); !slices.Equal(m, e.missed) {
		e.missed = m
		e.rev++
	}
}

const maxRetryWait = 10 * time.Second

// stateFailed 는 state.json 오류를 화면에 알리고, 손상이 아니면 잠시 뒤 다시 시도하게 한다.
func (e *Engine) stateFailed(err error) {
	var corrupt *corruptError
	var only *errOnlyBackup
	if errors.As(err, &corrupt) {
		e.setStateErr(err.Error())
		e.retryAt, e.retryWait = time.Time{}, 0
		return
	}
	msg := err.Error()
	if !errors.As(err, &only) {
		msg = "상태 파일 오류 (자동으로 다시 시도합니다): " + msg
	}
	e.setStateErr(msg)
	e.retryWait = min(max(time.Second, 2*e.retryWait), maxRetryWait)
	e.retryAt = e.now().Add(e.retryWait)
}

func (e *Engine) setStateErr(msg string) {
	if msg != e.stateErr {
		e.stateErr = msg
		e.rev++
	}
}

// read 는 내부에서 최신 자료가 필요할 때 쓴다. Refresh 의 changed 를 소비하지 않는다.
func (e *Engine) read() *Snapshot {
	e.mu.Lock()
	if !e.retryAt.IsZero() {
		e.retryAt = e.now() // 지난 일시적 오류로 점검이나 기록을 막지 않게 지금 다시 시도한다
	}
	e.sync()
	e.mu.Unlock()
	return e.Snapshot()
}

// Snapshot 은 마지막으로 읽은 자료의 복사본이다. 파일을 읽지 않는다.
func (e *Engine) Snapshot() *Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := &Snapshot{
		Today: e.today(), ListErrs: slices.Clone(e.listErrs), StateErr: e.stateErr,
		Missed: slices.Clone(e.missed), Editing: map[string]Holder{}, Daily: map[string]map[string]int{},
	}
	if e.checking != nil {
		h := *e.checking
		s.Checking = &h
	}
	for k, v := range e.editing {
		s.Editing[k] = v
	}
	st := e.state
	if st == nil {
		st = &State{}
	}
	host := func(r Row) Host {
		var d HostData
		if rec := st.Hosts[r.Host]; rec != nil {
			d = rec.HostData
			d.Hist = slices.Clone(d.Hist)
		}
		return Host{Row: r, HostData: d, Status: statusOf(r, d, s.Today)}
	}
	for _, r := range e.rows {
		s.Hosts = append(s.Hosts, host(r))
	}
	for _, rec := range st.Hosts {
		if rec.IDate != "" {
			s.History = append(s.History, host(rec.Info))
		}
	}
	sort.Slice(s.History, func(i, j int) bool {
		a, b := s.History[i], s.History[j]
		if a.IDate != b.IDate {
			return a.IDate > b.IDate
		}
		return cmpText(a.Host, b.Host) < 0
	})
	s.Log = slices.Clone(st.Log)
	if st.LastCheck != nil {
		l := *st.LastCheck
		s.LastCheck = &l
	}
	for d, m := range st.Daily {
		c := map[string]int{}
		for k, v := range m {
			c[k] = v
		}
		s.Daily[d] = c
	}
	return s
}

// apply 는 잠금 안에서 change 를 적용하고 저장한다.
func (e *Engine) apply(change func(*State) error) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.transact(change)
}

// act 는 서버 이력과 전체 작업 이력에 남긴다.
func (e *Engine) act(st *State, host, label string) {
	e.hist(st, host, label)
	st.Log = append(st.Log, e.stamp()+" "+host+" "+label)
}

// hist 는 서버 이력에만 남긴다.
func (e *Engine) hist(st *State, host, label string) {
	if rec := st.Hosts[host]; rec != nil {
		rec.Hist = tail(append(rec.Hist, e.stamp()+" "+label), maxHist)
	}
}
