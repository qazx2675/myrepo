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

// LoadRec builds the recommendation list: the built-in catalogue (builtinRec, embedded
// in the binary) with recommend.conf merged on top (mergeRec). A missing file is not an
// error. Found is true when the file exists or the built-in catalogue has a tool.
// Lines that toolhub does not understand are skipped and reported in Warnings.
func LoadRec(path string, c *Conf) *Rec {
	r := &Rec{Path: path}
	r.Tools, r.Warnings = parseRecText(builtinRec, builtinLabel)
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		r.Found = true
		tools, warns := parseRecText(string(data), filepath.Base(path))
		r.Warnings = append(r.Warnings, warns...)
		mergeRec(r, tools)
	case !os.IsNotExist(err):
		r.Warnings = append(r.Warnings, fmt.Sprintf("%s: 읽을 수 없습니다: %v", filepath.Base(path), err))
	}
	if len(r.Tools) > 0 {
		r.Found = true
	}
	r.link(c)
	return r
}

// builtinLabel names the built-in catalogue in warnings ("기본 추천:12: ...").
const builtinLabel = "기본 추천"

// splitKeywords splits a K line on commas and drops empty parts.
func splitKeywords(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = trimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// parseRecText parses recommend.conf text. label is the file name used in warnings.
//
//	[name]  tool section        Q text  task start          A text  command line
//	D text  description line    K a, b  keywords (before the first Q: tool keywords)
//	O -x text  option description of the tool (anywhere in the section)
func parseRecText(text, label string) ([]Tool, []string) {
	var tools []Tool
	var warns []string
	warn := func(n int, format string, a ...interface{}) {
		warns = append(warns, fmt.Sprintf("%s:%d: %s", label, n, fmt.Sprintf(format, a...)))
	}
	tool := -1 // index into tools, -1 = no valid section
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
			tool = -1
			if name == "" {
				warn(n, "빈 섹션 이름을 건너뜁니다")
				continue
			}
			for k := range tools {
				if asciiEqualFold(tools[k].Name, name) {
					tool = k
					break
				}
			}
			if tool < 0 {
				tools = append(tools, Tool{Name: name, Item: -1})
				tool = len(tools) - 1
			}
			continue
		}
		m := s[0]
		if strings.IndexByte("QADKO", m) >= 0 && (len(s) == 1 || s[1] == ' ' || s[1] == '\t') {
			body := trimSpace(s[1:])
			switch {
			case body == "":
				warn(n, "%c 줄에 내용이 없어 건너뜁니다", m)
			case tool < 0:
				warn(n, "[도구] 섹션 밖의 %c 줄을 건너뜁니다", m)
			case m == 'Q':
				tools[tool].Tasks = append(tools[tool].Tasks, Task{Q: body, Line: n})
				task = len(tools[tool].Tasks) - 1
			case m == 'O':
				// split at the first ASCII blank only: strings.Fields also splits at
				// U+3000 and the cut would fall inside that character
				i := strings.IndexAny(body, " \t")
				if i < 0 || trimSpace(body[i:]) == "" {
					warn(n, "O 줄에 옵션 설명이 없어 건너뜁니다: %s", body)
					continue
				}
				tools[tool].Opts = append(tools[tool].Opts, Opt{Flag: body[:i], Desc: trimSpace(body[i:])})
			case m == 'K' && task < 0:
				tools[tool].K = append(tools[tool].K, splitKeywords(body)...)
			case task < 0:
				warn(n, "Q 줄 앞의 %c 줄을 건너뜁니다", m)
			case m == 'K':
				tk := &tools[tool].Tasks[task]
				tk.K = append(tk.K, splitKeywords(body)...)
			case m == 'A':
				tk := &tools[tool].Tasks[task]
				tk.A = append(tk.A, body)
			default:
				tk := &tools[tool].Tasks[task]
				tk.D = append(tk.D, body)
			}
			continue
		}
		show := s
		if rs := []rune(show); len(rs) > 40 {
			show = string(rs[:40]) + "..."
		}
		warn(n, "알 수 없는 줄을 건너뜁니다: %s", show)
	}
	return tools, warns
}

// addMissing appends the strings of add that base does not have yet.
func addMissing(base, add []string) []string {
	for _, a := range add {
		found := false
		for _, b := range base {
			if b == a {
				found = true
				break
			}
		}
		if !found {
			base = append(base, a)
		}
	}
	return base
}

// mergeRec merges file tools into r (the built-in catalogue). A file section with the
// name of a built-in tool adds to it: a task with the same Q replaces the built-in
// A and D lines and adds its keywords; a new Q is added after the built-in tasks; an
// O line with the same option replaces the built-in description. Other sections are
// added after the built-in tools. An old copy of the sample therefore keeps the
// built-in keywords.
func mergeRec(r *Rec, file []Tool) {
	for _, ft := range file {
		bi := -1
		for k := range r.Tools {
			if asciiEqualFold(r.Tools[k].Name, ft.Name) {
				bi = k
				break
			}
		}
		if bi < 0 {
			r.Tools = append(r.Tools, ft)
			continue
		}
		bt := &r.Tools[bi]
		bt.K = addMissing(bt.K, ft.K)
		for _, o := range ft.Opts {
			replaced := false
			for k := range bt.Opts {
				if bt.Opts[k].Flag == o.Flag {
					bt.Opts[k].Desc = o.Desc
					replaced = true
					break
				}
			}
			if !replaced {
				bt.Opts = append(bt.Opts, o)
			}
		}
		for _, fk := range ft.Tasks {
			replaced := false
			for k := range bt.Tasks {
				if bt.Tasks[k].Q == fk.Q {
					bk := &bt.Tasks[k]
					switch {
					case len(fk.A) > 0: // a new command comes with its own notes
						bk.A, bk.D, bk.Line = fk.A, fk.D, fk.Line
					case len(fk.D) > 0: // only K and D lines: the command stays
						bk.D = fk.D
					}
					bk.K = addMissing(bk.K, fk.K)
					replaced = true
					break
				}
			}
			if !replaced {
				bt.Tasks = append(bt.Tasks, fk)
			}
		}
	}
}

// toolIndex returns the index of the tool with this name (ASCII case ignored), or -1.
func (r *Rec) toolIndex(name string) int {
	for i, t := range r.Tools {
		if asciiEqualFold(t.Name, name) {
			return i
		}
	}
	return -1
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
