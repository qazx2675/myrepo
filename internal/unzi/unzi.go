// Package unzi 는 압축 형식을 자동 판별해 푼다.
// 지원: .tar.gz/.tgz, .tar.bz2/.tbz2, .tar.xz/.txz, .tar.zst, .tar, .zip, .gz, .bz2, .xz, .zst, .7z, .rar
// 외부 프로그램 없이 Go 로만 처리한다(폐쇄망 서버에 7z/unrar 가 없어도 됨).
package unzi

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bodgit/sevenzip"
	"github.com/klauspost/compress/zstd"
	"github.com/nwaples/rardecode"
	"github.com/ulikunitz/xz"
)

// Format 은 판별한 압축 형식이다.
type Format string

const (
	TarGz  Format = "tar.gz"
	TarBz2 Format = "tar.bz2"
	TarXz  Format = "tar.xz"
	TarZst Format = "tar.zst"
	Tar    Format = "tar"
	Zip    Format = "zip"
	Gz     Format = "gz"
	Bz2    Format = "bz2"
	Xz     Format = "xz"
	Zst    Format = "zst"
	SevenZ Format = "7z"
	Rar    Format = "rar"
)

// Options 는 압축 해제 옵션이다.
type Options struct {
	Dest      string    // 대상 폴더 (없으면 만든다)
	Overwrite bool      // 있는 파일 덮어쓰기
	Verbose   bool      // 파일마다 출력
	List      bool      // 목록만 출력
	Log       io.Writer // 진행 출력 (nil 이면 버림)
}

// Stats 는 결과 요약이다.
type Stats struct {
	Files, Dirs, Links, Skipped int
	Bytes                       int64
}

func (o *Options) logf(format string, a ...interface{}) {
	if o.Log != nil {
		fmt.Fprintf(o.Log, format, a...)
	}
}

// DetectByName 은 확장자로 형식을 고른다.
func DetectByName(name string) Format {
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".tar.gz"), strings.HasSuffix(n, ".tgz"):
		return TarGz
	case strings.HasSuffix(n, ".tar.bz2"), strings.HasSuffix(n, ".tbz2"), strings.HasSuffix(n, ".tbz"):
		return TarBz2
	case strings.HasSuffix(n, ".tar.xz"), strings.HasSuffix(n, ".txz"):
		return TarXz
	case strings.HasSuffix(n, ".tar.zst"), strings.HasSuffix(n, ".tzst"):
		return TarZst
	case strings.HasSuffix(n, ".tar"):
		return Tar
	case strings.HasSuffix(n, ".zip"), strings.HasSuffix(n, ".jar"), strings.HasSuffix(n, ".war"):
		return Zip
	case strings.HasSuffix(n, ".gz"):
		return Gz
	case strings.HasSuffix(n, ".bz2"):
		return Bz2
	case strings.HasSuffix(n, ".xz"):
		return Xz
	case strings.HasSuffix(n, ".zst"):
		return Zst
	case strings.HasSuffix(n, ".7z"):
		return SevenZ
	case strings.HasSuffix(n, ".rar"):
		return Rar
	}
	return ""
}

// DetectByMagic 은 파일 앞부분 바이트로 형식을 고른다.
func DetectByMagic(head []byte) Format {
	switch {
	case bytes.HasPrefix(head, []byte{0x1f, 0x8b}):
		return Gz
	case bytes.HasPrefix(head, []byte("BZh")):
		return Bz2
	case bytes.HasPrefix(head, []byte{0xfd, '7', 'z', 'X', 'Z', 0}):
		return Xz
	case bytes.HasPrefix(head, []byte{0x28, 0xb5, 0x2f, 0xfd}):
		return Zst
	case bytes.HasPrefix(head, []byte("PK\x03\x04")), bytes.HasPrefix(head, []byte("PK\x05\x06")):
		return Zip
	case bytes.HasPrefix(head, []byte{'7', 'z', 0xbc, 0xaf, 0x27, 0x1c}):
		return SevenZ
	case bytes.HasPrefix(head, []byte("Rar!\x1a\x07")):
		return Rar
	case len(head) >= 262 && string(head[257:262]) == "ustar":
		return Tar
	}
	return ""
}

// Detect 는 내용(매직)을 먼저 보고, 확장자와 맞춰 최종 형식을 정한다.
func Detect(path string) (Format, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	byName := DetectByName(path)
	byMagic := DetectByMagic(head)
	if byMagic == "" {
		if byName == "" {
			return "", fmt.Errorf("알 수 없는 압축 형식입니다: %s", path)
		}
		return byName, nil
	}
	// 압축 스트림 + 이름이 tar 계열이면 tar 로
	switch byMagic {
	case Gz:
		if byName == TarGz {
			return TarGz, nil
		}
	case Bz2:
		if byName == TarBz2 {
			return TarBz2, nil
		}
	case Xz:
		if byName == TarXz {
			return TarXz, nil
		}
	case Zst:
		if byName == TarZst {
			return TarZst, nil
		}
	}
	return byMagic, nil
}

