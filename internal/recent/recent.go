// Package recent 는 작업 기록이다: 언제, 어느 서버의 어느 폴더에서 무엇을 쳤는지 (gosh -split 의 찾기가 읽는다).
//
//	자리  : 명령 기록 파일 옆 recent.<uid>/<사용자 이름>/<서버>.<연월>.jsonl (폴더 0700, 파일 0600)
//	한 줄 : Event 하나. 명령을 칠 때(S)와 끝날 때(E) 한 줄씩 더한다. 고치거나 잠그지 않는다
//	끄기  : setenv GOSH_RECENT off
//
// 쓰기는 따로 도는 고루틴이 한다. NFS 가 멈춰도 입력은 기다리지 않고, 밀린 기록은 버린다.
package recent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	keepDays = 90
	maxCmd   = 4000
)

// Event 는 기록 한 줄이다. 항목은 더하기만 한다.
type Event struct {
	K    string `json:"k"` // S 시작 · E 끝 · O gosh 를 켬 · X gosh 를 끝냄
	T    int64  `json:"t"` // 시각 (밀리초)
	ID   string `json:"id,omitempty"`
	PID  int    `json:"p,omitempty"`
	Host string `json:"h,omitempty"`
	Dir  string `json:"d,omitempty"`
	Cmd  string `json:"c,omitempty"`
	To   string `json:"to,omitempty"` // ssh 로 들어간 서버
	Code *int   `json:"x,omitempty"`  // 끝 코드 (모르면 없음)
	Ms   int64  `json:"ms,omitempty"`
	Name string `json:"n,omitempty"`  // 칸 이름
	Disp string `json:"dp,omitempty"` // ETX 화면 번호
}

// Off 는 사용자가 기록을 껐는지 본다.
func Off() bool {
	switch strings.ToLower(os.Getenv("GOSH_RECENT")) {
	case "off", "0", "no", "false":
		return true
	}
	return false
}

// Dir 은 기록 폴더다. 기록할 수 없으면 빈 문자열.
func Dir(histPath string) string {
	if histPath == "" || Off() {
		return ""
	}
	d := filepath.Dir(histPath)
	if d == "/dev" || d == "." {
		return ""
	}
	return filepath.Join(d, "recent."+strconv.Itoa(os.Getuid()))
}

// secure 는 폴더를 만들고 내 것이며 남이 볼 수 없는지 확인한다.
func secure(d string) bool {
	if os.MkdirAll(d, 0700) != nil {
		return false
	}
	fi, err := os.Lstat(d)
	if err != nil || !fi.IsDir() {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Getuid() {
		return false
	}
	if fi.Mode().Perm()&0077 != 0 {
		return os.Chmod(d, 0700) == nil
	}
	return true
}

// UserDir 은 이름마다 나눈 폴더다 (없으면 만든다). 이름이 없으면 "_".
func UserDir(dir, user string) string {
	if dir == "" {
		return ""
	}
	if user = Clean(user); user == "" {
		user = "_"
	}
	d := filepath.Join(dir, user)
	if !secure(dir) || !secure(d) {
		return ""
	}
	return d
}

// Clean 은 이름을 파일 이름으로 쓸 수 있게 다듬는다.
func Clean(n string) string {
	n = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r) {
			return -1
		}
		return r
	}, strings.TrimSpace(n))
	n = strings.TrimLeft(n, "._")
	if r := []rune(n); len(r) > 20 {
		n = string(r[:20])
	}
	return n
}

// Writer 는 기록을 뒤에서 쓴다. nil 이어도 된다.
type Writer struct {
	ch   chan Event
	done chan struct{}
	dir  string
	user string
	host string
	f    *os.File
	mon  string
}

// NewWriter 는 쓰는 고루틴을 켠다. user 가 비면 이 ETX 화면에서 고른 이름을 쓴다.
func NewWriter(dir, user, host string) *Writer {
	if dir == "" {
		return nil
	}
	w := &Writer{ch: make(chan Event, 64), done: make(chan struct{}), dir: dir, user: user, host: host}
	go w.run()
	return w
}

