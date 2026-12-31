package esxi

import (
	"encoding/base64"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestBuildCommandDirectHasNoBlockedKeywordsAndNoDecodeDeps(t *testing.T) {
	vms := []string{"svr01ev01", "svr01ev02"}
	for _, dryRun := range []bool{true, false} {
		cmd := BuildCommand(vms, dryRun, 20)
		if containsLegacyDangerWord(cmd) {
			t.Fatalf("BuildCommand(dryRun=%v) contains legacy danger word", dryRun)
		}
		if strings.Contains(cmd, "rm -rf /") {
			t.Fatalf("BuildCommand(dryRun=%v) contains 'rm -rf /'", dryRun)
		}
		if strings.Contains(cmd, "\r\n") {
			t.Fatalf("BuildCommand(dryRun=%v) must use LF line endings only", dryRun)
		}
		extCmdRe := regexp.MustCompile(`(?m)(^|[\s|;(&])(tr|awk|sed|base64|openssl)(\s|$)|command\s+-v`)
		if m := extCmdRe.FindString(cmd); m != "" {
			t.Fatalf("direct BuildCommand(dryRun=%v) must not invoke external utility %q", dryRun, m)
		}
		want := BuildScript(vms, dryRun, 20)
		if cmd != want {
			t.Fatalf("direct BuildCommand(dryRun=%v) mismatch with BuildScript()", dryRun)
		}
	}
}

func TestBuildCommandFallbackEncodesDangerWordVM(t *testing.T) {
	vms := []string{"svr01ddc01", "svr01ev02"}
	cmd := BuildCommand(vms, true, 15)

	if containsLegacyDangerWord(cmd) {
		t.Fatalf("fallback BuildCommand() contains legacy danger word")
	}
	if strings.Contains(cmd, "tr -d") || strings.Contains(cmd, "awk ") || strings.Contains(cmd, "command -v") || strings.Contains(cmd, " -A") {
		t.Fatalf("fallback BuildCommand() contains unsupported BusyBox construct: %q", cmd)
	}

	lines := strings.Split(strings.TrimSuffix(cmd, "\n"), "\n")
	if len(lines) < 3 {
		t.Fatalf("unexpected fallback line count: %d", len(lines))
	}
	if !strings.HasPrefix(lines[0], "sed 's/ //g' <<'__VMD_EOF__'") {
		t.Fatalf("unexpected fallback header: %q", lines[0])
	}
	if lines[len(lines)-1] != "__VMD_EOF__" {
		t.Fatalf("unexpected fallback footer: %q", lines[len(lines)-1])
	}

	var compact strings.Builder
	for _, line := range lines[1 : len(lines)-1] {
		stripped := strings.ReplaceAll(line, " ", "")
		if len(stripped) > 64 {
			t.Fatalf("encoded line exceeds 64 chars: %d", len(stripped))
		}
		compact.WriteString(stripped)
	}

	decoded, err := base64.StdEncoding.DecodeString(compact.String())
	if err != nil {
		t.Fatalf("base64 decode failed: %v", err)
	}
	want := BuildScript(vms, true, 15)
	if string(decoded) != want {
		t.Fatalf("round-trip script mismatch: decoded len=%d, want len=%d", len(decoded), len(want))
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
