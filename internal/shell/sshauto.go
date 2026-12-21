package shell

import (
	"os"
	"path/filepath"
	"strings"

	"gosh/internal/autostart"
)

// sshRewrite 는 gosh 안에서 친 "ssh 호스트" 가 etc/autostart.conf 패턴과 맞으면,
// 접속한 서버에서도 같은 NFS 경로의 gosh 를 이어서 띄우도록 원격 명령을 붙인다.
// 원격 서버에는 아무 설정도 필요 없다. 원격에서 gosh 에 닿지 못하면(NFS 미마운트·5초 무응답) 평소 로그인 셸이 뜬다.
// 원격 명령이 있는 ssh, scp, -T·-N 등은 그대로 둔다. 끄기: setenv GOSH_SSH_AUTO off
func (s *Session) sshRewrite(line string) (string, string) {
	if strings.EqualFold(os.Getenv("GOSH_SSH_AUTO"), "off") || s.cfg.Home == "" {
		return line, ""
	}
	host, ok := autostart.SSHTarget(line)
	if !ok {
		return line, ""
	}
	pats, err := autostart.Patterns(s.cfg.Home)
	if err != nil {
		return line, ""
	}
	if _, ok := autostart.Match(host, pats); !ok {
		return line, ""
	}
	bin := filepath.Join(s.cfg.Home, "bin", "gosh")
	if strings.ContainsAny(bin, " '\"$`\\!") {
		return line, "" // 따옴표로 안전하게 넘길 수 없는 경로
	}
	// 원격 로그인 셸(csh·bash 모두)에서 해석된다: gosh 에 5초 안에 닿으면 gosh, 아니면 평소 로그인 셸
	remote := "/usr/bin/timeout 5 /usr/bin/test -x " + bin + " && exec " + bin + " -remote || exec $SHELL -l"
	f := strings.Fields(strings.TrimSpace(line))
	out := "ssh -t " + strings.Join(f[1:], " ") + " '" + remote + "'"
	return out, host
}
