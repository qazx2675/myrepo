package gossh

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"esxi-vm-delete/internal/esxi"
	"esxi-vm-delete/internal/list"
)

// TestMain intercepts execution when GO_WANT_HELPER_GOSSH=1 so the test binary
// can act as a mock gossh executable before testing.Init()/flag.Parse() runs.
func TestMain(m *testing.M) {
	if os.Getenv("GO_WANT_HELPER_GOSSH") == "1" {
		runMockGossh()
		return
	}
	os.Exit(m.Run())
}

func runMockGossh() {
	var hostFile string
	sawScript := false
	args := os.Args[1:]
	cmd := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-script":
			sawScript = true
		case "-w":
			if i+1 < len(args) {
				hostFile = args[i+1]
				i++
			}
		case "-t", "-u", "-p", "-i", "-P":
			i++
		default:
			cmd = args[i]
		}
	}
	if !sawScript || hostFile == "" {
		fmt.Fprintln(os.Stderr, "missing -script or -w")
		os.Exit(2)
	}
	if len(cmd) > 256 {
		fmt.Fprintf(os.Stderr, "File too large: %d bytes\n", len(cmd))
		os.Exit(0)
	}

	data, err := os.ReadFile(hostFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read hostfile: %v\n", err)
		os.Exit(2)
	}
	host := strings.TrimSpace(string(data))
	stateDir := os.Getenv("MOCK_STATE_DIR")

	switch host {
	case "svr02":
		_ = os.WriteFile(hostFile+"_res_off", []byte(host+"\n"), 0600)
		os.Exit(0)
	case "svr03":
		_ = os.WriteFile(hostFile+"_res_refsed", []byte(host+"\n"), 0600)
		os.Exit(0)
	case "svr04":
		fmt.Fprintf(os.Stderr, "\x1b[31m%s: /bin/sh: some remote error\x1b[0m\n", host)
		os.Exit(0)
	}

	// Simulate stateful ESXi commands on svr01.
	vm1Deleted := fileExists(filepath.Join(stateDir, "del_12"))
	vm2Deleted := fileExists(filepath.Join(stateDir, "del_15"))
	dir1Gone := fileExists(filepath.Join(stateDir, "rm_12"))

	switch {
	case strings.HasPrefix(cmd, "vim-cmd vmsvc/getallvms"):
		fmt.Printf("%s: Vmid Name File GuestOS Version\n", host)
		if !vm1Deleted {
			fmt.Printf("%s: 12 svr01ev01 [datastore 1] svr01ev01/svr01ev01.vmx rhel8_64Guest vmx-19\n", host)
		}
		if !vm2Deleted {
			fmt.Printf("%s: 15 svr01ev02 [ds1] svr01ev02/svr01ev02.vmx rhel8_64Guest vmx-19\n", host)
		}
		fmt.Printf("%s: RC|0\n", host)
	case strings.HasPrefix(cmd, "vim-cmd vmsvc/power.getstate 12"):
		if fileExists(filepath.Join(stateDir, "off_12")) {
			fmt.Printf("%s: Powered off\n", host)
		} else {
			fmt.Printf("%s: Powered on\n", host)
		}
	case strings.HasPrefix(cmd, "vim-cmd vmsvc/power.getstate 15"):
		fmt.Printf("%s: Powered off\n", host)
	case strings.HasPrefix(cmd, "vim-cmd vmsvc/power.off 12"):
		_ = os.WriteFile(filepath.Join(stateDir, "off_12"), []byte("1"), 0600)
		fmt.Printf("%s: RC|0\n", host)
	case strings.HasPrefix(cmd, "vim-cmd vmsvc/destroy 12"):
		_ = os.WriteFile(filepath.Join(stateDir, "del_12"), []byte("1"), 0600)
		fmt.Printf("%s: RC|0\n", host)
	case strings.HasPrefix(cmd, "vim-cmd vmsvc/destroy 15"):
		_ = os.WriteFile(filepath.Join(stateDir, "del_15"), []byte("1"), 0600)
		_ = os.WriteFile(filepath.Join(stateDir, "rm_15"), []byte("1"), 0600)
		fmt.Printf("%s: RC|0\n", host)
	case strings.HasPrefix(cmd, "if [ -e '/vmfs/volumes/datastore 1/svr01ev01' ]"):
		if dir1Gone {
			fmt.Printf("%s: ABSENT\n", host)
		} else {
			fmt.Printf("%s: EXISTS\n", host)
		}
	case strings.HasPrefix(cmd, "if [ -e "):
		fmt.Printf("%s: ABSENT\n", host)
	case strings.HasPrefix(cmd, "rm -r -f -- '/vmfs/volumes/datastore 1/svr01ev01'"):
		_ = os.WriteFile(filepath.Join(stateDir, "rm_12"), []byte("1"), 0600)
		fmt.Printf("%s: RC|0\n", host)
	case strings.HasPrefix(cmd, "for d in /vmfs/volumes/*/'svr01ev01'"):
		if !dir1Gone {
			fmt.Printf("%s: DIR|/vmfs/volumes/datastore 1/svr01ev01|/vmfs/volumes/uuid1/svr01ev01\n", host)
		}
	case strings.HasPrefix(cmd, "for d in /vmfs/volumes/*/"):
		// no leftover dirs
	case strings.HasPrefix(cmd, "esxcli vm process list"):
		// no running processes left
	case strings.HasPrefix(cmd, "readlink -f "):
		fmt.Printf("%s: /vmfs/volumes/uuid1\n", host)
	default:
		fmt.Printf("%s: RC|0\n", host)
	}
	os.Exit(0)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func TestRunAllDeleteAndErrors(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable(): %v", err)
	}

	t.Setenv("GO_WANT_HELPER_GOSSH", "1")
	t.Setenv("MOCK_STATE_DIR", t.TempDir())

	targets := []list.HostTarget{
		{Host: "svr01", VMs: []string{"svr01ev01", "svr01ev02", "svr01ev03"}},
		{Host: "svr02", VMs: []string{"svr02ev01"}},
		{Host: "svr03", VMs: []string{"svr03ev01"}},
		{Host: "svr04", VMs: []string{"svr04ev01"}},
	}

	got, err := RunAll(context.Background(), targets, Options{
		GosshPath:       exe,
		Concurrency:     4,
		TimeoutSec:      5,
		PoweroffTimeout: 5,
		DryRun:          false,
	})
	if err != nil {
		t.Fatalf("RunAll() unexpected error: %v", err)
	}

	want := []HostResult{
		{
			Host: "svr01",
			VMs: []esxi.VMResult{
				{VM: "svr01ev01", Status: "DELETED", Detail: "verified_clean"},
				{VM: "svr01ev02", Status: "DELETED", Detail: "verified_clean"},
				{VM: "svr01ev03", Status: "NOT_FOUND", Detail: "already_clean"},
			},
		},
		{
			Host:      "svr02",
			SSHError:  "SSH_OFF",
			ErrorText: "host_unreachable",
		},
		{
			Host:      "svr03",
			SSHError:  "SSH_REFUSED",
			ErrorText: "connection_refused",
		},
		{
			Host:      "svr04",
			SSHError:  "NO_RESULT",
			ErrorText: "svr04: /bin/sh: some remote error",
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("RunAll() mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestRunAllDryRun(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable(): %v", err)
	}

	t.Setenv("GO_WANT_HELPER_GOSSH", "1")
	t.Setenv("MOCK_STATE_DIR", t.TempDir())

	targets := []list.HostTarget{
		{Host: "svr01", VMs: []string{"svr01ev01", "svr01ev02", "svr01ev03"}},
	}

	got, err := RunAll(context.Background(), targets, Options{
		GosshPath:       exe,
		Concurrency:     2,
		TimeoutSec:      5,
		PoweroffTimeout: 5,
		DryRun:          true,
	})
	if err != nil {
		t.Fatalf("RunAll(dryRun) unexpected error: %v", err)
	}

	want := []HostResult{
		{
			Host: "svr01",
			VMs: []esxi.VMResult{
				{VM: "svr01ev01", Status: "DRYRUN", Detail: "vmid=12 state=powered_on dir=/vmfs/volumes/datastore 1/svr01ev01"},
				{VM: "svr01ev02", Status: "DRYRUN", Detail: "vmid=15 state=powered_off dir=/vmfs/volumes/ds1/svr01ev02"},
				{VM: "svr01ev03", Status: "NOT_FOUND", Detail: "ready_to_create"},
			},
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("RunAll(dryRun) mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}
