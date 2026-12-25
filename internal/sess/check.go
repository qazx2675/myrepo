package sess

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Bundle 은 <GOSH_HOME>/bin 을 설치 때의 SHA256SUMS 와 비교한 결과다.
type Bundle struct {
	Total                    int // 비교한 항목 수 (0 = 기준 파일 없음)
	Changed, Missing, Unread []string
}

// Summary 는 한 줄 요약(-line)에 쓰는 값이다.
func (b Bundle) Summary() string {
	var p []string
	if len(b.Changed) > 0 {
		p = append(p, "changed:"+strings.Join(b.Changed, ","))
	}
	if len(b.Missing) > 0 {
		p = append(p, "missing:"+strings.Join(b.Missing, ","))
	}
	switch {
	case len(p) > 0:
		return strings.Join(p, ";")
	case b.Total == 0 || len(b.Unread) > 0:
		return "unknown"
	}
	return "ok"
}

// openRegular 는 보통 파일만 연다 (FIFO 에 멈추지 않는다).
func openRegular(path string) (*os.File, os.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err == nil && !fi.Mode().IsRegular() {
		err = os.ErrInvalid
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, fi, nil
}

// CheckBundle 은 읽기만 해서 비교한다.
func CheckBundle(home string) (b Bundle) {
	f, _, err := openRegular(filepath.Join(home, "SHA256SUMS"))
	if err != nil {
		return b
	}
	defer f.Close()
	sums, _ := io.ReadAll(io.LimitReader(f, 1<<16))
	for _, l := range strings.Split(string(sums), "\n") {
		w := strings.Fields(l)
		if len(w) != 2 {
			continue
		}
		name := strings.TrimPrefix(w[1], "*")
		if filepath.Dir(name) != "bin" {
			continue
		}
		b.Total++
		base := Clean(filepath.Base(name))
		bin, _, err := openRegular(filepath.Join(home, name))
		if os.IsNotExist(err) {
			b.Missing = append(b.Missing, base)
			continue
		} else if err != nil {
			b.Unread = append(b.Unread, base)
			continue
		}
		h := sha256.New()
		_, err = io.Copy(h, bin)
		bin.Close()
		switch {
		case err != nil:
			b.Unread = append(b.Unread, base)
		case !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), w[0]):
			b.Changed = append(b.Changed, base)
		}
	}
	return b
}

// ReadTime 은 파일 크기와 전부 읽는 데 걸리는 시간(초)이다.
func ReadTime(path string) (size int64, sec float64, err error) {
	f, fi, err := openRegular(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	start := time.Now()
	if _, err := io.Copy(io.Discard, io.LimitReader(f, 256<<20)); err != nil {
		return 0, 0, err
	}
	return fi.Size(), time.Since(start).Seconds(), nil
}
