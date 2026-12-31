package esxi

import (
	"fmt"
	"path"
	"strconv"
	"strings"
)

// VMResult represents the parsed result for a single VM on an ESXi host.
type VMResult struct {
	VM     string
	Status string // DELETED, CLEANED_DIR, NOT_FOUND, DRYRUN, FAIL, MISSING
	Detail string
}

// VMEntry represents one registered VM parsed from `vim-cmd vmsvc/getallvms`.
type VMEntry struct {
	VMID    string
	Name    string
	DSName  string
	RelDir  string
	VMDir   string
	RawLine string
}

// ParseGetAllVMs parses the output of `vim-cmd vmsvc/getallvms`.
func ParseGetAllVMs(lines []string) []VMEntry {
	var out []VMEntry
	for _, raw := range lines {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if _, err := strconv.Atoi(fields[0]); err != nil {
			continue
		}
		entry := VMEntry{
			VMID:    fields[0],
			Name:    fields[1],
			RawLine: line,
		}
		if ds, relDir, ok := ParseVMXPath(line); ok {
			entry.DSName = ds
			entry.RelDir = relDir
			if IsSafeDS(ds) && IsSafeRelDir(relDir) {
				entry.VMDir = "/vmfs/volumes/" + ds + "/" + relDir
			}
		}
		out = append(out, entry)
	}
	return out
}

// FindVMByName returns the exact matching registered VM entry, if any.
func FindVMByName(entries []VMEntry, name string) (VMEntry, bool) {
	for _, e := range entries {
		if e.Name == name {
			return e, true
		}
	}
	return VMEntry{}, false
}

// ParseVMXPath extracts datastore name and relative directory from a getallvms line.
// Example: "12 svr01ev01 [datastore 1] svr01ev01/svr01ev01.vmx rhel8_64Guest"
// returns ("datastore 1", "svr01ev01", true).
func ParseVMXPath(line string) (dsName, relDir string, ok bool) {
	openIdx := strings.IndexByte(line, '[')
	if openIdx < 0 {
		return "", "", false
	}
	rest := line[openIdx+1:]
	closeIdx := strings.IndexByte(rest, ']')
	if closeIdx <= 0 {
		return "", "", false
	}
	dsName = rest[:closeIdx]
	after := strings.TrimLeft(rest[closeIdx+1:], " \t")
	vmxIdx := strings.Index(after, ".vmx")
	if vmxIdx <= 0 {
		return "", "", false
	}
	relVMX := after[:vmxIdx+4]
	slashIdx := strings.LastIndexByte(relVMX, '/')
	if slashIdx <= 0 {
		return "", "", false
	}
	relDir = relVMX[:slashIdx]
	return dsName, relDir, true
}

// ParsePowerState normalizes `vim-cmd vmsvc/power.getstate` output.
func ParsePowerState(lines []string) string {
	joined := strings.Join(lines, "\n")
	switch {
	case strings.Contains(joined, "Powered off"):
		return "powered_off"
	case strings.Contains(joined, "Powered on"):
		return "powered_on"
	case strings.Contains(joined, "Suspended"):
		return "suspended"
	default:
		return "unknown"
	}
}

// FindWorldID extracts the World ID for an exact Display Name match from `esxcli vm process list`.
func FindWorldID(lines []string, targetVM string) string {
	var wid string
	for _, raw := range lines {
		line := strings.TrimSuffix(raw, "\r")
		if line != "" && line[0] != ' ' && line[0] != '\t' {
			wid = ""
		}
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "World ID:"):
			wid = strings.TrimSpace(strings.TrimPrefix(trimmed, "World ID:"))
		case strings.HasPrefix(trimmed, "Display Name:"):
			dn := strings.TrimSpace(strings.TrimPrefix(trimmed, "Display Name:"))
			if dn == targetVM && wid != "" {
				return wid
			}
		}
	}
	return ""
}

// ParseRCAndMessage splits combined stdout lines ending with "RC|<code>".
func ParseRCAndMessage(lines []string) (rc int, found bool, msg string) {
	var body []string
	for _, raw := range lines {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if strings.HasPrefix(line, "RC|") {
			if v, err := strconv.Atoi(strings.TrimPrefix(line, "RC|")); err == nil {
				rc = v
				found = true
				continue
			}
		}
		if line != "" {
			body = append(body, line)
		}
	}
	msg = strings.ReplaceAll(strings.Join(body, " "), "|", " ")
	return rc, found, msg
}

// DirEntry holds a datastore directory path and optional resolved symlink target.
type DirEntry struct {
	Path string
	Real string
}

