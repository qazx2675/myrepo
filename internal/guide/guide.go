// Package guide 는 F2 "경로 및 도움말" 화면을 만든다.
// 위쪽은 <GOSH_HOME>/etc/help.txt(없으면 내장본) 사용법, 아래쪽은 toolhub 경로 목록이다.
package guide

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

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

// Text 는 화면 전체를 만든다. 줄 끝은 \n 이다.
func Text(home, histPath string, color bool) string {
	f := Locate(home, histPath)
	var b strings.Builder
	paint := func(c, s string) string {
		if !color || c == "" {
			return s
		}
		return c + s + cOff
	}
	b.WriteString(paint(cHead, "━━ 경로 및 도움말 ━━") + paint(cDim, "  (F2 · help)") + "\n")
	body := DefaultHelp
	if f.Help != "" {
		if d, err := os.ReadFile(f.Help); err == nil {
			body = string(d)
		}
	}
	b.WriteString(RenderHelp(body, color))
	// 설정 위치
	b.WriteString(paint(cHead, "== 설정 파일") + "\n")
	help := f.Help
	if help == "" {
		help = "내장본 (" + filepath.Join(home, "etc", "help.txt") + " 를 만들면 그 내용을 씀)"
	}
	conf := f.DirConf
	if conf == "" {
		conf = "없음 (" + filepath.Join(home, "etc", "dir.conf") + " 에 '경로 | 설명' 줄을 적으면 아래에 나옴)"
	}
	row := func(k, v string) {
		b.WriteString(paint(cKey, padRight(k, 20)) + v + "\n")
	}
	row("위쪽 사용법", help)
	row("아래쪽 경로 목록", conf)
	row("Vim 설정", f.Vimrc)
	if f.History != "" {
		row("명령 기록", f.History)
	}
	// 경로 목록 (toolhub)
	b.WriteString(paint(cHead, "== 경로") + paint(cDim, "  mn 번호 로 이동 · mn 키워드 로 검색 · mn 화면에서 고르기") + "\n")
	b.WriteString(paths(f, color))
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

var pathRe = regexp.MustCompile(`(^|[\s(\[])(/[^\s|,;()\[\]]*)`)

// paths 는 toolhub 목록을 돌려준다. 경로는 종류별 색을 입힌다.
func paths(f Files, color bool) string {
	if f.Toolhub == "" {
		return dimLine("toolhub 가 없습니다 (<GOSH_HOME>/bin/toolhub 또는 /usr/local/lib/toolhub)", color)
	}
	if f.DirConf == "" {
		return dimLine("경로 목록이 없습니다. 위 '아래쪽 경로 목록' 파일을 만들면 여기에 나옵니다", color)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.Toolhub, "--mode", "list", "--conf", f.DirConf)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stdin = nil
	if err := cmd.Run(); err != nil && out.Len() == 0 {
		return dimLine("toolhub 목록을 읽지 못했습니다: "+err.Error(), color)
	}
	return ColorPaths(out.String(), color)
}

func dimLine(s string, color bool) string {
	if color {
		return cDim + s + cOff + "\n"
	}
	return s + "\n"
}

// ColorPaths 는 글 속의 절대 경로에 종류별 글자색을 입힌다. 경로 stat 은 200개까지만 한다.
func ColorPaths(text string, color bool) string {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return ""
	}
	var b strings.Builder
	n := 0
	for _, ln := range strings.Split(text, "\n") {
		ln = strings.TrimRight(ln, "\r")
		if !color {
			b.WriteString(ln + "\n")
			continue
		}
		trim := strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(trim, "|_"):
			b.WriteString(cDim + ln + cOff + "\n")
			continue
		case trim != "" && !strings.HasPrefix(trim, "-") && !strings.HasPrefix(trim, "[") && !strings.Contains(trim, "/"):
			b.WriteString("\x1b[1m" + ln + cOff + "\n") // 묶음 이름
			continue
		}
		ln = pathRe.ReplaceAllStringFunc(ln, func(m string) string {
			sm := pathRe.FindStringSubmatch(m)
			if n >= 200 {
				return m
			}
			n++
			k := hl.Classify(sm[2])
			if k == hl.KMissing {
				return sm[1] + cDim + sm[2] + cOff
			}
			return sm[1] + k.FG() + sm[2] + cOff
		})
		b.WriteString(ln + "\n")
	}
	return b.String()
}
