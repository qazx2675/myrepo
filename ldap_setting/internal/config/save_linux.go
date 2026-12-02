package config

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// lockWait 는 다른 사람의 저장이 끝나기를 기다리는 시간입니다.
const lockWait = 10 * time.Second

// confLock 은 설정 파일 하나의 저장 잠금입니다. 설정 파일은 rename 으로 바뀌므로(inode 가 달라짐)
// 바뀌지 않는 잠금 파일(.<이름>.lock)을 잠급니다. 이 파일은 지우지 않습니다.
type confLock struct {
	f    *os.File
	real string // 심볼릭 링크를 따라간 실제 설정 파일
}

func realPath(path string) (string, error) {
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(p)
}

func hiddenName(real, suffix string) string {
	return filepath.Join(filepath.Dir(real), "."+filepath.Base(real)+suffix)
}

// lockConf 는 링크가 가리키는 실제 파일 기준으로 잠그므로 링크와 원래 경로 중 어느 쪽으로 저장해도 겹치지 않습니다.
func lockConf(path string) (*confLock, error) {
	deadline := time.Now().Add(lockWait)
	for {
		real, err := realPath(path)
		if err != nil {
			return nil, err
		}
		name := hiddenName(real, ".lock")
		f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
		if err != nil {
			return nil, err
		}
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			// 잠그는 동안 잠금 파일이나 링크가 바뀌었으면 다시 잠급니다.
			held, e1 := f.Stat()
			onDisk, e2 := os.Lstat(name)
			again, e3 := realPath(path)
			if e1 == nil && e2 == nil && e3 == nil && os.SameFile(held, onDisk) && again == real {
				if !held.Mode().IsRegular() {
					f.Close()
					return nil, fmt.Errorf("잠금 파일이 일반 파일이 아닙니다: %s", name)
				}
				// root 가 만든 잠금 파일도 설정 파일의 소유자가 쓸 수 있게 합니다.
				if st, err := os.Stat(real); err == nil {
					_ = chownLike(f, st)
				}
				return &confLock{f, real}, nil
			}
		}
		f.Close()
		if err != nil && err != syscall.EWOULDBLOCK && err != syscall.EINTR {
			return nil, fmt.Errorf("잠금: %w", err)
		}
		if time.Now().After(deadline) {
			return nil, errors.New("다른 사람이 설정 파일을 저장하고 있습니다. 잠시 뒤에 다시 시도하십시오")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (l *confLock) unlock() { l.f.Close() }

// removeStale 은 저장 중에 강제로 끝난 프로세스가 남긴 임시 파일을 지웁니다.
// 임시 파일은 잠금을 잡은 동안에만 있으므로, 잠금을 잡은 뒤에 보이는 것은 모두 남은 것입니다.
func (l *confLock) removeStale() {
	ents, err := os.ReadDir(filepath.Dir(l.real))
	if err != nil {
		return
	}
	prefix := filepath.Base(hiddenName(l.real, ".tmp."))
	for _, e := range ents {
		if e.Type().IsRegular() && len(e.Name()) == len(prefix)+16 && e.Name()[:len(prefix)] == prefix {
			_ = os.Remove(filepath.Join(filepath.Dir(l.real), e.Name()))
		}
	}
}

// chownLike 는 f 의 소유자를 st 와 같게 합니다.
func chownLike(f *os.File, st os.FileInfo) error {
	want := st.Sys().(*syscall.Stat_t)
	now, err := f.Stat()
	if err != nil {
		return err
	}
	if cur := now.Sys().(*syscall.Stat_t); cur.Uid == want.Uid && cur.Gid == want.Gid {
		return nil
	}
	return f.Chown(int(want.Uid), int(want.Gid))
}

// writeTemp 는 같은 폴더에 권한 600 인 임시 파일을 새로 쓰고 디스크에 반영한 뒤, 다시 읽어 비교합니다.
func (l *confLock) writeTemp(data []byte, like os.FileInfo) (name string, err error) {
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	name = hiddenName(l.real, fmt.Sprintf(".tmp.%x", id))
	if err := writeNew(name, data, like); err != nil {
		return "", err
	}
	return name, nil
}

// writeNew 는 없던 파일만 새로 만듭니다(링크나 기존 파일이면 오류). 실패하면 지웁니다.
func writeNew(name string, data []byte, like os.FileInfo) (err error) {
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			_ = os.Remove(name)
		}
	}()
	if like != nil {
		if err := chownLike(f, like); err != nil {
			return fmt.Errorf("소유자를 유지할 수 없습니다: %w", err)
		}
	}
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	got, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, data) {
		return errors.New("쓴 내용이 다릅니다")
	}
	return nil
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// readConf 는 설정 파일의 내용과 정보를 함께 읽습니다.
func readConf(path string) ([]byte, os.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("일반 파일이 아닙니다: %s", path)
	}
	data, err := io.ReadAll(f)
	return data, st, err
}

// readBase 는 수동 입력의 바탕이 될 지금 설정을 읽고 검사합니다. 인프라가 하나도 없어도 됩니다.
func readBase(path string) (string, os.FileInfo, *Config, error) {
	data, st, err := readConf(path)
	if err != nil {
		return "", nil, nil, err
	}
	c, err := load(path, string(data))
	if err != nil && err != errNoInfra {
		return "", nil, nil, err
	}
	if err := checkOrderDups(path, string(data)); err != nil {
		return "", nil, nil, err
	}
	return string(data), st, c, nil
}

