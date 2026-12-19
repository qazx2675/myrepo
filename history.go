// history.go - shared history file: one entry per line, tab separated, escaped.
//
// Line: time \t name \t description \t target \t command \t loop-spec-JSON-or-empty
// Each part escapes \t, \n and \\ so that a multi-line loop stays on one line.
// Every user can write to the file, so a loaded entry is untrusted text.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// histMissingError is returned when the history file does not exist.
// cmdpick never creates the file: install.sh creates it with the right mode.
type histMissingError struct{ path string }

func (e *histMissingError) Error() string {
	return "공용 이력 파일이 없습니다: " + e.path + " (install.sh 로 먼저 설치하십시오)"
}
func (e *histMissingError) Unwrap() error { return os.ErrNotExist }

// histFileError turns a file error into a Korean message.
func histFileError(path string, err error) error {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return &histMissingError{path}
	case errors.Is(err, os.ErrPermission):
		return fmt.Errorf("이력 파일에 접근할 권한이 없습니다: %s", path)
	}
	return fmt.Errorf("이력 파일을 처리하지 못했습니다: %s (%v)", path, err)
}

var histEscaper = strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`)

func histEscape(s string) string { return histEscaper.Replace(s) }

// histUnescape reverses histEscape. An unknown escape stays as it is.
func histUnescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case 't':
				b.WriteByte('\t')
				i++
				continue
			case 'n':
				b.WriteByte('\n')
				i++
				continue
			case '\\':
				b.WriteByte('\\')
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// histClean removes control characters and bidi overrides. keepNL keeps '\n' and '\t'
// (for the command of a multi-line loop).
func histClean(s string, keepNL bool) string {
	s = strings.ToValidUTF8(s, "?")
	return strings.Map(func(r rune) rune {
		switch {
		case keepNL && (r == '\n' || r == '\t'):
			return r
		case unicode.IsControl(r), r == 0x2028, r == 0x2029,
			r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
}

// histFormat builds the file line of one entry, with the final newline.
func histFormat(e Entry) (string, error) {
	loop := ""
	if e.Loop != nil {
		b, err := json.Marshal(e.Loop)
		if err != nil {
			return "", fmt.Errorf("반복 설정을 저장 형식으로 바꾸지 못했습니다: %v", err)
		}
		loop = string(b)
	}
	parts := []string{e.Time, e.Name, e.Desc, e.Target, e.Command, loop}
	for i, p := range parts {
		parts[i] = histEscape(p)
	}
	return strings.Join(parts, "\t") + "\n", nil
}

// histParse reads one line. ok is false for a broken line.
func histParse(line string) (e Entry, ok bool) {
	p := strings.Split(line, "\t")
	if len(p) != 6 && len(p) != 5 {
		return e, false
	}
	e = Entry{
		Time:    histClean(histUnescape(p[0]), false),
		Name:    histClean(histUnescape(p[1]), false),
		Desc:    histClean(histUnescape(p[2]), false),
		Target:  histClean(histUnescape(p[3]), false),
		Command: histClean(histUnescape(p[4]), true),
	}
	if strings.TrimSpace(e.Command) == "" {
		return e, false
	}
	if len(p) == 6 && p[5] != "" {
		var ls *LoopSpec
		if err := json.Unmarshal([]byte(histUnescape(p[5])), &ls); err != nil {
			return e, false
		}
		if ls != nil {
			ls.Template = histClean(ls.Template, false)
			ls.Cond = histClean(ls.Cond, false)
			ls.Remote = histClean(ls.Remote, false)
			ls.Fields = histCleanMap(ls.Fields)
			ls.CondArgs = histCleanMap(ls.CondArgs)
		}
		e.Loop = ls
	}
	return e, true
}

func histCleanMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[histClean(k, false)] = histClean(v, true)
	}
	return out
}

// LoadHistory reads the history file. A broken line is skipped.
// A missing file gives a Korean error that names install.sh; the file is not created.
func LoadHistory(path string) ([]Entry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, histFileError(path, err)
	}
	var out []Entry
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		if e, ok := histParse(line); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

// AppendHistory adds one entry with a single O_APPEND write under flock.
// The file must exist. If the last line has no newline (a damaged write), a newline
// goes first so the new line stays whole.
func AppendHistory(path string, e Entry) error {
	if strings.TrimSpace(e.Command) == "" {
		return errors.New("저장할 명령이 비어 있습니다")
	}
	if e.Time == "" {
		e.Time = time.Now().Format("2006-01-02 15:04:05")
	}
	line, err := histFormat(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0)
	if err != nil {
		return histFileError(path, err)
	}
	defer f.Close()
	if err := histLock(f); err != nil {
		return fmt.Errorf("이력 파일을 잠그지 못했습니다: %s (%v)", path, err)
	}
	defer histUnlock(f)
	if st, err := f.Stat(); err == nil && st.Size() > 0 {
		var last [1]byte
		if _, err := f.ReadAt(last[:], st.Size()-1); err == nil || err == io.EOF {
			if last[0] != '\n' {
				line = "\n" + line
			}
		}
	}
	if _, err := f.WriteString(line); err != nil {
		return histFileError(path, err)
	}
	return nil
}

// SearchHistory returns the entries whose name, description or command contain q,
// ignoring case. An empty q returns all entries. The order stays.
func SearchHistory(es []Entry, q string) []Entry {
	q = strings.ToLower(strings.TrimSpace(q))
	out := make([]Entry, 0, len(es))
	for _, e := range es {
		if q == "" || strings.Contains(strings.ToLower(e.Name), q) ||
			strings.Contains(strings.ToLower(e.Desc), q) ||
			strings.Contains(strings.ToLower(e.Command), q) {
			out = append(out, e)
		}
	}
	return out
}

var (
	// key=value forms: password=, DB_PASSWD=, --token=, secret=
	secretAssignRe = regexp.MustCompile(`(?i)(password|passwd|token|secret|api[_-]?key)[a-z0-9_]*\s*=`)
	// long options with a separate value: --password foo
	secretLongRe = regexp.MustCompile(`(?i)--(password|passwd|passphrase|token|secret)[ \t]+[^\s-]`)
	segSplitRe   = regexp.MustCompile(`[;&|\n()]+`)
	portLikeRe   = regexp.MustCompile(`^[0-9:.,-]+$`)
)

// Commands that take a password after -p.
var secretCmds = map[string]bool{
	"mysql": true, "mysqldump": true, "mysqladmin": true, "mysqlimport": true, "mysqlshow": true,
	"mariadb": true, "sshpass": true, "useradd": true, "usermod": true, "vncviewer": true,
}

// Commands where -p means port, path, preserve or similar.
var benignPCmds = map[string]bool{
	"mkdir": true, "ssh": true, "scp": true, "sftp": true, "rsync": true, "cp": true, "mv": true,
	"install": true, "ls": true, "ps": true, "lsof": true, "pgrep": true, "pkill": true, "nc": true,
	"ncat": true, "telnet": true, "ping": true, "tar": true, "docker": true, "podman": true,
	"kubectl": true, "psql": true, "pg_dump": true, "pg_restore": true, "gossh": true, "ss": true,
	"netstat": true, "dirname": true, "basename": true, "chmod": true, "touch": true,
}

// looksSecret reports whether text looks like it holds a password or token.
// It is a warning aid only, so a false alarm is acceptable.
func looksSecret(s string) bool {
	if secretAssignRe.MatchString(s) || secretLongRe.MatchString(s) {
		return true
	}
	for _, seg := range segSplitRe.Split(s, -1) {
		if segHasPasswordOpt(strings.Fields(seg)) {
			return true
		}
	}
	return false
}

// segHasPasswordOpt checks the words of one command for -p value / -pvalue.
func segHasPasswordOpt(w []string) bool {
	secretCmd, benign := false, false
	for i, t := range w {
		base := t
		if k := strings.LastIndexByte(base, '/'); k >= 0 {
			base = base[k+1:]
		}
		if secretCmds[base] {
			secretCmd = true
		}
		if benignPCmds[base] {
			benign = true
		}
		if !strings.HasPrefix(t, "-p") || strings.HasPrefix(t, "--") {
			continue
		}
		rest := t[2:]
		if rest == "" { // "-p value"
			if i+1 >= len(w) {
				continue
			}
			v := strings.Trim(w[i+1], `'"`)
			if v == "" || strings.HasPrefix(v, "-") {
				continue
			}
			if secretCmd {
				return true
			}
			if benign || portLikeRe.MatchString(v) || strings.ContainsAny(v, "/{~") || strings.HasPrefix(v, ".") {
				continue
			}
			return true
		}
		// "-pVALUE"
		if portLikeRe.MatchString(rest) {
			continue
		}
		if secretCmd {
			return true
		}
		if !benign && len(rest) >= 4 {
			return true
		}
	}
	return false
}
