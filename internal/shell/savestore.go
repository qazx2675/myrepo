package shell

import (
	"bufio"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"gosh/internal/home"
	"gosh/internal/screen"
)

// save 로 이름을 붙인 화면의 저장 파일.
//
//	자리: 기록 파일과 같은 폴더의 sessions.<uid>/ (0700). 쓸 수 없거나 내 것이 아니면 ~/.gosh/sessions.<uid>/
//	파일: <이름>.screen (0600). 첫 줄 "gosh-screen 1", 둘째 줄 JSON(SavedMeta), 그 뒤는 gzip 으로 묶은 줄들
//
// 새 파일에 쓴 뒤 이름을 바꾸므로 쓰다가 끊겨도 앞의 저장본이 남는다.
// 읽을 때는 링크가 아닌 내 파일만 보고, 줄에는 글자와 색만 남긴다 (screen.Sanitize).

const (
	savedHead = "gosh-screen 1"
	savedExt  = ".screen"
	savedTmp  = ".tmp-"
)

// SavedMeta 는 목록에 보일 내용이다.
type SavedMeta struct {
	Name  string
	Token string // 지금 저장하고 있는 창. 다른 창이 이어받으면 바뀐다
	Host  string
	Dir   string
	Time  time.Time
	Lines int
}

// Saved 는 불러온 화면이다.
type Saved struct {
	SavedMeta
	Text []string
}

var (
	errSavedGone  = errors.New("저장한 것이 지워짐")
	errSavedTaken = errors.New("다른 창이 이어받음")
)

