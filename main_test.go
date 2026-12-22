package main

import (
	"slices"
	"strings"
	"testing"
)

func TestLaunchArgs(t *testing.T) {
	url, profile := "http://127.0.0.1:5555/#tok", `C:\임시 폴더\profile`
	args := launchArgs(url, profile)
	for _, want := range []string{
		"--app=" + url, "--user-data-dir=" + profile, "--window-size=1500,950",
		"--no-proxy-server",                     // 회사 프록시 뒤에서도 127.0.0.1 에 닿는다
		"--disable-background-timer-throttling", // 창이 뒤에 있어도 신호가 느려지지 않는다
		"--disable-renderer-backgrounding",
		"--no-first-run", "--no-default-browser-check",
		"--disable-background-networking", "--disable-component-update", "--disable-sync",
	} {
		if !slices.Contains(args, want) {
			t.Errorf("%s 가 없음: %q", want, args)
		}
	}
}

func TestBrowserPaths(t *testing.T) {
	env := map[string]string{"ProgramFiles(x86)": `C:\PF86`, "ProgramFiles": `C:\PF`, "LocalAppData": `C:\L`}
	getenv := func(k string) string { return env[k] }
	want := []string{
		`C:\PF86\Microsoft\Edge\Application\msedge.exe`,
		`C:\PF\Microsoft\Edge\Application\msedge.exe`,
		`C:\L\Microsoft\Edge\Application\msedge.exe`,
		`C:\PF86\Google\Chrome\Application\chrome.exe`,
		`C:\PF\Google\Chrome\Application\chrome.exe`,
		`C:\L\Google\Chrome\Application\chrome.exe`,
	}
	if got := browserPaths(getenv); !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	delete(env, "ProgramFiles(x86)")
	env["LocalAppData"] = ""
	if got := browserPaths(getenv); !slices.Equal(got, []string{want[1], want[4]}) {
		t.Errorf("빈 값을 건너뛰지 않음: %q", got)
	}
}
