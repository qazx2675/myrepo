package kspart

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// localRunner 는 스크립트를 이 컴퓨터의 bash 로 실행한다. /user/ 는 root 아래로 돌려서 /user 가 없어도 된다.
type localRunner struct {
	root   string
	calls  int
	inject string // 함수 정의 뒤에 넣을 셸 줄(고장 흉내)
	after  func(n int, out []byte) ([]byte, error)
}

func (r *localRunner) Run(ctx context.Context, script string) ([]byte, error) {
	r.calls++
	if r.root != "" {
		script = strings.ReplaceAll(script, " '/user/", " '"+r.root+"/user/")
		// used 의 첫 값은 경로가 아니라 파일 안에서 찾을 글이다.
		script = strings.ReplaceAll(script, "used '"+r.root+"/user/", "used '/user/")
	}
	script = strings.Replace(script, "say BEGIN\n", r.inject+"\nsay BEGIN\n", 1)
	cmd := exec.CommandContext(ctx, "bash", "--noprofile", "--norc", "-s")
	cmd.Stdin = strings.NewReader(script)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	out, err := cmd.Output()
	if err != nil && errb.Len() > 0 {
		err = fmt.Errorf("%w: %s", err, errb.String())
	}
	out = append([]byte("로그인 스크립트가 찍은 글\n줄바꿈 없는 글"), out...)
	if r.after != nil {
		return r.after(r.calls, out)
	}
	return out, err
}

// lab 은 가짜 TFTP 폴더와 kickstart 폴더다.
type lab struct {
	t        *testing.T
	c        *Client
	r        *localRunner // ssh 시험이면 nil
	root     string       // 실제 파일 위치 = root + 경로
	dir      string       // /user/...
	tftp     string
	ksA, ksB string
}

