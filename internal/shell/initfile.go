package shell

import (
	"gosh/internal/rundir"
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// prepareInit 은 하위 셸이 source 할 초기화 파일을 정한다.
//
// 보통은 <GOSH_HOME>/etc/gosh.csh 를 그대로 쓴다. 다만 Windows 를 거쳐 옮긴 설치본처럼
// 줄 끝에 CR(\r)이 붙어 있으면 csh 가 명령을 잘못 읽어 프롬프트 표지가 화면에 그대로 새고
// gosh 는 프롬프트를 찾지 못한다. 그때는 CR 을 뺀 사본을 개인 임시 폴더(0700)에 만들어 쓴다.
// 파일이 없거나 비어 있으면 바이너리에 든 기본본을 쓴다.
// 돌려주는 함수는 사본을 지운다 (여러 번 불러도 된다).
func prepareInit(home string, builtin []byte) (string, func()) {
	return prepareEtc(home, "gosh.csh", builtin)
}

// prepareEtc 는 <GOSH_HOME>/etc/<name> 에 대해 prepareInit 과 같은 일을 한다 (vimrc 에도 쓴다).
func prepareEtc(home, name string, builtin []byte) (string, func()) {
	path := filepath.Join(home, "etc", name)
	data, err := os.ReadFile(path)
	if err == nil && len(bytes.TrimSpace(data)) > 0 && !bytes.ContainsRune(data, '\r') {
		return path, func() {}
	}
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		data = builtin
	}
	if len(data) == 0 {
		return path, func() {}
	}
	data = bytes.ReplaceAll(data, []byte("\r"), nil)
	dir, err := os.MkdirTemp(rundir.Dir(), "gosh-init-"+strconv.Itoa(os.Getuid())+"-"+strconv.Itoa(os.Getpid())+"-")
	if err != nil {
		return path, func() {}
	}
	f := filepath.Join(dir, name)
	if err := os.WriteFile(f, data, 0600); err != nil {
		os.RemoveAll(dir)
		return path, func() {}
	}
	var once sync.Once
	return f, func() { once.Do(func() { os.RemoveAll(dir) }) }
}

func (s *Session) initFile() string {
	if s.initPath != "" {
		return s.initPath
	}
	return filepath.Join(s.cfg.Home, "etc", "gosh.csh")
}

func (s *Session) vimrc() string {
	if s.vimrcPath != "" {
		return s.vimrcPath
	}
	return filepath.Join(s.cfg.Home, "etc", "vimrc")
}

var (
	reOSC7766   = regexp.MustCompile("\x1b\\]7766;[^\x07\x1b]*(\x07|\x1b\\\\)?")
	reRaw7766   = regexp.MustCompile("\\]7766;[^\x07\\s]*\x07?")
	reCaretM    = regexp.MustCompile(`\^M`)
	reBlankRuns = regexp.MustCompile(`(\r?\n){3,}`)
)

// cleanStartup 은 프롬프트를 찾지 못했을 때 시작 출력에서 초기화 흔적(명령 에코, 새어 나온
// 표지, ^M)을 지우고, 마지막 줄(셸 프롬프트) 바로 앞에 help 를 끼워 넣는다.
func cleanStartup(b []byte, cmd, help string) []byte {
	b = bytes.TrimPrefix(b, []byte(cmd+"\r\n"))
	// 셸이 다시 그린 초기화 명령 줄은 통째로 지운다
	if i := bytes.Index(b, []byte(cmd)); i >= 0 {
		start := bytes.LastIndexByte(b[:i], '\n') + 1
		end := len(b)
		if j := bytes.IndexByte(b[i:], '\n'); j >= 0 {
			end = i + j + 1
		}
		b = append(append([]byte{}, b[:start]...), b[end:]...)
	}
	b = reOSC7766.ReplaceAll(b, nil)
	b = reRaw7766.ReplaceAll(b, nil)
	b = reCaretM.ReplaceAll(b, nil)
	b = reBlankRuns.ReplaceAll(b, []byte("\r\n\r\n"))
	last := bytes.LastIndexByte(b, '\n') + 1
	out := append([]byte{}, b[:last]...)
	out = append(out, help...)
	return append(out, b[last:]...)
}

// startupHelp 는 기본(패스스루) 모드로 떨어졌을 때 보여 줄 안내다.
func startupHelp(home, sh string) string {
	lines := []string{
		"",
		"[gosh] 셸 초기화를 확인하지 못해 기본 모드로 실행 중입니다. 명령은 그대로 쓸 수 있습니다.",
		"  하위 셸 : " + sh,
		"  점검    : gosh -doctor",
		"  다시 설치: 받은 설치 폴더에서 bash install.sh " + home,
		"  끝내기  : exit",
		"",
	}
	return strings.Join(lines, "\r\n")
}
