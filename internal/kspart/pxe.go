package kspart

import (
	"fmt"
	"net/netip"
	"path"
	"regexp"
	"strings"
)

// PXE 는 PXE 파일(grub.cfg-HEX, pxelinux.cfg/HEX)을 읽은 결과다.
type PXE struct {
	Path     string // 커널 줄이 가리키는 kickstart
	Warnings []string
}

var (
	ksArgRe    = regexp.MustCompile(`(?:^|[\s"'])(?:inst\.)?ks=`)
	ksValueRe  = regexp.MustCompile(`(?:^|[\s"'])(?:inst\.)?ks=([^\s"']+)`)
	localKSRe  = regexp.MustCompile(`=(?:hd|cdrom|bd|file|https?|ftp):[^\s]*$`)
	pathRunRe  = regexp.MustCompile(`^[A-Za-z0-9._+/-]+`)
	kernelCmds = []string{"linux", "linuxefi", "linux16", "kernel", "append"}
	loadCmds   = []string{"configfile", "source", ".", "normal", "include", "config"}
)

const blacklistKey = "modprobe.blacklist="

func inFold(list []string, w string) bool {
	for _, s := range list {
		if strings.EqualFold(s, w) {
			return true
		}
	}
	return false
}

// pxeLine 은 kickstart 를 가리키는 줄이다.
type pxeLine struct {
	idx    int
	at     []int   // 경로의 시작 위치
	kernel bool    // 커널 인자 줄
	toks   []token // kernel 일 때만
}

// findPaths 는 주석이 아닌 한 줄에서 kickstart(ksPrefix 로 시작하는 ....cfg)의 위치를 찾는다.
// 비슷하지만 확실하지 않은 것(URL 의 일부, .cfg.bak, 특수 문자)은 오류다.
func findPaths(s string) (path string, at []int, err error) {
	for from := 0; ; {
		i := strings.IndexByte(s[from:], '/')
		if i < 0 {
			return path, at, nil
		}
		i += from
		if _, _, ok := ksPrefix(s[i:]); !ok {
			from = i + 1
			continue
		}
		run := pathRunRe.FindString(s[i:])
		end := i + len(run)
		from = end
		word := s[i:]
		if j := strings.IndexAny(word, " \t\"'"); j >= 0 {
			word = word[:j]
		}
		if !strings.Contains(word, ".cfg") {
			continue // 커널·저장소 경로
		}
		if word != run || !SafeKSPath(run) || (i > 0 && !strings.ContainsRune(" \t\"'=:", rune(s[i-1]))) {
			return "", nil, fmt.Errorf("kickstart 경로를 확실히 읽지 못했습니다: %q", word)
		}
		if localKSRe.MatchString(s[:i]) {
			return "", nil, fmt.Errorf("PXE 서버의 파일이 아닌 kickstart 경로입니다: %q", run)
		}
		if path != "" && path != run {
			return "", nil, fmt.Errorf("kickstart 경로가 두 가지입니다: %s, %s", path, run)
		}
		path = run
		at = append(at, i)
	}
}

