package remote

import (
	"encoding/base64"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// gossh 는 명령 문자열에 이 단어들이 섞여 있으면 위험 작업으로 보고 실행을
// 거부합니다(대소문자 무시). BuildCommand 가 만드는 명령에는 절대 이런
// 3 글자 이상의 조각이 우연히도 나타나면 안 됩니다.
var dangerWords = []string{"reboot", "poweroff", "shutdown", "halt", "ddc"}

// 스크립트가 길어질수록(=base64 가 길어질수록) 위험 키워드가 우연히 섞일
// 확률이 올라갑니다. 실제로 /wappl 기능 추가로 스크립트가 길어지면서
// 재현됐습니다. 여러 크기의 스크립트에 대해 명령 문자열에 위험 키워드가
// 전혀 나타나지 않는지 확인합니다.
func TestBuildCommandNeverContainsDangerWords(t *testing.T) {
	for _, n := range []int{10, 100, 1000, 5000, 20000} {
		script := strings.Repeat("x", n)
		cmd := BuildCommand(script, Options{})
		lower := strings.ToLower(cmd)
		for _, w := range dangerWords {
			if strings.Contains(lower, w) {
				t.Fatalf("길이 %d 스크립트: 명령에 위험 키워드 %q 가 섞임: %s", n, w, cmd)
			}
		}
	}
}

// randomText 는 잘 압축되지 않는 긴 내용을 만듭니다(시험용, 항상 같은 값).
func randomText(n int) string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 =,./"
	r := rand.New(rand.NewSource(1))
	b := make([]byte, n)
	for i := range b {
		b[i] = chars[r.Intn(len(chars))]
	}
	return string(b)
}

// 압축이 안 되는 스크립트를 포함해, 명령에는 따옴표가 없고 바깥 명령 이름 말고는
// 세 글자 이상 이어진 조각이 없어야 합니다(gzip 같은 안쪽 명령도 보이지 않음).
func TestBuildCommandShape(t *testing.T) {
	re := regexp.MustCompile(`^echo ([A-Za-z0-9+/=]{1,2} )*[A-Za-z0-9+/=]{1,2} \| tr -d ' ' \| base64 -d \| bash$`)
	for _, s := range []string{"echo hi\n", strings.Repeat("reboot halt shutdown ddc poweroff\n", 500), randomText(40000)} {
		cmd := BuildCommand(s, Options{Root: "/r", DryRun: true})
		if !re.MatchString(cmd) {
			t.Errorf("명령 모양이 다릅니다: %.60s ... %s", cmd, cmd[len(cmd)-40:])
		}
	}
}

// 경계값: 120KB 까지는 허용하고 1바이트라도 넘으면 막습니다.
func TestCheckSize(t *testing.T) {
	if err := CheckSize(strings.Repeat("x", MaxCommandBytes)); err != nil {
		t.Error(err)
	}
	if err := CheckSize(strings.Repeat("x", MaxCommandBytes+1)); err == nil {
		t.Error("120KB 를 넘었는데 통과했습니다")
	}
}

// loginShells 는 이 장비에 있는 로그인 셸입니다. csh/tcsh 가 없으면 bash 만 시험합니다.
func loginShells(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, sh := range []string{"bash", "tcsh", "csh"} {
		if p, err := exec.LookPath(sh); err == nil {
			out = append(out, p)
		} else {
			t.Logf("%s 이(가) 없어 이 셸은 시험하지 않았습니다", sh)
		}
	}
	if len(out) == 0 {
		t.Skip("셸이 없어 건너뜁니다")
	}
	return out
}

// 실제 명령을 bash 와 csh/tcsh 로 실행해 내용·종료 코드·환경변수·정리를 확인합니다.
// 최대 크기에 가까운 명령도 인자 하나로 전달되어야 합니다.
func TestBuildCommandRuns(t *testing.T) {
	big := randomText(56000)
	for _, sh := range loginShells(t) {
		dir := t.TempDir()
		path, data := filepath.Join(dir, "apply.sh"), filepath.Join(dir, "data")
		script := "cat > '" + data + "' <<'E_O_F'\n" + big + "\nE_O_F\n" +
			"echo \"ROOT=$ROOT DRYRUN=$DRYRUN MODE=$(stat -c %a \"$0\")\"\n" +
			"printf '%s\\n' 'q\"u$o\\t!e'\\'''\nexit 7\n"
		cmdline := BuildCommand(script, Options{RemotePath: path, Root: "/r", DryRun: true})
		if err := CheckSize(cmdline); err != nil {
			t.Fatal(err)
		}
		if len(cmdline) < 100*1024 {
			t.Fatalf("최대 크기에 가까운 명령이 아닙니다: %d", len(cmdline))
		}
		cmd := exec.Command(sh, "-c", cmdline)
		out, _ := cmd.CombinedOutput()
		if want := "ROOT=/r DRYRUN=1 MODE=600\nq\"u$o\\t!e'\n"; string(out) != want {
			t.Errorf("%s: 출력이 다릅니다: %q", sh, out)
		}
		if code := cmd.ProcessState.ExitCode(); code != 7 {
			t.Errorf("%s: 종료 코드 %d", sh, code)
		}
		if got, _ := os.ReadFile(data); string(got) != big+"\n" {
			t.Errorf("%s: 큰 스크립트의 내용이 다릅니다 (%d바이트)", sh, len(got))
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s: 실행 뒤 스크립트가 남았습니다", sh)
		}
	}
}

