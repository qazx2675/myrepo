// security.go - 드라이버 보안 취약점 판정, 설치 전 경고·확인 (PLAN.md 11장)
package main

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Security 는 NVIDIA 보안 공지의 조치 버전이다. nil 이면 판정하지 않는다.
type Security struct {
	Fixed []string // 브랜치별 조치 버전 ("이 버전 이상이면 조치됨")
	Note  string   // 경고에 보여 줄 공지 이름
}

type verdict int

const (
	secFixed      verdict = iota // 조치됨
	secVulnerable                // 취약
	secUnknown                   // 확인 필요 (공지보다 새 브랜치)
)

var fixedRe = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+$`)

// ParseSecurity 는 공백으로 구분한 조치 버전 목록을 읽는다. 비어 있으면 nil(판정 안 함)이다.
func ParseSecurity(fixed, note string) (*Security, error) {
	f := strings.Fields(fixed)
	if len(f) == 0 {
		return nil, nil
	}
	seen := map[int]bool{}
	for _, v := range f {
		if !fixedRe.MatchString(v) {
			return nil, fmt.Errorf("SECURITY_FIXED(-security-fixed) 형식이 올바르지 않습니다: %q (예: \"580.196.11 595.112.13\")", v)
		}
		b := verNums(v)[0]
		if seen[b] {
			return nil, fmt.Errorf("SECURITY_FIXED(-security-fixed) 에 %d 브랜치가 두 번 있습니다", b)
		}
		seen[b] = true
	}
	slices.SortFunc(f, func(a, b string) int { return slices.Compare(verNums(a), verNums(b)) })
	if note == "" {
		note = "NVIDIA 보안 공지"
	}
	return &Security{Fixed: f, Note: note}, nil
}

// verNums 는 버전을 점으로 나눈 숫자로 바꾼다. 숫자 뒤에 붙은 글자는 버린다.
func verNums(v string) []int {
	var n []int
	for _, p := range strings.Split(v, ".") {
		end := 0
		for end < len(p) && p[end] >= '0' && p[end] <= '9' {
			end++
		}
		x, _ := strconv.Atoi(p[:end])
		n = append(n, x)
	}
	return n
}

// judge 는 설치하려는 버전을 판정한다. need 는 같은 브랜치의 조치 버전이다(그 브랜치에 없으면 "").
func (s *Security) judge(ver string) (v verdict, need string) {
	n := verNums(ver)
	for _, f := range s.Fixed {
		if fn := verNums(f); fn[0] == n[0] {
			if slices.Compare(n, fn) >= 0 {
				return secFixed, f
			}
			return secVulnerable, f
		}
	}
	if n[0] > verNums(s.Fixed[len(s.Fixed)-1])[0] { // Fixed 는 오름차순
		return secUnknown, ""
	}
	return secVulnerable, ""
}

// tag 는 버전 목록에 붙일 판정 표시다.
func (s *Security) tag(ver string) string {
	switch v, need := s.judge(ver); {
	case v == secFixed:
		return "[조치됨]"
	case v == secUnknown:
		return "[확인 필요]"
	case need != "":
		return "[취약 - " + need + " 이상 필요]"
	}
	return "[취약 - 이 브랜치는 수정 버전 없음]"
}

// ConfirmSecurity 는 실제로 드라이버를 설치할 서버(Fail·Skip 아님)만 보고, RHEL7 서버가 있으면 안내하고
// 취약 버전이 있으면 빨간 경고를 보여 준다. 취약 버전이 있는데 y 를 입력하지 않으면 false 를 돌려준다.
func ConfirmSecurity(in *bufio.Reader, out io.Writer, s *Security, ts []*Target) bool {
	if s == nil {
		return true
	}
	var rhel7, vers []string
	hosts := map[string][]string{} // 취약 버전별 호스트
	for _, t := range ts {
		if t.Fail != "" || t.Skip != "" || t.Status.GPUs == 0 { // GPU 없는 서버는 설치 때 건너뛴다
			continue
		}
		if t.Status.OSMajor == "7" {
			rhel7 = append(rhel7, t.Host)
		}
		if v, _ := s.judge(t.Version); v == secVulnerable {
			if hosts[t.Version] == nil {
				vers = append(vers, t.Version)
			}
			hosts[t.Version] = append(hosts[t.Version], t.Host)
		}
	}
	if len(rhel7) > 0 {
		fmt.Fprintf(out, "[안내] RHEL7 서버 %d대 (%s): 조치 버전(%d 이상)은 RHEL7 에 설치할 수 없습니다.\n",
			len(rhel7), strings.Join(rhel7, " "), verNums(s.Fixed[0])[0])
		fmt.Fprintln(out, "       RHEL8 이상으로 업그레이드해야 합니다.")
	}
	if len(vers) == 0 {
		return true
	}
	fmt.Fprint(out, red)
	fmt.Fprintf(out, "[보안 경고] %s 에 조치되지 않는 버전입니다.\n", s.Note)
	for _, v := range vers {
		fmt.Fprintf(out, "  %s : %d대 (%s)\n", v, len(hosts[v]), strings.Join(hosts[v], " "))
	}
	fmt.Fprintf(out, "조치 버전: %s 이상\n", strings.Join(s.Fixed, " / "))
	fmt.Fprint(out, "그래도 설치할까요? (y/n): "+reset)
	a, _ := in.ReadString('\n')
	return strings.TrimSpace(a) == "y" || strings.TrimSpace(a) == "Y"
}