func parsePXE(s string) (*PXE, []physLine, []pxeLine, error) {
	if strings.IndexByte(s, 0) >= 0 {
		return nil, nil, nil, refuse(0, "텍스트 파일이 아닙니다(NUL 문자)")
	}
	lines := splitLines(s)
	res := &PXE{}
	var hits []pxeLine
	kernel := false
	var others []string // 다루지 않는 모양의 kickstart 값. 못 찾았을 때 화면에 보인다
	for n, l := range lines {
		if isBlankOrComment(l.text) {
			continue
		}
		word := strings.Fields(l.text)[0]
		path, at, err := findPaths(l.text)
		if err != nil {
			return nil, nil, nil, refuse(n+1, "%v", err)
		}
		isKernel := inFold(kernelCmds, word)
		if path == "" {
			if isKernel && ksArgRe.MatchString(l.text) {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%d번째 줄의 kickstart 는 %s 가 아니라서 바꾸지 않습니다", n+1, KSPattern()))
				if m := ksValueRe.FindStringSubmatch(l.text); m != nil {
					others = append(others, m[1])
				}
			}
			continue
		}
		if inFold(loadCmds, word) {
			return nil, nil, nil, refuse(n+1, "다른 설정 파일을 읽는 줄입니다: %s", word)
		}
		if strings.HasSuffix(l.text, `\`) || (n > 0 && strings.HasSuffix(lines[n-1].text, `\`)) {
			return nil, nil, nil, refuse(n+1, "줄 이음(\\)이 있는 줄은 다루지 않습니다")
		}
		if res.Path != "" && res.Path != path {
			return nil, nil, nil, refuse(n+1, "kickstart 경로가 두 가지입니다: %s, %s", res.Path, path)
		}
		res.Path = path
		hit := pxeLine{idx: n, at: at, kernel: isKernel}
		if isKernel {
			kernel = true
			toks, comment, err := tokenize(l.text)
			if err != nil {
				return nil, nil, nil, refuse(n+1, "%v", err)
			}
			if comment {
				return nil, nil, nil, refuse(n+1, "커널 줄 안에 주석(#)이 있습니다")
			}
			for _, t := range toks {
				if t.start <= at[0] && at[0] < t.end && strings.ContainsAny(t.val, " \t") {
					return nil, nil, nil, refuse(n+1, "kickstart 가 여러 인자를 묶은 따옴표 안에 있습니다")
				}
				if strings.HasPrefix(t.val, blacklistKey) {
					raw := l.text[t.start:t.end]
					for _, m := range strings.Split(strings.TrimPrefix(raw, blacklistKey), ",") {
						if m != "" && !moduleRe.MatchString(m) {
							return nil, nil, nil, refuse(n+1, "modprobe.blacklist 값을 읽지 못했습니다: %q", raw)
						}
					}
				}
			}
			hit.toks = toks
		}
		hits = append(hits, hit)
	}
	if res.Path == "" {
		why := KSPattern() + " kickstart 경로가 없습니다"
		if ksRoot != "/user/" {
			why += " (" + EnvAccount + " 를 확인하세요)"
		}
		if len(others) > 0 {
			why += ". PXE 파일에 적힌 값: " + others[0]
		}
		return nil, nil, nil, refuse(0, "%s", why)
	}
	if !kernel {
		return nil, nil, nil, refuse(0, "커널 줄(linux, append)에 kickstart 경로가 없습니다")
	}
	return res, lines, hits, nil
}

// ScanPXE 는 PXE 파일이 가리키는 kickstart 경로를 찾는다. 확실하지 않으면 RefuseError 다.
func ScanPXE(data []byte) (*PXE, error) {
	p, _, _, err := parsePXE(string(data))
	return p, err
}

// blacklistEdit 는 커널 줄에 modules 를 더한다. 바꿀 것이 없으면 nil 이다.
func blacklistEdit(h pxeLine, modules []string) *edit {
	norm := func(m string) string { return strings.ReplaceAll(m, "-", "_") } // modprobe 는 둘을 같게 본다
	have := map[string]bool{}
	var first *token
	for i, t := range h.toks {
		if strings.HasPrefix(t.val, blacklistKey) {
			if first == nil {
				first = &h.toks[i]
			}
			for _, m := range strings.Split(strings.TrimPrefix(t.val, blacklistKey), ",") {
				have[norm(m)] = true
			}
		}
	}
	var add []string
	for _, m := range modules {
		if !have[norm(m)] {
			have[norm(m)] = true
			add = append(add, m)
		}
	}
	if len(add) == 0 {
		return nil
	}
	list := strings.Join(add, ",")
	if first != nil {
		if !strings.HasSuffix(first.val, "=") && !strings.HasSuffix(first.val, ",") {
			list = "," + list
		}
		return &edit{first.end, first.end, list}
	}
	for _, t := range h.toks {
		if t.start <= h.at[0] && h.at[0] < t.end {
			return &edit{t.end, t.end, " " + blacklistKey + list}
		}
	}
	return nil
}

// RewritePXE 는 kickstart 경로를 newPath 로 바꾸고, 그 커널 줄에 modprobe.blacklist 를 합친다.
// 주석 줄과 나머지 바이트는 그대로다.
func RewritePXE(data []byte, newPath string, modules []string) (*Rewrite, error) {
	if !SafeKSPath(newPath) {
		return nil, fmt.Errorf("쓸 수 없는 kickstart 경로입니다: %q", newPath)
	}
	for _, m := range modules {
		if !moduleRe.MatchString(m) {
			return nil, fmt.Errorf("쓸 수 없는 모듈 이름입니다: %q", m)
		}
	}
	p, lines, hits, err := parsePXE(string(data))
	if err != nil {
		return nil, err
	}
	for _, h := range hits {
		var edits []edit
		for _, at := range h.at {
			edits = append(edits, edit{at, at + len(p.Path), newPath})
		}
		if h.kernel {
			if e := blacklistEdit(h, modules); e != nil {
				edits = append(edits, *e)
			}
		}
		lines[h.idx].text = applyEdits(lines[h.idx].text, edits)
	}
	out := joinLines(lines)
	// 결과를 다시 읽어 확인한다.
	if q, _, _, err := parsePXE(out); err != nil || q.Path != newPath {
		return nil, refuse(0, "바꾼 PXE 내용을 확인하지 못했습니다: %v", err)
	}
	return &Rewrite{Data: []byte(out), Warnings: p.Warnings}, nil
}

// HexIP 는 IPv4 주소를 PXE 파일 이름에 쓰는 대문자 16진수 8자리로 바꾼다(gethostip -x 와 같다).
func HexIP(ip string) (string, error) {
	a, err := netip.ParseAddr(ip)
	if err != nil || !a.Is4() {
		return "", fmt.Errorf("IPv4 주소가 아닙니다: %q", ip)
	}
	b := a.As4()
	return fmt.Sprintf("%02X%02X%02X%02X", b[0], b[1], b[2], b[3]), nil
}

// PXEFiles 는 호스트의 UEFI, Legacy PXE 파일 경로다.
func PXEFiles(tftp, ip string) (uefi, legacy string, err error) {
	h, err := HexIP(ip)
	if err != nil {
		return "", "", err
	}
	return path.Join(tftp, "grub.cfg-"+h), path.Join(tftp, "pxelinux.cfg", h), nil
}
