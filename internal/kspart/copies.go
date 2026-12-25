package kspart

import (
	"fmt"
	"regexp"
	"strings"
)

var ksPathRe = regexp.MustCompile(`^/user/(?:[A-Za-z0-9._+-]+/)*[A-Za-z0-9._+-]+\.cfg$`)

// SafeKSPath 는 바꿀 수 있는 kickstart 경로인지 본다: /user/ 로 시작, .cfg 로 끝, 안전한 글자만.
func SafeKSPath(p string) bool {
	return ksPathRe.MatchString(p) && !strings.Contains(p, "/./") && !strings.Contains(p, "/../")
}

const headerPrefix = "# kspart:"

// SourceHeader 는 앞쪽 주석 묶음에서 `# kspart: source=PATH` 를 찾는다. 없으면 "" 이다.
// 머리 주석이 깨졌거나 여러 개면 RefuseError 다.
func SourceHeader(data []byte) (string, error) {
	src := ""
	for i, l := range splitLines(string(data)) {
		if !isBlankOrComment(l.text) {
			break
		}
		if !strings.HasPrefix(l.text, headerPrefix) {
			continue
		}
		p := strings.TrimPrefix(l.text, headerPrefix+" source=")
		if !SafeKSPath(p) {
			return "", refuse(i+1, "kspart 머리 주석을 읽지 못했습니다: %q", l.text)
		}
		if src != "" {
			return "", refuse(i+1, "kspart 머리 주석이 두 개 이상입니다")
		}
		src = p
	}
	return src, nil
}

// OriginalPath 는 PXE 파일이 가리키는 kickstart(path, 내용 data)의 원본 경로다.
// kspart 사본이면 머리 주석의 source, 아니면 path 그대로다.
func OriginalPath(path string, data []byte) (string, error) {
	src, err := SourceHeader(data)
	if err != nil {
		return "", err
	}
	if src == "" {
		return path, nil
	}
	if src == path {
		return "", refuse(0, "kspart 머리 주석이 자기 자신을 원본으로 가리킵니다: %s", path)
	}
	return src, nil
}

// addHeader 는 머리 주석을 첫 줄에 넣는다. 같은 머리 주석이 있으면 그대로 둔다.
func addHeader(s, source string) (string, error) {
	old, err := SourceHeader([]byte(s))
	if err != nil {
		return "", err
	}
	if old == source {
		return s, nil
	}
	if old != "" {
		return "", refuse(0, "이 파일은 다른 원본의 kspart 사본입니다: %s", old)
	}
	eol := "\n"
	if l := splitLines(s); len(l) > 0 && l[0].eol != "" {
		eol = l[0].eol
	}
	return headerPrefix + " source=" + source + eol + s, nil
}

// Target 은 바꿀 호스트와 그 호스트의 원본 kickstart(OriginalPath 결과)다.
type Target struct {
	Host      Host
	Kickstart string
}

// Copy 는 만들 사본 하나와 그 사본을 쓸 호스트들이다.
type Copy struct {
	Tag    string
	Source string // 원본. 쓰지 않는다
	Dest   string // NAME_HOST.cfg
	Hosts  []string
}

// PlanCopies 는 태그와 원본이 같은 호스트를 한 사본으로 묶는다. targets 는 호스트 파일 순서여야 한다.
// 사본 이름이 겹치거나 다른 원본과 같으면 아무것도 돌려주지 않고 오류를 낸다.
func PlanCopies(targets []Target) ([]Copy, error) {
	type key struct{ tag, src string }
	index := map[key]int{}
	used := map[string]string{} // 원본·사본 경로 -> 설명
	var out []Copy
	for _, t := range targets {
		if !hostNameRe.MatchString(t.Host.Name) {
			return nil, fmt.Errorf("쓸 수 없는 호스트 이름입니다: %q", t.Host.Name)
		}
		if !SafeKSPath(t.Kickstart) {
			return nil, fmt.Errorf("%s: 쓸 수 없는 kickstart 경로입니다: %q", t.Host.Name, t.Kickstart)
		}
		used[t.Kickstart] = "원본 kickstart"
		k := key{t.Host.Tag, t.Kickstart}
		i, ok := index[k]
		if !ok {
			i = len(out)
			index[k] = i
			dest := strings.TrimSuffix(t.Kickstart, ".cfg") + "_" + t.Host.Name + ".cfg"
			out = append(out, Copy{Tag: t.Host.Tag, Source: t.Kickstart, Dest: dest})
		}
		dup := false
		for _, h := range out[i].Hosts {
			dup = dup || h == t.Host.Name
		}
		if !dup {
			out[i].Hosts = append(out[i].Hosts, t.Host.Name)
		}
	}
	for _, c := range out {
		if what, ok := used[c.Dest]; ok {
			return nil, fmt.Errorf("사본 이름이 %s 와 겹칩니다: %s", what, c.Dest)
		}
		used[c.Dest] = "다른 사본"
	}
	return out, nil
}
