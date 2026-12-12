package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func asciiEqualFold(a, b string) bool { return asciiLower(a) == asciiLower(b) }

// lastFolder returns the last folder name of a path ("/a/b/" gives "b").
func lastFolder(p string) string {
	p = strings.TrimRight(p, "/")
	return p[strings.LastIndexByte(p, '/')+1:]
}

// itemMatchesTool is the link rule (plan 6.2): a plain item has the same name,
// or a path item has the same last folder name (ASCII case ignored).
func itemMatchesTool(it Item, tool string) bool {
	if it.IsPath {
		return asciiEqualFold(lastFolder(it.Name), tool)
	}
	return asciiEqualFold(it.Name, tool)
}

// LoadRec reads recommend.conf. A missing file gives Found=false and no error.
// Lines that toolhub does not understand are skipped and reported in Warnings.
func LoadRec(path string, c *Conf) *Rec {
	r := &Rec{Path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			r.Warnings = append(r.Warnings, fmt.Sprintf("%s: 읽을 수 없습니다: %v", filepath.Base(path), err))
		}
		return r
	}
	r.Found = true
	r.parse(string(data))
	r.link(c)
	return r
}

func (r *Rec) parse(text string) {
	base := filepath.Base(r.Path)
	warn := func(n int, format string, a ...interface{}) {
		r.Warnings = append(r.Warnings, fmt.Sprintf("%s:%d: %s", base, n, fmt.Sprintf(format, a...)))
	}
	tool := -1 // index into r.Tools, -1 = no valid section
	task := -1 // index into the tool's Tasks, -1 = no Q yet
	for i, line := range strings.Split(text, "\n") {
		n := i + 1
		s := trimSpace(strings.TrimSuffix(line, "\r"))
		if s == "" || s[0] == '#' {
			continue
		}
		if len(s) >= 2 && s[0] == '[' && s[len(s)-1] == ']' {
			name := trimSpace(s[1 : len(s)-1])
			task = -1
			if name == "" {
				tool = -1
				warn(n, "빈 섹션 이름을 건너뜁니다")
				continue
			}
			tool = -1
			for k := range r.Tools {
				if asciiEqualFold(r.Tools[k].Name, name) {
					tool = k
					break
				}
			}
			if tool < 0 {
				r.Tools = append(r.Tools, Tool{Name: name, Item: -1})
				tool = len(r.Tools) - 1
			}
			continue
		}
		m := s[0]
		if (m == 'Q' || m == 'A' || m == 'D') && (len(s) == 1 || s[1] == ' ' || s[1] == '\t') {
			text := trimSpace(s[1:])
			switch {
			case text == "":
				warn(n, "%c 줄에 내용이 없어 건너뜁니다", m)
			case tool < 0:
				warn(n, "[도구] 섹션 밖의 %c 줄을 건너뜁니다", m)
			case m == 'Q':
				r.Tools[tool].Tasks = append(r.Tools[tool].Tasks, Task{Q: text, Line: n})
				task = len(r.Tools[tool].Tasks) - 1
			case task < 0:
				warn(n, "Q 줄 앞의 %c 줄을 건너뜁니다", m)
			case m == 'A':
				tk := &r.Tools[tool].Tasks[task]
				tk.A = append(tk.A, text)
			default:
				tk := &r.Tools[tool].Tasks[task]
				tk.D = append(tk.D, text)
			}
			continue
		}
		show := s
		if rs := []rune(show); len(rs) > 40 {
			show = string(rs[:40]) + "..."
		}
		warn(n, "알 수 없는 줄을 건너뜁니다: %s", show)
	}
}

// link sets Tool.Item to the first dir.conf item that matches the tool name.
func (r *Rec) link(c *Conf) {
	for k := range r.Tools {
		r.Tools[k].Item = -1
		if c == nil {
			continue
		}
		for idx, it := range c.Items {
			if itemMatchesTool(it, r.Tools[k].Name) {
				r.Tools[k].Item = idx
				break
			}
		}
	}
}

// ToolForItem returns the index into Tools of the tool that links to the item
// (Tool.Item == itemIdx), or -1. When several items match one tool, only the
// first item links (plan 6.2). It is safe on a nil Rec.
func (r *Rec) ToolForItem(itemIdx int) int {
	if r == nil || itemIdx < 0 {
		return -1
	}
	for k := range r.Tools {
		if r.Tools[k].Item == itemIdx {
			return k
		}
	}
	return -1
}
