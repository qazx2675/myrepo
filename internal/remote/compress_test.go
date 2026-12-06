package remote

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 노드에 gzip 이 없으면 스크립트를 실행하지 않고 RESULT|FAIL 한 줄로 끝난다.
func TestBuildCommandWithoutGzip(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash 없음")
	}
	bin := t.TempDir()
	for _, n := range []string{"tr", "base64", "hostname", "rm", "chmod"} {
		p, err := exec.LookPath(n)
		if err != nil {
			t.Skip(n + " 없음")
		}
		if err := os.Symlink(p, filepath.Join(bin, n)); err != nil {
			t.Skip(err)
		}
	}
	os.Symlink(bash, filepath.Join(bin, "bash"))
	cmd := exec.Command(bash, "-c", BuildCommand("echo RAN\n", Options{RemotePath: filepath.Join(t.TempDir(), "x.sh")}))
	cmd.Env = []string{"PATH=" + bin}
	out, _ := cmd.CombinedOutput()
	s := string(out)
	if !strings.Contains(s, "RESULT|FAIL|") || !strings.Contains(s, "gzip 이 없습니다") || strings.Contains(s, "RAN") {
		t.Fatalf("gzip 없을 때 출력: %q", s)
	}
}

// 압축해서 보내므로 반복이 많은 큰 스크립트는 원문보다 명령이 짧다.
func TestBuildCommandCompresses(t *testing.T) {
	script := strings.Repeat("echo \"RESULT|OK|host|10.0.0.1\"\n", 2000)
	if n := len(BuildCommand(script, Options{})); n >= len(script) {
		t.Fatalf("압축되지 않았습니다: 원문 %d, 명령 %d", len(script), n)
	}
}
