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
	"time"

	"esxi-vm-delete/internal/esxi"
	"esxi-vm-delete/internal/list"
)

// Options configures gossh execution and remote ESXi behavior.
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
	SSHError  string // "", "SSH_OFF", "SSH_REFUSED", "SSH_ERROR", or "NO_RESULT"
	ErrorText string
}

type cmdOutput struct {
	lines     []string
	stderr    string
	sshErr    string
	errorText string
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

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

// RunAll executes VM inspection/deletion concurrently across all target ESXi hosts
// using short single-line commands (<256 bytes each) so ESXi's BusyBox /bin/sh never
// hits "File too large". All parsing, safety checks, and verification run in Go.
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
			results[idx] = runHost(ctx, bin, tmpDir, idx, t, opts)
		}(i, target)
	}

	wg.Wait()
	return results, nil
}

func runHost(ctx context.Context, bin, tmpDir string, idx int, target list.HostTarget, opts Options) HostResult {
	res := HostResult{Host: target.Host}
	hostFile := filepath.Join(tmpDir, fmt.Sprintf("%d_%s.host", idx, safeFileName(target.Host)))
	if err := os.WriteFile(hostFile, []byte(target.Host+"\n"), 0600); err != nil {
		res.SSHError = "SSH_ERROR"
		res.ErrorText = fmt.Sprintf("write hostfile: %v", err)
		return res
	}

	// Step 1: fetch inventory once per host.
	invOut := execGossh(ctx, bin, hostFile, target.Host, opts, esxi.CmdGetAllVMs())
	if invOut.sshErr != "" {
		res.SSHError = invOut.sshErr
		res.ErrorText = invOut.errorText
		return res
	}
	rc, foundRC, msg := esxi.ParseRCAndMessage(invOut.lines)
	if foundRC && rc != 0 {
		res.SSHError = "NO_RESULT"
		res.ErrorText = truncate("getallvms_failed:"+msg, 500)
		return res
	}
	if !foundRC && len(invOut.lines) == 0 {
		res.SSHError = "NO_RESULT"
		if invOut.stderr != "" {
			res.ErrorText = truncate(invOut.stderr, 500)
		} else {
			res.ErrorText = "empty_response_from_host"
		}
		return res
	}

	entries := esxi.ParseGetAllVMs(invOut.lines)
	vmResults := make([]esxi.VMResult, len(target.VMs))

	// Step 2: process each target VM concurrently on this host.
	var wg sync.WaitGroup
	for vi, vmName := range target.VMs {
		wg.Add(1)
		go func(vIdx int, vm string) {
			defer wg.Done()
			if opts.DryRun {
				vmResults[vIdx] = inspectOneVM(ctx, bin, hostFile, target.Host, opts, vm, entries)
			} else {
				vmResults[vIdx] = deleteOneVM(ctx, bin, hostFile, target.Host, opts, vm, entries)
			}
		}(vi, vmName)
	}
	wg.Wait()

	res.VMs = vmResults
	return res
}

func inspectOneVM(ctx context.Context, bin, hostFile, host string, opts Options, vm string, entries []esxi.VMEntry) esxi.VMResult {
	if entry, ok := esxi.FindVMByName(entries, vm); ok {
		pwOut := execGossh(ctx, bin, hostFile, host, opts, esxi.CmdPowerGetState(entry.VMID))
		if pwOut.sshErr != "" {
			return esxi.VMResult{VM: vm, Status: "FAIL", Detail: pwOut.errorText}
		}
		state := esxi.ParsePowerState(pwOut.lines)
		return esxi.VMResult{
			VM:     vm,
			Status: "DRYRUN",
			Detail: fmt.Sprintf("vmid=%s state=%s dir=%s", entry.VMID, state, entry.VMDir),
		}
	}

	dirOut := execGossh(ctx, bin, hostFile, host, opts, esxi.CmdListVMDirs(vm))
	if dirOut.sshErr != "" {
		return esxi.VMResult{VM: vm, Status: "FAIL", Detail: dirOut.errorText}
	}
	dirs := esxi.ParseDirEntries(dirOut.lines)
	if len(dirs) > 0 {
		var paths []string
		for _, d := range dirs {
			paths = append(paths, d.Path)
		}
		return esxi.VMResult{
			VM:     vm,
			Status: "DRYRUN",
			Detail: "unregistered leftover_dir=" + strings.Join(paths, ","),
		}
	}
	return esxi.VMResult{VM: vm, Status: "NOT_FOUND", Detail: "ready_to_create"}
}

