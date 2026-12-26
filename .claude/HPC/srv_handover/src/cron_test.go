package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 실제 crontab 은 건드리지 않는다. PATH 앞에 파일을 읽고 쓰는 가짜를 둔다.
func TestCron(t *testing.T) {
	v := newEnv(t)
	tab := filepath.Join(v.dir, "tab")
	v.write("bin/crontab", "#!/bin/bash\nif [ \"$1\" = -l ]; then [ -f "+tab+" ] || { echo 'no crontab for root' >&2; exit 1; }; cat "+tab+"; else cat > "+tab+"; fi\n")
	t.Setenv("PATH", filepath.Join(v.dir, "bin")+":"+os.Getenv("PATH"))
	t.Setenv("GOSH_SSH_JUMP", "jumphost")
	old := time.Local
	time.Local = kst
	defer func() { time.Local = old }()
	v.write("srv_handover.conf", "# c\nGOSSH=gossh\nJUMP=\n")

	var out strings.Builder
	must(t, CronInstall(v.cfg, "/opt/x/srv_handover_os8", &out)) // crontab 이 없던 경우
	v.write("tab", "1 2 * * * other # keep\n"+v.read("tab"))
	must(t, CronInstall(v.cfg, "/opt/x/srv_handover_os8", &out)) // 두 번 등록해도 3줄
	want := "1 2 * * * other # keep\n0 8 * * * '/opt/x/srv_handover_os8' check >/dev/null 2>&1 # srv_handover\n0 14 * * * '/opt/x/srv_handover_os8' check >/dev/null 2>&1 # srv_handover\n30 16 * * * '/opt/x/srv_handover_os8' check >/dev/null 2>&1 # srv_handover\n"
	if got := v.read("tab"); got != want {
		t.Fatal(got)
	}
	if got := v.read("srv_handover.conf"); got != "# c\nGOSSH=gossh\nJUMP=jumphost\n" {
		t.Fatalf("%q", got)
	}
	if !strings.Contains(out.String(), "되돌리기: crontab '") {
		t.Fatal(out.String())
	}
	must(t, CronRemove(v.cfg, &out))
	if got := v.read("tab"); got != "1 2 * * * other # keep\n" {
		t.Fatal(got)
	}
	baks, _ := filepath.Glob(filepath.Join(v.cfg.Data, "crontab-*.bak"))
	if len(baks) != 3 {
		t.Fatal(baks)
	}
	// 읽기 실패면 덮어쓰지 않는다
	v.write("bin/crontab", "#!/bin/bash\n[ \"$1\" = -l ] && { echo boom >&2; exit 1; }\necho overwritten > "+tab+"\n")
	if err := CronRemove(v.cfg, &out); err == nil || v.read("tab") != "1 2 * * * other # keep\n" {
		t.Fatal(err)
	}
}
