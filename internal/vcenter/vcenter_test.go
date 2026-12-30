package vcenter

import (
	"reflect"
	"strings"
	"testing"

	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"
)

func TestParseVCenterList(t *testing.T) {
	input := "\uFEFF# header\r\n\r\n192.168.0.50\r\n  # comment\r\n192.168.0.51\r\n192.168.0.50\r\nvc01.local\r\n"
	got, err := ParseVCenterList(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseVCenterList() unexpected error: %v", err)
	}
	want := []string{"192.168.0.50", "192.168.0.51", "vc01.local"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseVCenterList() = %v, want %v", got, want)
	}

	if _, err := ParseVCenterList(strings.NewReader("# only comment\n\n")); err == nil {
		t.Fatalf("expected error on empty vCenter list")
	}
	if _, err := ParseVCenterList(strings.NewReader("192.168.0.50 extra\n")); err == nil {
		t.Fatalf("expected error on multi-token line")
	}
	if _, err := ParseVCenterList(strings.NewReader("192.168.0.50;id\n")); err == nil {
		t.Fatalf("expected error on invalid characters")
	}
}

func TestShortName(t *testing.T) {
	if got := shortName("svr01.example.local"); got != "svr01" {
		t.Fatalf("shortName() = %q, want %q", got, "svr01")
	}
	if got := shortName("svr01"); got != "svr01" {
		t.Fatalf("shortName() = %q, want %q", got, "svr01")
	}
}

func TestExtractVMPathDir(t *testing.T) {
	cases := []struct {
		in      string
		wantDS  string
		wantDir string
		wantOK  bool
	}{
		{"[datastore1] svr01ev01/svr01ev01.vmx", "datastore1", "svr01ev01", true},
		{"[ds with space] folder/sub/svr01ev01.vmx", "ds with space", "folder/sub", true},
		{"[ds1] svr01ev01.vmx", "", "", false},
		{"invalid", "", "", false},
	}
	for _, tc := range cases {
		ds, dir, ok := extractVMPathDir(tc.in)
		if ok != tc.wantOK || ds != tc.wantDS || dir != tc.wantDir {
			t.Fatalf("extractVMPathDir(%q) = (%q,%q,%v), want (%q,%q,%v)",
				tc.in, ds, dir, ok, tc.wantDS, tc.wantDir, tc.wantOK)
		}
	}
}

func TestMatchHost(t *testing.T) {
	hosts := []mo.HostSystem{
		{ManagedEntity: mo.ManagedEntity{Name: "svr01.dc1.local"}},
		{ManagedEntity: mo.ManagedEntity{Name: "svr02.dc1.local"}},
		{ManagedEntity: mo.ManagedEntity{Name: "svr02.dc2.local"}},
	}

	if h, n := matchHost(hosts, "svr01.dc1.local"); n != 1 || h.Name != "svr01.dc1.local" {
		t.Fatalf("exact match failed: host=%q count=%d", h.Name, n)
	}
	if h, n := matchHost(hosts, "svr01"); n != 1 || h.Name != "svr01.dc1.local" {
		t.Fatalf("short match failed: host=%q count=%d", h.Name, n)
	}
	if _, n := matchHost(hosts, "svr02"); n != 2 {
		t.Fatalf("ambiguous match expected count=2, got %d", n)
	}
	if _, n := matchHost(hosts, "svr99"); n != 0 {
		t.Fatalf("missing match expected count=0, got %d", n)
	}
}

func TestMatchHostAcrossVCs(t *testing.T) {
	vcs := []vcHosts{
		{
			IP: "192.168.0.50",
			Hosts: []mo.HostSystem{
				{ManagedEntity: mo.ManagedEntity{Name: "svr01.dc1.local"}},
				{ManagedEntity: mo.ManagedEntity{Name: "dup01.dc1.local"}},
			},
		},
		{
			IP: "192.168.0.51",
			Hosts: []mo.HostSystem{
				{ManagedEntity: mo.ManagedEntity{Name: "svr02.dc2.local"}},
				{ManagedEntity: mo.ManagedEntity{Name: "dup01.dc2.local"}},
			},
		},
	}

	if idx, h, n := matchHostAcrossVCs(vcs, "svr02"); n != 1 || idx != 1 || h.Name != "svr02.dc2.local" {
		t.Fatalf("expected svr02 on vc[1], got idx=%d host=%q count=%d", idx, h.Name, n)
	}
	if idx, h, n := matchHostAcrossVCs(vcs, "dup01.dc1.local"); n != 1 || idx != 0 || h.Name != "dup01.dc1.local" {
		t.Fatalf("expected exact dup01.dc1.local on vc[0], got idx=%d host=%q count=%d", idx, h.Name, n)
	}
	if _, _, n := matchHostAcrossVCs(vcs, "dup01"); n != 2 {
		t.Fatalf("expected ambiguous dup01 count=2, got %d", n)
	}
	if _, _, n := matchHostAcrossVCs(vcs, "missing01"); n != 0 {
		t.Fatalf("expected missing01 count=0, got %d", n)
	}
}

func TestCheckVMOwnership(t *testing.T) {
	h1 := types.ManagedObjectReference{Type: "HostSystem", Value: "host-1"}
	h2 := types.ManagedObjectReference{Type: "HostSystem", Value: "host-2"}
	names := map[types.ManagedObjectReference]string{
		h1: "svr01.local",
		h2: "svr02.local",
	}

	vmOnH1 := mo.VirtualMachine{Runtime: types.VirtualMachineRuntimeInfo{Host: &h1, ConnectionState: types.VirtualMachineConnectionStateConnected}}
	if err := checkVMOwnership(vmOnH1, h1, names); err != nil {
		t.Fatalf("expected nil error for matching host, got %v", err)
	}

	vmOnH2 := mo.VirtualMachine{Runtime: types.VirtualMachineRuntimeInfo{Host: &h2, ConnectionState: types.VirtualMachineConnectionStateConnected}}
	if err := checkVMOwnership(vmOnH2, h1, names); err == nil || !strings.Contains(err.Error(), "host_mismatch:actual=svr02.local") {
		t.Fatalf("expected host_mismatch error, got %v", err)
	}

	vmOrphan := mo.VirtualMachine{Runtime: types.VirtualMachineRuntimeInfo{ConnectionState: types.VirtualMachineConnectionStateOrphaned}}
	if err := checkVMOwnership(vmOrphan, h1, names); err != nil {
		t.Fatalf("expected orphaned VM allowed, got %v", err)
	}

	vmInacc := mo.VirtualMachine{Runtime: types.VirtualMachineRuntimeInfo{ConnectionState: types.VirtualMachineConnectionStateInaccessible}}
	if err := checkVMOwnership(vmInacc, h1, names); err != nil {
		t.Fatalf("expected inaccessible VM allowed, got %v", err)
	}

	vmUnknown := mo.VirtualMachine{Runtime: types.VirtualMachineRuntimeInfo{ConnectionState: types.VirtualMachineConnectionStateDisconnected}}
	if err := checkVMOwnership(vmUnknown, h1, names); err == nil || !strings.Contains(err.Error(), "unknown_host_owner") {
		t.Fatalf("expected unknown_host_owner error, got %v", err)
	}
}
