package main

import (
	"os"
	"strings"
)

const spaceChars = " \t\n\v\f\r"

func trimSpace(s string) string { return strings.Trim(s, spaceChars) }

// LoadConf reads and parses dir.conf with the rules of the old mn script.
func LoadConf(path string) (*Conf, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseConf(path, string(data), os.Getenv("HOME")), nil
}

// parseConf follows parse_conf of the old mn:
//   - strip one trailing CR; skip empty lines and lines that start with "#"
//   - a line that starts with a blank (space or tab) continues the previous item
//     (ignored when there is no previous item in the current section)
//   - [section] or [section/sub] starts a section (default section: 기타)
//   - "name | desc" splits at the first "|"; a line without a name is skipped
//   - a name that starts with "/" or "~" is a path item (~ becomes home)
func parseConf(path, text, home string) *Conf {
	c := &Conf{Path: path}
	sec := "기타"
	cur := -1
	np := 0
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		t := trimSpace(line)
		if t == "" || line[0] == '#' {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			if cur >= 0 {
				c.Items[cur].More = append(c.Items[cur].More, t)
			}
			continue
		}
		if len(t) >= 2 && t[0] == '[' && t[len(t)-1] == ']' {
			sec = trimSpace(t[1 : len(t)-1])
			cur = -1
			continue
		}
		name, desc := t, ""
		if k := strings.IndexByte(t, '|'); k >= 0 {
			name, desc = t[:k], t[k+1:]
		}
		name, desc = trimSpace(name), trimSpace(desc)
		if name == "" {
			continue
		}
		it := Item{Section: strings.Split(sec, "/"), Name: name, Key: name, Desc: desc, Line: i + 1}
		switch name[0] {
		case '/':
			it.IsPath = true
		case '~':
			it.IsPath = true
			it.Name = home + name[1:]
		}
		if it.IsPath {
			np++
			it.Num = np
		}
		c.Items = append(c.Items, it)
		cur = len(c.Items) - 1
	}
	return c
}