func newLab(t *testing.T) *lab {
	r := &localRunner{root: t.TempDir()}
	l := &lab{t: t, r: r, root: r.root, dir: "/user/ks", tftp: filepath.Join(t.TempDir(), "tftp")}
	if err := os.MkdirAll(l.root+l.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	l.fill(r)
	return l
}

func (l *lab) fill(r Runner) {
	l.t.Helper()
	var err error
	if l.c, err = NewClient(r, l.tftp); err != nil {
		l.t.Fatal(err)
	}
	if err := os.MkdirAll(l.tftp+"/pxelinux.cfg", 0o755); err != nil {
		l.t.Fatal(err)
	}
	l.ksA, l.ksB = l.dir+"/a.cfg", l.dir+"/b.cfg"
	l.put(l.root+l.ksA, ksOrig, 0o640)
	l.put(l.root+l.ksB, strings.Replace(ksOrig, "text\n", "text\n# b\n", 1), 0o644)
	if os.Geteuid() == 0 {
		if err := os.Chown(l.root+l.ksA, 1234, 2345); err != nil {
			l.t.Fatal(err)
		}
	}
	l.put(l.uefi(11), grubFor(l.ksA), 0o604)
	l.put(l.legacy(11), appendFor(l.ksA), 0o644)
	l.put(l.legacy(12), appendFor(l.ksA), 0o644)
	l.put(l.uefi(13), grubFor(l.ksA), 0o644)
	l.put(l.legacy(13), appendFor(l.ksB), 0o644)
	l.put(l.legacy(15), appendFor(l.ksA)+appendFor(l.ksB), 0o644)
	if err := os.Symlink(l.legacy(12), l.legacy(16)); err != nil {
		l.t.Fatal(err)
	}
}

func grubFor(ks string) string {
	return "set timeout=5\n# ks=" + ks + "\nmenuentry 'r8' {\n  linuxefi vmlinuz inst.ks=nfs:192.0.2.1:" + ks + " ip=dhcp\n  initrdefi initrd.img\n}\n"
}

func appendFor(ks string) string {
	return "label r8\n  kernel vmlinuz\n  append initrd=initrd.img ks=nfs:192.0.2.1:" + ks + "\n"
}

func ip(n int) string { return fmt.Sprintf("192.0.2.%d", n) }

func (l *lab) uefi(n int) string   { return fmt.Sprintf("%s/grub.cfg-C00002%02X", l.tftp, n) }
func (l *lab) legacy(n int) string { return fmt.Sprintf("%s/pxelinux.cfg/C00002%02X", l.tftp, n) }

func (l *lab) put(p, s string, mode os.FileMode) {
	l.t.Helper()
	if err := os.WriteFile(p, []byte(s), mode); err != nil {
		l.t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lab) get(p string) string {
	l.t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		l.t.Fatal(err)
	}
	return string(b)
}

// snap 은 모든 파일의 내용이다.
func (l *lab) snap() map[string]string {
	l.t.Helper()
	m := map[string]string{}
	for _, d := range []string{l.root + l.dir, l.tftp} {
		err := filepath.Walk(d, func(p string, fi os.FileInfo, err error) error {
			if err == nil && fi.Mode().IsRegular() {
				m[p] = l.get(p)
			}
			return err
		})
		if err != nil {
			l.t.Fatal(err)
		}
	}
	return m
}

func (l *lab) same(want map[string]string) {
	l.t.Helper()
	got := l.snap()
	for p, s := range got {
		if want[p] != s {
			l.t.Errorf("바뀌었거나 생긴 파일: %s", p)
		}
	}
	for p := range want {
		if _, ok := got[p]; !ok {
			l.t.Errorf("없어진 파일: %s", p)
		}
	}
}

func (l *lab) sameMeta(a, b string) {
	l.t.Helper()
	fa, err := os.Stat(a)
	fb, err2 := os.Stat(b)
	if err != nil || err2 != nil {
		l.t.Fatal(err, err2)
	}
	sa, sb := fa.Sys().(*syscall.Stat_t), fb.Sys().(*syscall.Stat_t)
	if sa.Mode != sb.Mode || sa.Uid != sb.Uid || sa.Gid != sb.Gid {
		l.t.Errorf("권한·소유자가 다르다: %s, %s", a, b)
	}
}

func (l *lab) scan(hs ...Host) *Scan {
	l.t.Helper()
	s, err := l.c.Scan(context.Background(), hs)
	if err != nil {
		l.t.Fatal(err)
	}
	return s
}

// edits 는 원본에서 / 크기만 바꾼다.
func (l *lab) edits(s *Scan, rootMiB int64, tags ...string) map[string]GroupEdit {
	m := map[string]GroupEdit{}
	for _, tag := range tags {
		parts := append([]Part(nil), s.Kickstarts[l.ksA].Parts...)
		for i := range parts {
			if parts[i].Mount == "/" {
				parts[i].SizeMiB = rootMiB
			}
		}
		m[tag] = GroupEdit{Layout: Layout{Parts: parts}, Modules: []string{"nouveau"}}
	}
	return m
}

func (l *lab) preview(s *Scan, rootMiB int64, sel ...string) *Plan {
	l.t.Helper()
	p, err := l.c.Preview(context.Background(), s, sel, l.edits(s, rootMiB, "", "A", "B"))
	if err != nil {
		l.t.Fatal(err)
	}
	return p
}

func statuses(fs []FileResult) string {
	var s []string
	for _, f := range fs {
		s = append(s, f.Status.String())
	}
	return strings.Join(s, ",")
}

// scenario 는 스캔, 미리보기, 적용, 다시 적용, 되돌리기를 차례로 한다. ssh 시험도 같은 것을 쓴다.
func (l *lab) scenario() {
	t, ctx := l.t, context.Background()
	orig := l.snap()
	hs := []Host{{ip(11), "A"}, {ip(12), "A"}, {ip(13), "B"}, {ip(14), ""}, {ip(15), ""}, {ip(16), ""}, {"no-such-host.invalid", ""}}
	s := l.scan(hs...)
	for i, want := range []string{"", "", "", "PXE 파일이 없습니다", "두 가지", "심볼릭", "IP 를 찾지"} {
		if r := s.Hosts[i].Reason; !strings.Contains(r, want) || (want == "") != (r == "") {
			t.Errorf("%s: Reason = %q, want %q", hs[i].Name, r, want)
		}
	}
	if h := s.Hosts[0]; h.Hex != "C000020B" || h.IP != ip(11) || !h.Files[0].Exists || h.Files[1].Original != l.ksA {
		t.Errorf("스캔 = %+v", h)
	}
	g, err := s.Groups([]string{ip(11), ip(12), ip(13)})
	if err != nil || len(g) != 2 || len(g[0].Hosts) != 2 || len(g[0].Originals) != 1 || len(g[1].Originals) != 2 {
		t.Fatalf("Groups = %+v, %v", g, err)
	}

	p := l.preview(s, 40960, ip(11), ip(12), ip(13))
	l.same(orig) // 여기까지는 읽기만 한다
	copyA, copyB1, copyB2 := l.dir+"/a_"+ip(11)+".cfg", l.dir+"/a_"+ip(13)+".cfg", l.dir+"/b_"+ip(13)+".cfg"
	if len(p.Copies) != 3 || p.Copies[0].Dest != copyA || p.Copies[1].Dest != copyB1 || p.Copies[2].Dest != copyB2 || len(p.Files) != 5 || p.NeedOverwrite() {
		t.Fatalf("Plan = %+v", p)
	}
	r, err := l.c.Apply(ctx, p, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := statuses(append(r.Copies, r.Files...)); got != strings.Repeat("바뀜,", 7)+"바뀜" {
		t.Errorf("결과 = %s", got)
	}
	now := l.snap()
	for f, s := range orig { // 원본 kickstart 는 그대로, PXE 파일은 백업이 있다
		if strings.HasPrefix(f, l.root+l.dir) && now[f] != s {
			t.Errorf("원본이 바뀌었다: %s", f)
		}
	}
	for _, f := range r.Files {
		if now[f.Backup] != orig[f.Path] || now[f.Path] == orig[f.Path] {
			t.Errorf("백업이 다르다: %+v", f)
		}
		l.sameMeta(f.Backup, f.Path)
	}
	if len(r.RestoreCommands()) != 5 || len(now) != len(orig)+8 {
		t.Errorf("파일 수 %d -> %d, 되돌리기 %v", len(orig), len(now), r.RestoreCommands())
	}
	a := now[l.root+copyA]
	if !strings.HasPrefix(a, "# kspart: source="+l.ksA+"\n") || !strings.Contains(a, "--size=40960") {
		t.Errorf("사본 =\n%s", a)
	}
	l.sameMeta(l.root+l.ksA, l.root+copyA)
	if u := now[l.uefi(11)]; !strings.Contains(u, copyA+" modprobe.blacklist=nouveau") || !strings.Contains(u, "# ks="+l.ksA+"\n") {
		t.Errorf("UEFI =\n%s", u)
	}
	if !strings.Contains(now[l.uefi(13)], copyB1) || !strings.Contains(now[l.legacy(13)], copyB2) {
		t.Error("원본이 다른 두 파일이 각자의 사본을 가리키지 않는다")
	}

	// 다시: 11 만 고르면 같은 사본을 덮어쓰고, 그 사본을 쓰는 12 를 알려야 한다.
	s = l.scan(hs[:3]...)
	if f := s.Hosts[0].Files[0]; f.Kickstart != copyA || f.Original != l.ksA {
		t.Fatalf("다시 스캔 = %+v", f)
	}
	p = l.preview(s, 51200, ip(11))
	if !p.NeedOverwrite() || len(p.Copies[0].Affected) != 2 || p.Copies[0].Affected[0] != (Affected{l.legacy(12), ip(12)}) ||
		p.Copies[0].Affected[1] != (Affected{l.legacy(16), ""}) { // 16 은 12 의 링크이고 이번 스캔에 없다
		t.Fatalf("덮어쓰기 = %+v", p.Copies)
	}
	if r, err := l.c.Apply(ctx, p, false); err == nil || r != nil {
		t.Error("확인 없이 사본을 덮어썼다")
	}
	l.same(now)
	r, err = l.c.Apply(ctx, p, true)
	if err != nil {
		t.Fatal(err)
	}
	if statuses(r.Copies) != "바뀜" || statuses(r.Files) != "이미 같음,이미 같음" || l.get(l.root+r.Copies[0].Backup) != a {
		t.Errorf("덮어쓰기 결과 = %+v", r)
	}

	// 되돌리기
	bs, err := l.c.ListBackups(ctx)
	if err != nil || len(bs) != 5 {
		t.Fatalf("백업 = %+v, %v", bs, err)
	}
	var sel []Backup
	for _, b := range bs {
		if b.IP == ip(11) {
			sel = append(sel, b)
		}
	}
	if err := os.Remove(l.legacy(11)); err != nil { // PXE 파일이 없어졌어도 되돌린다
		t.Fatal(err)
	}
	rp, err := l.c.PreviewRestore(ctx, sel)
	if err != nil || len(rp.Files) != 2 || len(rp.Files[0].Diff) == 0 {
		t.Fatalf("PreviewRestore = %+v, %v", rp, err)
	}
	r, err = l.c.Restore(ctx, rp)
	if err != nil || statuses(r.Files) != "바뀜,바뀜" {
		t.Fatalf("Restore = %+v, %v", r, err)
	}
	for _, f := range []string{l.uefi(11), l.legacy(11)} {
		if l.get(f) != orig[f] {
			t.Errorf("되돌리지 못했다: %s", f)
		}
	}
	for f := range l.snap() {
		if strings.Contains(f, ".tmp.") {
			t.Errorf("임시 파일이 남았다: %s", f)
		}
	}
}

func TestScenario(t *testing.T) { newLab(t).scenario() }

func TestScanCallCount(t *testing.T) {
	l := newLab(t)
	l.scan(Host{ip(11), ""}, Host{ip(12), ""}, Host{ip(13), ""})
	if l.r.calls > 4 {
		t.Errorf("접속 %d번", l.r.calls)
	}
}

func TestScanSameIP(t *testing.T) {
	l := newLab(t)
	l.r.inject = "getent() { echo '192.0.2.11 STREAM x'; }"
	s := l.scan(Host{"n1", ""}, Host{"n2", ""})
	if s.Hosts[0].OK() || s.Hosts[1].OK() {
		t.Errorf("IP 가 같은 호스트를 받았다: %+v", s.Hosts)
	}
}

func TestScanGethostip(t *testing.T) {
	l := newLab(t)
	l.r.inject = "type() { return 0; }; gethostip() { [ \"$1 $2\" = '-x n1' ] && echo C000020C; }; getent() { echo '192.0.2.12 STREAM n1'; echo '192.0.2.99 STREAM'; }"
	h := l.scan(Host{"n1", ""}).Hosts[0]
	if h.IP != ip(12) || !h.OK() || len(h.Warnings) != 1 {
		t.Errorf("gethostip = %+v", h)
	}
}

func TestScanSourceProblems(t *testing.T) {
	l := newLab(t)
	l.put(l.legacy(17), appendFor(l.dir+"/gone.cfg"), 0o644)
	l.put(l.root+l.dir+"/c1.cfg", "# kspart: source="+l.dir+"/c2.cfg\n"+ksOrig, 0o644)
	l.put(l.root+l.dir+"/c2.cfg", "# kspart: source="+l.ksA+"\n"+ksOrig, 0o644)
	l.put(l.legacy(18), appendFor(l.dir+"/c1.cfg"), 0o644)
	l.put(l.root+l.dir+"/lvm.cfg", ksOrig+"%include /tmp/x\n", 0o644)
	l.put(l.legacy(19), appendFor(l.dir+"/lvm.cfg"), 0o644)
	if err := os.Link(l.legacy(12), l.legacy(20)); err != nil {
		t.Fatal(err)
	}
	s := l.scan(Host{ip(17), ""}, Host{ip(18), ""}, Host{ip(19), ""}, Host{ip(20), ""})
	for i, want := range []string{"파일이 없습니다", "도 kspart 사본", "lvm.cfg", "하드링크"} {
		if !strings.Contains(s.Hosts[i].Reason, want) {
			t.Errorf("Reason = %q, want %q", s.Hosts[i].Reason, want)
		}
	}
}

// 사본 이름에 사람이 만든 파일이 있으면 확인을 받아도 쓰지 않는다.
func TestPreviewKeepsForeignFile(t *testing.T) {
	for name, body := range map[string]string{
		"머리 주석 없음": ksOrig,
		"다른 원본":    "# kspart: source=/user/ks/b.cfg\n" + ksOrig,
	} {
		l := newLab(t)
		l.put(l.root+l.dir+"/a_"+ip(11)+".cfg", body, 0o644)
		s := l.scan(Host{ip(11), "A"}, Host{ip(12), "A"}, Host{ip(13), "B"})
		p := l.preview(s, 40960, ip(11), ip(12), ip(13))
		if len(p.Skipped) != 2 || len(p.Files) != 2 || len(p.Copies) != 2 {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

func TestApplyStopsWhenChanged(t *testing.T) {
	for name, victim := range map[string]func(l *lab) string{
		"PXE":       func(l *lab) string { return l.legacy(12) },
		"kickstart": func(l *lab) string { return l.root + l.ksA },
		"사본 이름":     func(l *lab) string { return l.root + l.dir + "/a_" + ip(11) + ".cfg" },
	} {
		l := newLab(t)
		p := l.preview(l.scan(Host{ip(11), "A"}, Host{ip(12), "A"}), 40960, ip(11), ip(12))
		l.put(victim(l), "다른 작업이 씀\n", 0o644)
		before := l.snap()
		r, err := l.c.Apply(context.Background(), p, false)
		if err == nil || r == nil || r.Uncertain {
			t.Errorf("%s: %+v, %v", name, r, err)
		}
		l.same(before)
	}
}

func TestApplyPartial(t *testing.T) {
	l := newLab(t)
	p := l.preview(l.scan(Host{ip(11), "A"}, Host{ip(12), "A"}), 40960, ip(11), ip(12))
	// 세 PXE 파일 중 두 번째에서 실패한다.
	l.r.inject = "mv() { case ${!#} in */pxelinux.cfg/C000020B) echo '디스크 고장' >&2; return 1;; esac; command mv \"$@\"; }"
	old := l.get(l.legacy(11))
	r, err := l.c.Apply(context.Background(), p, false)
	if err == nil || !strings.Contains(err.Error(), "디스크 고장") || !strings.Contains(err.Error(), "C000020B") {
		t.Fatalf("err = %v", err)
	}
	if statuses(r.Copies) != "바뀜" || statuses(r.Files) != "바뀜,바뀌지 않음,바뀌지 않음" {
		t.Errorf("결과 = %+v", r)
	}
	if l.get(l.legacy(11)) != old || len(r.RestoreCommands()) != 1 {
		t.Errorf("되돌리기 = %v", r.RestoreCommands())
	}
	for f := range l.snap() {
		if strings.Contains(f, ".tmp.") {
			t.Errorf("임시 파일이 남았다: %s", f)
		}
	}
}

// 사본이 다 만들어지지 않으면 PXE 파일은 건드리지 않는다.
func TestApplyCopyFailure(t *testing.T) {
	l := newLab(t)
	p := l.preview(l.scan(Host{ip(13), "B"}), 40960, ip(13))
	l.r.inject = "base64() { if [ \"$1\" = -d ] && [ -e '" + l.root + l.dir + "/a_" + ip(13) + ".cfg' ]; then head -c 10; else command base64 \"$@\"; fi; }"
	r, err := l.c.Apply(context.Background(), p, false)
	if err == nil || statuses(r.Copies) != "바뀜,바뀌지 않음" || statuses(r.Files) != "바뀌지 않음,바뀌지 않음" {
		t.Errorf("%+v, %v", r, err)
	}
}

// 답이 끊기면 성공이라고 하지 않고, 다시 읽은 실제 상태를 알린다.
func TestApplyLostConnection(t *testing.T) {
	l := newLab(t)
	p := l.preview(l.scan(Host{ip(12), "A"}), 40960, ip(12))
	base := l.r.calls
	l.r.after = func(n int, out []byte) ([]byte, error) {
		switch n {
		case base + 2: // PXE 단계의 마지막 답이 없어짐
			return out[:bytes.LastIndex(out, []byte("kspart-"))], errors.New("끊김")
		}
		return out, nil
	}
	r, err := l.c.Apply(context.Background(), p, false)
	if err == nil || !r.Uncertain || statuses(r.Files) != "바뀜" || r.Files[0].Backup == "" {
		t.Errorf("%+v, %v", r, err)
	}
	// 확인도 못 하면 모른다고 한다.
	l = newLab(t)
	p = l.preview(l.scan(Host{ip(12), "A"}), 40960, ip(12))
	l.r.after = func(int, []byte) ([]byte, error) { return nil, errors.New("끊김") }
	r, err = l.c.Apply(context.Background(), p, false)
	if err == nil || statuses(r.Files) != "확인 못 함" {
		t.Errorf("%+v, %v", r, err)
	}
}

// 스크립트가 중간에 잘리면 아무것도 실행되지 않는다.
func TestTruncatedScript(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("bash", "-s")
	cmd.Stdin = strings.NewReader("N=x\n" + prelude + "touch " + dir + "/ran\n")
	out, _ := cmd.CombinedOutput()
	if _, err := os.Stat(dir + "/ran"); err == nil || strings.Contains(string(out), "BEGIN") {
		t.Errorf("잘린 스크립트가 실행됐다: %s", out)
	}
}

func TestBackupNeverClobbered(t *testing.T) {
	l := newLab(t)
	// 첫 시각에 이미 백업이 있으면 다음 시각을 쓴다.
	l.r.inject = "date() { if [ -e '" + l.tftp + "/second' ]; then echo 20260102030406; else : > '" + l.tftp + "/second'; echo 20260102030405; fi; }"
	l.put(l.legacy(12)+".bak-20260102030405", "옛 백업", 0o600)
	p := l.preview(l.scan(Host{ip(12), "A"}), 40960, ip(12))
	r, err := l.c.Apply(context.Background(), p, false)
	if err != nil || r.Files[0].Backup != l.legacy(12)+".bak-20260102030406" {
		t.Errorf("%+v, %v", r, err)
	}
	eq(t, l.get(l.legacy(12)+".bak-20260102030405"), "옛 백업")
}

func TestRestoreRefuses(t *testing.T) {
	l := newLab(t)
	for _, p := range []string{l.ksA, l.legacy(12), l.tftp + "/../x/grub.cfg-C000020C.bak-20260102030405",
		l.tftp + "/grub.cfg-C000020C.bak-20261302030405", l.tftp + "/grub.cfg-C000020C.bak-20260102030405;id"} {
		if _, err := l.c.PreviewRestore(context.Background(), []Backup{{Path: p}}); err == nil {
			t.Errorf("받았다: %q", p)
		}
	}
	if l.r.calls != 0 {
		t.Error("나쁜 경로로 접속했다")
	}
	b := l.legacy(12) + ".bak-20260102030405"
	l.put(b, "x\n", 0o644)
	rp, err := l.c.PreviewRestore(context.Background(), []Backup{{Path: b}})
	if err != nil {
		t.Fatal(err)
	}
	l.put(l.legacy(12), "다른 작업이 씀\n", 0o644)
	if r, err := l.c.Restore(context.Background(), rp); err == nil || statuses(r.Files) != "예상과 다른 내용" {
		t.Errorf("%+v, %v", r, err)
	}
	eq(t, l.get(l.legacy(12)), "다른 작업이 씀\n")
}

func TestBadInputNeverConnects(t *testing.T) {
	for _, s := range []string{"", "-oProxyCommand=id", "a b", "a;id", "root@a", "a\nb", "a'b"} {
		if _, err := NewSSH(s); err == nil {
			t.Errorf("서버 %q 를 받았다", s)
		}
	}
	if _, err := Servers("pxe01,-oProxyCommand=id"); err == nil {
		t.Error("나쁜 서버 목록을 받았다")
	}
	if s, err := Servers(" pxe01, ,pxe02 "); err != nil || strings.Join(s, "|") != "pxe01|pxe02" {
		t.Errorf("Servers = %q, %v", s, err)
	}
	for _, p := range []string{"tftp", "-x", "/", "/a b", "/a/../b", "/a;id", "/a'b", "/a\nb", "/$(id)"} {
		if _, err := TFTPRoot(p); err == nil {
			t.Errorf("TFTP %q 를 받았다", p)
		}
	}
	if p, err := TFTPRoot("/srv/tftp/"); err != nil || p != "/srv/tftp" {
		t.Errorf("TFTPRoot = %q, %v", p, err)
	}
	r := &localRunner{}
	c, err := NewClient(r, "")
	if err != nil || c.tftp != DefaultTFTP {
		t.Fatal(c, err)
	}
	for _, h := range []string{"-x", "a;id", "a'b", "$(id)"} {
		if _, err := c.Scan(context.Background(), []Host{{h, ""}}); err == nil {
			t.Errorf("호스트 %q 를 받았다", h)
		}
	}
	if _, err := c.read(context.Background(), []string{"/etc/passwd"}); err == nil {
		t.Error("TFTP, /user 밖의 파일을 읽었다")
	}
	if r.calls != 0 {
		t.Error("나쁜 값으로 접속했다")
	}
}

func TestSSHArgs(t *testing.T) {
	t.Setenv("GOSH_SSH_JUMP", "")
	s, err := NewSSH("pxe01")
	if err != nil {
		t.Fatal(err)
	}
	a := strings.Join(s.route(), " ")
	if !strings.Contains(a, "-o BatchMode=yes -o ConnectTimeout=10 ") || !strings.HasSuffix(a, " root@pxe01 bash --noprofile --norc -s") || s.Notice() != "" {
		t.Errorf("ssh %s", a)
	}
}

// needSSH 는 묻지 않고 되는 ssh root@localhost 가 있을 때만 시험한다.
func needSSH(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root 가 아니다")
	}
	if err := exec.Command("ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "root@localhost", "true").Run(); err != nil {
		t.Skipf("ssh root@localhost 가 되지 않는다: %v", err)
	}
}

// 실제 ssh 와 실제 /user 로 처음부터 끝까지 한다. 자기 폴더 하나만 만들고 그것만 지운다.
func TestE2ESSH(t *testing.T) {
	needSSH(t)
	list := func() string {
		es, err := os.ReadDir("/user")
		if err != nil {
			t.Skipf("/user 가 없다: %v", err)
		}
		var s []string
		for _, e := range es {
			s = append(s, e.Name())
		}
		return strings.Join(s, "\n")
	}
	before := list()
	dir := fmt.Sprintf("/user/kspart-e2e-%d-%d", os.Getpid(), time.Now().UnixNano())
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Skipf("/user 에 폴더를 만들 수 없다: %v", err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
		if after := list(); after != before {
			t.Errorf("/user 가 달라졌다:\n%s\n->\n%s", before, after)
		}
	}()
	t.Setenv("GOSH_SSH_JUMP", "")
	s, err := NewSSH("localhost")
	if err != nil {
		t.Fatal(err)
	}
	l := &lab{t: t, dir: dir + "/ks", tftp: dir + "/tftp"}
	if err := os.Mkdir(l.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	l.fill(s)
	l.scenario()
}

// 직접 닿지 않으면(가짜 ping 이 실패) 실제 ssh -J 로 자식 프로세스에서 접속한다.
func TestE2EJump(t *testing.T) {
	needSSH(t)
	bin := t.TempDir()
	if err := os.WriteFile(bin+"/ping", []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("GOSH_SSH_JUMP", "127.0.0.1")
	s, err := NewSSH("localhost")
	if err != nil {
		t.Fatal(err)
	}
	out, err := s.Run(context.Background(), "echo \"jump $SSH_CLIENT\"; exit 0\n")
	if err != nil || !strings.Contains(string(out), "jump ") {
		t.Errorf("%q, %v", out, err)
	}
	if s.args[0] != "-J" || !strings.Contains(s.Notice(), "127.0.0.1 경유") {
		t.Errorf("경유하지 않았다: %q, %q", s.args, s.Notice())
	}
}

// 취소하면 ssh 와 그 자식이 파이프를 잡고 있어도 바로 돌아온다. 접속 실패는 까닭을 알린다.
func TestSSHCancelAndFailure(t *testing.T) {
	bin := t.TempDir()
	fake := func(body string) {
		if err := os.WriteFile(bin+"/ssh", []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("GOSH_SSH_JUMP", "")
	s, _ := NewSSH("pxe01")
	fake("sleep 30 & sleep 30\n")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := s.Run(ctx, "x"); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 10*time.Second {
		t.Errorf("err = %v, %v", err, time.Since(start))
	}
	fake("(: < /dev/tty) 2>/dev/null && echo TTY >&2\nprintf 'Permission \\033[2Jdenied\\n' >&2; exit 255\n")
	_, err := s.Run(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "접속 실패: Permission [2Jdenied") {
		t.Errorf("err = %v", err)
	}
}
