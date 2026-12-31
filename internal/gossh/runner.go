package gossh

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"esxi-vm-delete/internal/esxi"
	"esxi-vm-delete/internal/list"
)

// Options configures gossh execution and remote script behavior.
type Options struct {
	GosshPath       string
	User            string
	Password        string
	KeyPath         string
	Port            string
	Concurrency     int
	TimeoutSec      int
	PoweroffTimeout int
	DryRun          bool
}

// HostResult holds the outcome for a single ESXi host.
type HostResult struct {
	Host      string
	VMs       []esxi.VMResult
	SSHError  string // "", "SSH_OFF", "SSH_REFUSED", or "SSH_ERROR"
	ErrorText string
}

// FindBinary resolves the gossh executable path.
func FindBinary(explicit string) (string, error) {
	if explicit != "" {
		if path, err := exec.LookPath(explicit); err == nil {
			return path, nil
		}
		info, err := os.Stat(explicit)
		if err != nil {
			return "", fmt.Errorf("gossh binary %q not accessible: %w", explicit, err)
		}
		if info.IsDir() {
			return "", fmt.Errorf("gossh path %q is a directory", explicit)
		}
		return explicit, nil
	}

	if path, err := exec.LookPath("gossh"); err == nil {
		return path, nil
	}

	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for _, name := range []string{"gossh_os8", "gossh"} {
			cand := filepath.Join(dir, name)
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				return cand, nil
			}
		}
	}

	if cwd, err := os.Getwd(); err == nil {
		for _, name := range []string{"gossh_os8", "gossh"} {
			cand := filepath.Join(cwd, name)
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				return cand, nil
			}
		}
	}

	return "", fmt.Errorf("gossh binary not found in PATH, beside executable, or in current directory (use -gossh)")
}

// RunAll executes VM deletion concurrently across all target ESXi hosts,
// preserving the original target order in the returned slice.
func RunAll(ctx context.Context, targets []list.HostTarget, opts Options) ([]HostResult, error) {
	bin := opts.GosshPath
	if bin == "" {
		var err error
		bin, err = FindBinary("")
		if err != nil {
			return nil, err
		}
	}

	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = 50
	}
	if concurrency > len(targets) {
		concurrency = len(targets)
	}

	tmpDir, err := os.MkdirTemp("", "esxi-vm-delete-*")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	results := make([]HostResult, len(targets))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for i, target := range targets {
		wg.Add(1)
		go func(idx int, t list.HostTarget) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = HostResult{
					Host:      t.Host,
					SSHError:  "SSH_ERROR",
					ErrorText: ctx.Err().Error(),
				}
				return
			}
			results[idx] = runOne(ctx, bin, tmpDir, idx, t, opts)
		}(i, target)
	}

	wg.Wait()
	return results, nil
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

func runOne(ctx context.Context, bin, tmpDir string, idx int, target list.HostTarget, opts Options) HostResult {
	res := HostResult{Host: target.Host}

	hostFile := filepath.Join(tmpDir, fmt.Sprintf("%d_%s.host", idx, safeFileName(target.Host)))
	if err := os.WriteFile(hostFile, []byte(target.Host+"\n"), 0600); err != nil {
		res.SSHError = "SSH_ERROR"
		res.ErrorText = fmt.Sprintf("write hostfile: %v", err)
		return res
	}

	command := esxi.BuildCommand(target.VMs, opts.DryRun, opts.PoweroffTimeout)

	args := []string{"-script", "-w", hostFile}
	if opts.User != "" {
		args = append(args, "-u", opts.User)
	}
	if opts.Password != "" {
		args = append(args, "-p", opts.Password)
	}
	if opts.KeyPath != "" {
		args = append(args, "-i", opts.KeyPath)
	}
	if opts.Port != "" {
		args = append(args, "-P", opts.Port)
	}
	if opts.TimeoutSec > 0 {
		args = append(args, "-t", fmt.Sprint(opts.TimeoutSec))
	}
	args = append(args, command)

	cmd := exec.CommandContext(ctx, bin, args...)
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		res.SSHError = "SSH_ERROR"
		res.ErrorText = err.Error()
		return res
	}
	errPipe, err := cmd.StderrPipe()
	if err != nil {
		res.SSHError = "SSH_ERROR"
		res.ErrorText = err.Error()
		return res
	}
	if err := cmd.Start(); err != nil {
		res.SSHError = "SSH_ERROR"
		res.ErrorText = err.Error()
		return res
	}

	var stdout, stderr bytes.Buffer
	var ioWG sync.WaitGroup
	ioWG.Add(2)
	go func() { defer ioWG.Done(); _, _ = io.Copy(&stdout, outPipe) }()
	go func() { defer ioWG.Done(); _, _ = io.Copy(&stderr, errPipe) }()
	ioWG.Wait()
	runErr := cmd.Wait()

	if isNonEmptyFile(hostFile + "_res_refsed") {
		res.SSHError = "SSH_REFUSED"
		res.ErrorText = "connection_refused"
		return res
	}
	if isNonEmptyFile(hostFile + "_res_off") {
		res.SSHError = "SSH_OFF"
		res.ErrorText = "host_unreachable"
		return res
	}

	lines := extractHostLines(stdout.String(), target.Host)
	parsed := esxi.ParseOutput(lines, target.VMs)

	if allMissing(parsed) {
		stderrClean := strings.TrimSpace(stripANSI(stderr.String()))
		stdoutClean := strings.TrimSpace(stripANSI(stdout.String()))
		combined := stderrClean
		if combined == "" {
			combined = stdoutClean
		} else if stdoutClean != "" {
			combined = stderrClean + " | stdout: " + stdoutClean
		}

		if runErr != nil {
			res.SSHError = "SSH_ERROR"
			if combined == "" {
				combined = runErr.Error()
			}
			res.ErrorText = truncate(oneLine(combined), 500)
			return res
		}
		if combined != "" {
			res.SSHError = "NO_RESULT"
			res.ErrorText = truncate(oneLine(combined), 500)
			return res
		}
	}

	res.VMs = parsed
	return res
}

func extractHostLines(raw, host string) []string {
	var out []string
	prefix := host + ": "
	shortHost := strings.Split(host, ".")[0]
	shortPrefix := ""
	if shortHost != "" && shortHost != host {
		shortPrefix = shortHost + ": "
	}
	sc := bufio.NewScanner(strings.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSuffix(stripANSI(sc.Text()), "\r")
		if strings.HasPrefix(line, prefix) {
			out = append(out, strings.TrimPrefix(line, prefix))
			continue
		}
		if shortPrefix != "" && strings.HasPrefix(line, shortPrefix) {
			out = append(out, strings.TrimPrefix(line, shortPrefix))
			continue
		}
		if idx := strings.Index(line, "VMRES|"); idx >= 0 {
			out = append(out, line[idx:])
		}
	}
	return out
}

func stripANSI(s string) string {
	return ansiRe.ReplaceAllString(s, "")
}

func truncate(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "..."
}

func allMissing(vms []esxi.VMResult) bool {
	if len(vms) == 0 {
		return true
	}
	for _, v := range vms {
		if v.Status != "MISSING" {
			return false
		}
	}
	return true
}

func isNonEmptyFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Size() > 0
}

func safeFileName(host string) string {
	var b strings.Builder
	b.Grow(len(host))
	for i := 0; i < len(host); i++ {
		c := host[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}
