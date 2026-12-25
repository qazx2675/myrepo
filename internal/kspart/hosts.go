package kspart

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode"

	"gosh/internal/hosts"
)

// Host 는 호스트 파일의 한 호스트다. Tag 가 없으면 "".
type Host struct{ Name, Tag string }

// 호스트 이름은 뒤에 `ssh root@...` 에 들어가므로 글자를 제한한다.
var hostNameRe = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._-]*$`)

// ParseHosts 는 `HOST [TAG]` 줄을 읽는다. 범위식을 펼치고 파일 순서를 지킨다.
// 같은 호스트가 같은 태그로 또 나오면 한 번만 두고, 태그가 다르면 오류다.
func ParseHosts(r io.Reader) ([]Host, error) {
	sc := bufio.NewScanner(r)
	var out []Host
	seen := map[string]string{}
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if n == 1 {
			line = strings.TrimPrefix(line, "\ufeff")
		}
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) > 2 {
			return nil, fmt.Errorf("%d번째 줄: `호스트 [태그]` 형식이 아닙니다(태그는 한 단어): %q", n, line)
		}
		tag := ""
		if len(f) == 2 {
			tag = f[1]
			if strings.IndexFunc(tag, unicode.IsControl) >= 0 {
				return nil, fmt.Errorf("%d번째 줄: 태그에 제어 문자가 있습니다: %q", n, tag)
			}
		}
		names := hosts.Expand(f[0])
		if len(names) == 0 {
			return nil, fmt.Errorf("%d번째 줄: 범위식에서 호스트가 나오지 않습니다: %q", n, f[0])
		}
		for _, name := range names {
			if !hostNameRe.MatchString(name) {
				return nil, fmt.Errorf("%d번째 줄: 쓸 수 없는 호스트 이름입니다: %q", n, name)
			}
			if old, ok := seen[name]; ok {
				if old != tag {
					return nil, fmt.Errorf("%d번째 줄: %s 가 서로 다른 태그로 두 번 있습니다(%q, %q)", n, name, old, tag)
				}
				continue
			}
			seen[name] = tag
			out = append(out, Host{name, tag})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