// Extract 는 압축 파일 하나를 푼다.
func Extract(path string, o Options) (Stats, error) {
	var st Stats
	fm, err := Detect(path)
	if err != nil {
		return st, err
	}
	if o.Dest == "" {
		o.Dest = "."
	}
	if !o.List {
		if err := os.MkdirAll(o.Dest, 0755); err != nil {
			return st, err
		}
	}
	dest, err := filepath.Abs(o.Dest)
	if err != nil {
		return st, err
	}
	o.Dest = dest
	f, err := os.Open(path)
	if err != nil {
		return st, err
	}
	defer f.Close()
	switch fm {
	case TarGz, TarBz2, TarXz, TarZst, Gz, Bz2, Xz, Zst:
		r, closer, err := decompressor(fm, bufio.NewReaderSize(f, 64*1024))
		if err != nil {
			return st, fmt.Errorf("%s: %w", path, err)
		}
		defer closer()
		br := bufio.NewReaderSize(r, 64*1024)
		isTar := fm == TarGz || fm == TarBz2 || fm == TarXz || fm == TarZst
		if !isTar {
			// 단일 압축이지만 안에 tar 가 들어 있으면 tar 로 푼다
			if h, _ := br.Peek(512); len(h) >= 262 && string(h[257:262]) == "ustar" {
				isTar = true
			}
		}
		if isTar {
			return st, untar(br, &o, &st)
		}
		return st, single(br, path, &o, &st)
	case Tar:
		return st, untar(bufio.NewReaderSize(f, 64*1024), &o, &st)
	case Zip:
		return st, unzip(path, &o, &st)
	case SevenZ:
		return st, un7z(path, &o, &st)
	case Rar:
		return st, unrar(f, &o, &st)
	}
	return st, fmt.Errorf("지원하지 않는 형식: %s", fm)
}

func decompressor(fm Format, r io.Reader) (io.Reader, func(), error) {
	nop := func() {}
	switch fm {
	case TarGz, Gz:
		g, err := gzip.NewReader(r)
		if err != nil {
			return nil, nop, err
		}
		return g, func() { g.Close() }, nil
	case TarBz2, Bz2:
		return bzip2.NewReader(r), nop, nil
	case TarXz, Xz:
		x, err := xz.NewReader(r)
		return x, nop, err
	case TarZst, Zst:
		z, err := zstd.NewReader(r, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true))
		if err != nil {
			return nil, nop, err
		}
		return z, z.Close, nil
	}
	return nil, nop, errors.New("압축 형식 아님")
}

// safePath 는 압축 안 이름을 대상 폴더 안의 경로로 바꾼다. 밖으로 나가면 오류.
func safePath(dest, name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	clean := filepath.Clean("/" + name)
	if clean == "/" {
		return dest, nil
	}
	if strings.HasPrefix(name, "/") || hasDotDot(name) {
		return "", fmt.Errorf("위험한 경로라 건너뜁니다: %s", name)
	}
	p := filepath.Join(dest, clean)
	if p != dest && !strings.HasPrefix(p, dest+string(filepath.Separator)) {
		return "", fmt.Errorf("대상 폴더 밖 경로라 건너뜁니다: %s", name)
	}
	// 부모 경로에 심볼릭 링크가 끼어 밖으로 나가는지 확인
	parent := filepath.Dir(p)
	if rp, err := filepath.EvalSymlinks(parent); err == nil {
		rd, _ := filepath.EvalSymlinks(dest)
		if rd == "" {
			rd = dest
		}
		if rp != rd && !strings.HasPrefix(rp, rd+string(filepath.Separator)) {
			return "", fmt.Errorf("심볼릭 링크를 통해 대상 폴더 밖으로 나가는 경로라 건너뜁니다: %s", name)
		}
	}
	return p, nil
}

func hasDotDot(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

func (o *Options) entry(kind, name string, size int64) {
	if o.List {
		o.logf("%s %12d  %s\n", kind, size, name)
	} else if o.Verbose {
		o.logf("  %s\n", name)
	}
}

func writeFile(p string, r io.Reader, mode os.FileMode, mtime time.Time, o *Options, st *Stats) error {
	if _, err := os.Lstat(p); err == nil && !o.Overwrite {
		st.Skipped++
		_, err := io.Copy(io.Discard, r)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return err
	}
	if fi, err := os.Lstat(p); err == nil && (fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular()) {
		os.Remove(p) // 링크를 따라 엉뚱한 파일을 덮지 않도록 지운다
	}
	perm := mode.Perm()
	if perm == 0 {
		perm = 0644
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm|0200)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, r)
	cerr := f.Close()
	if err != nil {
		return err
	}
	if cerr != nil {
		return cerr
	}
	os.Chmod(p, perm)
	if !mtime.IsZero() {
		os.Chtimes(p, mtime, mtime)
	}
	st.Files++
	st.Bytes += n
	return nil
}

