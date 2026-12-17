package main

import (
	"os"
	"path/filepath"
	"strings"
)

// etcConf is the system-wide dir.conf of an install with install.sh (root).
const etcConf = "/etc/dir/dir.conf"

// fileExists reports whether p is an existing file that is not a folder.
func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// exeDir is the folder of the running toolhub_os8 (on Linux the real file, after links),
// or "" when it cannot be found.
func exeDir() string {
	p, err := os.Executable()
	if err != nil || p == "" {
		return ""
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return filepath.Dir(p)
}

// resolveConf picks dir.conf: --conf, else $MN_CONF (either one is used as given, found
// or not), else dir.conf next to the binary, else /etc/dir/dir.conf. tried lists the
// places looked at, in order. When nothing is found, path is the first of them.
func resolveConf(flag, env, dir string) (path string, tried []string) {
	if flag != "" {
		return flag, []string{flag}
	}
	if env != "" {
		return env, []string{env}
	}
	if dir != "" && filepath.Join(dir, "dir.conf") != etcConf {
		tried = append(tried, filepath.Join(dir, "dir.conf"))
	}
	tried = append(tried, etcConf)
	for _, c := range tried {
		if fileExists(c) {
			return c, tried
		}
	}
	return tried[0], tried
}

// resolveRec picks recommend.conf: --rec, else the one in the folder of dir.conf. When
// dir.conf was not found and that folder has none either, the one next to the binary or
// /etc/dir/recommend.conf is used if it exists.
func resolveRec(flag, conf string, confFound bool, dir string) string {
	if flag != "" {
		return flag
	}
	r := filepath.Join(filepath.Dir(conf), "recommend.conf")
	if confFound || fileExists(r) {
		return r
	}
	var cands []string
	if dir != "" {
		cands = append(cands, filepath.Join(dir, "recommend.conf"))
	}
	cands = append(cands, filepath.Join(filepath.Dir(etcConf), "recommend.conf"))
	for _, c := range cands {
		if fileExists(c) {
			return c
		}
	}
	return r
}

// missingConf is the empty Conf used when dir.conf cannot be read, so that the screen
// still opens (the recommended tasks are built into the binary).
func missingConf(path string, tried []string, err error) *Conf {
	c := &Conf{Path: path, Missing: true, Tried: tried}
	if err != nil && !os.IsNotExist(err) {
		c.ReadErr = err.Error()
	}
	return c
}

// MissingNote is the one-line form of MissingLines for the list mode (stderr), or "".
func (c *Conf) MissingNote() string {
	if c == nil || !c.Missing {
		return ""
	}
	what := "dir.conf 가 없어"
	if c.ReadErr != "" {
		what = "dir.conf 를 읽을 수 없어"
	}
	return "알림: " + what + " 목록이 비어 있습니다 (찾아본 곳: " + strings.Join(c.Tried, ", ") + "). '경로 | 설명' 줄로 dir.conf 를 만드세요."
}

// MissingLines is the Korean guidance shown when dir.conf is missing (nil otherwise).
func (c *Conf) MissingLines() []string {
	if c == nil || !c.Missing {
		return nil
	}
	first := "dir.conf 가 없어 빈 목록입니다. 추천작업(Tab)은 그대로 쓸 수 있습니다."
	if c.ReadErr != "" {
		first = "dir.conf 를 읽을 수 없어(권한 등) 빈 목록입니다. 추천작업(Tab)은 쓸 수 있습니다."
	}
	lines := []string{first}
	if len(c.Tried) > 1 {
		lines = append(lines, "찾아본 곳: "+strings.Join(c.Tried, ", "),
			"목록을 쓰려면 위 경로 중 한 곳에 dir.conf 를 만들고")
	} else {
		lines = append(lines, "파일: "+c.Path, "목록을 쓰려면 이 파일에")
	}
	lines = append(lines, "'경로 | 설명' 줄을 적으세요. 예) /appl/tools | 공용 도구")
	return lines
}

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
