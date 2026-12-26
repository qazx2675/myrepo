package main

// rfselect.go — 관리자 계정 파일(rf.conf)을 정하고, 여러 개면 메뉴로 고르게 합니다.
//
// 찾는 순서 (앞에서 정해지면 뒤는 보지 않음):
//  1. -rf-conf 로 준 파일        ─ 이번 실행에만. 파일이 없으면 다른 곳을 찾지 않고 멈춤
//  2. 환경변수 RF_TOOL_CONF      ─ 위와 같음
//  3. bios.conf 의 rf_conf       ─ 메뉴에서 "앞으로 이 파일만 사용"으로 저장한 선택
//  4. /etc/rf_tool/rf.conf
//  5. bios.conf 가 있는 폴더(= bios.sh 폴더)와 바로 아래 폴더의 rf.conf ─ 한 개면 그대로 쓰고, 여러 개면 메뉴
//
// 어디에도 없으면 관리자 계정 없이 진행합니다. 물을 수 없는 실행(cron, -auto, 터미널 아님)에서 골라야 하면 접속하지 않고 멈춥니다.
// 화면에는 경로·날짜·벤더 이름만 보여 주고 계정 이름과 비밀번호는 보여 주지 않습니다.

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// rfChoice 는 정한 rf.conf 입니다. Path 가 "" 이면 관리자 계정 파일이 없습니다.
type rfChoice struct {
	Path, Why string
}

const (
	rfWhyFlag    = "-rf-conf"
	rfWhyEnv     = "환경변수 " + envRFConf
	rfWhySaved   = "저장한 선택"
	rfWhyOnce    = "이번만"
	rfWhyDefault = "기본 위치"
	rfWhyFound   = "bios.sh 폴더에서 찾음"
)

// rfNotePrefix 는 지금 쓰는 관리자 계정 파일을 알리는 줄의 앞부분입니다.
const rfNotePrefix = "관리자 계정 파일: "

var errRFCanceled = errors.New("취소했습니다. 서버에 접속하지 않았습니다")

// rfAsk 는 물을 수 있는 터미널입니다 (nil 이면 물을 수 없음).
type rfAsk struct {
	in  *bufio.Reader
	out io.Writer
}

// newRFAsk 는 표준입력과 표준에러가 모두 터미널일 때만 물을 수 있게 합니다. 한 글자씩 읽어 뒤에 여는 화면의 입력을 먹지 않습니다.
func newRFAsk() *rfAsk {
	if !ttyIsTerminal(int(os.Stdin.Fd())) || !ttyIsTerminal(int(os.Stderr.Fd())) {
		return nil
	}
	return &rfAsk{in: bufio.NewReaderSize(oneByte{os.Stdin}, 16), out: os.Stderr}
}

type oneByte struct{ r io.Reader }

func (o oneByte) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return o.r.Read(p[:1])
}

func (a *rfAsk) line(q string) (string, bool) {
	fmt.Fprint(a.out, q)
	s, err := a.in.ReadString('\n')
	if err != nil {
		fmt.Fprintln(a.out)
		return "", false
	}
	return strings.TrimSpace(s), true
}

// pick 은 1~n 번호를 받습니다. 세 번 잘못 입력하거나 입력이 끝나면 0.
func (a *rfAsk) pick(n int) int {
	for i := 0; i < 3; i++ {
		s, ok := a.line(fmt.Sprintf("선택 [1-%d]: ", n))
		if !ok {
			return 0
		}
		if v, err := strconv.Atoi(s); err == nil && v >= 1 && v <= n {
			return v
		}
		fmt.Fprintf(a.out, "1 부터 %d 사이의 번호를 입력하십시오.\n", n)
	}
	return 0
}

func (a *rfAsk) yes(q string) bool {
	s, ok := a.line(q + " [y/N]: ")
	return ok && (strings.EqualFold(s, "y") || strings.EqualFold(s, "yes"))
}