// gzip 이 실패하면(오류, 일부만 풀고 실패, 설치되지 않음) 스크립트를 한 줄도 실행하지 않고 FAIL 을 남깁니다.
func TestBuildCommandGzipFailure(t *testing.T) {
	for _, sh := range loginShells(t) {
		for name, fake := range map[string]string{
			"오류":        "#!/bin/sh\ncat >/dev/null\nexit 1\n",
			"일부만 풀고 실패": "#!/bin/sh\ncat >/dev/null\necho 'touch \"$RAN\"'\nexit 1\n",
			"없음":        "",
		} {
			dir := t.TempDir()
			bin, path, ran := filepath.Join(dir, "bin"), filepath.Join(dir, "apply.sh"), filepath.Join(dir, "ran")
			if err := os.Mkdir(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			env := append(os.Environ(), "RAN="+ran, "PATH="+bin+":"+os.Getenv("PATH"))
			if fake != "" {
				if err := os.WriteFile(filepath.Join(bin, "gzip"), []byte(fake), 0o755); err != nil {
					t.Fatal(err)
				}
			} else {
				// gzip 만 빠진 PATH 를 만듭니다.
				for _, c := range []string{"bash", "tr", "base64", "hostname", "chmod", "rm"} {
					p, err := exec.LookPath(c)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(p, filepath.Join(bin, c)); err != nil {
						t.Fatal(err)
					}
				}
				env = append(env, "PATH="+bin)
			}
			cmd := exec.Command(sh, "-f", "-c", BuildCommand("touch \"$RAN\"\n", Options{RemotePath: path}))
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Errorf("%s/%s: 실패 종료 코드가 아닙니다", sh, name)
			}
			if st := (Result{Lines: strings.Split(string(out), "\n")}).Summary(); st != "FAIL" {
				t.Errorf("%s/%s: 상태 %s\n%s", sh, name, st, out)
			}
			for _, p := range []string{ran, path} {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Errorf("%s/%s: %s 가 있으면 안 됩니다", sh, name, filepath.Base(p))
				}
			}
		}
	}
}

// 명령이 중간에 잘려 도착하면 안쪽 명령이 한 부분도 실행되지 않고, 내용도 출력되지 않습니다.
func TestBuildCommandTruncated(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash 가 없어 건너뜁니다")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "apply.sh")
	full := BuildCommand("echo RAN\n"+randomText(3000), Options{RemotePath: path})
	const tail = " | tr -d ' ' | base64 -d | bash"
	words := strings.Fields(strings.TrimSuffix(full, tail))
	for _, n := range []int{20, len(words) / 2, len(words) - 10} {
		out, _ := exec.Command(bash, "-c", strings.Join(words[:n-n%2], " ")+tail).CombinedOutput()
		if strings.Contains(string(out), "RAN") || len(out) > 500 {
			t.Errorf("%d개만 도착: 일부가 실행되거나 내용이 출력됐습니다: %.200s", n, out)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%d개만 도착: 스크립트 파일이 만들어졌습니다", n)
		}
	}
}

// echo <spaceOut(b64)> | tr -d ' ' | base64 -d 파이프라인을 로컬에서 그대로
// 흉내내, 공백을 끼워 넣어도 원래 내용이 정확히 복원되는지 확인합니다.
func TestSpaceOutRoundTrip(t *testing.T) {
	for _, s := range []string{"", "a", "ab", "abc", "hello world!! 한글 테스트", strings.Repeat("Zz9+/=", 500)} {
		b64 := base64.StdEncoding.EncodeToString([]byte(s))
		spaced := spaceOut(b64)

		// 원격 파이프라인 시뮬레이션: echo(그대로 통과) | tr -d ' ' | base64 -d
		stripped := strings.ReplaceAll(spaced, " ", "")
		if stripped != b64 {
			t.Fatalf("공백 제거 후 원본 base64 와 다름: got %q want %q", stripped, b64)
		}
		decoded, err := base64.StdEncoding.DecodeString(stripped)
		if err != nil {
			t.Fatalf("복호화 실패: %v", err)
		}
		if string(decoded) != s {
			t.Fatalf("왕복 결과가 다름: got %q want %q", decoded, s)
		}
	}
}

