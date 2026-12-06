package config

import (
	"fmt"
	"strings"
)

// BodyProblem 은 양식 본문에서 찾은 오류 한 줄입니다(Line 은 1부터).
type BodyProblem struct {
	Line int
	Msg  string
}

// CheckTemplateBody 는 path 의 공통 양식으로 저장할 본문을 설정 파일을 읽을 때와 같은 규칙으로 검사합니다
// (모르는 변수, ldap.conf 의 대문자 키, {bindpw} 자리). 양식 블록을 닫거나 여는 줄(@end, @template)과
// 빈 본문도 오류입니다. 오류는 줄 번호 순서입니다.
func CheckTemplateBody(path, body string) []BodyProblem {
	known := false
	for _, p := range TemplatePaths {
		known = known || p == path
	}
	if !known {
		return []BodyProblem{{1, fmt.Sprintf("양식을 쓸 수 없는 파일입니다: %s", path)}}
	}
	if strings.TrimSpace(body) == "" {
		return []BodyProblem{{1, "양식 내용이 비어 있습니다"}}
	}
	var out []BodyProblem
	for i, l := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		l = strings.TrimSuffix(l, "\r")
		mark := strings.Trim(l, " \t\r")
		word, _, _ := strings.Cut(strings.ReplaceAll(mark, "\t", " "), " ")
		if mark == "@end" || word == "@template" {
			out = append(out, BodyProblem{i + 1, fmt.Sprintf("양식 안에는 %s 줄을 쓸 수 없습니다 (양식 블록의 시작·끝 표시입니다)", word)})
			continue
		}
		if msg := checkTemplateLine(path, l); msg != "" {
			out = append(out, BodyProblem{i + 1, msg})
		}
	}
	return out
}

// CommonTemplate 은 path 의 공통 양식('@template <경로>', infra= 없음)입니다.
func (c *Config) CommonTemplate(path string) (Template, bool) {
	for _, t := range c.templates {
		if t.Infra == "" && t.Path == path {
			return t, true
		}
	}
	return Template{}, false
}

// DedicatedInfras 는 path 에 전용 양식(infra=)이 있어 공통 양식이 적용되지 않는 인프라 이름입니다(이름순).
func (c *Config) DedicatedInfras(path string) []string {
	var out []string
	for _, name := range c.InfraNames() {
		if t, ok := c.Infras[name].Templates[path]; ok && t.Infra != "" {
			out = append(out, name)
		}
	}
	return out
}

// replaceCommonBlock 은 data 에서 path 의 공통 양식 블록 본문만 body 로 바꾼 내용을 만듭니다.
func replaceCommonBlock(data, path, body string) (string, error) {
	lines := strings.Split(data, "\n")
	for i, text := range lines {
		mark := strings.Trim(strings.TrimSuffix(text, "\r"), " \t\r")
		word, rest, _ := strings.Cut(strings.ReplaceAll(mark, "\t", " "), " ")
		if word != "@template" {
			continue
		}
		if t, msg := parseTemplateHead(rest); msg != "" || t.Path != path || t.Infra != "" {
			continue
		}
		end := -1
		for j := i + 1; j < len(lines) && end < 0; j++ {
			m := strings.Trim(strings.TrimSuffix(lines[j], "\r"), " \t\r")
			if w, _, _ := strings.Cut(strings.ReplaceAll(m, "\t", " "), " "); w == "@template" {
				break
			} else if m == "@end" {
				end = j
			}
		}
		if end < 0 {
			return "", fmt.Errorf("%d번째 줄의 양식 블록이 닫히지 않았습니다", i+1)
		}
		eol := ""
		if strings.HasSuffix(text, "\r") {
			eol = "\r"
		}
		var out []string
		out = append(out, lines[:i+1]...)
		for _, l := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
			out = append(out, l+eol)
		}
		out = append(out, lines[end:]...)
		return strings.Join(out, "\n"), nil
	}
	if data != "" && !strings.HasSuffix(data, "\n") {
		data += "\n"
	}
	if data != "" && !strings.HasSuffix(data, "\n\n") {
		data += "\n"
	}
	return data + "@template " + path + "\n" + body + "@end\n", nil
}