// ParseDirEntries parses lines emitted by CmdListVMDirs ("DIR|<path>|<real>").
func ParseDirEntries(lines []string) []DirEntry {
	var out []DirEntry
	for _, raw := range lines {
		line := strings.TrimSuffix(raw, "\r")
		if !strings.HasPrefix(line, "DIR|") {
			continue
		}
		parts := strings.SplitN(line, "|", 3)
		if len(parts) < 2 || parts[1] == "" {
			continue
		}
		entry := DirEntry{Path: parts[1]}
		if len(parts) >= 3 && parts[2] != "" {
			entry.Real = parts[2]
		}
		out = append(out, entry)
	}
	return out
}

// IsSafeDS validates a datastore name component.
func IsSafeDS(ds string) bool {
	if ds == "" || ds == "." || ds == ".." {
		return false
	}
	return !strings.ContainsAny(ds, "/") && !strings.Contains(ds, "..")
}

// IsSafeRelDir validates a relative directory inside a datastore.
func IsSafeRelDir(rel string) bool {
	if rel == "" || rel == "." || rel == ".." {
		return false
	}
	if strings.HasPrefix(rel, "/") || strings.Contains(rel, "..") {
		return false
	}
	return true
}

// IsSafeVMDir ensures dir is strictly /vmfs/volumes/<ds>/<subdir...> with no traversal.
func IsSafeVMDir(dir string) bool {
	if !strings.HasPrefix(dir, "/vmfs/volumes/") || strings.HasSuffix(dir, "/") {
		return false
	}
	if strings.Contains(dir, "..") {
		return false
	}
	rest := strings.TrimPrefix(dir, "/vmfs/volumes/")
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 || slash == len(rest)-1 {
		return false
	}
	ds := rest[:slash]
	rel := rest[slash+1:]
	return IsSafeDS(ds) && IsSafeRelDir(rel)
}

// IsDirReferenced checks whether any registered VM entry refers to targetDir
// (either directly or via resolved datastore symlink path).
func IsDirReferenced(targetDir, targetReal string, entries []VMEntry, realByDS map[string]string) bool {
	cleanTarget := path.Clean(targetDir)
	for _, e := range entries {
		if e.VMDir == "" {
			continue
		}
		if path.Clean(e.VMDir) == cleanTarget {
			return true
		}
		if targetReal != "" {
			if dsReal := realByDS[e.DSName]; dsReal != "" {
				candReal := path.Clean(dsReal + "/" + e.RelDir)
				if candReal == path.Clean(targetReal) {
					return true
				}
			}
		}
	}
	return false
}

// ShellQuote wraps s in POSIX single quotes, escaping embedded single quotes.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Short ESXi command builders (each well under ESXi's /bin/sh limit).

func CmdGetAllVMs() string {
	return "vim-cmd vmsvc/getallvms 2>&1; echo \"RC|$?\""
}

func CmdPowerGetState(vmid string) string {
	return fmt.Sprintf("vim-cmd vmsvc/power.getstate %s 2>&1", vmid)
}

func CmdPowerOff(vmid string) string {
	return fmt.Sprintf("vim-cmd vmsvc/power.off %s 2>&1; echo \"RC|$?\"", vmid)
}

func CmdDestroy(vmid string) string {
	return fmt.Sprintf("vim-cmd vmsvc/destroy %s 2>&1; echo \"RC|$?\"", vmid)
}

func CmdUnregister(vmid string) string {
	return fmt.Sprintf("vim-cmd vmsvc/unregister %s 2>&1; echo \"RC|$?\"", vmid)
}

func CmdProcessList() string {
	return "esxcli vm process list 2>&1"
}

func CmdProcessKill(worldID, killType string) string {
	return fmt.Sprintf("esxcli vm process kill --type=%s --world-id=%s 2>&1; echo \"RC|$?\"", killType, worldID)
}

func CmdListVMDirs(vmName string) string {
	return fmt.Sprintf("for d in /vmfs/volumes/*/%s; do if [ -d \"$d\" ]; then r=$(readlink -f \"$d\" 2>/dev/null); echo \"DIR|$d|$r\"; fi; done", ShellQuote(vmName))
}

func CmdStatPath(p string) string {
	return fmt.Sprintf("if [ -e %s ]; then echo EXISTS; else echo ABSENT; fi", ShellQuote(p))
}

func CmdRemoveDir(dir string) string {
	return fmt.Sprintf("rm -r -f -- %s 2>&1; echo \"RC|$?\"", ShellQuote(dir))
}

func CmdReadlinkDS(dsName string) string {
	return fmt.Sprintf("readlink -f %s 2>/dev/null", ShellQuote("/vmfs/volumes/"+dsName))
}