// Add 는 한 줄을 맡긴다. 밀려 있으면 버린다 (입력을 막지 않는다).
func (w *Writer) Add(e Event) {
	if w == nil {
		return
	}
	if len(e.Cmd) > maxCmd {
		e.Cmd = strings.ToValidUTF8(e.Cmd[:maxCmd], "")
	}
	select {
	case w.ch <- e:
	default:
	}
}

// Close 는 남은 기록을 잠깐 기다린다.
func (w *Writer) Close() {
	if w == nil {
		return
	}
	close(w.ch)
	select {
	case <-w.done:
	case <-time.After(300 * time.Millisecond):
	}
}

func (w *Writer) run() {
	defer close(w.done)
	for e := range w.ch {
		if w.user == "" {
			w.user = UserOf(w.dir, DisplayKey(w.host))
			if w.user == "" {
				w.user = "_"
			}
		}
		mon := time.UnixMilli(e.T).Format("200601")
		if w.f == nil || mon != w.mon {
			if w.f != nil {
				w.f.Close()
				w.f = nil
			}
			d := UserDir(w.dir, strings.TrimPrefix(w.user, "_"))
			if d == "" {
				continue
			}
			f, err := os.OpenFile(filepath.Join(d, w.host+"."+mon+".jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND|syscall.O_NOFOLLOW, 0600)
			if err != nil {
				continue
			}
			w.f, w.mon = f, mon
			prune(d, ".jsonl", keepDays)
		}
		if b, err := json.Marshal(e); err == nil {
			w.f.Write(append(b, '\n'))
		}
	}
	if w.f != nil {
		w.f.Close()
	}
}

// prune 은 days 일 넘게 바뀌지 않은 파일을 지운다.
func prune(d, suffix string, days int) {
	es, err := os.ReadDir(d)
	if err != nil {
		return
	}
	for _, e := range es {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), suffix) {
			continue
		}
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > time.Duration(days)*24*time.Hour {
			os.Remove(filepath.Join(d, e.Name()))
		}
	}
}

// Prune 은 오래된 화면 기록을 지운다.
func Prune(d, suffix string, days int) { prune(d, suffix, days) }

// ---------------- 읽기 ----------------

// Job 은 찾기 결과 한 건이다.
type Job struct {
	Event
	User string
	End  bool
}

// Load 는 사용자 한 명(user) 또는 모두(all)의 작업을 최근 것부터 돌려준다.
func Load(dir, user string, all bool, max int) []Job {
	if dir == "" {
		return nil
	}
	if user == "" {
		user = "_"
	}
	es, _ := os.ReadDir(dir)
	var out []Job
	for _, e := range es {
		if !e.IsDir() || !all && e.Name() != user {
			continue
		}
		fs, _ := filepath.Glob(filepath.Join(dir, e.Name(), "*.jsonl"))
		for _, f := range fs {
			out = append(out, loadFile(f, e.Name())...)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T > out[j].T })
	if max > 0 && len(out) > max {
		out = out[:max]
	}
	return out
}

func loadFile(f, user string) []Job {
	fd, err := os.Open(f)
	if err != nil {
		return nil
	}
	defer fd.Close()
	var out []Job
	idx := map[string]int{}
	sc := bufio.NewScanner(fd)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	old := time.Now().AddDate(0, 0, -keepDays).UnixMilli()
	for sc.Scan() {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.T < old {
			continue
		}
		switch e.K {
		case "S":
			idx[e.ID] = len(out)
			out = append(out, Job{Event: e, User: user})
		case "E":
			if i, ok := idx[e.ID]; ok {
				out[i].Code, out[i].Ms, out[i].End = e.Code, e.Ms, true
			}
		}
	}
	return out
}

// Tail 은 한 파일에 새로 더해진 줄만 읽는다 (다른 창의 상태 보기용).
type Tail struct {
	off map[string]int64
}

