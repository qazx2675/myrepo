package kspart

import (
	"fmt"
	"regexp"
	"strings"
)

var moduleRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ParseBlacklist 는 쉼표로 나눈 모듈 이름을 읽는다. 순서를 지키며 중복을 지운다.
// 빈 입력은 nil 이고, 쓸 수 없는 이름이 하나라도 있으면 오류다.
func ParseBlacklist(input string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, name := range strings.Split(input, ",") {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		if !moduleRe.MatchString(name) {
			return nil, fmt.Errorf("모듈 이름에는 영문자·숫자·_·- 만 쓸 수 있습니다: %q", name)
		}
		seen[name] = true
		out = append(out, name)
	}
	return out, nil
}