func untar(r io.Reader, o *Options, st *Stats) error {
	tr := tar.NewReader(r)
	var warn error
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		o.entry(tarKind(h.Typeflag), h.Name, h.Size)
		if o.List {
			continue
		}
		p, err := safePath(o.Dest, h.Name)
		if err != nil {
			o.logf("경고: %v\n", err)
			warn = err
			continue
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0755); err != nil {
				return err
			}
			os.Chmod(p, os.FileMode(h.Mode).Perm()|0700)
			st.Dirs++
		case tar.TypeReg, tar.TypeRegA, tar.TypeGNUSparse:
			if err := writeFile(p, tr, os.FileMode(h.Mode), h.ModTime, o, st); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if _, err := os.Lstat(p); err == nil {
				if !o.Overwrite {
					st.Skipped++
					continue
				}
				os.Remove(p)
			}
			os.MkdirAll(filepath.Dir(p), 0755)
			if err := os.Symlink(h.Linkname, p); err != nil {
				return err
			}
			st.Links++
		case tar.TypeLink:
			src, err := safePath(o.Dest, h.Linkname)
			if err != nil {
				o.logf("경고: %v\n", err)
				continue
			}
			os.Remove(p)
			os.MkdirAll(filepath.Dir(p), 0755)
			if err := os.Link(src, p); err != nil {
				return err
			}
			st.Links++
		default:
			// 장치 파일·FIFO 등은 건너뛴다
		}
	}
	_ = warn
	return nil
}

func tarKind(t byte) string {
	switch t {
	case tar.TypeDir:
		return "d"
	case tar.TypeSymlink, tar.TypeLink:
		return "l"
	}
	return "-"
}

func single(r io.Reader, path string, o *Options, st *Stats) error {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	out := strings.TrimSuffix(base, ext)
	if out == "" || out == base {
		out = base + ".out"
	}
	o.entry("-", out, -1)
	if o.List {
		return nil
	}
	p := filepath.Join(o.Dest, out)
	mtime := time.Time{}
	if fi, err := os.Stat(path); err == nil {
		mtime = fi.ModTime()
	}
	return writeFile(p, r, 0644, mtime, o, st)
}

func unzip(path string, o *Options, st *Stats) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		kind := "-"
		if f.FileInfo().IsDir() {
			kind = "d"
		}
		o.entry(kind, f.Name, int64(f.UncompressedSize64))
		if o.List {
			continue
		}
		p, err := safePath(o.Dest, f.Name)
		if err != nil {
			o.logf("경고: %v\n", err)
			continue
		}
		if f.FileInfo().IsDir() {
			os.MkdirAll(p, 0755)
			st.Dirs++
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			tgt, _ := io.ReadAll(io.LimitReader(rc, 4096))
			rc.Close()
			os.Remove(p)
			os.MkdirAll(filepath.Dir(p), 0755)
			if err := os.Symlink(string(tgt), p); err != nil {
				return err
			}
			st.Links++
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = writeFile(p, rc, f.Mode(), f.Modified, o, st)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func un7z(path string, o *Options, st *Stats) error {
	r, err := sevenzip.OpenReader(path)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		isDir := f.FileInfo().IsDir()
		kind := "-"
		if isDir {
			kind = "d"
		}
		o.entry(kind, f.Name, int64(f.UncompressedSize))
		if o.List {
			continue
		}
		p, err := safePath(o.Dest, f.Name)
		if err != nil {
			o.logf("경고: %v\n", err)
			continue
		}
		if isDir {
			os.MkdirAll(p, 0755)
			st.Dirs++
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode()
		if mode.Perm() == 0 {
			mode = 0644
		}
		err = writeFile(p, rc, mode, f.Modified, o, st)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func unrar(f *os.File, o *Options, st *Stats) error {
	rr, err := rardecode.NewReader(f, "")
	if err != nil {
		return err
	}
	for {
		h, err := rr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		kind := "-"
		if h.IsDir {
			kind = "d"
		}
		o.entry(kind, h.Name, h.UnPackedSize)
		if o.List {
			continue
		}
		p, err := safePath(o.Dest, h.Name)
		if err != nil {
			o.logf("경고: %v\n", err)
			continue
		}
		if h.IsDir {
			os.MkdirAll(p, 0755)
			st.Dirs++
			continue
		}
		mode := h.Mode()
		if mode.Perm() == 0 {
			mode = 0644
		}
		if err := writeFile(p, rr, mode, h.ModificationTime, o, st); err != nil {
			return err
		}
	}
	return nil
}
