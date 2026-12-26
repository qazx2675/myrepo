package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	maxLog   = 500
	maxHist  = 50
	keepDays = 60
)

type LastCheck struct {
	At     string `json:"at"`
	Target int    `json:"target"`
	OK     int    `json:"ok"`
}

// Record 는 서버 한 대의 저장 값이다. Info 는 목록에서 지워진 뒤에도 이력에 쓴다.
type Record struct {
	Info Row `json:"info"`
	HostData
}

type State struct {
	Version   int                       `json:"version"`
	Created   time.Time                 `json:"created"`
	Rows      []Row                     `json:"rows"` // 마지막으로 정상이었던 목록
	Hosts     map[string]*Record        `json:"hosts"`
	Log       []string                  `json:"log"`
	LastCheck *LastCheck                `json:"lastCheck,omitempty"`
	Daily     map[string]map[string]int `json:"daily"`
}

func tail(s []string, n int) []string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

// corruptError 는 사람이 파일을 고칠 때까지 다시 시도하지 않는 오류다.
type corruptError struct{ msg string }

func (e *corruptError) Error() string { return e.msg }

// errOnlyBackup 은 state.json 이 없고 백업만 있는 경우다. 새로 만들면 다음 저장 때 백업까지 덮어쓴다.
type errOnlyBackup struct{ path string }

func (e *errOnlyBackup) Error() string { // 화면 알림줄 한 줄에 복구 명령이 모두 보이게 짧게 쓴다
	return "state.json 이 없습니다. 복구: cp -p " + shellQuote(e.path) + "{.bak,}"
}

// readState 는 파일과 백업이 모두 없으면 (nil, nil, nil), 깨졌으면 오류다.
func readState(path string) (*State, []byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if _, berr := os.Lstat(path + ".bak"); !errors.Is(berr, os.ErrNotExist) {
			return nil, nil, &errOnlyBackup{path}
		}
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	st := &State{}
	if err := json.Unmarshal(b, st); err != nil || st.Version != 1 {
		return nil, nil, &corruptError{fmt.Sprintf("state.json 이 손상되었습니다. 덮어쓰지 않습니다: %s (직전 백업: state.json.bak)", path)}
	}
	return st, b, nil
}

func writeAtomic(path string, b []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // rename 뒤에는 아무것도 하지 않는다
	_, err = f.Write(b)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// transact 는 state.lock 을 잡고, 다시 읽고, change 만 적용하고, 임시 파일+rename 으로 저장한다.
// change 가 오류를 돌려주면 저장하지 않는다. e.mu 를 가진 상태에서 부른다.
func (e *Engine) transact(change func(*State) error) (err error) {
	wait := 10 * time.Second
	if change == nil && !e.retryAt.IsZero() {
		wait = 200 * time.Millisecond // 다시 시도하는 동안 화면을 오래 막지 않는다
	}
	changeFailed := false
	defer func() {
		if err != nil && !changeFailed {
			e.stateFailed(err)
		}
	}()
	lk, err := os.OpenFile(filepath.Join(e.Cfg.locksDir(), "state.lock"), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer lk.Close()
	for end := time.Now().Add(wait); ; {
		err = syscall.Flock(int(lk.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(end) {
			return fmt.Errorf("state.lock 을 잡지 못했습니다: %w", err)
		}
		time.Sleep(5 * time.Millisecond)
	}

	path := e.Cfg.statePath()
	st, old, err := readState(path)
	if err != nil {
		return err
	}
	if st == nil {
		st = &State{Version: 1, Created: e.now()}
	}
	if st.Hosts == nil {
		st.Hosts = map[string]*Record{}
	}
	if st.Daily == nil {
		st.Daily = map[string]map[string]int{}
	}

	rows, listOK := e.loadList(st)
	if listOK {
		e.syncList(st, rows)
	}
	if change != nil {
		if err := change(st); err != nil {
			changeFailed = true
			e.stateStamp = stamp{} // 목록 반영이 저장되지 않았으므로 다음에 다시 읽는다
			return err
		}
	}
	e.recordDaily(st)
	st.Log = tail(st.Log, maxLog)

	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if !bytes.Equal(b, old) {
		if old != nil { // old 는 위에서 읽기에 성공한 내용이다
			if err := writeAtomic(path+".bak", old, 0o644); err != nil {
				return err
			}
		}
		if err := writeAtomic(path, b, 0o644); err != nil {
			return err
		}
	}
	e.setStateErr("")
	e.retryAt, e.retryWait = time.Time{}, 0
	e.state = st
	if now := stampOf(path); now != e.stateStamp {
		e.stateStamp = now
		e.rev++
	}
	return nil
}

// syncList 는 목록 변화를 저장 값에 반영한다. 저장된 목록과 비교하므로 여러 사용자가 봐도 이력은 한 번만 남는다.
func (e *Engine) syncList(st *State, rows []Row) {
	now := map[string]bool{}
	before := map[string]bool{}
	for _, r := range st.Rows {
		before[r.Host] = true
	}
	first := st.Rows == nil
	for _, r := range rows {
		now[r.Host] = true
		rec := st.Hosts[r.Host]
		if rec == nil {
			rec = &Record{HostData: HostData{Hist: []string{"목록에 등록됨"}}}
			st.Hosts[r.Host] = rec
		}
		rec.Info = r
		if !first && !before[r.Host] {
			st.Log = append(st.Log, e.stamp()+" "+r.Host+" 목록에 추가")
		}
	}
	for _, r := range st.Rows {
		if !now[r.Host] {
			st.Log = append(st.Log, e.stamp()+" "+r.Host+" 목록에서 삭제 (메모·이관 기록은 보관)")
		}
	}
	st.Rows = rows
}

// recordDaily 는 오늘의 서비스일자별 HW장애 대수를 남긴다.
func (e *Engine) recordDaily(st *State) {
	if len(st.Rows) == 0 {
		return
	}
	today := e.today()
	m := map[string]int{}
	for _, r := range st.Rows {
		if rec := st.Hosts[r.Host]; rec != nil && (Host{Status: statusOf(r, rec.HostData, today)}).Fault() {
			m[r.Date]++
		}
	}
	st.Daily[today] = m
	old := e.now().In(kst).AddDate(0, 0, -keepDays).Format("2006-01-02")
	for d := range st.Daily {
		if d < old {
			delete(st.Daily, d)
		}
	}
}