// ReadForInput 은 수동 입력에 쓸 지금 설정을 읽습니다.
func ReadForInput(path string) (*Config, error) {
	_, _, c, err := readBase(path)
	return c, err
}

// CheckWritable 은 설정 파일과 폴더에 저장할 수 있는지 실제로 써 보며 확인합니다(설정 파일은 바꾸지 않음).
func CheckWritable(path string) error {
	lk, err := lockConf(path)
	if err != nil {
		return err
	}
	defer lk.unlock()
	lk.removeStale()
	f, err := os.OpenFile(lk.real, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	f.Close()
	if err != nil {
		return err
	}
	tmp, err := lk.writeTemp(make([]byte, st.Size()+4096), st)
	if err != nil {
		return err
	}
	return os.Remove(tmp)
}

// prepare 는 최신 설정으로 다시 확인합니다. 저장과 이번만 사용이 같이 씁니다.
func (d Draft) prepare(c *Config) error {
	if err := d.checkStale(c); err != nil {
		return err
	}
	return d.Check(c)
}

// Save 는 새 인프라를 설정 파일에 저장합니다. 돌려주는 값은 원본의 백업 경로입니다.
// 오류이면 설정 파일은 바뀌지 않았습니다. 교체까지 끝났지만 폴더를 디스크에 반영하지 못했으면
// 저장된 것이므로 오류 대신 warn 으로 알립니다.
func (d Draft) Save(path string) (backup, warn string, err error) {
	lk, err := lockConf(path)
	if err != nil {
		return "", "", err
	}
	defer lk.unlock()
	lk.removeStale()

	oldData, st, old, err := readBase(lk.real)
	if err != nil {
		return "", "", err
	}
	if err := d.prepare(old); err != nil {
		return "", "", err
	}
	if same := old.SameLDAP(d.Infra); same != "" {
		return "", "", &SameLDAPError{same}
	}

	newData := d.compose(oldData, old)
	tmp, err := lk.writeTemp([]byte(newData), st)
	if err != nil {
		return "", "", err
	}
	defer os.Remove(tmp) // rename 이 끝나면 없는 이름입니다
	if err := d.verifyFile(tmp, newData, oldData, old); err != nil {
		return "", "", err
	}

	// 원본 백업도 임시 파일로 다 쓴 다음 이름을 붙여, 중간에 끝나도 덜 쓴 백업이 남지 않게 합니다.
	bakTmp, err := lk.writeTemp([]byte(oldData), st)
	if err != nil {
		return "", "", err
	}
	defer os.Remove(bakTmp)

	// 잠금을 모르는 편집기가 그사이 파일을 바꿨는지 마지막으로 봅니다.
	now, nowSt, err := readConf(lk.real)
	if err != nil {
		return "", "", err
	}
	if !os.SameFile(st, nowSt) || string(now) != oldData {
		return "", "", errors.New("저장하는 동안 다른 프로그램이 설정 파일을 바꿨습니다. 다시 저장하십시오")
	}

	base := lk.real + ".bak." + time.Now().Format("20060102150405")
	backup = base
	for i := 1; ; i++ {
		// Link 는 이미 있는 이름을 덮어쓰지 않습니다.
		if err = os.Link(bakTmp, backup); err == nil {
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return "", "", err
		}
		backup = fmt.Sprintf("%s-%d", base, i)
	}
	dir := filepath.Dir(lk.real)
	if err := syncDir(dir); err != nil {
		_ = os.Remove(backup)
		return "", "", err
	}
	if err := os.Rename(tmp, lk.real); err != nil {
		_ = os.Remove(backup)
		return "", "", err
	}
	if err := syncDir(dir); err != nil {
		warn = fmt.Sprintf("저장은 됐지만 폴더를 디스크에 반영하지 못했습니다: %v", err)
	}
	return backup, warn, nil
}

// WriteOnce 는 이번 작업에만 쓸 전체 설정을 out 에 새로 만듭니다(권한 600). 원래 설정 파일은 바꾸지 않습니다.
// 체크가 인프라를 추측하지 않고 이름으로 고르므로 LDAP 값이 같은 인프라가 있어도 만듭니다.
func (d Draft) WriteOnce(path, out string) error {
	oldData, _, old, err := readBase(path)
	if err != nil {
		return err
	}
	if err := d.prepare(old); err != nil {
		return err
	}
	newData := d.compose(oldData, old)
	if err := writeNew(out, []byte(newData), nil); err != nil {
		return err
	}
	if err := d.verifyFile(out, newData, oldData, old); err != nil {
		_ = os.Remove(out)
		return err
	}
	return nil
}

// ErrorText 는 저장 오류를 화면에 보일 이유로 바꿉니다.
func ErrorText(err error) string {
	switch {
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return "디스크 공간이 부족합니다"
	case errors.Is(err, syscall.EROFS):
		return "읽기 전용 파일 시스템이라 쓸 수 없습니다"
	case errors.Is(err, os.ErrPermission):
		return "쓰기 권한이 없습니다 (파일과 폴더의 소유자와 권한을 확인하십시오)"
	}
	return err.Error()
}
