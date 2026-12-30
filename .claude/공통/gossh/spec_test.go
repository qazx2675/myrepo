package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseSpecSelection(t *testing.T) {
	for in, want := range map[string]string{
		"AC": "AC", "a,c": "AC", "c a": "AC", "A-C": "ABC", "a-c,p": "ABCP", "ACCA": "AC",
		"all": "ABCDEFGHIJKLMNOP", " ALL ": "ABCDEFGHIJKLMNOP",
	} {
		sel, err := parseSpecSelection(in)
		if err != nil || specLetters(sel) != want {
			t.Errorf("%q = %q, %v (원함 %q)", in, specLetters(sel), err, want)
		}
	}
	for _, in := range []string{"", "Z", "A1", "C-A", "-C", "A-", ","} {
		if sel, err := parseSpecSelection(in); err == nil {
			t.Errorf("%q 는 오류여야 함: %v", in, sel)
		}
	}
}

func TestPreprocessSpecArgs(t *testing.T) {
	for _, c := range []struct{ in, want []string }{
		{[]string{"-spec", "AC", "-w", "h"}, []string{"-spec", "-specsel=AC", "-w", "h"}},
		{[]string{"-w", "h", "-spec", "a-c,p"}, []string{"-w", "h", "-spec", "-specsel=a-c,p"}},
		{[]string{"-spec", "-w", "h"}, []string{"-spec", "-w", "h"}},
		{[]string{"-w", "h", "-spec"}, []string{"-w", "h", "-spec"}},
	} {
		if got := preprocessArgs(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v = %v, 원함 %v", c.in, got, c.want)
		}
	}
}

// 가짜 dmidecode/lspci/nvidia-smi 로 항목 조각을 실제 bash 에서 돌려 본다.
func runSpecScript(t *testing.T, name string, fakes map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for f, body := range fakes {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("#!/bin/sh\n"+body+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, it := range specItems {
		if it.name != name {
			continue
		}
		cmd := exec.Command("bash", "-s")
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		cmd.Stdin = strings.NewReader(surveyScript(specHead + it.script))
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return strings.TrimSpace(string(out))
	}
	t.Fatalf("항목 없음: %s", name)
	return ""
}

const fakeDmi = `cat <<'E'
# dmidecode 3.3

Handle 0x1100, DMI type 17, 84 bytes
Memory Device
	Size: 64 GB
	Speed: 3200 MT/s
	Volatile Size: 64 GB
	Configured Memory Speed: 2933 MT/s

Handle 0x1101, DMI type 17, 84 bytes
Memory Device
	Size: 65536 MB
	Speed: 3200 MT/s
	Configured Clock Speed: 2933 MT/s

Handle 0x1102, DMI type 17, 84 bytes
Memory Device
	Size: No Module Installed
	Speed: Unknown
E`

func TestSpecScripts(t *testing.T) {
	if got := runSpecScript(t, "메모리용량", map[string]string{"dmidecode": fakeDmi}); !strings.HasPrefix(got, "128GB (64GBx2, 슬롯 2/3), OS ") {
		t.Errorf("메모리용량: %q", got)
	}
	if got, want := runSpecScript(t, "메모리속도", map[string]string{"dmidecode": fakeDmi}), "정격 3200 MT/s x2 / 동작 2933 MT/s x2"; got != want {
		t.Errorf("메모리속도: %q", got)
	}
	if got := runSpecScript(t, "메모리속도", map[string]string{"dmidecode": "exit 1"}); !strings.HasPrefix(got, "확인불가") {
		t.Errorf("dmidecode 실패: %q", got)
	}
	lspci := `echo '17:00.0 3D controller [0302]: NVIDIA Corporation GA100 [A100 SXM4 80GB] [10de:20b2] (rev a1)'
echo '31:00.0 3D controller [0302]: NVIDIA Corporation GA100 [A100 SXM4 80GB] [10de:20b2] (rev a1)'`
	if got, want := runSpecScript(t, "GPU", map[string]string{"lspci": lspci, "nvidia-smi": "echo 'NVIDIA A100'"}), "NVIDIA A100 x1 (PCI 2개 중 드라이버 인식 1개)"; got != want {
		t.Errorf("GPU: %q", got)
	}
	if got, want := runSpecScript(t, "GPU", map[string]string{"lspci": lspci, "nvidia-smi": "exit 9"}), "NVIDIA Corporation GA100 [A100 SXM4 80GB] x2 (드라이버 응답 없음)"; got != want {
		t.Errorf("GPU 드라이버 없음: %q", got)
	}
	if got := runSpecScript(t, "GPU", map[string]string{"lspci": "true"}); got != "없음" {
		t.Errorf("GPU 없음: %q", got)
	}
	// 모든 항목은 어느 리눅스에서든 오류 없이 한 줄을 낸다.
	for _, it := range specItems {
		if got := runSpecScript(t, it.name, nil); got == "" || strings.Contains(got, "\n") {
			t.Errorf("%s: 한 줄이 아님 %q", it.name, got)
		}
	}
}

func TestRunSpec(t *testing.T) {
	dir := t.TempDir()
	hf, last := filepath.Join(dir, "h"), filepath.Join(dir, "last")
	var gotCmds []string
	run := func(hs, cmds []string, full bool) map[string]surveyHost {
		gotCmds = cmds
		cells := make([]surveyCell, len(cmds))
		for i := range cells {
			cells[i] = surveyCell{out: "a|b\n", ok: true}
		}
		return map[string]surveyHost{"s1": {reachable: true, cells: cells}, "s2": {}}
	}
	if code := runSpec([]string{"s1", "s2"}, hf, "ac", last, run); code != 0 {
		t.Fatal(code)
	}
	b, _ := os.ReadFile(hf + sufSpecTxt)
	if want := "hostname|OS|모델/BIOS\ns1|a/b|a/b\ns2|-|-\n"; string(b) != want {
		t.Errorf("표 %q", b)
	}
	if len(gotCmds) != 2 || specLetters(loadSpecLast(last)) != "AC" {
		t.Errorf("명령 %d개, 지난 선택 %s", len(gotCmds), specLetters(loadSpecLast(last)))
	}
	if code := runSpec([]string{"s1"}, hf, "Z", last, run); code != 1 {
		t.Error("잘못된 글자는 종료코드 1")
	}
}
