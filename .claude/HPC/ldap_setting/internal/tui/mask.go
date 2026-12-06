package tui

import (
	"strings"

	"ldap-automation/internal/render"
)

// secret 은 mask 가 켜져 있으면 bindpw 값을 가린 글자로 바꿉니다(값이 비어 있으면 그대로 비웁니다).
func (m *Model) secret(v string) string {
	if m.pv.mask && v != "" {
		return render.MaskedSecret
	}
	return v
}

// shown 은 입력 칸에 보일 글자입니다. mask 가 켜져 있으면 bindpw 칸은 글자 수만큼 * 로 보입니다.
func (m *Model) shown(fd *field) []rune {
	if m.pv.mask && fd == &m.ldap[4] {
		return []rune(strings.Repeat("*", len(fd.val)))
	}
	return fd.val
}

// helpOf 는 칸의 설명입니다. mask 가 켜져 있으면 bindpw 가 화면에 그대로 보인다는 말을 바꿉니다.
func (m *Model) helpOf(fd *field) string {
	if m.pv.mask && fd == &m.ldap[4] {
		return strings.ReplaceAll(fd.help, "화면에 그대로 보이니 주위를 확인하십시오", "화면에는 * 로 가려 보입니다")
	}
	return fd.help
}

// maskLine 은 설정 파일에 들어갈 'infra.<이름>.bindpw = 값' 줄의 값을 mask 가 켜져 있으면 가립니다.
func (m *Model) maskLine(l string) string {
	if !m.pv.mask {
		return l
	}
	if k, _, ok := strings.Cut(l, "="); ok && strings.HasSuffix(strings.TrimSpace(k), ".bindpw") {
		return k + "= " + render.MaskedSecret
	}
	return l
}
