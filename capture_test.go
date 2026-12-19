package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func setCaptureLimits(t *testing.T, d time.Duration, max int) {
	oldT, oldM := captureTimeout, captureMax
	captureTimeout, captureMax = d, max
	t.Cleanup(func() { captureTimeout, captureMax = oldT, oldM })
}

func alive(marker string) bool { return exec.Command("pgrep", "-f", marker).Run() == nil }

func waitGone(t *testing.T, marker string) {
	for end := time.Now().Add(3 * time.Second); alive(marker); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("process %q still runs", marker)
		}
	}
}

func TestCaptureLocal(t *testing.T) {
	c := runCapture(context.Background(), "", `printf 'a\tb\r\n\n\033[31m한글\033[0m'; echo err >&2; exit 3`)
	if string(c.Raw) != "a\tb\r\n\n\x1b[31m한글\x1b[0m" || c.Stderr != "err\n" || c.ExitCode != 3 || c.Truncated || c.TimedOut {
		t.Fatalf("%+v", c)
	}
	if want := []string{"a\tb", "", "한글"}; !reflect.DeepEqual(c.Lines, want) {
		t.Fatalf("lines %q", c.Lines)
	}
	c = runCapture(context.Background(), "", `[ -t 0 ] || [ -t 1 ] || [ -t 2 ] || echo notty; readlink /proc/self/fd/0; echo "$BASH" | grep -c bash; kill -TERM $$`)
	if want := []string{"notty", "/dev/null", "1"}; !reflect.DeepEqual(c.Lines, want) || c.ExitCode != 143 {
		t.Fatalf("%q exit %d", c.Lines, c.ExitCode)
	}
	if c = runCapture(context.Background(), "", "true"); c.Lines != nil || c.ExitCode != 0 {
		t.Fatalf("%+v", c)
	}
	// a background writer is still part of the pipeline output
	if c = runCapture(context.Background(), "", "(sleep 0.2; echo late) & echo now"); len(c.Lines) != 2 {
		t.Fatalf("%q", c.Lines)
	}
}

func TestCaptureTimeoutKillsGroup(t *testing.T) {
	setCaptureLimits(t, 300*time.Millisecond, 1<<20)
	for _, cmd := range []string{
		"echo out; sleep 98761 & sleep 98761; :",
		"echo out; exec >&- 2>&-; sleep 98761; :", // pipes closed early
	} {
		start := time.Now()
		c := runCapture(context.Background(), "", cmd)
		if !c.TimedOut || len(c.Lines) != 1 || time.Since(start) > 2*time.Second {
			t.Fatalf("%s: %+v in %v", cmd, c, time.Since(start))
		}
		waitGone(t, "sleep 98761")
	}
}

func TestCaptureEscapedProcess(t *testing.T) {
	setCaptureLimits(t, 200*time.Millisecond, 1<<20)
	start := time.Now()
	c := runCapture(context.Background(), "", "setsid sleep 5 & echo out; wait")
	if !c.TimedOut || len(c.Lines) != 1 || time.Since(start) > 4*time.Second {
		t.Fatalf("%+v in %v", c, time.Since(start))
	}
}

func TestCaptureCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	c := runCapture(ctx, "", "echo out; sleep 98762 | cat; :")
	if c.TimedOut || ctx.Err() == nil || len(c.Lines) != 1 || c.ExitCode == 0 {
		t.Fatalf("%+v", c)
	}
	waitGone(t, "sleep 98762")
	if c = runCapture(ctx, "", "echo x"); c.ExitCode != -1 || c.Lines != nil {
		t.Fatalf("%+v", c)
	}
}

func TestCaptureSizeLimit(t *testing.T) {
	if captureTimeout != 60*time.Second || captureMax != 5*1024*1024 {
		t.Fatal("wrong default limits")
	}
	c := runCapture(context.Background(), "", "yes cmdpick98763")
	if !c.Truncated || c.TimedOut || len(c.Raw) != captureMax {
		t.Fatalf("truncated %v timeout %v len %d", c.Truncated, c.TimedOut, len(c.Raw))
	}
	waitGone(t, "yes cmdpick98763")
	setCaptureLimits(t, 10*time.Second, 4)
	if c = runCapture(context.Background(), "", "printf 1234; head -c 1000000 /dev/zero >&2"); c.Truncated || string(c.Raw) != "1234" || len(c.Stderr) != stderrMax {
		t.Fatalf("truncated %v raw %q stderr %d", c.Truncated, c.Raw, len(c.Stderr))
	}
}

func TestCaptureSSH(t *testing.T) {
	dir := t.TempDir()
	stub := "#!/bin/bash\nprintf '<%s>\\n' \"$@\"\necho denied >&2\nexit 255\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(stub), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	c := runCapture(context.Background(), "root@node01", `df -h | awk '{print $5}'`)
	want := "<-o> <BatchMode=yes> <-o> <ConnectTimeout=10> <-o> <StrictHostKeyChecking=accept-new> <--> <root@node01> <df -h | awk '{print $5}'>"
	if got := strings.Join(c.Lines, " "); got != want || c.ExitCode != 255 || c.Stderr != "denied\n" {
		t.Fatalf("%s\nexit %d stderr %q", got, c.ExitCode, c.Stderr)
	}
	for _, h := range []string{"", "-oProxyCommand=x", "a b", "a\tb", "a\n", "a\u00a0b"} {
		if _, err := sshArgs(h); err == nil {
			t.Errorf("host %q accepted", h)
		}
		if h != "" {
			if c := runCapture(context.Background(), h, "x"); c.ExitCode != -1 || c.Stderr == "" || c.Lines != nil {
				t.Errorf("host %q: %+v", h, c)
			}
		}
	}
}

func TestCleanLine(t *testing.T) {
	for in, want := range map[string]string{
		"a\tb\r":                            "a\tb",
		"\x1b[1;31m40%\x1b[0m\x1b[K x":      "40% x",
		"\x1b]0;title\x07a\x1b]8;;u\x1b\\b": "ab",
		"\x1b(Bx\x1b7y\x1b":                 "xy",
		"a\x00\x08\x7f\u0085b":              "ab",
		"한\xffb\xec\x95":                    "한\xffb\xec\x95",
		"\x1b[31한":                          "한",
		"\x1b[":                             "",
		"'\"$\\*[!":                         "'\"$\\*[!",
	} {
		if got := cleanLine(in); got != want {
			t.Errorf("cleanLine(%q) = %q, want %q", in, got, want)
		}
	}
}