// rfFile 은 후보 한 개입니다. bad 가 비어 있지 않으면 고를 수 없는 이유입니다.
type rfFile struct {
	path, date, vendors, bad string
}

// readRFFile 은 후보의 날짜·벤더와 쓸 수 있는지를 봅니다. strict 면 소유자와 권한도 봅니다 (/etc 밖에서 찾은 파일).
func readRFFile(path string, strict bool) rfFile {
	f := rfFile{path: path, date: "-", vendors: "-"}
	st, err := os.Stat(path)
	switch {
	case os.IsNotExist(err):
		f.bad = "파일이 없음"
	case err != nil:
		f.bad = "읽을 수 없음"
	case !st.Mode().IsRegular():
		f.bad = "일반 파일이 아님"
	}
	if f.bad != "" {
		return f
	}
	f.date = st.ModTime().Format("2006-01-02")
	if strict && runtime.GOOS != "windows" {
		if !ownerOK(st) {
			f.bad = "파일 소유자가 root 나 지금 사용자가 아님"
			return f
		}
		if st.Mode().Perm()&0o077 != 0 {
			f.bad = "다른 사용자가 읽을 수 있는 권한 (chmod 600 필요)"
			return f
		}
	}
	users, err := rfConfUsers(path)
	if err != nil {
		f.bad = "읽을 수 없음"
		return f
	}
	var vs []string
	for _, v := range fallbackVendors {
		if users[v] != "" {
			vs = append(vs, vendorLabel(v))
		}
	}
	n := 0
	for k := range users {
		if isRFHostKey(k) {
			n++
		}
	}
	if n > 0 {
		vs = append(vs, fmt.Sprintf("서버별 %d대", n))
	}
	if len(vs) > 0 {
		f.vendors = strings.Join(vs, ", ")
	} else {
		f.vendors = "(계정 없음)"
	}
	return f
}

// rfConfUsers 는 rf.conf 의 계정 이름만 읽습니다 (벤더 또는 host:<호스트> → 이름). 비밀번호 줄은 버립니다.
func rfConfUsers(path string) (map[string]string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > rfConfMaxBytes {
		return nil, errors.New("파일이 너무 큼")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, l := range strings.Split(strings.TrimPrefix(string(b), "\xef\xbb\xbf"), "\n") {
		l = strings.TrimSpace(l)
		eq := strings.Index(l, "=")
		if eq < 0 || strings.HasPrefix(l, "#") {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(l[:eq]))
		if !strings.HasSuffix(k, "_user") {
			continue
		}
		k = strings.TrimSuffix(k, "_user")
		if v := strings.TrimSpace(l[eq+1:]); v != "" && validRFVendor(k) {
			m[k] = v
		}
	}
	return m, nil
}

// findRFConfs 는 dir 과 바로 아래 폴더의 rf.conf 입니다 (링크와 결과·덤프 폴더는 보지 않음).
func findRFConfs(dir string, conf *Config) []string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil
	}
	skip := map[string]bool{"results": true, "dumps": true}
	if conf != nil {
		for _, d := range []string{conf.ResultDir, conf.DumpDir} {
			if !filepath.IsAbs(d) {
				skip[filepath.Clean(d)] = true
			}
		}
	}
	var out []string
	add := func(p string) {
		if st, err := os.Lstat(p); err == nil && st.Mode().IsRegular() {
			out = append(out, p)
		}
	}
	add(filepath.Join(abs, "rf.conf"))
	ents, _ := os.ReadDir(abs)
	for _, e := range ents {
		if e.IsDir() && !skip[e.Name()] { // DirEntry 는 링크를 따라가지 않아 링크 폴더는 빠진다
			add(filepath.Join(abs, e.Name(), "rf.conf"))
		}
	}
	return out
}

func rfExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil || !os.IsNotExist(err) // 권한 때문에 볼 수 없는 것도 "있음" — 다른 파일로 대신하지 않는다
}

