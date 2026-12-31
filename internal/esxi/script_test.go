package esxi

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseGetAllVMs(t *testing.T) {
	lines := []string{
		"Vmid   Name        File                                        Guest OS       Version   Annotation",
		"12     svr01ev01   [datastore 1] svr01ev01/svr01ev01.vmx       rhel8_64Guest  vmx-19    [note]",
		"15     svr01ev02   [ds2] folder/svr01ev02/svr01ev02.vmx        rhel8_64Guest  vmx-19",
		"Skipping invalid VM '18'",
	}

	got := ParseGetAllVMs(lines)
	if len(got) != 2 {
		t.Fatalf("expected 2 entries, got %d: %+v", len(got), got)
	}
	if got[0].VMID != "12" || got[0].Name != "svr01ev01" || got[0].DSName != "datastore 1" || got[0].RelDir != "svr01ev01" || got[0].VMDir != "/vmfs/volumes/datastore 1/svr01ev01" {
		t.Fatalf("unexpected entry[0]: %+v", got[0])
	}
	if got[1].VMID != "15" || got[1].Name != "svr01ev02" || got[1].DSName != "ds2" || got[1].RelDir != "folder/svr01ev02" || got[1].VMDir != "/vmfs/volumes/ds2/folder/svr01ev02" {
		t.Fatalf("unexpected entry[1]: %+v", got[1])
	}

	if _, ok := FindVMByName(got, "svr01ev0"); ok {
		t.Fatalf("FindVMByName must require exact match")
	}
	if e, ok := FindVMByName(got, "svr01ev01"); !ok || e.VMID != "12" {
		t.Fatalf("FindVMByName exact match failed: %+v %v", e, ok)
	}
}

func TestFindWorldID(t *testing.T) {
	lines := []string{
		"svr01ev01",
		"   World ID: 111111",
		"   Process ID: 0",
		"   Display Name: svr01ev01",
		"svr01ev02",
		"   World ID: 222222",
		"   Display Name: svr01ev02",
	}
	if got := FindWorldID(lines, "svr01ev02"); got != "222222" {
		t.Fatalf("FindWorldID(svr01ev02) = %q, want 222222", got)
	}
	if got := FindWorldID(lines, "svr01ev0"); got != "" {
		t.Fatalf("FindWorldID prefix should not match, got %q", got)
	}
}

func TestParsePowerState(t *testing.T) {
	if got := ParsePowerState([]string{"Retrieved runtime info", "Powered on"}); got != "powered_on" {
		t.Fatalf("got %q", got)
	}
	if got := ParsePowerState([]string{"Retrieved runtime info", "Powered off"}); got != "powered_off" {
		t.Fatalf("got %q", got)
	}
	if got := ParsePowerState([]string{"Suspended"}); got != "suspended" {
		t.Fatalf("got %q", got)
	}
	if got := ParsePowerState([]string{"err"}); got != "unknown" {
		t.Fatalf("got %q", got)
	}
}

func TestParseRCAndMessage(t *testing.T) {
	rc, found, msg := ParseRCAndMessage([]string{"err|line1", "line2", "RC|1"})
	if !found || rc != 1 || msg != "err line1 line2" {
		t.Fatalf("got rc=%d found=%v msg=%q", rc, found, msg)
	}
	rc, found, msg = ParseRCAndMessage([]string{"RC|0"})
	if !found || rc != 0 || msg != "" {
		t.Fatalf("got rc=%d found=%v msg=%q", rc, found, msg)
	}
}

func TestParseDirEntries(t *testing.T) {
	got := ParseDirEntries([]string{
		"noise",
		"DIR|/vmfs/volumes/ds1/svr01ev01|/vmfs/volumes/63aa-bb/svr01ev01",
	})
	want := []DirEntry{{
		Path: "/vmfs/volumes/ds1/svr01ev01",
		Real: "/vmfs/volumes/63aa-bb/svr01ev01",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSafetyAndSymlinkReference(t *testing.T) {
	if !IsSafeVMDir("/vmfs/volumes/datastore 1/svr01ev01") {
		t.Fatalf("expected valid VM dir")
	}
	for _, bad := range []string{
		"/vmfs/volumes/ds1",
		"/vmfs/volumes/ds1/",
		"/vmfs/volumes/ds1/../other",
		"/tmp/svr01ev01",
		"/",
	} {
		if IsSafeVMDir(bad) {
			t.Fatalf("IsSafeVMDir(%q) should be false", bad)
		}
	}

	entries := []VMEntry{{
		Name:   "other_vm",
		DSName: "datastore1",
		RelDir: "svr01ev01",
		VMDir:  "/vmfs/volumes/datastore1/svr01ev01",
	}}
	realByDS := map[string]string{"datastore1": "/vmfs/volumes/63aa-bb"}
	if !IsDirReferenced("/vmfs/volumes/63aa-bb/svr01ev01", "/vmfs/volumes/63aa-bb/svr01ev01", entries, realByDS) {
		t.Fatalf("expected symlinked datastore dir to be detected as referenced")
	}
	if IsDirReferenced("/vmfs/volumes/ds2/svr01ev02", "/vmfs/volumes/99cc-dd/svr01ev02", entries, realByDS) {
		t.Fatalf("expected unrelated dir not to be referenced")
	}
}

func TestTinyCommandsAreShort(t *testing.T) {
	cmds := []string{
		CmdGetAllVMs(),
		CmdPowerGetState("12"),
		CmdPowerOff("12"),
		CmdDestroy("12"),
		CmdUnregister("12"),
		CmdProcessList(),
		CmdProcessKill("998877", "hard"),
		CmdListVMDirs("svr01ev01"),
		CmdStatPath("/vmfs/volumes/datastore 1/svr01ev01"),
		CmdRemoveDir("/vmfs/volumes/datastore 1/svr01ev01"),
		CmdReadlinkDS("datastore 1"),
	}
	for _, c := range cmds {
		if len(c) > 256 {
			t.Fatalf("command too long (%d bytes): %q", len(c), c)
		}
		if strings.Contains(c, "\n") {
			t.Fatalf("command must be single-line: %q", c)
		}
	}
	if got := ShellQuote("a'b"); got != `'a'\''b'` {
		t.Fatalf("ShellQuote = %q", got)
	}
}
