package render

import (
	"encoding/base64"
	"fmt"
	"strings"

	"ldap-automation/internal/config"
)

// Values 는 양식의 변수에 넣을 값입니다.
type Values struct {
	URIs       []string // NONE 을 빼고 사이트 순서까지 반영한 최종 적용 순서
	BindDN     string
	BindPW     string
	DNS        []string
	NTP        []string
	Storage    string
	Mountpoint string
	WapplMount string
}

// File 은 양식으로 완성한 파일 하나입니다. Content 가 노드에 들어갈 내용 전체입니다.
type File struct {
	Path    string
	Content string
}

// ValuesFor 는 (인프라, 사이트)에 적용할 값을 모읍니다.
// DNS/NTP 는 in 의 값을 그대로 쓰므로, 노드 묶음마다 다르면 in 의 DNS/NTP 를 바꿔 넘깁니다.
func ValuesFor(in config.Infra, site string) (Values, error) {
	st, ok := in.Sites[site]
	if !ok {
		return Values{}, fmt.Errorf("인프라 %q 에 사이트 %q 가 정의되어 있지 않습니다", in.Name, site)
	}
	return Values{
		URIs: in.URIList(site), BindDN: in.BindDN, BindPW: in.BindPW,
		DNS: in.DNS, NTP: in.NTP,
		Storage: st.Storage, Mountpoint: st.Mountpoint, WapplMount: st.WapplMount,
	}, nil
}

// RenderTemplates 는 이 인프라에 쓸 양식을 모두 완성합니다(순서는 config.TemplatePaths).
func RenderTemplates(in config.Infra, site string) ([]File, error) {
	v, err := ValuesFor(in, site)
	if err != nil {
		return nil, err
	}
	var out []File
	for _, path := range config.TemplatePaths {
		if in.IsCCC() && path == "/etc/auto.appl" {
			continue
		}
		t, ok := in.Templates[path]
		if !ok {
			continue
		}
		content, err := RenderTemplate(t, v)
		if err != nil {
			return nil, err
		}
		out = append(out, File{Path: path, Content: content})
	}
	return out, nil
}

// RenderTemplate 은 양식 하나에 값을 넣어 파일 전체 내용을 만듭니다.
func RenderTemplate(t config.Template, v Values) (string, error) {
	vars := v.vars()
	if t.Path == "/etc/autofs_ldap_auth.conf" {
		for name, val := range vars {
			vars[name] = xmlEscaper.Replace(val)
		}
	}

	var b strings.Builder
	for i, line := range strings.SplitAfter(t.Body, "\n") {
		if config.IsTemplateComment(t.Path, strings.TrimSuffix(line, "\n")) {
			b.WriteString(line)
			continue
		}
		s, err := renderLine(line, vars)
		if err != nil {
			return "", fmt.Errorf("%s:%d: %w", t.File, t.Line+1+i, err)
		}
		b.WriteString(s)
	}
	if b.Len() == 0 {
		return "", fmt.Errorf("%s:%d: %s 양식을 완성하면 내용이 비게 됩니다", t.File, t.Line, t.Path)
	}
	return b.String(), nil
}

// xmlEscaper 는 XML 속성값에 넣을 수 있게 바꿉니다(lib_common.sh 의 xml_escape 와 같은 규칙).
var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;")

// renderLine 은 한 줄의 변수를 한 번만 바꿉니다(넣은 값 안의 {dns1} 같은 글자는 다시 보지 않음).
//
//   - 변수가 비면 바로 앞의 공백과 쉼표도 지웁니다(양식 글자만 지우고, 넣은 값은 그대로).
//   - 줄의 변수가 모두 비거나 {wappl_mount} 가 비면 빈 문자열을 돌려줍니다(줄 전체를 뺌).
func renderLine(line string, vars map[string]string) (string, error) {
	locs := config.TemplateVarRe.FindAllStringSubmatchIndex(line, -1)
	if len(locs) == 0 {
		return line, nil
	}
	var b strings.Builder
	pos, filled, drop := 0, false, false
	for _, l := range locs {
		name := line[l[2]:l[3]]
		val, ok := vars[name]
		if !ok {
			return "", fmt.Errorf("모르는 변수입니다: {%s}", name)
		}
		text := line[pos:l[0]]
		pos = l[1]
		if val != "" {
			filled = true
		} else {
			text = strings.TrimRight(text, " \t,")
			drop = drop || name == "wappl_mount"
		}
		b.WriteString(text)
		b.WriteString(val)
	}
	if drop || !filled {
		return "", nil
	}
	b.WriteString(line[pos:])
	return b.String(), nil
}

func (v Values) vars() map[string]string {
	m := map[string]string{
		"binddn": v.BindDN, "bindpw": v.BindPW,
		"storage": v.Storage, "mountpoint": v.Mountpoint, "wappl_mount": v.WapplMount,
	}
	for prefix, list := range map[string][]string{"uri": v.URIs, "dns": v.DNS, "ntp": v.NTP} {
		for i := 0; i < 3; i++ {
			val := ""
			if i < len(list) {
				val = list[i]
			}
			m[fmt.Sprintf("%s%d", prefix, i+1)] = val
		}
	}
	return m
}

// writeTemplates 는 완성한 양식을 apply 스크립트에 넣습니다.
// 어떤 글자가 있어도 그대로 전달되도록 base64 로 넣고 노드에서 풉니다.
func writeTemplates(b *strings.Builder, files []File) {
	paths := make([]string, 0, len(files))
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	writeVar(b, "TEMPLATE_FILES", strings.Join(paths, " "))
	b.WriteString("template_b64()\n{\n    case \"$1\" in\n")
	for _, f := range files {
		fmt.Fprintf(b, "        %s) echo %s ;;\n", f.Path, base64.StdEncoding.EncodeToString([]byte(f.Content)))
	}
	b.WriteString("        *) return 1 ;;\n    esac\n}\n")
}