// 세 글자 이상 이어진 조각이 없어야 한다는 핵심 성질을 직접 확인합니다.
func TestSpaceOutBreaksRunsOfThree(t *testing.T) {
	spaced := spaceOut(strings.Repeat("A", 100))
	for _, part := range strings.Split(spaced, " ") {
		if len(part) > 2 {
			t.Fatalf("공백으로 끊이지 않은 조각이 3자 이상임: %q", part)
		}
	}
}

// IP 확인 명령은 따옴표가 없고, 위험 키워드가 없고, bash 와 csh/tcsh 로 같은 결과를 낸다. 아무 파일도 만들지 않는다.
func TestBuildProbeCommand(t *testing.T) {
	cmd := BuildProbeCommand()
	re := regexp.MustCompile("^echo ([A-Za-z0-9+/=]{1,2} )*[A-Za-z0-9+/=]{1,2} \\| tr -d ' ' \\| base64 -d \\| bash$")
	if !re.MatchString(cmd) {
		t.Fatalf("명령 모양이 다릅니다: %s", cmd)
	}
	for _, w := range dangerWords {
		if strings.Contains(strings.ToLower(cmd), w) {
			t.Fatalf("위험 키워드 %q 가 섞임", w)
		}
	}
	for _, sh := range loginShells(t) {
		dir := t.TempDir()
		c := exec.Command(sh, "-c", cmd)
		c.Dir = dir
		c.Env = append(os.Environ(), "SSH_CONNECTION=10.9.9.9 51000 10.1.20.7 22")
		out, err := c.CombinedOutput()
		if err != nil || string(out) != "IPPROBE|10.9.9.9 51000 10.1.20.7 22\n" {
			t.Errorf("%s: %q %v", sh, out, err)
		}
		if ents, _ := os.ReadDir(dir); len(ents) != 0 {
			t.Errorf("%s: 파일을 만들었습니다", sh)
		}
		c = exec.Command(sh, "-c", cmd)
		c.Env = os.Environ()
		for i, e := range c.Env {
			if strings.HasPrefix(e, "SSH_CONNECTION=") {
				c.Env[i] = "X=1"
			}
		}
		if out, _ := c.CombinedOutput(); string(out) != "IPPROBE|\n" {
			t.Errorf("%s: SSH_CONNECTION 이 없을 때 %q", sh, out)
		}
	}
}

// 결과 줄은 표시가 붙은 줄만 읽고, 노드 쪽 주소는 세 번째 값이다. IPv4 로 바꿀 수 있는 IPv6 는 IPv4 로 읽는다.
func TestParseProbe(t *testing.T) {
	for name, tc := range map[string]struct {
		lines []string
		want  string // 비어 있으면 오류
	}{
		"일반":          {[]string{"IPPROBE|10.9.9.9 51000 10.1.20.7 22"}, "10.1.20.7"},
		"로그인 출력이 섞임":  {[]string{"Last login: x", "welcome 1.2.3.4 5 6 7", "IPPROBE|10.9.9.9 1 10.1.10.5 22", "RESULT|x"}, "10.1.10.5"},
		"IPv4-mapped": {[]string{"IPPROBE|::ffff:10.9.9.9 1 ::ffff:10.1.10.5 22"}, "10.1.10.5"},
		"IPv6":        {[]string{"IPPROBE|fe80::2 1 fe80::1 22"}, ""},
		"값이 비어 있음":    {[]string{"IPPROBE|"}, ""},
		"필드가 모자람":     {[]string{"IPPROBE|10.9.9.9 51000"}, ""},
		"주소가 아님":      {[]string{"IPPROBE|a b c d"}, ""},
		"표시한 줄이 없음":   {[]string{"hello", "10.1.2.3 1 10.1.2.4 22"}, ""},
	} {
		got, err := ParseProbe(tc.lines)
		if tc.want == "" {
			if err == nil {
				t.Errorf("%s: 오류가 나야 합니다: %v", name, got)
			}
			continue
		}
		if err != nil || got.String() != tc.want {
			t.Errorf("%s: %v %v, 기대 %s", name, got, err, tc.want)
		}
	}
}