// rfDefault 는 시험에서 바꿔 끼우는 기본 위치입니다.
var rfDefault = defaultRFConf

// pickRFConf 는 쓸 rf.conf 를 정합니다. ask 가 nil 이면 물을 수 없습니다. confPath 는 bios.conf 경로입니다.
func pickRFConf(flagVal string, conf *Config, confPath string, ask *rfAsk, note io.Writer) (rfChoice, error) {
	for _, x := range []rfChoice{{flagVal, rfWhyFlag}, {os.Getenv(envRFConf), rfWhyEnv}} {
		if x.Path == "" {
			continue
		}
		if !rfExists(x.Path) {
			return rfChoice{}, fmt.Errorf("관리자 계정 파일 %s 이(가) 없습니다 (%s 로 정한 파일이라 다른 곳은 찾지 않습니다)", x.Path, x.Why)
		}
		return x, nil
	}
	dir := filepath.Dir(confPath)
	head := ""
	if conf.RFConf != "" {
		f := readRFFile(conf.RFConf, conf.RFConf != rfDefault)
		if f.bad == "" {
			return rfChoice{conf.RFConf, rfWhySaved}, nil
		}
		head = fmt.Sprintf("저장한 rf.conf 를 쓸 수 없습니다: %s (%s)", conf.RFConf, f.bad)
		if f.bad == "파일이 없음" {
			head = "저장한 파일이 없습니다: " + conf.RFConf
		}
	} else if rfExists(rfDefault) {
		return rfChoice{rfDefault, rfWhyDefault}, nil
	}
	files := rfCandidates(dir, conf)
	good, bad := splitRF(files)
	if head == "" {
		switch {
		case len(files) == 0:
			return rfChoice{}, nil
		case len(good) == 0:
			for _, f := range bad {
				fmt.Fprintf(note, "경고: %s 은(는) 쓰지 않습니다 — %s\n", f.path, f.bad)
			}
			return rfChoice{}, nil
		case len(files) == 1:
			return rfChoice{good[0].path, rfWhyFound}, nil
		}
	}
	if ask == nil {
		msg := head
		if msg == "" {
			msg = fmt.Sprintf("rf.conf 가 %d개라 고를 수 없습니다", len(files))
		}
		msg += ". 서버에 접속하지 않았습니다"
		for _, f := range files {
			msg += "\n    " + f.path
			if f.bad != "" {
				msg += " (" + f.bad + ")"
			}
		}
		return rfChoice{}, errors.New(msg + "\n    터미널에서 " + rfConfCmd + " 로 고르면 다음 실행부터 그 파일을 씁니다")
	}
	if head != "" {
		fmt.Fprintf(ask.out, "%s\n어느 것을 쓸까요?\n\n", head)
	} else {
		fmt.Fprintf(ask.out, "rf.conf 가 여러 개 있습니다. 어느 것을 쓸까요?\n%s 가 없어 bios.sh 폴더에서 찾았습니다\n\n", rfDefault)
	}
	writeRFTable(ask.out, good, bad, "")
	fmt.Fprintf(ask.out, "  %d) 취소\n\n", len(good)+1)
	n := ask.pick(len(good) + 1)
	if n == 0 || n == len(good)+1 {
		return rfChoice{}, errRFCanceled
	}
	p := good[n-1].path
	fmt.Fprint(ask.out, "\n어떻게 쓸까요?\n  1) 앞으로 이 파일만 사용\n  2) 이번만 사용\n")
	switch ask.pick(2) {
	case 1:
		if err := saveConfKey(confPath, "rf_conf", p); err != nil {
			return rfChoice{}, fmt.Errorf("선택을 %s 에 저장하지 못했습니다: %w", confPath, err)
		}
		conf.RFConf = p
		fmt.Fprintf(ask.out, "저장했습니다. bios.sh, auth_info, cron 이 이 파일만 씁니다\n다른 rf.conf 는 읽지 않고, 지우거나 옮기지도 않습니다\n바꾸려면: %s\n\n", rfConfCmd)
		return rfChoice{p, rfWhySaved}, nil
	case 2:
		fmt.Fprint(ask.out, "이번 실행에만 씁니다. 다음에 다시 묻습니다\n\n")
		return rfChoice{p, rfWhyOnce}, nil
	}
	return rfChoice{}, errRFCanceled
}