// SavedDir 는 저장 폴더를 돌려준다. make 면 없을 때 만든다. 쓸 곳이 없으면 "".
func SavedDir(histPath string, make bool) string {
	sub := "sessions." + strconv.Itoa(os.Geteuid())
	var cands []string
	if fi, err := os.Stat(histPath); histPath != "" && (err != nil || fi.Mode().IsRegular()) {
		cands = append(cands, filepath.Join(filepath.Dir(histPath), sub))
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		cands = append(cands, filepath.Join(h, ".gosh", sub))
	}
	for _, d := range cands {
		if make {
			if filepath.Base(filepath.Dir(d)) == ".gosh" {
				os.MkdirAll(filepath.Dir(d), 0700)
			}
			os.Mkdir(d, 0700)
		}
		// 남이 만든 폴더나 남이 들여다볼 수 있는 폴더는 쓰지 않는다 (NFS root squash 로 주인이 바뀌는 곳도)
		fi, err := os.Lstat(d)
		if err != nil || !fi.IsDir() || fi.Mode().Perm()&0077 != 0 {
			continue
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Geteuid() || !unixAccessW(d) {
			continue
		}
		return d
	}
	return ""
}

// savedNameErr 는 이름으로 쓸 수 없는 까닭이다. 쓸 수 있으면 "".
func savedNameErr(n string) string {
	if n == "" || len([]rune(n)) > 40 || len(n) > 120 {
		return "이름은 40자까지입니다"
	}
	if n[0] == '-' || n[0] == '.' {
		return "이름은 - 나 . 으로 시작할 수 없습니다"
	}
	for _, r := range n {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && !strings.ContainsRune("._-+@", r) {
			return "이름에는 글자·숫자와 . _ - + @ 만 쓸 수 있습니다"
		}
	}
	return ""
}

func newToken() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func openSaved(dir, name string) (*os.File, *bufio.Reader, SavedMeta, error) {
	var m SavedMeta
	f, err := os.OpenFile(filepath.Join(dir, name+savedExt), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, m, err
	}
	bad := func(why string) (*os.File, *bufio.Reader, SavedMeta, error) {
		f.Close()
		return nil, nil, m, errors.New(why)
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return bad("보통 파일이 아님")
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Geteuid() {
		return bad("다른 계정의 파일")
	}
	r := bufio.NewReader(f)
	head := make([]byte, len(savedHead)+1)
	if _, err := io.ReadFull(r, head); err != nil || string(head) != savedHead+"\n" {
		return bad("gosh 가 저장한 파일이 아님")
	}
	j, err := r.ReadSlice('\n') // 4096 바이트까지
	if err != nil || json.Unmarshal(j, &m) != nil {
		return bad("내용이 온전하지 않음")
	}
	m.Name = name // 파일 이름이 기준이다
	m.Host, m.Dir = screen.Sanitize(oneLine(m.Host)), oneLine(m.Dir)
	return f, r, m, nil
}

func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// LoadSaved 는 저장한 화면을 읽는다.
func LoadSaved(dir, name string) (*Saved, error) {
	if why := savedNameErr(name); why != "" {
		return nil, errors.New(why)
	}
	f, r, m, err := openSaved(dir, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(r)
	if err != nil {
		return nil, errors.New("내용이 온전하지 않음")
	}
	b, err := io.ReadAll(io.LimitReader(z, 2*screen.MaxBytes))
	if err != nil {
		return nil, errors.New("내용이 온전하지 않음")
	}
	s := &Saved{SavedMeta: m}
	if t := strings.TrimSuffix(string(b), "\n"); t != "" {
		s.Text = screen.Trim(strings.Split(t, "\n"))
	}
	for i, l := range s.Text {
		s.Text[i] = screen.Sanitize(l)
	}
	for len(s.Text) > 0 && isDivider(s.Text[len(s.Text)-1]) { // 열기만 하고 아무것도 안 한 것이 쌓이지 않게
		s.Text = s.Text[:len(s.Text)-1]
	}
	return s, nil
}

// writeSaved 는 저장한다. mine 이면 내가 앞서 쓴 파일이 그대로 있을 때만 쓴다
// (지워졌거나 다른 창이 이어받았으면 errSavedGone·errSavedTaken).
func writeSaved(dir string, m SavedMeta, text []string, mine bool) error {
	if mine {
		f, _, old, err := openSaved(dir, m.Name)
		if os.IsNotExist(err) {
			return errSavedGone
		} else if err != nil {
			return err
		}
		f.Close()
		if old.Token != m.Token {
			return errSavedTaken
		}
	}
	m.Lines = len(text)
	j, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(j) > 4000 { // 읽을 때의 한도
		m.Dir = ""
		j, _ = json.Marshal(m)
	}
	f, err := os.CreateTemp(dir, savedTmp+"*") // 0600
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	w.WriteString(savedHead + "\n")
	w.Write(append(j, '\n'))
	z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	for _, l := range text {
		io.WriteString(z, l)
		z.Write([]byte{'\n'})
	}
	err = z.Close()
	if e := w.Flush(); err == nil {
		err = e
	}
	if e := f.Sync(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, m.Name+savedExt))
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

func savedExists(dir, name string) bool {
	_, err := os.Lstat(filepath.Join(dir, name+savedExt))
	return err == nil
}

// ListSaved 는 저장한 것을 최근 순서로 돌려준다.
func ListSaved(dir string) []SavedMeta {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []SavedMeta
	for _, e := range ents {
		n := e.Name()
		if strings.HasPrefix(n, savedTmp) {
			// 쓰다가 죽은 gosh 가 남긴 것
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
				os.Remove(filepath.Join(dir, n))
			}
			continue
		}
		name := strings.TrimSuffix(n, savedExt)
		if name == n || savedNameErr(name) != "" {
			continue
		}
		if f, _, m, err := openSaved(dir, name); err == nil {
			f.Close()
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out
}

// RemoveSaved 는 저장한 것 하나를 지운다.
func RemoveSaved(dir, name string) error {
	if why := savedNameErr(name); why != "" {
		return errors.New(why)
	}
	return os.Remove(filepath.Join(dir, name+savedExt))
}

// SavedDirFor 는 세션 밖(gosh -r)에서 쓰는 저장 폴더다.
func SavedDirFor(goshHome string) string { return SavedDir(home.HistoryPath(goshHome), false) }

func savedWhen(t time.Time) string {
	t = t.Local()
	if t.Year() != time.Now().Year() {
		return t.Format("2006/1/2 15:04")
	}
	return t.Format("1/2 15:04")
}

// 되살린 화면과 새로 쓰는 화면 사이의 구분선
const (
	dividerHead = "\x1b[0;33m── "
	dividerTail = " 까지의 화면 ──"
)

func (m *SavedMeta) divider() string {
	return dividerHead + m.Name + " · " + savedWhen(m.Time) + dividerTail + "\x1b[0m"
}

func isDivider(l string) bool {
	return strings.HasPrefix(l, dividerHead) && strings.HasSuffix(l, dividerTail+"\x1b[0m")
}

// savedErr 는 불러오지 못한 까닭을 사람이 읽을 말로 바꾼다.
func savedErr(dir, name string, err error) string {
	if !os.IsNotExist(err) {
		return fmt.Sprintf("%q 을(를) 열 수 없습니다: %v", name, err)
	}
	msg := fmt.Sprintf("%q 으로 저장한 것이 없습니다.", name)
	var near []string
	for _, m := range ListSaved(dir) {
		if len(near) < 8 {
			near = append(near, m.Name)
		}
	}
	if len(near) > 0 {
		msg += " 저장한 것: " + strings.Join(near, ", ")
	}
	return msg
}

// OpenSaved 는 gosh -r 이름: 읽지 못하면 까닭을 함께 돌려준다.
func OpenSaved(dir, name string) (*Saved, string) {
	if dir == "" {
		return nil, "저장한 것이 없습니다. gosh 안에서 save 이름 으로 저장합니다."
	}
	s, err := LoadSaved(dir, name)
	if err != nil {
		return nil, savedErr(dir, name, err)
	}
	return s, ""
}