func deleteOneVM(ctx context.Context, bin, hostFile, host string, opts Options, vm string, entries []esxi.VMEntry) esxi.VMResult {
	powerTimeout := opts.PoweroffTimeout
	if powerTimeout <= 0 {
		powerTimeout = 15
	}

	action := "DELETED"
	vmDir := ""

	if entry, ok := esxi.FindVMByName(entries, vm); ok {
		vmDir = entry.VMDir

		pwOut := execGossh(ctx, bin, hostFile, host, opts, esxi.CmdPowerGetState(entry.VMID))
		if pwOut.sshErr != "" {
			return esxi.VMResult{VM: vm, Status: "FAIL", Detail: "power_getstate_failed:" + pwOut.errorText}
		}
		if esxi.ParsePowerState(pwOut.lines) != "powered_off" {
			_ = execGossh(ctx, bin, hostFile, host, opts, esxi.CmdPowerOff(entry.VMID))
			if !waitForPowerOff(ctx, bin, hostFile, host, opts, entry.VMID, time.Duration(powerTimeout)*time.Second) {
				if wid := findRemoteWorldID(ctx, bin, hostFile, host, opts, vm); wid != "" {
					_ = execGossh(ctx, bin, hostFile, host, opts, esxi.CmdProcessKill(wid, "hard"))
					if !waitForWorldGone(ctx, bin, hostFile, host, opts, vm, 5*time.Second) {
						if wid2 := findRemoteWorldID(ctx, bin, hostFile, host, opts, vm); wid2 != "" {
							_ = execGossh(ctx, bin, hostFile, host, opts, esxi.CmdProcessKill(wid2, "force"))
							waitForWorldGone(ctx, bin, hostFile, host, opts, vm, 5*time.Second)
						}
					}
				}
			}
		}

		destOut := execGossh(ctx, bin, hostFile, host, opts, esxi.CmdDestroy(entry.VMID))
		drc, dFound, dmsg := esxi.ParseRCAndMessage(destOut.lines)
		if destOut.sshErr != "" || !dFound || drc != 0 {
			unregOut := execGossh(ctx, bin, hostFile, host, opts, esxi.CmdUnregister(entry.VMID))
			urc, uFound, _ := esxi.ParseRCAndMessage(unregOut.lines)
			if unregOut.sshErr != "" || !uFound || urc != 0 {
				fresh, err := fetchEntries(ctx, bin, hostFile, host, opts)
				if err != nil {
					return esxi.VMResult{VM: vm, Status: "FAIL", Detail: "destroy_failed:" + dmsg}
				}
				if _, stillThere := esxi.FindVMByName(fresh, vm); stillThere {
					if dmsg == "" {
						dmsg = destOut.errorText
					}
					if dmsg == "" {
						dmsg = destOut.stderr
					}
					return esxi.VMResult{VM: vm, Status: "FAIL", Detail: "destroy_failed:" + dmsg}
				}
			}
		}

		if vmDir != "" && esxi.IsSafeVMDir(vmDir) {
			stOut := execGossh(ctx, bin, hostFile, host, opts, esxi.CmdStatPath(vmDir))
			if stOut.sshErr == "" && strings.Contains(strings.Join(stOut.lines, "\n"), "EXISTS") {
				fresh, err := fetchEntries(ctx, bin, hostFile, host, opts)
				if err == nil {
					realByDS := resolveDSReals(ctx, bin, hostFile, host, opts, fresh)
					dirReal := readlinkPath(ctx, bin, hostFile, host, opts, vmDir)
					if !esxi.IsDirReferenced(vmDir, dirReal, fresh, realByDS) {
						_ = execGossh(ctx, bin, hostFile, host, opts, esxi.CmdRemoveDir(vmDir))
					}
				}
			}
		}
	} else {
		action = "CLEANED_DIR"
		dirOut := execGossh(ctx, bin, hostFile, host, opts, esxi.CmdListVMDirs(vm))
		if dirOut.sshErr != "" {
			return esxi.VMResult{VM: vm, Status: "FAIL", Detail: dirOut.errorText}
		}
		dirs := esxi.ParseDirEntries(dirOut.lines)
		if len(dirs) == 0 {
			return esxi.VMResult{VM: vm, Status: "NOT_FOUND", Detail: "already_clean"}
		}

		if wid := findRemoteWorldID(ctx, bin, hostFile, host, opts, vm); wid != "" {
			return esxi.VMResult{VM: vm, Status: "FAIL", Detail: "process_still_running:wid=" + wid}
		}

		realByDS := resolveDSReals(ctx, bin, hostFile, host, opts, entries)
		for _, d := range dirs {
			if !esxi.IsSafeVMDir(d.Path) {
				continue
			}
			if esxi.IsDirReferenced(d.Path, d.Real, entries, realByDS) {
				return esxi.VMResult{VM: vm, Status: "FAIL", Detail: "dir_referenced_by_other_vm:" + d.Path}
			}
			_ = execGossh(ctx, bin, hostFile, host, opts, esxi.CmdRemoveDir(d.Path))
		}
	}

	// Post-delete verification: ensure immediate recreation is safe.
	verifyEntries, err := fetchEntries(ctx, bin, hostFile, host, opts)
	if err != nil {
		return esxi.VMResult{VM: vm, Status: "FAIL", Detail: "verify_getallvms_failed:" + err.Error()}
	}
	if _, stillThere := esxi.FindVMByName(verifyEntries, vm); stillThere {
		return esxi.VMResult{VM: vm, Status: "FAIL", Detail: "still_in_inventory"}
	}

	if vmDir != "" {
		stOut := execGossh(ctx, bin, hostFile, host, opts, esxi.CmdStatPath(vmDir))
		if stOut.sshErr == "" && strings.Contains(strings.Join(stOut.lines, "\n"), "EXISTS") {
			return esxi.VMResult{VM: vm, Status: "FAIL", Detail: "dir_still_exists:" + vmDir}
		}
	}

	remDirOut := execGossh(ctx, bin, hostFile, host, opts, esxi.CmdListVMDirs(vm))
	if remDirOut.sshErr == "" {
		remDirs := esxi.ParseDirEntries(remDirOut.lines)
		if len(remDirs) > 0 {
			realByDS := resolveDSReals(ctx, bin, hostFile, host, opts, verifyEntries)
			for _, d := range remDirs {
				if !esxi.IsDirReferenced(d.Path, d.Real, verifyEntries, realByDS) {
					return esxi.VMResult{VM: vm, Status: "FAIL", Detail: "dir_still_exists:" + d.Path}
				}
			}
		}
	}

	if remWid := findRemoteWorldID(ctx, bin, hostFile, host, opts, vm); remWid != "" {
		return esxi.VMResult{VM: vm, Status: "FAIL", Detail: "process_still_running:wid=" + remWid}
	}

	return esxi.VMResult{VM: vm, Status: action, Detail: "verified_clean"}
}

