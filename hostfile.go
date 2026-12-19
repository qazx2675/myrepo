// hostfile.go - host lists with the same rules as gossh.
package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const maxHosts = 100000

var errManyHosts = fmt.Errorf("호스트가 %d개보다 많습니다. 범위를 확인하십시오", maxHosts)
var hostRange = regexp.MustCompile(`(.*?)\[([^\]]+)\](.*)`)

// expandHosts gives the hosts that gossh reads from a host file with this text.
// Like gossh, it splits at commas first, so a comma inside [] does not work.
func expandHosts(text string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			continue
		}
		for _, tok := range strings.FieldsFunc(line, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
			hosts, err := expandHost(tok)
			if err != nil {
				return nil, err
			}
			for _, h := range hosts {
				if !seen[h] {
					seen[h] = true
					out = append(out, h)
				}
			}
			if len(out) > maxHosts {
				return nil, errManyHosts
			}
		}
	}
	return out, nil
}

// expandHost expands name[001-100]. More than one [] is possible.
func expandHost(tok string) ([]string, error) {
	m := hostRange.FindStringSubmatch(tok)
	if m == nil {
		return []string{tok}, nil
	}
	item := strings.TrimSpace(m[2])
	if item == "" {
		return nil, nil
	}
	names := []string{item}
	if k := strings.Index(item, "-"); k > 0 {
		a, err1 := strconv.Atoi(item[:k])
		b, err2 := strconv.Atoi(item[k+1:])
		if err1 == nil && err2 == nil {
			if a > b {
				a, b = b, a
			}
			if b-a >= maxHosts || b-a < 0 {
				return nil, errManyHosts
			}
			pad := 0
			if k > 1 && item[0] == '0' {
				pad = k
			}
			names = nil
			for i := a; i <= b; i++ {
				names = append(names, fmt.Sprintf("%0*d", pad, i))
			}
		}
	}
	var out []string
	for _, n := range names {
		hosts, err := expandHost(m[1] + n + m[3])
		if err != nil {
			return nil, err
		}
		if out = append(out, hosts...); len(out) > maxHosts {
			return nil, errManyHosts
		}
	}
	return out, nil
}

// hostList is a host file that a loop can use.
type hostList struct {
	path  string   // file for the command
	hosts []string // nil if the file is not readable
	plain bool     // $(grep -v '^#' path) gives exactly hosts
}

// readHosts reads the host file field. If it holds names (with "," or "[") and no such file exists, they are the list.
func readHosts(field string) (hostList, error) {
	path := strings.TrimSpace(field)
	if path == "" {
		return hostList{}, errors.New("호스트 파일을 입력하십시오. 예: hosts.txt")
	}
	open := path
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			open = filepath.Join(home, path[2:])
		}
	}
	info, err := os.Stat(open)
	names := err != nil && !strings.Contains(path, "/") && strings.ContainsAny(path, ",[")
	if !names && (err != nil || !info.Mode().IsRegular()) {
		return hostList{path: path}, nil
	}
	text := path
	if !names {
		data, err := os.ReadFile(open)
		if err != nil {
			return hostList{path: path}, nil
		}
		text = string(data)
	}
	hosts, err := expandHosts(text)
	if err != nil {
		return hostList{}, err
	}
	if len(hosts) == 0 {
		return hostList{}, fmt.Errorf("호스트 파일에 호스트가 없습니다: %s", path)
	}
	for _, h := range hosts {
		if strings.ContainsAny(h, "[]") {
			return hostList{}, fmt.Errorf("호스트 이름의 대괄호를 풀 수 없습니다: %s  (대괄호 안에는 [001-100] 처럼 범위 하나만 씁니다. 쉼표는 gossh 도 읽지 못합니다)", h)
		}
		if strings.ContainsAny(h, "*?\\") {
			return hostList{}, fmt.Errorf("호스트 이름에 쓸 수 없는 글자가 있습니다: %s", h)
		}
	}
	if names {
		var created bool
		path, created, err = writeHosts(hosts)
		if err != nil {
			return hostList{}, err
		}
		if created {
			if typedFile != "" {
				os.Remove(typedFile)
			}
			typedFile = path
		}
		return hostList{path, hosts, true}, nil
	}
	return hostList{path, hosts, sameWords(text, hosts)}, nil
}

// sameWords tells if the shell splits $(grep -v '^#' file) into exactly hosts.
func sameWords(text string, hosts []string) bool {
	n := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		for _, w := range strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' }) {
			if n >= len(hosts) || hosts[n] != w {
				return false
			}
			n++
		}
	}
	return n == len(hosts)
}

// writeHosts writes one host on each line to a file in the current directory.
// The name depends on the content, so a file that an older command uses never changes.
func writeHosts(hosts []string) (name string, created bool, err error) {
	text := strings.Join(hosts, "\n") + "\n"
	sum := sha256.Sum256([]byte(text))
	name = fmt.Sprintf("cmdpick_hosts_%x.txt", sum[:4])
	if old, err := os.ReadFile(name); err == nil && string(old) == text {
		return name, false, nil
	}
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		return "", false, fmt.Errorf("현재 디렉터리에 호스트 파일을 만들 수 없습니다: %v", err)
	}
	return name, true, nil
}

// typedFile is the file for host names that the operator types now. Each key press can make a new one.
var typedFile string

// KeepHostFile keeps the file of typed host names. Call it when a loop is run, saved or printed.
func KeepHostFile() { typedFile = "" }
