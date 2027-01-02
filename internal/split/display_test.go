package split

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// su - 처럼 환경을 비운 셸에서는 이 터미널을 띄운 프로세스의 DISPLAY 를 쓰고, ssh 너머에서는 남의 화면을 쓰지 않는다.
func TestFindDisplay(t *testing.T) {
	d := t.TempDir()
	put := func(pid, ppid, comm, env string) {
		os.MkdirAll(filepath.Join(d, pid), 0o755)
		os.WriteFile(filepath.Join(d, pid, "stat"), []byte(pid+" ("+comm+") S "+ppid+" 1 1"), 0o644)
		os.WriteFile(filepath.Join(d, pid, "environ"), []byte(strings.ReplaceAll(env, " ", "\x00")+"\x00"), 0o644)
	}
	put("10", "1", "gnome-terminal-", "HOME=/home/a DISPLAY=:0 XDG_RUNTIME_DIR=/run/user/1000 XAUTHORITY=/run/x")
	put("11", "10", "bash", "HOME=/home/a DISPLAY=:0 XAUTHORITY=/run/x")
	put("12", "11", "su", "HOME=/home/a")
	put("13", "12", "odd) name", "HOME=/root")
	put("20", "1", "gnome-session", "DISPLAY=:0")
	put("21", "20", "sshd", "HOME=/")
	put("22", "21", "csh", "HOME=/root SSH_CONNECTION=1")
	if disp, auth := findDisplay(d, 13); disp != ":0" || len(auth) != 2 || auth[0] != "/run/x" || auth[1] != "/home/a/.Xauthority" {
		t.Errorf("su -: %q %q", disp, auth)
	}
	if disp, _ := findDisplay(d, 22); disp != "" {
		t.Errorf("ssh 너머에서 %q", disp)
	}
	if disp, _ := findDisplay(d, 99); disp != "" {
		t.Errorf("없는 프로세스에서 %q", disp)
	}
}
