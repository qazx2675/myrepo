package render

import "strings"

// ChangedTemplate 은 표준본도 양식도 없는 파일을 처음 편집할 때 시작할 내용입니다.
// 도구가 바꾸는 줄(changedLines)을 값 대신 양식 변수({uri1}, {bindpw} 등)로 채워 돌려줍니다.
// 줄마다 \n 으로 끝나며, 양식 본문과 같은 문법입니다.
func ChangedTemplate(path string) string {
	v := Values{
		URIs:   []string{"{uri1}", "{uri2}", "{uri3}"},
		BindDN: "{binddn}", BindPW: "{bindpw}",
		DNS:        []string{"{dns1}", "{dns2}", "{dns3}"},
		NTP:        []string{"{ntp1}", "{ntp2}", "{ntp3}"},
		Storage:    "{storage}",
		Mountpoint: "{mountpoint}",
		WapplMount: "{wappl_mount}",
	}
	lines := changedLines(path, v)
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}
