package kspart

import (
	"fmt"
	"regexp"
	"strings"
)

// PXE 파일의 kickstart 경로는 두 가지 모양이다.
//
//	/user/....cfg        그대로 읽고 쓴다
//	/계정/계정/....cfg   스토리지의 마운트 지점. PXE 서버의 실제 파일은 /user/계정/....cfg (automount NFS 경로)
//
// EnvAccount 는 다룰 계정을 하나로 좁히는 환경 변수다. 정하지 않으면 두 모양을 모두 알아서 읽는다.
const EnvAccount = "GOSH_PXE_ACCOUNT"

// ksRoot 는 PXE 파일에 적힌 경로의 앞부분, ksReal 은 PXE 서버에서 실제로 읽고 쓰는 앞부분이다.
// 계정을 정하지 않았으면 둘 다 /user/ 이고 /계정/계정/ 는 ksPrefix 가 경로에서 알아낸다.
// 시작할 때 SetAccount 로만 바꾼다. 코드 안의 kickstart 경로는 모두 PXE 파일에 적는 모양이고,
// PXE 서버의 셸에 줄 때만 RealPath 로 바꾼다.
var ksRoot, ksReal = "/user/", "/user/"

var (
	ksRestRe  = regexp.MustCompile(`^(?:[A-Za-z0-9._+-]+/)*[A-Za-z0-9._+-]+\.cfg$`)
	accountRe = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)
)

// SetAccount 는 환경 변수 값을 적용한다. 빈 값이면 기본 /user/ 다.
// 틀린 값은 기본값으로 넘어가지 않고 오류다.
func SetAccount(v string) error {
	a := strings.TrimSpace(v)
	if a == "" {
		ksRoot, ksReal = "/user/", "/user/"
		return nil
	}
	if !accountRe.MatchString(a) || a == "." || a == ".." {
		return fmt.Errorf("%s 값을 쓸 수 없습니다: %q (계정 이름 하나만. 예: setenv %s abc)", EnvAccount, v, EnvAccount)
	}
	ksRoot, ksReal = "/"+a+"/"+a+"/", "/user/"+a+"/"
	return nil
}

// ksPrefix 는 p 가 kickstart 경로의 앞부분으로 시작하면 PXE 파일에 적는 앞부분과 실제 앞부분을 돌려준다.
func ksPrefix(p string) (root, real string, ok bool) {
	if strings.HasPrefix(p, ksRoot) {
		return ksRoot, ksReal, true
	}
	if ksRoot != "/user/" || !strings.HasPrefix(p, "/") { // 계정을 정했으면 그 계정만
		return "", "", false
	}
	i := strings.IndexByte(p[1:], '/')
	if i < 0 {
		return "", "", false
	}
	a := p[1 : 1+i]
	if !accountRe.MatchString(a) || a == "." || a == ".." || !strings.HasPrefix(p[2+i:], a+"/") {
		return "", "", false
	}
	return "/" + a + "/" + a + "/", "/user/" + a + "/", true
}

// KSPattern 은 안내에 쓰는 PXE 파일 안의 경로 모양이다.
func KSPattern() string {
	if ksRoot == "/user/" {
		return "/user/....cfg 나 /계정/계정/....cfg"
	}
	return ksRoot + "....cfg"
}

// RealPath 는 PXE 파일에 적힌 kickstart 경로(와 그 백업)를 PXE 서버의 실제 파일 경로로 바꾼다.
// 그 밖의 경로(TFTP 파일)는 그대로다.
func RealPath(p string) string {
	if !SafeKSPath(bakRe.ReplaceAllString(p, "")) {
		return p
	}
	root, real, _ := ksPrefix(p)
	return real + p[len(root):]
}

// otherForm 은 같은 파일을 PXE 파일이 가리킬 수 있는 다른 모양(/user/계정 <-> /계정/계정)이다. 없으면 "" 이다.
func otherForm(p string) string {
	if r := RealPath(p); r != p {
		return r
	}
	rest := strings.TrimPrefix(p, "/user/")
	if rest == p {
		return ""
	}
	if i := strings.IndexByte(rest, '/'); i > 0 {
		if q := "/" + rest[:i] + "/" + rest; SafeKSPath(q) {
			return q
		}
	}
	return ""
}

// PathNote 는 PXE 파일의 경로와 실제 파일이 다를 때 화면에 보일 안내다. 모두 같으면 "" 다.
func PathNote(paths ...string) string {
	var out []string
	seen := map[string]bool{}
	for _, p := range paths {
		if RealPath(p) == p {
			continue
		}
		root, real, _ := ksPrefix(p)
		if n := "PXE 파일의 " + root + " 는 실제 파일 " + real + " 입니다"; !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return strings.Join(out, " · ")
}

// SafeKSPath 는 바꿀 수 있는 kickstart 경로인지 본다: ksPrefix 로 시작, .cfg 로 끝, 안전한 글자만.
func SafeKSPath(p string) bool {
	root, _, ok := ksPrefix(p)
	return ok && ksRestRe.MatchString(p[len(root):]) && !strings.Contains(p, "/./") && !strings.Contains(p, "/../")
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
	used := map[string]string{} // 원본·사본의 실제 경로 -> 설명
	form := map[string]string{} // 원본의 실제 경로 -> PXE 파일에 적힌 모양
	var out []Copy
	for _, t := range targets {
		if !hostNameRe.MatchString(t.Host.Name) {
			return nil, fmt.Errorf("쓸 수 없는 호스트 이름입니다: %q", t.Host.Name)
		}
		if !SafeKSPath(t.Kickstart) {
			return nil, fmt.Errorf("%s: 쓸 수 없는 kickstart 경로입니다: %q", t.Host.Name, t.Kickstart)
		}
		real := RealPath(t.Kickstart)
		if old := form[real]; old != "" && old != t.Kickstart {
			return nil, fmt.Errorf("같은 파일을 두 가지 경로로 가리킵니다: %s, %s. 부팅 방식에서 UEFI 나 Legacy 한쪽만 골라 실행하세요", old, t.Kickstart)
		}
		form[real] = t.Kickstart
		used[real] = "원본 kickstart"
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
		if what, ok := used[RealPath(c.Dest)]; ok {
			return nil, fmt.Errorf("사본 이름이 %s 와 겹칩니다: %s", what, c.Dest)
		}
		used[RealPath(c.Dest)] = "다른 사본"
	}
	return out, nil
}
