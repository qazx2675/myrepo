package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ldap-automation/internal/config"
	"ldap-automation/internal/remote"
	"ldap-automation/internal/tui"
)

// importOpts 는 -import-base(표준본 불러오기)의 옵션입니다.
type importOpts struct {
	confPath string
	el8, el7 string // RHEL 8·9 / RHEL 6·7 표준본을 읽을 노드. 하나만 줘도 됩니다
	root     string // 테스트용 -root (노드에서 이 아래를 읽음)
	remote   remote.Options
	now      func() time.Time // 백업 폴더 이름의 시각 (테스트 주입점)
}

// importFlags 는 -import-base 와 함께 쓸 수 있는 옵션입니다(접속 옵션과 -config, -root).
var importFlags = map[string]bool{
	"import-base": true, "base-el8": true, "base-el7": true, "config": true, "root": true,
	"gossh": true, "u": true, "p": true, "i": true, "P": true, "c": true, "t": true,
}

// checkImportFlags 는 -import-base 의 옵션을 노드에 접속하기 전에 확인합니다. set 은 명령줄에 준 옵션 이름입니다.
func checkImportFlags(on bool, el8, el7 string, set []string) error {
	if !on {
		if el8 != "" || el7 != "" {
			return fmt.Errorf("-base-el8, -base-el7 은 -import-base 와 함께만 쓸 수 있습니다")
		}
		return nil
	}
	for _, name := range set {
		if !importFlags[name] {
			return fmt.Errorf("-import-base 에는 -config, -base-el8, -base-el7, -root 와 접속 옵션(-gossh -u -p -i -P -c -t)만 함께 쓸 수 있습니다: -%s", name)
		}
	}
	if el8 == "" && el7 == "" {
		return fmt.Errorf("-import-base 에는 -base-el8 <RHEL 8·9 노드> 또는 -base-el7 <RHEL 6·7 노드> 가 필요합니다")
	}
	if el8 == el7 {
		return fmt.Errorf("-base-el8 과 -base-el7 에 같은 노드 %q 를 줄 수 없습니다", el8)
	}
	for _, h := range []string{el8, el7} {
		if strings.ContainsAny(h, " \t|/'\"") {
			return fmt.Errorf("노드 이름이 잘못됐습니다: %q", h)
		}
	}
	return nil
}

// baseNode 는 표준본을 읽을 노드 한 대입니다.
type baseNode struct {
	role   string // el8, el7
	host   string
	groups []config.BaseGroup
	read   remote.BaseRead
}

// importNodes 는 노드마다 읽을 묶음을 정합니다. 공통 파일은 el8 노드에서, el8 노드가 없으면 el7 노드에서 읽습니다.
func importNodes(el8, el7 string) []*baseNode {
	group := func(dir string) config.BaseGroup {
		for _, g := range config.BaseGroups {
			if g.Dir == dir {
				return g
			}
		}
		panic("표준본 묶음이 없습니다: " + dir)
	}
	var nodes []*baseNode
	if el8 != "" {
		nodes = append(nodes, &baseNode{role: "el8", host: el8, groups: []config.BaseGroup{group("common"), group("el8")}})
	}
	if el7 != "" {
		n := &baseNode{role: "el7", host: el7, groups: []config.BaseGroup{group("el7")}}
		if el8 == "" {
			n.groups = append([]config.BaseGroup{group("common")}, n.groups...)
		}
		nodes = append(nodes, n)
	}
	return nodes
}

var releaseRe = regexp.MustCompile(`release\s+([0-9]+)`)

