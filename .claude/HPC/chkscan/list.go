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
	if !utf8.Valid(b) {
		if d, err := korean.EUCKR.NewDecoder().Bytes(b); err == nil {
			b = d
		}
	}
	return strings.ReplaceAll(string(b), "\r", "")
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
		f := strings.Fields(line)
		if f[0] == "bash" || f[0] == "sh" {
			f = f[1:]
		}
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