func rfCandidates(dir string, conf *Config) []rfFile {
	var files []rfFile
	if rfExists(rfDefault) {
		files = append(files, readRFFile(rfDefault, false))
	}
	for _, p := range findRFConfs(dir, conf) {
		if !sameFile(p, rfDefault) {
			files = append(files, readRFFile(p, true))
		}
	}
	return files
}

func splitRF(files []rfFile) (good, bad []rfFile) {
	for _, f := range files {
		if f.bad == "" {
			good = append(good, f)
		} else {
			bad = append(bad, f)
		}
	}
	return good, bad
}

func writeRFTable(w io.Writer, good, bad []rfFile, now string) {
	width := tuiStrWidth("경로")
	for _, f := range append(append([]rfFile(nil), good...), bad...) {
		if n := tuiStrWidth(f.path); n > width {
			width = n
		}
	}
	line := func(no, p, d, v string) {
		fmt.Fprintf(w, "%s %s  %s  %s\n", tuiPadR(no, 4), tuiPadR(p, width), tuiPadR(d, 10), v)
	}
	line("", "경로", "수정한 날", "들어 있는 벤더")
	for i, f := range good {
		v := f.vendors
		if now != "" && sameFile(f.path, now) {
			v += "  지금 사용"
		}
		line(fmt.Sprintf("  %d)", i+1), f.path, f.date, v)
	}
	for _, f := range bad {
		line("  -", f.path, f.date, "고를 수 없음: "+f.bad)
	}
}