// osMajor 는 os-release 의 VERSION_ID(없으면 redhat-release 의 'release N')에서 주 버전을 꺼냅니다. 모르면 0.
func osMajor(versionID, redhatRelease string) int {
	s, _, _ := strings.Cut(strings.TrimSpace(versionID), ".")
	if s == "" {
		if m := releaseRe.FindStringSubmatch(redhatRelease); m != nil {
			s = m[1]
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// osOK 는 노드의 OS 가 그 역할(el8: RHEL 8·9, el7: RHEL 6·7)에 맞는지 봅니다.
func osOK(role string, major int) bool {
	if role == "el8" {
		return major == 8 || major == 9
	}
	return major == 6 || major == 7
}

// readBaseNode 는 gossh 로 노드 한 대의 OS 버전과 파일을 읽습니다(읽기만 하고 바꾸지 않습니다).
// gossh 의 원래 출력(파일 내용 포함)은 화면에 내지 않습니다.
func readBaseNode(n *baseNode, o importOpts) error {
	var paths []string
	for _, g := range n.groups {
		paths = append(paths, g.Paths...)
	}
	hostFile, cleanup, err := remote.WriteHostFile([]string{n.host})
	if err != nil {
		return fmt.Errorf("호스트 목록 임시파일을 만들지 못했습니다: %v", err)
	}
	defer cleanup()
	ro := o.remote
	ro.Monitor = nil
	results, _, runErr := remote.Run(hostFile, remote.BuildBaseReadCommand(paths, o.root), ro)
	for _, r := range results {
		if r.Host == n.host {
			n.read, err = remote.ParseBaseRead(r.Lines)
			return err
		}
	}
	msg := "gossh 응답 없음 (접속하지 못했습니다)"
	if runErr != nil {
		msg += fmt.Sprintf(": %v", runErr)
	}
	return fmt.Errorf("%s", msg)
}

// checkBaseNode 는 노드 한 대를 읽고 OS 가 역할에 맞는지 봅니다. 맞으면 주 버전을 돌려줍니다.
func checkBaseNode(n *baseNode, o importOpts) (int, error) {
	if err := readBaseNode(n, o); err != nil {
		return 0, err
	}
	major := osMajor(n.read.VersionID, n.read.RedhatRelease)
	if !osOK(n.role, major) {
		want := "RHEL 8·9"
		if n.role == "el7" {
			want = "RHEL 6·7"
		}
		return major, fmt.Errorf("%s 노드가 아닙니다 (VERSION_ID=%q, redhat-release=%q)", want, n.read.VersionID, n.read.RedhatRelease)
	}
	return major, nil
}

// convertBaseItems 는 읽은 파일을 모두 표준본으로 바꾸고, 어느 파일에서 나온 bindpw 든 다른 파일에도 남지 않았는지 봅니다.
func convertBaseItems(nodes []*baseNode) []*baseItem {
	var items []*baseItem
	var secrets []string
	for _, n := range nodes {
		for _, g := range n.groups {
			for _, p := range g.Paths {
				it := &baseItem{group: g, path: p}
				items = append(items, it)
				content, ok := n.read.Files[p]
				switch {
				case n.read.Missing[p]:
					it.status = "MISSING"
				case n.read.Unreadable[p] || !ok:
					it.fail("노드에서 읽지 못했습니다")
				default:
					c, err := config.ConvertBase(p, content)
					if err != nil {
						it.fail("%v", err)
						continue
					}
					it.status, it.conv = "SAVED", c
					secrets = append(secrets, c.Secrets...)
				}
			}
		}
	}
	for _, it := range items {
		if it.status != "SAVED" {
			continue
		}
		if err := config.VerifyBase(it.path, it.conv.Body, secrets); err != nil {
			it.fail("%v — 저장하지 않음", err)
		}
	}
	return items
}

// baseItem 은 표준본 파일 하나의 처리 결과입니다.
type baseItem struct {
	group  config.BaseGroup
	path   string
	status string // SAVED, MISSING, FAIL
	reason string
	conv   config.BaseImport
	kept   bool // FAIL 이어도 이전 표준본을 새 폴더에 그대로 두었음
}

func (it *baseItem) fail(format string, args ...interface{}) {
	it.status, it.reason = "FAIL", fmt.Sprintf(format, args...)
}

// line 은 파일 한 줄 결과입니다. 다음 단계(ldap_change.sh)가 읽으므로 형식을 바꾸지 마십시오.
//
//	BASE|<묶음>|<논리 경로>|SAVED|저장 (변수 N개)
//	BASE|<묶음>|<논리 경로>|MISSING|없음 — 노드에 없어 건너뜀
//	BASE|<묶음>|<논리 경로>|FAIL|오류 — <이유>[ — 이전 표준본 유지]
func (it *baseItem) line() string {
	msg := ""
	switch it.status {
	case "SAVED":
		msg = fmt.Sprintf("저장 (변수 %d개)", it.conv.Vars)
	case "MISSING":
		msg = "없음 — 노드에 없어 건너뜀"
	default:
		msg = "오류 — " + it.reason
		if it.kept {
			msg += " — 이전 표준본 유지"
		}
	}
	return fmt.Sprintf("BASE|%s|%s|%s|%s", it.group.Dir, it.path, it.status, msg)
}

// runImportBase 는 운영 노드의 설정 파일을 읽어 <설정 파일 폴더>/base/<묶음>/ 에 표준본으로 저장하고 종료 코드를 돌려줍니다.
// 0: 전부 성공(없는 파일은 성공으로 봄), 1: 일부 또는 전부 실패, 2: 옵션 오류.
// 노드 확인(접속, OS 버전)에 하나라도 실패하면 아무것도 쓰지 않습니다.
// 원래 값(bindpw, uri, binddn)은 출력하지 않습니다.
func runImportBase(o importOpts, w io.Writer) int {
	confDir := filepath.Dir(o.confPath)
	if st, err := os.Stat(confDir); err != nil || !st.IsDir() {
		fmt.Fprintf(os.Stderr, "오류: 설정 파일 폴더가 없습니다: %s\n", confDir)
		return 2
	}
	if o.now == nil {
		o.now = time.Now
	}
	fmt.Fprintf(w, "표준본 불러오기: 저장 위치=%s\n", filepath.Join(confDir, "base"))
	if o.root != "" {
		fmt.Fprintf(w, "경고: -root=%s 로 노드의 실제 /etc 가 아닌 곳에서 읽습니다 (테스트 모드)\n", o.root)
	}

	nodes := importNodes(o.el8, o.el7)
	nodeFail := false
	for _, n := range nodes {
		major, err := checkBaseNode(n, o)
		if err != nil {
			fmt.Fprintf(w, "BASENODE|%s|%s|FAIL|%v\n", n.role, n.host, err)
			nodeFail = true
			continue
		}
		fmt.Fprintf(w, "BASENODE|%s|%s|OK|RHEL %d\n", n.role, n.host, major)
	}
	if nodeFail {
		fmt.Fprintln(w, "오류: 노드 확인에 실패해 아무것도 저장하지 않았습니다")
		return 1
	}

	// 모든 파일을 먼저 바꾸고, 어느 파일에서 나온 bindpw 든 다른 파일에도 남지 않았는지 봅니다.
	items := convertBaseItems(nodes)

	failed := false
	stamp := o.now().Format("20060102-150405")
	for _, n := range nodes {
		for _, g := range n.groups {
			var gi []*baseItem
			for _, it := range items {
				if it.group.Dir == g.Dir {
					gi = append(gi, it)
				}
			}
			backup := saveBaseGroup(confDir, g, gi, stamp)
			counts := map[string]int{}
			for _, it := range gi {
				fmt.Fprintln(w, it.line())
				counts[it.status]++
			}
			failed = failed || counts["FAIL"] > 0
			fmt.Fprintf(w, "BASEGROUP|%s|from=%s|saved=%d|missing=%d|fail=%d|backup=%s\n",
				g.Dir, n.host, counts["SAVED"], counts["MISSING"], counts["FAIL"], backup)
		}
	}
	if failed {
		fmt.Fprintln(w, "결과: 일부 파일을 저장하지 못했습니다")
		return 1
	}
	fmt.Fprintln(w, "결과: 완료")
	return 0
}

// saveBaseGroup 은 묶음 하나를 저장하고 이전 표준본을 옮긴 곳을 돌려줍니다(없으면 "-").
// 저장할 파일이 하나도 없으면 이전 표준본을 그대로 둡니다. 이전 base/<묶음> 은 base/<묶음>.bak.<시각> 으로 옮깁니다.
// 쓰기에 실패한 파일은 FAIL 로 바꿉니다. FAIL 인 파일은 이전 표준본이 있으면 새 폴더에 그대로 옮겨 유지합니다(MISSING 은 빠집니다).
// items 에 없는 묶음의 파일(미리보기에서 파일 하나만 불러온 경우)도 이전 표준본을 그대로 유지합니다.
func saveBaseGroup(confDir string, g config.BaseGroup, items []*baseItem, stamp string) string {
	var save []*baseItem
	for _, it := range items {
		if it.status == "SAVED" {
			save = append(save, it)
		}
	}
	if len(save) == 0 {
		for _, it := range items {
			if it.status == "FAIL" { // 폴더를 그대로 두므로 이전 표준본이 이미 유지됩니다
				_, e := os.Lstat(config.BaseFilePath(confDir, g, it.path))
				it.kept = e == nil
			}
		}
		return "-"
	}
	baseDir := filepath.Join(confDir, "base")
	dir := filepath.Join(baseDir, g.Dir)
	backup := "-"
	err := os.MkdirAll(baseDir, 0o700)
	if err == nil {
		if _, e := os.Lstat(dir); e == nil {
			backup = dir + ".bak." + stamp
			if err = os.Rename(dir, backup); err != nil {
				backup = "-"
			}
		}
	}
	if err == nil {
		err = os.Mkdir(dir, 0o700)
	}
	if err != nil {
		for _, it := range save {
			it.fail("표준본 폴더를 준비하지 못했습니다: %v", err)
		}
		return backup
	}
	for _, it := range save {
		if err := writeBaseFile(config.BaseFilePath(confDir, g, it.path), it.conv.Body); err != nil {
			it.fail("쓰기 실패: %v", err)
		}
	}
	if backup != "-" {
		given := map[string]bool{}
		for _, it := range items {
			given[it.path] = true
			if it.status == "FAIL" {
				it.kept = keepOldBase(backup, dir, config.BaseFilePath(confDir, g, it.path))
			}
		}
		for _, p := range groupPaths(g.Dir) {
			if !given[p] {
				keepOldBase(backup, dir, config.BaseFilePath(confDir, g, p))
			}
		}
	}
	return backup
}

// groupPaths 는 묶음의 모든 파일입니다.
func groupPaths(dir string) []string {
	for _, g := range config.BaseGroups {
		if g.Dir == dir {
			return g.Paths
		}
	}
	return nil
}

// tuiImport 는 미리보기 화면의 i/I(표준본 불러오기)를 -import-base 와 같은 규칙으로 연결합니다.
// 읽기(노드 확인, 변수로 바꾸기, bindpw 남음 검사)와 저장(.bak 보관, 임시 파일 뒤 rename)은 -import-base 의 함수를 그대로 씁니다.
func tuiImport(confDir string, o importOpts) tui.BaseImport {
	return tui.BaseImport{
		Read: func(req tui.ImportRequest) tui.ImportResult { return readBaseForTUI(req, o) },
		Save: func(files []tui.ImportFile) ([]string, error) { return saveBaseForTUI(confDir, files, o.now) },
	}
}

// readBaseForTUI 는 노드에서 읽어 표준본으로 바꾼 결과를 돌려줍니다(저장하지 않음). req.Path 가 있으면 그 파일만 읽습니다.
// 공통 파일은 -import-base 처럼 RHEL 8·9 노드에서, 없으면 RHEL 6·7 노드에서 읽습니다.
func readBaseForTUI(req tui.ImportRequest, o importOpts) tui.ImportResult {
	var nodes []*baseNode
	for _, n := range importNodes(req.EL8, req.EL7) {
		if req.Path != "" {
			var keep []config.BaseGroup
			for _, g := range n.groups {
				for _, p := range g.Paths {
					if p == req.Path {
						g.Paths = []string{p}
						keep = append(keep, g)
						break
					}
				}
			}
			if n.groups = keep; len(keep) == 0 {
				continue
			}
		}
		nodes = append(nodes, n)
	}
	if len(nodes) == 0 {
		return tui.ImportResult{Err: "읽을 노드가 없습니다"}
	}
	for _, n := range nodes {
		if _, err := checkBaseNode(n, o); err != nil {
			label := "RHEL 8·9"
			if n.role == "el7" {
				label = "RHEL 6·7"
			}
			return tui.ImportResult{Err: fmt.Sprintf("%s 노드 %s: %v", label, n.host, err)}
		}
	}
	host := map[string]string{}
	for _, n := range nodes {
		for _, g := range n.groups {
			host[g.Dir] = n.host
		}
	}
	var r tui.ImportResult
	for _, it := range convertBaseItems(nodes) {
		f := tui.ImportFile{Group: it.group.Dir, Path: it.path, Host: host[it.group.Dir], Status: it.status, Reason: it.reason}
		if it.status == "SAVED" {
			f.Status, f.Body = "OK", it.conv.Body
		}
		r.Files = append(r.Files, f)
	}
	return r
}

// saveBaseForTUI 는 읽은 파일을 묶음마다 saveBaseGroup 으로 저장하고, 이전 묶음을 옮긴 곳을 돌려줍니다.
// 넘기지 않은 같은 묶음의 파일은 이전 표준본을 그대로 둡니다.
func saveBaseForTUI(confDir string, files []tui.ImportFile, now func() time.Time) ([]string, error) {
	if now == nil {
		now = time.Now
	}
	stamp := now().Format("20060102-150405")
	var backups, fails []string
	for _, g := range config.BaseGroups {
		var gi []*baseItem
		for _, f := range files {
			if f.Group == g.Dir && f.Status == "OK" {
				gi = append(gi, &baseItem{group: g, path: f.Path, status: "SAVED", conv: config.BaseImport{Body: f.Body}})
			}
		}
		if len(gi) == 0 {
			continue
		}
		if b := saveBaseGroup(confDir, g, gi, stamp); b != "-" {
			backups = append(backups, b)
		}
		for _, it := range gi {
			if it.status == "FAIL" {
				fails = append(fails, it.path+": "+it.reason)
			}
		}
	}
	if len(fails) > 0 {
		return backups, fmt.Errorf("%s", strings.Join(fails, ", "))
	}
	return backups, nil
}

// keepOldBase 는 옮겨 둔 이전 묶음(oldDir)에서 dest 에 해당하는 표준본을 새 묶음 폴더(dir)로 복사합니다.
// 이전 표준본이 없거나 복사하지 못하면 false 입니다.
func keepOldBase(oldDir, dir, dest string) bool {
	rel, err := filepath.Rel(dir, dest)
	if err != nil {
		return false
	}
	old := filepath.Join(oldDir, rel)
	if st, err := os.Lstat(old); err != nil || !st.Mode().IsRegular() {
		return false
	}
	data, err := os.ReadFile(old)
	return err == nil && writeBaseFile(dest, string(data)) == nil
}

// writeBaseFile 은 같은 폴더의 임시 파일에 쓴 뒤 rename 으로 바꿉니다(폴더 0700, 파일 0600).
func writeBaseFile(dest, body string) (err error) {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(dest)+".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	if err = f.Chmod(0o600); err != nil {
		return err
	}
	if _, err = f.WriteString(body); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), dest)
}
