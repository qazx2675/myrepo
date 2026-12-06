package render

import (
	"fmt"
	"strings"

	"ldap-automation/internal/config"
)

// 미리보기 파일 하나가 어디서 왔는지(결정 순서: 인프라 전용 양식 > 공통 양식 > 표준본 > 표준본 없음).
const (
	SourceInfraTemplate  = "인프라양식"
	SourceCommonTemplate = "공통양식"
	SourceBase           = "표준본"
	SourceNoBase         = "표준본없음"
	SourceSkipped        = "적용안함" // CCC 의 auto.appl
)

// MaskedSecret 은 mask 가 켜졌을 때 bindpw 대신 보이는 글자입니다.
const MaskedSecret = "********"

// PreviewFile 은 노드에 써질 설정 파일 하나의 미리보기입니다.
type PreviewFile struct {
	Path     string   // 논리 경로. 예: /etc/sssd/sssd.conf
	Group    string   // 묶음 이름. 공통 / RHEL 8·9 / RHEL 6·7
	GroupDir string   // 묶음 폴더. common / el8 / el7
	Source   string   // Source* 상수
	Lines    []string // 보여 줄 줄(끝의 \n 없음). 적용 안 함이거나 오류면 비어 있을 수 있습니다
	Note     string   // 화면에 덧붙일 안내(없으면 빈 문자열)
}

// Preview 는 (인프라, 사이트)에 적용했을 때 RHEL 묶음별로 노드에 써질 파일을 만듭니다.
// 순서는 config.BaseGroups, 묶음 안에서는 파일 순서입니다. 파일마다 결정 순서는 다음과 같습니다.
//   - 인프라 전용 @template / 공통 @template : 값을 넣어 완성한 전체 내용
//   - 표준본(base 가 가진 파일) : 값을 넣은 전체 내용. 참고용이며 실제 적용은 정해진 줄만 바뀝니다
//   - 표준본 없음 : 도구가 바꾸는 줄만(apply_body.sh 가 쓰는 형식 그대로)
//
// CCC 인프라는 binddn/bindpw 의 {N} 을 그대로 두고, auto.appl 은 '적용 안 함' 으로 표시합니다.
// mask 가 true 면 bindpw 를 MaskedSecret 으로 가립니다. base 는 nil 이어도 됩니다(모두 표준본 없음).
// 파일 하나의 양식 오류는 그 파일의 Note 에 담고 나머지는 계속 만듭니다.
func Preview(cfg *config.Config, infraName, site string, base *config.Base, mask bool) ([]PreviewFile, error) {
	in, ok := cfg.Infras[infraName]
	if !ok {
		return nil, fmt.Errorf("인프라 %q 가 설정에 없습니다", infraName)
	}
	v, err := ValuesFor(in, site)
	if err != nil {
		return nil, err
	}
	if mask && v.BindPW != "" {
		v.BindPW = MaskedSecret
	}
	var out []PreviewFile
	for _, g := range config.BaseGroups {
		for _, p := range g.Paths {
			f := previewOne(in, v, base, p)
			f.Path, f.Group, f.GroupDir = p, g.Label, g.Dir
			out = append(out, f)
		}
	}
	return out, nil
}

// wholeFile 은 양식·표준본이 없어도 도구가 파일 전체를 새로 쓰는 파일입니다.
func wholeFile(path string) bool {
	return path == "/etc/autofs_ldap_auth.conf" || path == "/etc/auto.appl"
}

func previewOne(in config.Infra, v Values, base *config.Base, path string) PreviewFile {
	if in.IsCCC() && path == "/etc/auto.appl" {
		return PreviewFile{Source: SourceSkipped, Note: "적용 안 함(백업 후 제거)"}
	}
	if t, ok := in.Templates[path]; ok {
		src := SourceCommonTemplate
		if t.Infra != "" {
			src = SourceInfraTemplate
		}
		return renderedPreview(t, v, src, "")
	}
	if body, ok := base.Get(path); ok {
		note := "표준본 — 참고용입니다. 실제 적용은 정해진 줄만 바뀝니다"
		if wholeFile(path) {
			note = "표준본 — 참고용입니다. 실제 적용은 도구가 파일 전체를 새로 씁니다"
		}
		return renderedPreview(config.Template{Path: path, Body: body, File: "표준본 " + path}, v, SourceBase, note)
	}
	note := "표준본 없음 — 불러오기 필요"
	if p := base.Problem(path); p != "" {
		note += " (표준본을 쓸 수 없습니다: " + p + ")"
	}
	if wholeFile(path) {
		note += " (아래는 도구가 쓰는 파일 전체)"
	} else {
		note += " (아래는 도구가 바꾸는 줄만)"
	}
	return PreviewFile{Source: SourceNoBase, Lines: changedLines(path, v), Note: note}
}

func renderedPreview(t config.Template, v Values, src, note string) PreviewFile {
	s, err := RenderTemplate(t, v)
	if err != nil {
		return PreviewFile{Source: src, Note: "미리보기를 만들 수 없습니다: " + err.Error()}
	}
	return PreviewFile{Source: src, Lines: splitLines(s), Note: note}
}

func splitLines(s string) []string {
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// changedLines 는 양식·표준본이 없을 때 apply_body.sh 가 넣거나 고치는 줄을 그 형식 그대로 만듭니다.
func changedLines(path string, v Values) []string {
	uri := strings.Join(v.URIs, " ")
	switch path {
	case "/etc/openldap/ldap.conf":
		return []string{"URI " + uri, "binddn " + v.BindDN, "bindpw " + v.BindPW}
	case "/etc/autofs.conf":
		return []string{`ldap_uri = "` + uri + `"`}
	case "/etc/autofs_ldap_auth.conf": // 파일 전체를 만듭니다(apply_autofs_auth)
		return []string{
			`<?xml version="1.0" ?>`,
			"<autofs_ldap_sasl_conf",
			`    usetls="no"`,
			`    tlsrequired="no"`,
			`    authrequired="simple"`,
			`    user="` + xmlEscaper.Replace(v.BindDN) + `"`,
			`    secret="` + xmlEscaper.Replace(v.BindPW) + `"`,
			"/>",
		}
	case "/etc/sssd/sssd.conf": // [domain/...] 섹션 안의 키
		return []string{"ldap_uri = " + uri, "ldap_default_bind_dn = " + v.BindDN, "ldap_default_authtok = " + v.BindPW}
	case "/etc/nslcd.conf":
		return []string{"uri " + uri, "binddn " + v.BindDN, "bindpw " + v.BindPW}
	case "/etc/resolv.conf":
		return listLines("nameserver ", v.DNS, "")
	case "/etc/chrony.conf", "/etc/ntp.conf":
		return listLines("server ", v.NTP, " iburst")
	case "/etc/auto.appl": // 파일 전체를 만듭니다(make_auto_appl)
		l := []string{"/appl\t-ro,hard,tcp,vers=3\t" + v.Storage + ":" + v.Mountpoint}
		if v.WapplMount != "" {
			l = append(l, "/wappl\t-rw,hard,tcp,vers=3\t"+v.Storage+":"+v.WapplMount)
		}
		return l
	}
	return nil
}

func listLines(prefix string, items []string, suffix string) []string {
	var out []string
	for _, it := range items {
		if it != "" {
			out = append(out, prefix+it+suffix)
		}
	}
	return out
}
