package gossh

import (
	"context"
	"fmt"
	"os"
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
	for i := 0; i < len(args); i++ {
		if args[i] == "-script" {
			sawScript = true
		} else if args[i] == "-w" && i+1 < len(args) {
			hostFile = args[i+1]
			i++
		}
	}
	if !sawScript || hostFile == "" {
		fmt.Fprintln(os.Stderr, "missing -script or -w")
		os.Exit(2)
	}

	data, err := os.ReadFile(hostFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read hostfile: %v\n", err)
		os.Exit(2)
	}
	host := strings.TrimSpace(string(data))

	switch host {
	case "svr01":
		fmt.Printf("%s: VMRES|svr01ev01|DELETED|verified_clean\n", host)
		fmt.Printf("%s: VMRES|svr01ev02|DELETED|verified_clean\n", host)
	case "svr02":
		_ = os.WriteFile(hostFile+"_res_off", []byte(host+"\n"), 0600)
	case "svr03":
		_ = os.WriteFile(hostFile+"_res_refsed", []byte(host+"\n"), 0600)
	case "svr04":
		fmt.Printf("\x1b[32m%s: raw error without marker\x1b[0m\n", host)
	default:
		fmt.Printf("%s: VMRES|unknown|FAIL|unexpected_host\n", host)
	}
	os.Exit(0)
}

func TestRunAllWithMockGossh(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable(): %v", err)
	}

	t.Setenv("GO_WANT_HELPER_GOSSH", "1")
	targets := []list.HostTarget{
		{Host: "svr01", VMs: []string{"svr01ev01", "svr01ev02"}},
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
			ErrorText: "svr04: raw error without marker",
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("RunAll() mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}
