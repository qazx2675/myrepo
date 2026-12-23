package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/korean"
	"mvdan.cc/sh/v3/syntax"
)

// Entry 는 run.txt 의 실제 항목 한 줄이다.
type Entry struct {
	No   int    // 1-based, counts only real entries
	Raw  string // the trimmed line
	Name string // base name of the script, for example check_selinux.sh
	Path string
	Args []string
	Src  string // decoded text, LF only
	Err  string // Korean message, empty when the file loaded
}

// DecodeText drops BOM and CR; EUC-KR to UTF-8 when b is not valid UTF-8.
func DecodeText(b []byte) string {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(b) { // 두 인코딩이 섞인 파일이 있어 줄마다 정한다
		ls := bytes.Split(b, []byte("\n"))
		for i, l := range ls {
			if isUTF8(l) {
				ls[i] = bytes.ToValidUTF8(l, []byte("\uFFFD"))
			} else if d, err := korean.EUCKR.NewDecoder().Bytes(l); err == nil {
				ls[i] = d
			}
		}
		b = bytes.Join(ls, []byte("\n"))
	}
	return strings.ReplaceAll(string(b), "\r", "")
}

// isUTF8 은 한글 같은 3바이트 글자가 깨진 바이트만큼은 있는 줄을 UTF-8 로 본다.
func isUTF8(l []byte) bool {
	wide, bad, multi := 0, 0, 0
	for len(l) > 0 {
		r, n := utf8.DecodeRune(l)
		switch {
		case wide > 0 && !utf8.FullRune(l): // 글자 중간에서 잘린 끝
			return wide >= bad
		case r == utf8.RuneError && n == 1:
			bad++
		case n >= 3:
			wide++
		case n == 2:
			multi++
		}
		l = l[n:]
	}
	return wide > 0 && wide >= bad || bad+multi == 0
}

// script 는 bash, sh 와 그 옵션을 떼고 스크립트와 인자만 남긴다.
func script(f []string) []string {
	if b := filepath.Base(f[0]); b != "bash" && b != "sh" {
		return f
	}
	f = f[1:]
	for len(f) > 0 && len(f[0]) > 1 && (f[0][0] == '-' || f[0][0] == '+') {
		o := f[0]
		f = f[1:]
		if o == "--" {
			break
		}
		if len(f) > 0 && !strings.HasPrefix(o, "--") && strings.ContainsAny(o[len(o)-1:], "oO") { // 값을 받는 옵션
			f = f[1:]
		}
	}
	return f
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func LoadList(runTxt, scriptDir string) ([]Entry, error) {
	raw, err := os.ReadFile(runTxt)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, line := range strings.Split(DecodeText(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := script(strings.Fields(line))
		if len(f) == 0 {
			continue
		}
		e := Entry{No: len(out) + 1, Raw: line, Name: filepath.Base(f[0]), Args: f[1:]}
		if filepath.IsAbs(f[0]) {
			e.Path = f[0]
		} else {
			e.Path = filepath.Join(scriptDir, f[0])
		}
		if !fileExists(e.Path) {
			if alt := filepath.Join(scriptDir, e.Name); fileExists(alt) {
				e.Path = alt
			}
		}
		if b, err := os.ReadFile(e.Path); err != nil {
			e.Err = "파일 없음: " + e.Path
		} else {
			e.Src = DecodeText(b)
		}
		out = append(out, e)
	}
	return out, nil
}

// RunEnv returns literal values of `export NAME=value`.
func RunEnv(runShSrc string) map[string]string {
	env := map[string]string{}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(runShSrc), "run.sh")
	if f == nil || err != nil {
		return env
	}
	syntax.Walk(f, func(n syntax.Node) bool {
		d, ok := n.(*syntax.DeclClause)
		if !ok || d.Variant.Value != "export" {
			return true
		}
		for _, a := range d.Args {
			if a.Name == nil || a.Value == nil {
				continue
			}
			if v, ok := literal(a.Value); ok {
				env[a.Name.Value] = v
			}
		}
		return true
	})
	return env
}

// literal returns the word text when it has no expansion.
func literal(w *syntax.Word) (string, bool) {
	var sb strings.Builder
	for _, p := range w.Parts {
		switch x := p.(type) {
		case *syntax.Lit:
			sb.WriteString(x.Value)
		case *syntax.SglQuoted:
			sb.WriteString(x.Value)
		case *syntax.DblQuoted:
			for _, q := range x.Parts {
				l, ok := q.(*syntax.Lit)
				if !ok {
					return "", false
				}
				sb.WriteString(l.Value)
			}
		default:
			return "", false
		}
	}
	return sb.String(), true
}
