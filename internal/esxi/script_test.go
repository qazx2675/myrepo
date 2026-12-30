package esxi

import (
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

func TestBuildCommandNoBlockedKeywordsAndRoundTrip(t *testing.T) {
	vms := []string{"svr01ev01", "svr01ev02"}
	cmd := BuildCommand(vms, false, 20)

	blocked := []string{
		"poweroff",
		"reboot",
		"shutdown",
		"halt",
		"init 0",
		"init 6",
		"ddc",
		"rm -rf /",
	}
	lower := strings.ToLower(cmd)
	for _, kw := range blocked {
		if strings.Contains(lower, kw) {
			t.Fatalf("BuildCommand() contains blocked keyword %q in %q", kw, cmd)
		}
	}

	// Extract spaced base64 payload between "printf '%s\n' '" and "' | tr -d".
	const prefix = "printf '%s\\n' '"
	const marker = "' | tr -d ' '"
	if !strings.HasPrefix(cmd, prefix) {
		t.Fatalf("unexpected command prefix: %q", cmd)
	}
	idx := strings.Index(cmd, marker)
	if idx < 0 {
		t.Fatalf("missing tr marker in command: %q", cmd)
	}
	if strings.Contains(cmd, " -A") {
		t.Fatalf("command must not use openssl -A flag: %q", cmd)
	}
	spaced := cmd[len(prefix):idx]
	compact := strings.ReplaceAll(spaced, " ", "")
	decoded, err := base64.StdEncoding.DecodeString(compact)
	if err != nil {
		t.Fatalf("base64 decode failed: %v", err)
	}

	want := BuildScript(vms, false, 20)
	if string(decoded) != want {
		t.Fatalf("round-trip script mismatch: decoded len=%d, want len=%d", len(decoded), len(want))
	}
	if strings.Contains(want, "\r\n") {
		t.Fatalf("script must use LF line endings only")
	}
}

func TestParseOutput(t *testing.T) {
	lines := []string{
		"some noise line",
		"VMRES|svr01ev01|DELETED|verified_clean",
		"VMRES|svr01ev02|FAIL|dir_still_exists:/vmfs/volumes/ds1/svr01ev02",
	}
	got := ParseOutput(lines, []string{"svr01ev01", "svr01ev02", "svr01ev03"})
	want := []VMResult{
		{VM: "svr01ev01", Status: "DELETED", Detail: "verified_clean"},
		{VM: "svr01ev02", Status: "FAIL", Detail: "dir_still_exists:/vmfs/volumes/ds1/svr01ev02"},
		{VM: "svr01ev03", Status: "MISSING", Detail: "no_response_from_host"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseOutput() mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestParseOutputGlobalError(t *testing.T) {
	lines := []string{
		"VMRES|ALL|FAIL|getallvms_failed:connection_lost",
	}
	got := ParseOutput(lines, []string{"svr01ev01"})
	want := []VMResult{
		{VM: "svr01ev01", Status: "MISSING", Detail: "getallvms_failed:connection_lost"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseOutput() mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}
