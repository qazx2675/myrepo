// Package guide 는 F2 "도구 도움말" 과 gosh -h 의 전체 설명을 만든다.
// 원본은 하나, <GOSH_HOME>/etc/help.txt(없으면 내장본)이다. F2 는 그 "== 도구" 구역만 보인다.
package guide

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"gosh/internal/hl"
)

const (
	cHead = "\x1b[1;36m"
	cKey  = "\x1b[1;33m"
	cDim  = "\x1b[2m"
	cOff  = "\x1b[0m"
)

// Files 는 화면을 만드는 데 쓰는 파일 위치이다.
type Files struct {
	Help    string // 사용법 파일 (비면 내장본)
	Toolhub string // toolhub 실행 파일 (비면 없음)
	DirConf string // dir.conf (비면 없음)
	Vimrc   string
	History string
}

// Locate 는 파일 위치를 찾는다.
func Locate(home, histPath string) Files {
	f := Files{Vimrc: filepath.Join(home, "etc", "vimrc"), History: histPath}
	for _, p := range []string{os.Getenv("GOSH_HELP"), filepath.Join(home, "etc", "help.txt")} {
		if p != "" && readable(p) {
			f.Help = p
			break
		}
	}
	for _, p := range []string{filepath.Join(home, "bin", "toolhub"), "/usr/local/lib/toolhub/toolhub_os8"} {
		if fi, err := os.Stat(p); err == nil && fi.Mode()&0111 != 0 {
			f.Toolhub = p
			break
		}
	}
	if f.Toolhub == "" {
		if p, err := exec.LookPath("toolhub"); err == nil {
			f.Toolhub = p
		}
	}
	cands := []string{os.Getenv("MN_CONF"), filepath.Join(home, "etc", "dir.conf")}
	if f.Toolhub != "" {
		cands = append(cands, filepath.Join(filepath.Dir(f.Toolhub), "dir.conf"))
	}
	cands = append(cands, "/usr/local/lib/toolhub/dir.conf", "/etc/dir/dir.conf")
	for _, p := range cands {
		if p != "" && readable(p) {
			f.DirConf = p
			break
		}
	}
	return f
}

func readable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// mark 는 More 에서 다른 색(자홍 바탕)으로 눈에 띄게 하는 말이다.
const (
	mark  = "Intelligence 를 통해 질문"
	cMark = "\x1b[1;37;45m"
)

// More 는 F2 화면 위쪽의 안내이다 (작은 Vim 창에서도 보이게 목록보다 먼저) (help.txt 를 고쳐 써도 남도록 코드에 둔다).
const More = "나머지 항목 설명은 gosh -h 또는 컨플루언스 gosh 를 참고하세요.\n" +
	"컨플루언스를 참고하는 경우 Intelligence 를 통해 질문식으로 참고하세요.\n" +
	"Intelligence 로 질문하는 방법은 99. 스크립트 페이지에 있습니다."

func (f Files) body() string {
	if f.Help != "" {
		if d, err := os.ReadFile(f.Help); err == nil {
			return string(d)
		}
	}
	return DefaultHelp
}

// toolsOnly 는 "== 도구" 구역만 남긴다. 그 제목이 없는 파일(사용자가 새로 쓴 것)은 그대로 둔다.
func toolsOnly(body string) string {
	var out []string
	in := false
	for _, ln := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(ln, "==") {
			in = strings.TrimSpace(strings.TrimLeft(ln, "=")) == "도구"
		}
		if in {
			out = append(out, ln)
		}
	}
	if len(out) == 0 {
		return body
	}
	return strings.Join(out, "\n")
}

// Text 는 F2 · help 화면이다. 줄 끝은 \n 이다.
func Text(home, histPath string, color bool) string {
	f := Locate(home, histPath)
	head, more := "━━ 도구 도움말 ━━", More
	sub := "  (F2 · help)"
	if color {
		head, sub, more = cHead+head+cOff, cDim+sub+cOff, cKey+strings.ReplaceAll(more, "\n", cOff+"\n"+cKey)+cOff
		more = strings.Replace(more, mark, cOff+cMark+mark+cOff+cKey, 1)
	}
	return head + sub + "\n" + more + "\n" + RenderHelp(toolsOnly(f.body()), color)
}

// Full 은 gosh -h 에 붙는 전체 설명이다.
func Full(home, histPath string, color bool) string {
	f := Locate(home, histPath)
	var b strings.Builder
	paint := func(c, s string) string {
		if !color {
			return s
		}
		return c + s + cOff
	}
	b.WriteString(RenderHelp(f.body(), color))
	b.WriteString(paint(cHead, "== 설정 파일") + "\n")
	help := f.Help
	if help == "" {
		help = "내장본 (" + filepath.Join(home, "etc", "help.txt") + " 를 만들면 그 내용을 씀)"
	}
	conf := f.DirConf
	if conf == "" {
		conf = "없음 (" + filepath.Join(home, "etc", "dir.conf") + " 에 '경로 | 설명' 줄을 적으면 mn·mnc 에 나옴)"
	}
	row := func(k, v string) {
		b.WriteString(paint(cKey, padRight(k, 20)) + v + "\n")
	}
	row("사용법", help)
	row("mn·mnc 경로 목록", conf)
	row("Vim 설정", f.Vimrc)
	if f.History != "" {
		row("명령 기록", f.History)
	}
	return b.String()
}

func padRight(s string, w int) string {
	n := 0
	for _, r := range s {
		if r >= 0x1100 && (r <= 0x115f || (r >= 0x2e80 && r <= 0xa4cf) || (r >= 0xac00 && r <= 0xd7a3) || (r >= 0xf900 && r <= 0xfaff) || (r >= 0xff00 && r <= 0xff60)) {
			n += 2
		} else {
			n++
		}
	}
	if n >= w {
		return s + "  "
	}
	return s + strings.Repeat(" ", w-n)
}

var keyRe = regexp.MustCompile(`^(\S.*?)\s{2,}(\S.*)$`)

// RenderHelp 는 help.txt 형식을 화면용으로 바꾼다.
func RenderHelp(body string, color bool) string {
	var b strings.Builder
	for _, ln := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		t := strings.TrimRight(ln, " \t")
		switch {
		case strings.HasPrefix(t, "#"):
			continue
		case t == "":
			continue
		case strings.HasPrefix(t, "=="):
			if color {
				b.WriteString(cHead + t + cOff + "\n")
			} else {
				b.WriteString(t + "\n")
			}
			continue
		}
		if m := keyRe.FindStringSubmatch(t); m != nil {
			k, v := m[1], legend(m[2], color)
			if color {
				b.WriteString(cKey + padRight(k, 20) + cOff + v + "\n")
			} else {
				b.WriteString(padRight(k, 20) + v + "\n")
			}
			continue
		}
		b.WriteString(legend(t, color) + "\n")
	}
	return b.String()
}

// legend 는 @DIR @SCRIPT @TEXT @BIN 표지를 종류별 색 견본으로 바꾼다.
func legend(s string, color bool) string {
	rep := []struct {
		tag  string
		kind hl.Kind
		name string
	}{{"@DIR", hl.KDir, "폴더/"}, {"@SCRIPT", hl.KScript, "run.sh"}, {"@TEXT", hl.KText, "a.txt"}, {"@BIN", hl.KBinary, "prog"}}
	for _, r := range rep {
		v := "[" + r.name + "]"
		if color {
			v = r.kind.Badge() + r.name + cOff
		}
		s = strings.ReplaceAll(s, r.tag, v)
	}
	return s
}
