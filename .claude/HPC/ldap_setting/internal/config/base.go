package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// BaseGroup 은 표준본을 묶는 단위(공통 / RHEL 8·9 / RHEL 6·7)입니다.
// Dir 은 <설정 파일 폴더>/base/ 아래의 폴더 이름입니다.
type BaseGroup struct {
	Dir   string
	Label string
	Paths []string
}

// BaseGroups 는 표준본·미리보기의 묶음입니다. 경로를 모두 모으면 TemplatePaths 9개와 같습니다.
// RHEL 8·9 는 sssd+chrony, RHEL 6·7 은 nslcd+ntp 를 씁니다(apply_body.sh 의 AUTH_BACKEND/TIME_BACKEND).
var BaseGroups = []BaseGroup{
	{"common", "공통", []string{
		"/etc/openldap/ldap.conf", "/etc/autofs.conf", "/etc/autofs_ldap_auth.conf",
		"/etc/resolv.conf", "/etc/auto.appl",
	}},
	{"el8", "RHEL 8·9", []string{"/etc/sssd/sssd.conf", "/etc/chrony.conf"}},
	{"el7", "RHEL 6·7", []string{"/etc/nslcd.conf", "/etc/ntp.conf"}},
}

// BaseFilePath 는 표준본 파일의 실제 위치입니다(<confDir>/base/<묶음>/<논리 경로>).
func BaseFilePath(confDir string, g BaseGroup, logical string) string {
	return filepath.Join(confDir, "base", g.Dir, filepath.FromSlash(logical))
}

// Base 는 운영 노드에서 읽어 온 표준본입니다. 내용은 @template 본문과 같은 문법입니다.
type Base struct {
	Files    map[string]string // 논리 경로 -> 본문(줄마다 \n 으로 끝남). 없는 파일은 키가 없습니다
	Problems map[string]string // 논리 경로 -> 못 쓰는 이유(변수 오류 등). 이 파일은 Files 에 없습니다
}

// Get 은 표준본 본문을 돌려줍니다. nil 이어도 안전합니다.
func (b *Base) Get(logical string) (string, bool) {
	if b == nil {
		return "", false
	}
	s, ok := b.Files[logical]
	return s, ok
}

// Problem 은 그 파일의 표준본을 못 쓰는 이유를 돌려줍니다(없으면 빈 문자열).
func (b *Base) Problem(logical string) string {
	if b == nil {
		return ""
	}
	return b.Problems[logical]
}

// LoadBase 는 <confDir>/base/{common,el8,el7} 아래 9개 파일을 읽습니다.
// 없는 파일은 없음으로 둡니다. 변수 검사는 @template 과 같은 규칙(모르는 변수, {bindpw} 자리)이며,
// 걸린 파일은 Problems 에 이유를 남기고 Files 에서 뺍니다. 읽기 오류(권한 등)만 error 입니다.
func LoadBase(confDir string) (*Base, error) {
	b := &Base{Files: map[string]string{}, Problems: map[string]string{}}
	for _, g := range BaseGroups {
		for _, p := range g.Paths {
			file := BaseFilePath(confDir, g, p)
			data, err := os.ReadFile(file)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			body := strings.ReplaceAll(string(data), "\r\n", "\n")
			if strings.TrimSpace(body) == "" {
				b.Problems[p] = fmt.Sprintf("%s: 내용이 비어 있습니다", file)
				continue
			}
			if !strings.HasSuffix(body, "\n") {
				body += "\n"
			}
			if msg := checkBaseBody(p, body); msg != "" {
				b.Problems[p] = fmt.Sprintf("%s:%s", file, msg)
				continue
			}
			b.Files[p] = body
		}
	}
	return b, nil
}

// checkBaseBody 는 표준본의 모든 줄을 양식 줄 검사에 통과시킵니다. 첫 오류를 '줄번호: 안내' 로 돌려줍니다.
func checkBaseBody(logical, body string) string {
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	for i, l := range lines {
		if m := checkTemplateLine(logical, l); m != "" {
			return fmt.Sprintf("%d: %s", i+1, m)
		}
	}
	return ""
}
