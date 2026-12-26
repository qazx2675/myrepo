package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Holder 는 잠금을 가진 사용자다. 잠금 파일 내용이며 다른 사용자가 읽는다.
type Holder struct {
	ID    string `json:"id"`
	PID   int    `json:"pid"`
	Since string `json:"since"`
}

func (h Holder) Mine() bool { return h.PID == os.Getpid() }

// BusyError 는 다른 사용자가 잠금을 가지고 있을 때의 오류다.
type BusyError struct {
	Check bool              // 점검 잠금
	Hosts map[string]Holder // 수정 잠금
	By    Holder
}

func (e *BusyError) Error() string {
	if e.Check {
		return e.By.ID + " 점검 중"
	}
	var names []string
	for h := range e.Hosts {
		names = append(names, h)
	}
	sort.Strings(names)
	for i, h := range names {
		names[i] = h + " (" + e.Hosts[h].ID + " 수정 중)"
	}
	return strings.Join(names, ", ")
}

var parenRe = regexp.MustCompile(`\(([^)]*)\)`)

// identity 는 "접속IP (tty, pid N)" 이다. 모두 root 라서 계정 이름은 쓰지 않는다.
func identity() string {
	from := ""
	if f := strings.Fields(os.Getenv("SSH_CONNECTION")); len(f) > 0 {
		from = f[0]
	}
	if from == "" {
		if out, err := exec.Command("who", "-m").Output(); err == nil {
			from = strings.TrimSpace(string(out))
			if m := parenRe.FindStringSubmatch(from); m != nil {
				from = m[1]
			} else {
				from = strings.Join(strings.Fields(from), " ")
			}
		}
	}
	if from == "" {
		from = os.Getenv("DISPLAY")
	}
	if from == "" {
		from = "local"
	}
	info := fmt.Sprintf("pid %d", os.Getpid())
	if tty, err := os.Readlink("/proc/self/fd/0"); err == nil && strings.HasPrefix(tty, "/dev/") && tty != "/dev/null" {
		info = strings.TrimPrefix(tty, "/dev/") + ", " + info
	}
	return from + " (" + info + ")"
}

var errLocked = errors.New("locked")

// 화면 반응(100ms 미만)을 위해 짧게 둔다. 상태 확인과 겹치는 시간은 수 µs 다.
const lockWait = 20 * time.Millisecond

// tryLock 은 path 를 배타 잠금한다. 다른 사용자의 상태 확인(공유 잠금)과 겹칠 수 있어 잠깐 다시 시도한다.
// Go 는 파일을 CLOEXEC 로 열어서 gossh 가 잠금을 물려받지 않는다. 잠금 파일은 지우지 않는다.
func tryLock(path string, wait time.Duration) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	for end := time.Now().Add(wait); ; {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		if time.Now().After(end) {
			f.Close()
			return nil, errLocked
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func writeHolder(f *os.File, h Holder) error {
	b, _ := json.Marshal(h)
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err := f.WriteAt(b, 0)
	return err
}

func unlock(f *os.File) {
	f.Truncate(0) // 다른 사용자가 수정 시각으로 해제를 안다
	f.Close()
}

// probeLock 은 누군가 잠금을 가지고 있으면 그 사용자를 돌려준다.
// 프로세스가 죽으면 내용은 남고 잠금만 풀리므로, 내용이 있으면 잠금을 확인한다.
func probeLock(path string) (Holder, bool) {
	var h Holder
	f, err := os.Open(path)
	if err != nil {
		return h, false
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.Size() == 0 {
		return h, false
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) == nil {
		return h, false
	}
	b, _ := io.ReadAll(f)
	if json.Unmarshal(b, &h) != nil {
		h.ID = "다른 사용자"
	}
	return h, true
}

const (
	checkLockName = "check.lock"
	editPrefix    = "edit-"
)

func (e *Engine) editPath(host string) string {
	return filepath.Join(e.Cfg.locksDir(), editPrefix+url.PathEscape(host)+".lock")
}

func (e *Engine) holder() Holder {
	return Holder{ID: e.ID, PID: os.Getpid(), Since: e.stamp()}
}

// CheckLock 은 점검 잠금이다. RunCheck / RunHT 가 풀어 준다.
type CheckLock struct{ f *os.File }

func (l *CheckLock) Release() {
	if l != nil && l.f != nil {
		unlock(l.f)
		l.f = nil
	}
}

// LockCheck 는 기다리지 않는다. 사용 중이면 *BusyError.
func (e *Engine) LockCheck() (*CheckLock, error) {
	path := filepath.Join(e.Cfg.locksDir(), checkLockName)
	f, err := tryLock(path, lockWait)
	if errors.Is(err, errLocked) {
		h, ok := probeLock(path)
		if !ok || h.ID == "" {
			h.ID = "다른 사용자"
		}
		return nil, &BusyError{Check: true, By: h}
	}
	if err != nil {
		return nil, err
	}
	if err := writeHolder(f, e.holder()); err != nil {
		unlock(f)
		return nil, err
	}
	return &CheckLock{f}, nil
}

// HostLocks 는 서버별 수정 잠금 묶음이다. 메모·인시던트명을 입력하는 동안 가지고 있는다.
type HostLocks struct{ files map[string]*os.File }

func (l *HostLocks) Has(host string) bool { return l != nil && l.files[host] != nil }

func (l *HostLocks) Release() {
	if l == nil {
		return
	}
	for h, f := range l.files {
		unlock(f)
		delete(l.files, h)
	}
}

// LockHosts 는 모두 잠그거나 하나도 잠그지 않는다. 사용 중인 서버를 모두 담은 *BusyError 를 돌려준다.
func (e *Engine) LockHosts(hosts ...string) (*HostLocks, error) {
	l := &HostLocks{files: map[string]*os.File{}}
	busy := map[string]Holder{}
	sorted := append([]string(nil), hosts...)
	sort.Strings(sorted)
	for _, host := range sorted {
		if _, ok := busy[host]; ok || l.files[host] != nil {
			continue
		}
		f, err := tryLock(e.editPath(host), lockWait)
		if errors.Is(err, errLocked) {
			h, ok := probeLock(e.editPath(host))
			if !ok || h.ID == "" {
				h.ID = "다른 사용자"
			}
			busy[host] = h
			continue
		}
		if err == nil {
			l.files[host] = f
			err = writeHolder(f, e.holder())
		}
		if err != nil {
			l.Release()
			return nil, err
		}
	}
	if len(busy) > 0 {
		l.Release()
		return nil, &BusyError{Hosts: busy}
	}
	return l, nil
}

// heldLocks 는 지금 누가 무엇을 잠갔는지 읽는다.
func (e *Engine) heldLocks() (check *Holder, edits map[string]Holder) {
	edits = map[string]Holder{}
	ents, _ := os.ReadDir(e.Cfg.locksDir())
	for _, ent := range ents {
		name := ent.Name()
		isEdit := strings.HasPrefix(name, editPrefix) && strings.HasSuffix(name, ".lock")
		if name != checkLockName && !isEdit {
			continue
		}
		h, ok := probeLock(filepath.Join(e.Cfg.locksDir(), name))
		if !ok {
			continue
		}
		if name == checkLockName {
			check = &h
			continue
		}
		host, err := url.PathUnescape(strings.TrimSuffix(strings.TrimPrefix(name, editPrefix), ".lock"))
		if err == nil {
			edits[host] = h
		}
	}
	return check, edits
}