// rfNameDiff 는 두 rf.conf 에서 계정 이름이 서로 다른 벤더(서버별 계정 포함)입니다. 비밀번호는 rf.enc 에 벤더별로 하나라 이름이 바뀌면 어긋날 수 있습니다.
func rfNameDiff(from, to string) []string {
	a, err := rfConfUsers(from)
	if err != nil {
		return nil
	}
	b, err := rfConfUsers(to)
	if err != nil {
		return nil
	}
	var out []string
	for k, v := range b {
		if a[k] != "" && a[k] != v {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// cmdRFConf 는 `rf-conf` 명령입니다: 지금 쓰는 파일을 보여 주고 바꾸거나 저장한 선택을 지웁니다. 서버에는 접속하지 않습니다.
func cmdRFConf(args []string) error {
	fs := flag.NewFlagSet("rf-conf", flag.ContinueOnError)
	confPath := fs.String("conf", "bios.conf", "설정 파일")
	show := fs.Bool("path", false, "지금 쓰는 파일 경로만 출력 (묻지 않음, 없으면 빈 줄)")
	fs.Usage = func() { fmt.Fprint(fs.Output(), rfConfUsage) }
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := noExtraArgs(fs); err != nil {
		return err
	}
	conf, err := loadConf(*confPath)
	if err != nil {
		return err
	}
	if *show {
		c, err := pickRFConf("", conf, *confPath, nil, io.Discard)
		if err != nil {
			return err
		}
		fmt.Println(c.Path)
		return nil
	}
	ask := newRFAsk()
	if ask == nil {
		return errors.New("rf-conf 는 터미널에서 실행하십시오")
	}
	ask.out = os.Stdout
	return changeRFConf(conf, *confPath, ask)
}

func changeRFConf(conf *Config, confPath string, ask *rfAsk) error {
	w := ask.out
	now, why := conf.RFConf, rfWhySaved
	switch {
	case now != "":
	case rfExists(rfDefault):
		now, why = rfDefault, rfWhyDefault
	}
	if e := os.Getenv(envRFConf); e != "" {
		fmt.Fprintf(w, "주의: 환경변수 %s=%s 가 있어, 여기서 고른 것보다 그 파일을 먼저 씁니다\n", envRFConf, e)
	}
	switch {
	case now == "":
		fmt.Fprintln(w, "지금 쓰는 파일: (정하지 않음)")
	case !rfExists(now):
		fmt.Fprintf(w, "지금 쓰는 파일: %s (%s) — 파일이 없습니다\n", now, why)
	default:
		fmt.Fprintf(w, "지금 쓰는 파일: %s (%s)\n", now, why)
	}
	files := rfCandidates(filepath.Dir(confPath), conf)
	if conf.RFConf != "" && rfExists(conf.RFConf) { // 다른 폴더에 있는 파일을 저장해 두었을 수 있다
		have := false
		for _, f := range files {
			have = have || sameFile(f.path, conf.RFConf)
		}
		if !have {
			files = append([]rfFile{readRFFile(conf.RFConf, true)}, files...)
		}
	}
	good, bad := splitRF(files)
	if len(good) == 0 && conf.RFConf == "" { // 고를 것이 없으면 취소만 있는 메뉴를 보이지 않는다
		fmt.Fprintf(w, "\n고를 수 있는 rf.conf 가 없습니다. %s 에 만들거나 bios.sh 폴더에 두십시오 (소유자만 읽게: chmod 600)\n", rfDefault)
		if len(bad) > 0 {
			writeRFTable(w, good, bad, now)
		}
		return nil
	}
	fmt.Fprint(w, "\n앞으로 쓸 파일을 고르십시오\n")
	if len(files) == 0 {
		fmt.Fprintf(w, "  (%s 와 bios.sh 폴더에서 rf.conf 를 찾지 못했습니다)\n", rfDefault)
	} else {
		writeRFTable(w, good, bad, now)
	}
	n := len(good)
	clear, cancel := 0, n+1
	if conf.RFConf != "" {
		clear, cancel = n+1, n+2
		fmt.Fprintf(w, "  %d) 저장한 선택 지우기 (다음 실행 때 다시 찾기)\n", clear)
	}
	fmt.Fprintf(w, "  %d) 취소\n\n", cancel)
	switch c := ask.pick(cancel); {
	case c == 0 || c == cancel:
		fmt.Fprintln(w, "취소했습니다. 바꾸지 않았습니다.")
		return nil
	case c == clear:
		if err := saveConfKey(confPath, "rf_conf", ""); err != nil {
			return err
		}
		fmt.Fprintln(w, "저장한 선택을 지웠습니다. 다음 실행 때 다시 찾습니다\nrf.conf 파일은 그대로 있습니다")
		return nil
	default:
		p := good[c-1].path
		if d := rfNameDiff(now, p); len(d) > 0 && !sameFile(now, p) {
			for _, k := range d {
				fmt.Fprintf(w, "\n%s 관리자 계정 이름이 지금 파일과 다릅니다", vendorLabel(k))
			}
			redo := "rf " + d[0]
			if isRFHostKey(d[0]) {
				redo = "rf-host " + d[0][len(rfHostPrefix):]
			}
			fmt.Fprintf(w, "\n  저장된 비밀번호(rf.enc)가 이 계정의 것이 아니면 로그인 거부가 쌓입니다\n  비밀번호 다시 저장: bash encrypt.sh %s\n\n", redo)
			if !ask.yes("그래도 바꿀까요?") {
				fmt.Fprintf(w, "바꾸지 않았습니다. 계속 %s 를 씁니다.\n", now)
				return nil
			}
		}
		if err := saveConfKey(confPath, "rf_conf", p); err != nil {
			return err
		}
		fmt.Fprintf(w, "바꿨습니다. bios.sh, auth_info, cron 이 이 파일만 씁니다: %s\n", p)
		return nil
	}
}
