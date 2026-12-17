package main

import (
	"io"
	"strings"
)

// Item is one entry of dir.conf.
type Item struct {
	Section []string // section path split on "/"; items before the first section: ["기타"]
	Name    string   // display name; path items have ~ expanded to $HOME
	Key     string   // the name exactly as written in dir.conf (~ not expanded); the key of the stats file
	Desc    string   // text after the first "|", trimmed (empty if none)
	More    []string // continuation description lines, in order
	IsPath  bool
	Num     int // 1-based global path number; 0 for plain items
	Line    int // 1-based source line
}

// DescLines returns the description lines as the old mn shows them:
// Desc first (when not empty), then every continuation line.
func (it Item) DescLines() []string {
	var out []string
	if it.Desc != "" {
		out = append(out, it.Desc)
	}
	return append(out, it.More...)
}

// SectionString returns the section path joined with "/".
func (it Item) SectionString() string { return strings.Join(it.Section, "/") }

// Conf is a parsed dir.conf.
type Conf struct {
	Path    string
	Items   []Item
	Missing bool     // dir.conf was not found or could not be read: an empty list with guidance
	ReadErr string   // when Missing and the file exists but cannot be read (permission, ...)
	Tried   []string // the places that were looked at, in order
}

// PathCount returns the number of path items.
func (c *Conf) PathCount() int {
	n := 0
	for i := range c.Items {
		if c.Items[i].IsPath {
			n++
		}
	}
	return n
}

// PathItem returns the index into Items of path item number n (1-based), or -1.
func (c *Conf) PathItem(n int) int {
	if n < 1 {
		return -1
	}
	for i := range c.Items {
		if c.Items[i].IsPath && c.Items[i].Num == n {
			return i
		}
	}
	return -1
}

// Task is one recommended task of a tool.
type Task struct {
	Q    string
	A    []string
	D    []string
	K    []string // search keywords (K lines), not shown
	Line int
}

// Opt is one option description of a tool (O line): "O -b text" gives Flag "-b".
type Opt struct {
	Flag string
	Desc string
}

// Tool is one [section] of recommend.conf.
type Tool struct {
	Name  string
	Tasks []Task
	K     []string // tool keywords (K lines before the first Q), for every task
	Opts  []Opt    // option descriptions (O lines)
	Item  int      // index into Conf.Items, -1 if no link
}

// Rec is a parsed recommend.conf.
type Rec struct {
	Path     string
	Found    bool
	Tools    []Tool
	Warnings []string // "recommend.conf:12: ..."
}

// App is what the list mode and the TUI work on.
type App struct {
	Conf      *Conf
	Rec       *Rec
	CdFile    string
	Direct    bool // started without mn.sh (no --cd-file): a move opens a shell in the folder
	NoMouse   bool
	HotKey    hotKey // Korean/English toggle key of the search box
	KeyWarn   string // warning for a toggle key value that cannot be used, or ""
	StatsPath string // shared stats file; empty means no recording and no counting
	Stats     *Stats // counts read at start; nil when not loaded
	Out       io.Writer
	ExeDir    string // folder of toolhub_os8 (for the hook hint), may be ""
}
