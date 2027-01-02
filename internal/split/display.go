package split

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// display 는 복사에 쓸 X 화면과 열쇠 파일이다. 환경에 없으면 이 터미널을 띄운 프로세스들에서 찾는다.
func display() (disp string, auth []string) {
	if d := os.Getenv("DISPLAY"); d != "" {
		return d, nil
	}
	return findDisplay("/proc", os.Getppid())
}

// findDisplay 는 부모를 따라 올라가며 DISPLAY 를 찾는다 (su - 처럼 환경을 비운 셸).
// sshd 를 만나면 그만둔다: 그 위는 이 사람이 보는 화면이 아니다.
func findDisplay(proc string, pid int) (disp string, auth []string) {
	for i := 0; i < 40 && pid > 1; i++ {
		dir := filepath.Join(proc, strconv.Itoa(pid))
		st, err := os.ReadFile(filepath.Join(dir, "stat"))
		if err != nil {
			return "", nil
		}
		s := string(st)
		l, r := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		if l < 0 || r < l || strings.HasPrefix(s[l+1:r], "sshd") {
			return "", nil
		}
		b, _ := os.ReadFile(filepath.Join(dir, "environ"))
		env := map[string]string{}
		for _, v := range strings.Split(string(b), "\x00") {
			if k := strings.IndexByte(v, '='); k > 0 {
				env[v[:k]] = v[k+1:]
			}
		}
		if disp = env["DISPLAY"]; disp != "" {
			if f := env["XAUTHORITY"]; f != "" {
				auth = append(auth, f)
			}
			if h := env["HOME"]; h != "" {
				auth = append(auth, filepath.Join(h, ".Xauthority"))
			}
			if d := env["XDG_RUNTIME_DIR"]; d != "" {
				l, _ := filepath.Glob(filepath.Join(d, ".mutter-Xwaylandauth.*"))
				auth = append(auth, l...)
			}
			return disp, auth
		}
		f := strings.Fields(s[r+1:])
		if len(f) < 2 {
			return "", nil
		}
		pid, _ = strconv.Atoi(f[1])
	}
	return "", nil
}