// Read 는 이 서버의 이번 달 기록에서 지난번 뒤로 더해진 줄을 돌려준다.
func (t *Tail) Read(dir, host string) []Event {
	if dir == "" {
		return nil
	}
	first := t.off == nil
	if first {
		t.off = map[string]int64{}
	}
	fs, _ := filepath.Glob(filepath.Join(dir, "*", host+"."+time.Now().Format("200601")+".jsonl"))
	var out []Event
	for _, f := range fs {
		fd, err := os.Open(f)
		if err != nil {
			continue
		}
		fi, err := fd.Stat()
		if err != nil {
			fd.Close()
			continue
		}
		off := t.off[f]
		if first && fi.Size() > 512<<10 {
			off = fi.Size() - 512<<10
		}
		if fi.Size() > off {
			b := make([]byte, fi.Size()-off)
			n, _ := fd.ReadAt(b, off)
			b = b[:n]
			if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
				t.off[f] = off + int64(i) + 1
				for _, l := range bytes.Split(b[:i], []byte("\n")) {
					var e Event
					if json.Unmarshal(l, &e) == nil {
						out = append(out, e)
					}
				}
			}
		}
		fd.Close()
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T < out[j].T })
	return out
}

// ---------------- 사용자 이름 ----------------

// users.json: 고른 이름들과, ETX 화면마다 고른 이름. 같은 root 를 나눠 보려는 것이지 막는 것이 아니다.
type users struct {
	Names []string          `json:"names"`
	Disp  map[string]string `json:"disp"`
}

// Screen 은 이 사람이 쓰는 화면을 가리킨다: ETX 화면 번호, ssh 로 들어왔으면 들어온 곳의 주소.
// 같은 화면에서 띄운 다른 창을 찾을 때만 쓴다.
func Screen() string {
	if d := os.Getenv("DISPLAY"); d != "" && !strings.HasPrefix(d, "localhost:") {
		return d
	}
	if f := strings.Fields(os.Getenv("SSH_CLIENT")); len(f) > 0 {
		return "ssh:" + f[0]
	}
	return os.Getenv("DISPLAY")
}

// DisplayKey 는 이 ETX 접속을 가리키는 이름이다. 화면 번호는 다시 쓰이므로 X 서버가 뜬 시각을 붙인다.
func DisplayKey(host string) string {
	d := os.Getenv("DISPLAY")
	if d == "" {
		return ""
	}
	k := host + "|" + d
	if i := strings.LastIndexByte(d, ':'); i >= 0 {
		n := d[i+1:]
		if j := strings.IndexByte(n, '.'); j >= 0 {
			n = n[:j]
		}
		if h := d[:i]; h == "" || h == "unix" || h == host {
			if fi, err := os.Lstat("/tmp/.X11-unix/X" + n); err == nil {
				k += "|" + strconv.FormatInt(fi.ModTime().Unix(), 10)
			}
		}
	}
	return k
}

func readUsers(dir string) users {
	var u users
	if b, err := os.ReadFile(filepath.Join(dir, "users.json")); err == nil {
		json.Unmarshal(b, &u)
	}
	if u.Disp == nil {
		u.Disp = map[string]string{}
	}
	return u
}

// UserOf 는 이 ETX 화면에서 고른 이름이다 (없으면 빈 문자열).
func UserOf(dir, key string) string {
	if dir == "" || key == "" {
		return ""
	}
	return Clean(readUsers(dir).Disp[key])
}

// Names 는 지금까지 만든 이름들이다.
func Names(dir string) []string {
	if dir == "" {
		return nil
	}
	return readUsers(dir).Names
}

// SetUser 는 이름을 기억하고 이 ETX 화면에 잇는다.
func SetUser(dir, key, name string) error {
	if dir == "" || !secure(dir) {
		return os.ErrPermission
	}
	u := readUsers(dir)
	found := false
	for _, n := range u.Names {
		found = found || n == name
	}
	if !found && name != "" {
		u.Names = append(u.Names, name)
		sort.Strings(u.Names)
	}
	if key != "" {
		if len(u.Disp) > 200 {
			u.Disp = map[string]string{}
		}
		u.Disp[key] = name
	}
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	return WriteFile(filepath.Join(dir, "users.json"), b)
}

// WriteFile 은 새 파일에 쓰고 이름을 바꾼다 (0600).
func WriteFile(p string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(p), ".tmp-")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
