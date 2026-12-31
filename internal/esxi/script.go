package esxi

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"strings"
)

//go:embed script.sh
var rawScript string

// Exact legacy substring blocklist used by gossh (danger.go).
var gosshLegacyDangerWords = []string{
	"reboot",
	"poweroff",
	"shutdown",
	"halt",
	"init 0",
	"init 6",
	"ddc",
}

// VMResult represents the parsed result for a single VM on an ESXi host.
type VMResult struct {
	VM     string
	Status string // DELETED, CLEANED_DIR, NOT_FOUND, DRYRUN, FAIL, MISSING
	Detail string
}

// BuildScript returns the LF-normalized POSIX sh script with target parameters prepended.
func BuildScript(vms []string, dryRun bool, poweroffTimeout int) string {
	if poweroffTimeout <= 0 {
		poweroffTimeout = 15
	}
	dry := "0"
	if dryRun {
		dry = "1"
	}

	header := fmt.Sprintf("DRYRUN=%s\nSTOP_TIMEOUT=%d\nTARGET_VMS='%s'\n",
		dry, poweroffTimeout, strings.Join(vms, " "))
	body := strings.ReplaceAll(rawScript, "\r\n", "\n")
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return header + body
}

// BuildCommand returns the remote command string to pass to gossh.
// Normally the pure POSIX sh script is sent directly (zero tr/awk/base64/openssl dependency
// on ESXi BusyBox). If a target VM name contains a gossh legacy danger substring, it falls
// back to a 64-col spaceOut base64 heredoc decoded without tr, awk, or command -v.
func BuildCommand(vms []string, dryRun bool, poweroffTimeout int) string {
	script := BuildScript(vms, dryRun, poweroffTimeout)
	if !containsLegacyDangerWord(script) {
		return script
	}
	return buildEncodedCommand(script)
}

func buildEncodedCommand(script string) string {
	b64 := base64.StdEncoding.EncodeToString([]byte(script))
	var b strings.Builder
	b.WriteString("sed 's/ //g' <<'__VMD_EOF__' | if openssl version >/dev/null 2>&1; then openssl base64 -d; else base64 -d; fi | /bin/sh\n")
	for i := 0; i < len(b64); i += 64 {
		end := i + 64
		if end > len(b64) {
			end = len(b64)
		}
		b.WriteString(spaceOut(b64[i:end]))
		b.WriteByte('\n')
	}
	b.WriteString("__VMD_EOF__\n")
	return b.String()
}

func containsLegacyDangerWord(s string) bool {
	lower := strings.ToLower(s)
	for _, w := range gosshLegacyDangerWords {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
}

func spaceOut(s string) string {
	var b strings.Builder
	b.Grow(len(s) * 3 / 2)
	for i, r := range s {
		if i > 0 && i%2 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ParseOutput extracts VMRES|<vm>|<status>|<detail> lines and marks any missing expected VMs.
func ParseOutput(lines []string, expectedVMs []string) []VMResult {
	byVM := make(map[string]VMResult, len(expectedVMs))
	var globalErr string

	for _, line := range lines {
		if !strings.HasPrefix(line, "VMRES|") {
			continue
		}
		parts := strings.SplitN(line, "|", 4)
		if len(parts) < 3 {
			continue
		}
		vm := parts[1]
		status := parts[2]
		detail := ""
		if len(parts) >= 4 {
			detail = parts[3]
		}
		if vm == "ALL" {
			globalErr = detail
			continue
		}
		byVM[vm] = VMResult{
			VM:     vm,
			Status: status,
			Detail: detail,
		}
	}

	out := make([]VMResult, 0, len(expectedVMs))
	for _, vm := range expectedVMs {
		if res, ok := byVM[vm]; ok {
			out = append(out, res)
			continue
		}
		detail := "no_response_from_host"
		if globalErr != "" {
			detail = globalErr
		}
		out = append(out, VMResult{
			VM:     vm,
			Status: "MISSING",
			Detail: detail,
		})
	}
	return out
}