func fetchEntries(ctx context.Context, bin, hostFile, host string, opts Options) ([]esxi.VMEntry, error) {
	out := execGossh(ctx, bin, hostFile, host, opts, esxi.CmdGetAllVMs())
	if out.sshErr != "" {
		return nil, fmt.Errorf("%s", out.errorText)
	}
	rc, found, msg := esxi.ParseRCAndMessage(out.lines)
	if !found || rc != 0 {
		return nil, fmt.Errorf("%s", msg)
	}
	return esxi.ParseGetAllVMs(out.lines), nil
}

func findRemoteWorldID(ctx context.Context, bin, hostFile, host string, opts Options, vm string) string {
	out := execGossh(ctx, bin, hostFile, host, opts, esxi.CmdProcessList())
	if out.sshErr != "" {
		return ""
	}
	return esxi.FindWorldID(out.lines, vm)
}

func waitForPowerOff(ctx context.Context, bin, hostFile, host string, opts Options, vmid string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		out := execGossh(ctx, bin, hostFile, host, opts, esxi.CmdPowerGetState(vmid))
		if out.sshErr == "" && esxi.ParsePowerState(out.lines) == "powered_off" {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func waitForWorldGone(ctx context.Context, bin, hostFile, host string, opts Options, vm string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if findRemoteWorldID(ctx, bin, hostFile, host, opts, vm) == "" {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func resolveDSReals(ctx context.Context, bin, hostFile, host string, opts Options, entries []esxi.VMEntry) map[string]string {
	out := make(map[string]string)
	for _, e := range entries {
		if e.DSName == "" {
			continue
		}
		if _, seen := out[e.DSName]; seen {
			continue
		}
		out[e.DSName] = readlinkPath(ctx, bin, hostFile, host, opts, "/vmfs/volumes/"+e.DSName)
	}
	return out
}

func readlinkPath(ctx context.Context, bin, hostFile, host string, opts Options, p string) string {
	if !strings.HasPrefix(p, "/vmfs/volumes/") {
		return ""
	}
	res := execGossh(ctx, bin, hostFile, host, opts, "readlink -f "+esxi.ShellQuote(p)+" 2>/dev/null")
	if res.sshErr != "" || len(res.lines) == 0 {
		return ""
	}
	return strings.TrimSpace(res.lines[0])
}

func execGossh(ctx context.Context, bin, hostFile, host string, opts Options, command string) cmdOutput {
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
		return cmdOutput{sshErr: "SSH_ERROR", errorText: err.Error()}
	}
	errPipe, err := cmd.StderrPipe()
	if err != nil {
		return cmdOutput{sshErr: "SSH_ERROR", errorText: err.Error()}
	}
	if err := cmd.Start(); err != nil {
		return cmdOutput{sshErr: "SSH_ERROR", errorText: err.Error()}
	}

	var stdout, stderr bytes.Buffer
	var ioWG sync.WaitGroup
	ioWG.Add(2)
	go func() { defer ioWG.Done(); _, _ = io.Copy(&stdout, outPipe) }()
	go func() { defer ioWG.Done(); _, _ = io.Copy(&stderr, errPipe) }()
	ioWG.Wait()
	runErr := cmd.Wait()

	if isNonEmptyFile(hostFile + "_res_refsed") {
		return cmdOutput{sshErr: "SSH_REFUSED", errorText: "connection_refused"}
	}
	if isNonEmptyFile(hostFile + "_res_off") {
		return cmdOutput{sshErr: "SSH_OFF", errorText: "host_unreachable"}
	}

	stderrClean := truncate(oneLine(stripANSI(stderr.String())), 500)
	if runErr != nil {
		msg := stderrClean
		if msg == "" {
			msg = truncate(oneLine(stripANSI(stdout.String())), 500)
		}
		if msg == "" {
			msg = runErr.Error()
		}
		return cmdOutput{sshErr: "SSH_ERROR", errorText: msg, stderr: stderrClean}
	}

	return cmdOutput{
		lines:  extractHostLines(stdout.String(), host),
		stderr: stderrClean,
	}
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
