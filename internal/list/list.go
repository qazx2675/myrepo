package list

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// HostTarget represents one ESXi host and the exact VM names to delete on it.
type HostTarget struct {
	Host string
	VMs  []string
}

// ParseFile reads and strictly validates a target list file.
func ParseFile(path string) ([]HostTarget, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open list file %q: %w", path, err)
	}
	defer f.Close()

	targets, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return targets, nil
}

// Parse reads and strictly validates target lines from r.
// Each non-empty, non-comment line must have: <esxi_hostname> <vm1> [vm2 ...]
// Duplicate hosts are merged in order, and duplicate VM names per host are deduplicated.
func Parse(r io.Reader) ([]HostTarget, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var targets []HostTarget
	hostIndex := make(map[string]int)
	vmSeen := make(map[string]map[string]struct{})

	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSuffix(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		fields := strings.Fields(trimmed)
		if len(fields) < 2 {
			return nil, fmt.Errorf("line %d: expected '<esxi_hostname> <vm_name...>', got %q", lineNo, trimmed)
		}

		host := fields[0]
		if err := ValidateHost(host); err != nil {
			return nil, fmt.Errorf("line %d: invalid host %q: %w", lineNo, host, err)
		}

		idx, exists := hostIndex[host]
		if !exists {
			idx = len(targets)
			hostIndex[host] = idx
			targets = append(targets, HostTarget{Host: host})
			vmSeen[host] = make(map[string]struct{})
		}

		seen := vmSeen[host]
		for _, vm := range fields[1:] {
			if err := ValidateVM(vm); err != nil {
				return nil, fmt.Errorf("line %d: invalid VM name %q for host %q: %w", lineNo, vm, host, err)
			}
			if _, dup := seen[vm]; dup {
				continue
			}
			seen[vm] = struct{}{}
			targets[idx].VMs = append(targets[idx].VMs, vm)
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read list: %w", err)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("no valid host/VM entries found")
	}
	return targets, nil
}

// ValidateHost permits only [A-Za-z0-9._:-], disallowing leading '-' and '..'.
func ValidateHost(host string) error {
	if host == "" {
		return fmt.Errorf("empty host name")
	}
	if strings.HasPrefix(host, "-") {
		return fmt.Errorf("must not start with '-'")
	}
	if strings.Contains(host, "..") {
		return fmt.Errorf("must not contain '..'")
	}
	for i := 0; i < len(host); i++ {
		c := host[i]
		if !isHostChar(c) {
			return fmt.Errorf("contains disallowed character %q", c)
		}
	}
	return nil
}

// ValidateVM permits only [A-Za-z0-9._-], disallowing leading '.', '-', or '..'.
func ValidateVM(vm string) error {
	if vm == "" {
		return fmt.Errorf("empty VM name")
	}
	if strings.HasPrefix(vm, ".") || strings.HasPrefix(vm, "-") {
		return fmt.Errorf("must not start with '.' or '-'")
	}
	if strings.Contains(vm, "..") {
		return fmt.Errorf("must not contain '..'")
	}
	for i := 0; i < len(vm); i++ {
		c := vm[i]
		if !isVMChar(c) {
			return fmt.Errorf("contains disallowed character %q", c)
		}
	}
	return nil
}

func isAlphaNum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func isHostChar(c byte) bool {
	return isAlphaNum(c) || c == '.' || c == '_' || c == ':' || c == '-'
}

func isVMChar(c byte) bool {
	return isAlphaNum(c) || c == '.' || c == '_' || c == '-'
}
