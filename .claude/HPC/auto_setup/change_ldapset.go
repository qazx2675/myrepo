// change_ldapset.go - m 메뉴 LDAP 흐름(LDAP 변경·IP+LDAP 변경)에 ldap_setting 의 수동 입력·설정 파일 미리보기·CCC 번호·
// 자산현황에 없는 서버의 사이트 선택을 붙인다. 동작은 ldap_setting/ldap_change.sh 의 choose_infra·manual_input·menu_preview·
// ask_ccc_num·ask_unknown_sites 와 같은 의미다 (표준본 불러오기는 넣지 않음, 원복 흐름은 해당 없음).
//
// 흐름: infra 선택 화면(csInfra)의 목록 번호 다음 N+1~N+4 = 설정 추가(full)·일회성 적용(once)·CCC 설정 추가(ccc)·설정 파일 미리보기.
// 수동 입력·미리보기는 엔진 화면(/dev/tty)에 터미널을 넘긴다 — changeState 는 c.ext 에 실행할 명령만 두고, change_tui.go 가
// 'w'·'s' 와 같은 방식(workOutside: raw 해제 → 실행 → raw 복원 → 다시 그리기)으로 실행한 뒤 afterExt 를 부른다.
// infra 가 정해진 뒤: CCC 인프라(infra.<이름>.kind = ccc)면 번호 입력(csCCC) → 대상 입력(Ctrl+D) → (일회성 적용이 아니면)
// -list-unknown-hosts 로 자산현황에 없는 서버 확인 → 있으면 사이트 선택(csSite) → dry-run → 미리보기 → yes → 실행.
// 안전 규칙: 엔진 화면 호출에는 항상 -mask-secret, ldap_setting_dir 이 비면 수동 입력·미리보기는 안내만 하고 실행하지 않는다.
// 수동 입력 결과 파일은 정확히 네 줄(status= infra= config= kind=)·링크 아님·요청 종류와 같을 때만 믿는다.
// 임시 폴더(as_ldapset_*, 0700: 수동 입력 결과·일회성 설정·사이트 파일)는 흐름을 닫거나 실행이 끝나면 지운다. assets.txt 는 바꾸지 않는다.
package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ldapSetItem: infra 선택 화면의 목록 뒤 항목 (번호 = infra 수 + 순서). kind 가 비면 설정 파일 미리보기.
type ldapSetItem struct{ kind, label string }

var ldapSetItems = []ldapSetItem{
	{"full", "수동 입력 / 설정 추가"},
	{"once", "수동 입력 / 일회성 적용 (저장하지 않음)"},
	{"ccc", "수동 입력 / CCC 설정 추가 (설정 파일에 저장)"},
	{"", "설정 파일 미리보기 (저장된 인프라)"},
}

// ldapSetDirMsg: ldap_setting_dir 이 비어 있을 때 수동 입력·미리보기를 고르면 (아무것도 실행하지 않음)
const ldapSetDirMsg = "ldap_setting_dir 을 설정하세요 (auto_setup.conf — 수동 입력·미리보기는 ldap_setting 폴더의 엔진을 씁니다)"

// ldapOnceConfName: 엔진이 '이번만 사용' 때 -manual-out 과 같은 폴더에 만드는 설정 (엔진 manual.go onceConfName)
const ldapOnceConfName = "ldap_config.once.conf"

// ldapListTimeout: -list-unknown-hosts (노드 접속 없음) 시간 상한
const ldapListTimeout = 60 * time.Second

var (
	ldapInfraNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	cccNumRe        = regexp.MustCompile(`^[0-9]{1,3}$`)
)

// chgExt: 터미널을 넘겨 실행할 엔진 화면 (manual 이 비면 미리보기)
type chgExt struct {
	name   string
	args   []string
	manual string // full | once | ccc
	dir    string // 수동 입력 결과 폴더 (0700)
	infra  string // 미리보기 인프라
}

// unkSites: 자산현황에 없는 서버의 사이트 선택 단계 (ldap_change.sh ask_unknown_sites)
type unkSites struct {
	hosts []string
	sites []string
	def   string // DEFAULT_SITE (비면 Enter 기본값 없음)
	mode  int    // 0 = 아직(2대 이상: 1 모두 같은 사이트 / 2 서버마다), 1 = 모두 같은, 2 = 서버마다
	picks []string
	saved []rune // 대상 입력 (Esc 로 입력 단계에 돌아갈 때 되살림)
}

// validCCCNum: CCC 번호 — 1~3자리 숫자, 입력 그대로 사용 (1 → ccc1_search, 007 → ccc007_search)
func validCCCNum(s string) bool { return cccNumRe.MatchString(s) }

// ldapRunConf: 이번 실행의 LDAP 설정 (일회성이면 그 파일)
func (c *changeState) ldapRunConf() string {
	if c.onceConf != "" {
		return c.onceConf
	}
	return c.env.ldapConfPath()
}

// reloadInfras: 설정이 바뀌었을 수 있을 때 (수동 입력·미리보기의 공통 양식 저장) infra 목록·CCC 표시·비밀값 마스크를 다시 읽는다.
// 일회성 설정이 있으면 그 bindpw 도, CCC 번호가 정해져 있으면 번호로 바꾼 bindpw 도 마스크에 더한다.
func (c *changeState) reloadInfras() {
	conf := c.env.ldapConfPath()
	c.infras, _ = ldapInfraNames(conf)
	c.loadCCC()
	c.mask = loadSecretMask(conf)
	if c.onceConf != "" {
		o := loadSecretMask(c.onceConf)
		seen := map[string]bool{}
		for _, v := range c.mask.vals {
			seen[v] = true
		}
		for _, v := range o.vals {
			if !seen[v] {
				seen[v] = true
				c.mask.vals = append(c.mask.vals, v)
			}
		}
		sort.Slice(c.mask.vals, func(a, b int) bool { return len(c.mask.vals[a]) > len(c.mask.vals[b]) })
	}
	c.addCCCMask()
}

// addMask: 마스크에 값을 더한다 (빈 값·중복 제외, 긴 값부터 가리도록 길이순 정렬 유지)
func (c *changeState) addMask(vals ...string) {
	seen := map[string]bool{}
	for _, v := range c.mask.vals {
		seen[v] = true
	}
	for _, v := range vals {
		if v != "" && !seen[v] {
			seen[v] = true
			c.mask.vals = append(c.mask.vals, v)
		}
	}
	sort.Slice(c.mask.vals, func(a, b int) bool { return len(c.mask.vals[a]) > len(c.mask.vals[b]) })
}

// addCCCMask: CCC 번호가 정해졌으면 그 인프라 bindpw 의 {N} 을 번호(입력 그대로, 007 은 007)로 바꾼 값도 가린다.
// 엔진 WithCCCNumber 와 같은 치환 — 엔진은 binddn·bindpw 의 {N} 만 바꾸고 그 밖의 비밀 키 값은 설정 그대로라 이미 마스크에 있다.
// 인프라·번호가 바뀌어 이전 번호의 값이 남아도 무해하다.
func (c *changeState) addCCCMask() {
	if c.cccNum == "" || c.infra == "" {
		return
	}
	v := ldapInfraValue(c.ldapRunConf(), c.infra, "bindpw")
	if !strings.Contains(v, "{N}") {
		return
	}
	v = strings.ReplaceAll(v, "{N}", c.cccNum)
	c.addMask(v, strings.Trim(v, `"'`))
}

// loadCCC: infra 목록 중 CCC 인프라 (화면의 (CCC) 표시)
func (c *changeState) loadCCC() {
	c.cccInfras = map[string]bool{}
	for _, n := range c.infras {
		if ldapInfraValue(c.env.ldapConfPath(), n, "kind") == "ccc" {
			c.cccInfras[n] = true
		}
	}
}

// ldapInfraValue: infra.<infra>.<key> 의 값 — ldap_change.sh is_ccc_infra·ccc_binddn_acct 와 같은 규칙
// (@template ~ @end 블록 안은 읽지 않음, 앞뒤 공백 제거, 여러 번 나오면 마지막 값). 못 읽으면 "".
func ldapInfraValue(path, infra, key string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	want, val, inside := "infra."+infra+"."+key, "", false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		t := strings.TrimRight(strings.TrimLeft(sc.Text(), " \t"), " \t\r")
		if t == "@template" || strings.HasPrefix(t, "@template ") || strings.HasPrefix(t, "@template\t") {
			inside = true
			continue
		}
		if inside {
			if t == "@end" {
				inside = false
			}
			continue
		}
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if k, v, ok := strings.Cut(t, "="); ok && strings.TrimRight(k, " \t") == want {
			val = strings.TrimLeft(v, " \t")
		}
	}
	return val
}

// cccAccount: CCC 인프라의 binddn 에서 {N} 을 번호로 바꾼 첫 RDN 값 (예: ccc12_search) — ldap_change.sh ccc_binddn_acct
func cccAccount(conf, infra, num string) string {
	v := strings.ReplaceAll(ldapInfraValue(conf, infra, "binddn"), "{N}", num)
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	if _, after, ok := strings.Cut(v, "="); ok {
		v = after
	}
	return v
}

// afterInfra: infra 가 정해진 뒤 — CCC 인프라면 번호 입력, 아니면 대상 입력 (ldap_change.sh: choose_infra → is_ccc_infra 면 ask_ccc_num)
func (c *changeState) afterInfra() {
	c.cccNum = ""
	if ldapInfraValue(c.ldapRunConf(), c.infra, "kind") == "ccc" {
		c.step, c.in, c.msg = csCCC, nil, ""
		return
	}
	c.enterInput()
}

func (c *changeState) cccKey(ev keyEv) bool {
	switch {
	case ev.k == kEsc || (ev.k == kRune && ev.r == 'q' && len(c.in) == 0):
		return true
	case ev.k == kEnter:
		v := strings.TrimSpace(string(c.in))
		c.in = nil
		if !validCCCNum(v) {
			c.msg = "[X] 1~3자리 숫자만 입력하십시오 (예: 1, 12, 007)"
			return false
		}
		c.cccNum = v
		c.addCCCMask() // 엔진 출력에 나올 실제 bindpw (설정의 {N} → 번호)
		c.enterInput()
	default:
		c.editLine(ev)
	}
	return false
}

// pickLDAPSet: infra 화면의 목록 뒤 항목 i (1~4). ldap_setting_dir 이 비면 안내만 한다.
func (c *changeState) pickLDAPSet(i int) {
	it := ldapSetItems[i-1]
	if c.env.LDAPSettingDir == "" {
		c.msg = ldapSetDirMsg
		return
	}
	if p := ldapEngineProblem(c.env.LDAPEngine); p != "" {
		c.msg = "[X] " + p
		return
	}
	if it.kind == "" {
		if len(c.infras) == 0 {
			c.msg = "[!] 저장된 인프라가 없습니다"
			return
		}
		c.step, c.in, c.msg = csPvPick, nil, ""
		return
	}
	d, err := c.manualDir()
	if err != nil {
		c.msg = "[X] 수동 입력용 임시 폴더를 만들 수 없습니다: " + err.Error()
		return
	}
	c.msg = ""
	c.ext = &chgExt{name: c.env.LDAPEngine, manual: it.kind, dir: d,
		args: []string{"-manual-input", "-manual-kind", it.kind, "-config", c.env.ldapConfPath(),
			"-manual-out", filepath.Join(d, "result"), "-mask-secret"}}
	c.ext.args = append(c.ext.args, c.ldapGosshArgs()...) // 최종 확인 미리보기의 i/I(표준본 불러오기)가 쓴다
}

// ldapGosshArgs: 엔진 화면(수동 입력·미리보기)의 i/I(표준본 불러오기)가 노드를 읽을 때 쓸 gossh. -p 는 넘기지 않는다(키 인증).
func (c *changeState) ldapGosshArgs() []string {
	if c.env.Gossh == "" {
		return nil
	}
	return []string{"-gossh", c.env.Gossh}
}

// ldapEngineProblem: 터미널을 넘기기 전에 엔진 실행 파일 확인 (없음·실행 권한 없음이면 사유)
func ldapEngineProblem(p string) string {
	if p == "" {
		return ldapEngineName + " 을 찾을 수 없습니다"
	}
	st, err := os.Stat(p)
	if err != nil {
		return "LDAP 엔진이 없습니다: " + p
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
		return "LDAP 엔진을 실행할 수 없습니다 (실행 파일·권한 확인): " + p
	}
	return ""
}

// ensureTmp: 이 흐름의 임시 폴더 (0700, 흐름을 닫거나 실행이 끝나면 cleanupTmp 가 지움)
func (c *changeState) ensureTmp() (string, error) {
	if c.tmpDir != "" {
		return c.tmpDir, nil
	}
	d, err := os.MkdirTemp("", "as_ldapset_")
	if err == nil {
		if err = os.Chmod(d, 0700); err != nil {
			os.RemoveAll(d)
		}
	}
	if err != nil {
		return "", err
	}
	c.tmpDir = d
	return d, nil
}

// manualDir: 수동 입력 한 번에 쓰는 새 폴더 (0700 — 엔진이 결과 파일·일회성 설정을 이 안에 새로 만든다)
func (c *changeState) manualDir() (string, error) {
	base, err := c.ensureTmp()
	if err != nil {
		return "", err
	}
	d, err := os.MkdirTemp(base, "manual_")
	if err == nil {
		err = os.Chmod(d, 0700)
	}
	return d, err
}

// cleanupTmp: 임시 폴더(수동 입력 결과·일회성 설정·사이트 파일) 삭제
func (c *changeState) cleanupTmp() {
	if c.tmpDir != "" {
		os.RemoveAll(c.tmpDir)
		c.tmpDir = ""
	}
	c.onceConf, c.siteFile = "", ""
}

// afterExt: 엔진 화면이 끝난 뒤 (rc = 종료 코드, err = 시작 실패, stderr = 엔진 표준에러 — 첫 줄만 마스킹해 안내에 씀)
func (c *changeState) afterExt(x *chgExt, rc int, err error, stderr string) {
	// 엔진 화면이 설정(새 인프라·공통 양식)이나 일회성 설정을 새로 썼을 수 있음 — 마스크를 다시 읽고 (결과 폴더의 once.conf 포함) 첫 줄을 가린다
	c.reloadInfras()
	if x.dir != "" {
		c.addMask(loadSecretMask(filepath.Join(x.dir, ldapOnceConfName)).vals...)
	}
	first := ""
	for _, l := range splitLines(c.mask.apply(stripANSI(stderr))) {
		if l = strings.TrimSpace(l); l != "" {
			first = clip(strings.TrimPrefix(l, "오류: "))
			break
		}
	}
	if err != nil {
		if x.dir != "" {
			os.RemoveAll(x.dir)
		}
		c.reloadInfras()
		c.step, c.in, c.msg = csInfra, nil, "[X] LDAP 엔진을 실행하지 못했습니다: "+clip(err.Error())
		return
	}
	if x.manual == "" {
		c.reloadInfras() // 미리보기의 e(공통 양식 편집)로 설정이 바뀌었을 수 있음
		c.step, c.in, c.msg = csInfra, nil, ""
		switch rc {
		case 0:
		case 2:
			c.msg = "[X] 그런 인프라가 없습니다: " + x.infra
		default:
			c.msg = fmt.Sprintf("[X] 설정 파일 미리보기 오류 (종료 코드 %d — 설정 파일 오류 또는 터미널 없음)", rc)
			if first != "" {
				c.msg += ": " + first
			}
		}
		return
	}
	c.afterManual(x, rc, first)
}

// manualResult: -manual-out 결과 파일 네 줄
type manualResult struct{ status, infra, config, kind string }

// readManualResult: 결과 파일을 읽는다. 링크·일반 파일 아님·정확히 네 줄(status= infra= config= kind= 각 한 번)이 아님·
// kind 가 full|once|ccc 가 아니거나 요청한 종류와 다르면 ok=false (값은 안내용으로 돌려줌).
func readManualResult(path, want string) (r manualResult, ok bool) {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 64*1024 {
		return r, false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return r, false
	}
	s := string(b)
	if !strings.HasSuffix(s, "\n") {
		return r, false
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) != 4 {
		return r, false
	}
	seen := map[string]bool{}
	for _, l := range lines {
		k, v, cut := strings.Cut(l, "=")
		if !cut || seen[k] {
			return r, false
		}
		seen[k] = true
		switch k {
		case "status":
			r.status = v
		case "infra":
			r.infra = v
		case "config":
			r.config = v
		case "kind":
			r.kind = v
		default:
			return r, false
		}
	}
	if (r.kind != "full" && r.kind != "once" && r.kind != "ccc") || r.kind != want {
		return r, false
	}
	return r, true
}

// samePath: 두 경로가 (심볼릭 링크를 풀어서) 같은 파일 (ldap_change.sh 의 readlink -f 비교)
func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	norm := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		if r, err := filepath.Abs(p); err == nil {
			p = r
		}
		return filepath.Clean(p)
	}
	return norm(a) == norm(b)
}

// privateFile: 링크가 아닌 일반 파일이고 다른 사용자 권한이 없음 (0600)
func privateFile(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0077 == 0
}

func hasName(names []string, n string) bool {
	for _, x := range names {
		if x == n {
			return true
		}
	}
	return false
}

// afterManual: 수동 입력 결과 판정 (ldap_change.sh manual_input 과 같은 조건) — 종료 코드·status·kind 가 서로 맞을 때만 진행
func (c *changeState) afterManual(x *chgExt, rc int, errLine string) {
	res, ok := readManualResult(filepath.Join(x.dir, "result"), x.manual)
	switch {
	case ok && rc == 11 && res.status == "cancelled":
		os.RemoveAll(x.dir)
		c.reloadInfras() // 공통 양식 저장으로 설정이 이미 바뀌었을 수 있음
		c.step, c.in = csInfra, nil
		c.msg = "[!] 수동 입력을 취소했습니다 (종류: " + res.kind + ") — 인프라를 다시 고르세요"
	case ok && rc == 0 && res.status == "saved" && (res.kind == "full" || res.kind == "ccc") &&
		ldapInfraNameRe.MatchString(res.infra) && samePath(res.config, c.env.ldapConfPath()):
		os.RemoveAll(x.dir)
		c.reloadInfras()
		if !hasName(c.infras, res.infra) {
			c.setFatal("수동 입력한 인프라 '" + res.infra + "' 를 설정에서 찾을 수 없어 중단합니다 — 노드는 바꾸지 않았습니다")
			return
		}
		c.manual, c.once, c.onceFlat, c.infra, c.msg = res.kind, false, false, res.infra, ""
		c.afterInfra()
	case ok && rc == 10 && res.status == "once" && (res.kind == "full" || res.kind == "once") &&
		ldapInfraNameRe.MatchString(res.infra) && samePath(res.config, filepath.Join(x.dir, ldapOnceConfName)) &&
		privateFile(filepath.Join(x.dir, ldapOnceConfName)):
		once := filepath.Join(x.dir, ldapOnceConfName)
		if names, err := ldapInfraNames(once); err != nil || !hasName(names, res.infra) {
			os.RemoveAll(x.dir)
			c.setFatal("수동 입력한 인프라 '" + res.infra + "' 를 이번만 쓰는 설정에서 찾을 수 없어 중단합니다 — 노드는 바꾸지 않았습니다")
			return
		}
		c.onceConf = once // 이번 실행의 dry-run·적용에 -config 로 (흐름이 끝나면 임시 폴더와 함께 삭제)
		c.reloadInfras()  // 일회성 설정의 bindpw 도 마스크에
		c.manual, c.once, c.onceFlat, c.infra, c.msg = res.kind, true, res.kind == "once", res.infra, ""
		c.afterInfra()
	default:
		os.RemoveAll(x.dir)
		m := fmt.Sprintf("수동 입력 결과를 믿을 수 없어 중단합니다: 종료 코드 %d, status='%s', kind='%s', infra='%s' — 노드는 바꾸지 않았습니다",
			rc, clip(res.status), clip(res.kind), clip(res.infra))
		if errLine != "" {
			m += " (" + errLine + ")"
		}
		c.setFatal(m)
	}
}

// pvKey: 설정 파일 미리보기의 인프라 고르기 (빈 Enter·Esc = 인프라 선택으로)
func (c *changeState) pvKey(ev keyEv) bool {
	switch {
	case ev.k == kEsc || (ev.k == kRune && ev.r == 'q' && len(c.in) == 0):
		c.step, c.in, c.msg = csInfra, nil, ""
	case ev.k == kEnter:
		v := strings.TrimSpace(string(c.in))
		c.in = nil
		if v == "" {
			c.step, c.msg = csInfra, ""
			return false
		}
		n := menuNum(v, len(c.infras))
		if n == 0 {
			c.msg = fmt.Sprintf("[X] 1~%d 사이의 번호를 입력하십시오", len(c.infras))
			return false
		}
		name := c.infras[n-1]
		c.msg = ""
		c.ext = &chgExt{name: c.env.LDAPEngine, infra: name,
			args: append([]string{"-preview-infra", name, "-config", c.env.ldapConfPath(), "-mask-secret"}, c.ldapGosshArgs()...)}
	default:
		c.editLine(ev)
	}
	return false
}

// menuNum: 1~max 사이 번호 (아니면 0)
func menuNum(s string, max int) int {
	if len(s) == 0 || len(s) > 4 {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil || strings.ContainsAny(s, "+-") || n < 1 || n > max {
		return 0
	}
	return n
}

// ---- 자산현황에 없는 서버 ----

// ldapUnknownArgs: -list-unknown-hosts 인자 (노드 접속 없음 — 엔진이 -no-restart·-dry-run 과 함께 쓰는 것을 막으므로 붙이지 않는다)
func ldapUnknownArgs(conf, assets, infra, hostFile, cccNum string) []string {
	a := []string{"-config", conf, "-assets", assets, "-infra", infra, "-host-file", hostFile}
	if cccNum != "" {
		a = append(a, "-ccc-num", cccNum)
	}
	return append(a, "-list-unknown-hosts")
}

// parseUnknownHosts: 엔진 -list-unknown-hosts 출력 (UNKNOWN|<host>, SITES|a,b,.., DEFAULT_SITE|<x 또는 빈칸>). 그 밖의 줄은 무시.
// 호스트 이름이 올바르지 않거나 공백이 든 사이트는 버리고, 기본 사이트가 목록에 없으면 비운다.
func parseUnknownHosts(out string) (unk, sites []string, def string) {
	seen := map[string]bool{}
	for _, l := range splitLines(out) {
		l = strings.TrimRight(l, "\r")
		switch {
		case strings.HasPrefix(l, "UNKNOWN|"):
			if h := strings.TrimSpace(strings.TrimPrefix(l, "UNKNOWN|")); hostRe.MatchString(h) && !seen[h] {
				seen[h] = true
				unk = append(unk, h)
			}
		case strings.HasPrefix(l, "SITES|"):
			sites = nil
			for _, s := range strings.Split(strings.TrimPrefix(l, "SITES|"), ",") {
				if s = strings.TrimSpace(s); s != "" && !strings.ContainsAny(s, " \t") && clip(s) == s {
					sites = append(sites, s)
				}
			}
		case strings.HasPrefix(l, "DEFAULT_SITE|"):
			def = strings.TrimSpace(strings.TrimPrefix(l, "DEFAULT_SITE|"))
		}
	}
	if !hasName(sites, def) {
		def = ""
	}
	return
}

// checkUnknownSites: 대상 입력 뒤 dry-run 전 — 자산현황에 없는 서버가 있으면 사이트 선택, 없으면 dry-run (일회성 적용은 건너뜀)
func (c *changeState) checkUnknownSites() {
	c.siteFile, c.sitePicks, c.unk = "", nil, nil
	if c.onceFlat {
		c.startDry()
		return
	}
	o, err := c.listUnknown()
	if err != nil {
		c.setFatal("[X] 자산현황에 없는 서버를 확인하지 못했습니다: " + err.Error() + " — 노드는 바꾸지 않았습니다")
		return
	}
	if strings.Contains(o.Stderr, "flag provided but not defined: -list-unknown-hosts") { // 옛 엔진: 종전처럼 엔진이 건너뜀
		c.warns = append(c.warns, "LDAP 엔진이 -list-unknown-hosts 를 모릅니다 (옛 엔진) — 자산현황에 없는 서버는 엔진이 건너뜁니다")
		c.startDry()
		return
	}
	if o.StartErr != nil || o.RC != 0 || o.Killed {
		c.setFatal("[X] 자산현황에 없는 서버를 확인하지 못했습니다 (" + engineErr(o) + ") — 노드는 바꾸지 않았습니다")
		return
	}
	unk, sites, def := parseUnknownHosts(o.Stdout)
	if len(unk) == 0 {
		c.startDry()
		return
	}
	if len(sites) == 0 {
		c.setFatal("[X] 인프라 '" + c.infra + "' 에서 선택할 수 있는 사이트가 없습니다 — 노드는 바꾸지 않았습니다")
		return
	}
	c.unk = &unkSites{hosts: unk, sites: sites, def: def, saved: c.in}
	if len(unk) == 1 {
		c.unk.mode = 1
	}
	c.step, c.in, c.msg = csSite, nil, ""
}

// listUnknown: 엔진 -list-unknown-hosts 실행 (출력 캡처, 마스킹). 호스트 파일은 자체 임시 폴더(0700)에 두고 바로 지운다.
func (c *changeState) listUnknown() (changeOut, error) {
	d, err := os.MkdirTemp("", "as_ldapset_")
	if err != nil {
		return changeOut{}, err
	}
	defer os.RemoveAll(d)
	if err := os.Chmod(d, 0700); err != nil {
		return changeOut{}, err
	}
	hf := filepath.Join(d, "hosts.txt")
	if err := os.WriteFile(hf, []byte(hostList(c.hosts)), 0600); err != nil {
		return changeOut{}, err
	}
	cancel := make(chan struct{})
	t := time.AfterFunc(ldapListTimeout, func() { close(cancel) })
	defer t.Stop()
	o := c.env.Exec(changeCmd{Name: c.env.LDAPEngine, Args: ldapUnknownArgs(c.ldapRunConf(), c.env.ldapAssetsPath(), c.infra, hf, c.cccNum),
		Env: []string{"TMPDIR=" + d, "NO_COLOR=1"}}, cancel, nil)
	c.flushKeys = true // 실행(최대 60초) 동안 눌린 키가 사이트 선택에 들어가지 않게 TUI 가 버린다
	o.Stdout, o.Stderr = c.mask.apply(o.Stdout), c.mask.apply(o.Stderr)
	return o, nil
}

func (c *changeState) siteKey(ev keyEv) bool {
	u := c.unk
	switch {
	case ev.k == kEsc || (ev.k == kRune && ev.r == 'q' && len(c.in) == 0):
		c.step, c.in, c.unk = csInput, u.saved, nil
		c.msg = "사이트 선택을 취소했습니다 (아무것도 바꾸지 않음) — Ctrl+D 로 다시 확인하거나 Esc 로 닫기"
	case ev.k == kEnter:
		v := strings.TrimSpace(string(c.in))
		c.in = nil
		if u.mode == 0 {
			switch v {
			case "1":
				u.mode, c.msg = 1, ""
			case "2":
				u.mode, c.msg = 2, ""
			default:
				c.msg = "[X] 1 또는 2 를 입력하십시오"
			}
			return false
		}
		s := ""
		switch {
		case v == "" && u.def != "":
			s = u.def
		case v == "":
			c.msg = fmt.Sprintf("[X] 기본 사이트가 없습니다 — 1~%d 사이의 번호를 입력하십시오", len(u.sites))
			return false
		default:
			n := menuNum(v, len(u.sites))
			if n == 0 {
				c.msg = fmt.Sprintf("[X] 1~%d 사이의 번호를 입력하십시오", len(u.sites))
				return false
			}
			s = u.sites[n-1]
		}
		c.msg = ""
		if u.mode == 1 {
			u.picks = nil
			for range u.hosts {
				u.picks = append(u.picks, s)
			}
		} else {
			u.picks = append(u.picks, s)
		}
		if len(u.picks) >= len(u.hosts) {
			c.finishSites()
		}
	default:
		c.editLine(ev)
	}
	return false
}

// finishSites: 고른 사이트를 "hostname site" 줄로 0600 임시 파일에 쓰고 dry-run (assets.txt 는 바꾸지 않음)
func (c *changeState) finishSites() {
	u := c.unk
	c.unk = nil
	c.in = u.saved
	p, err := writeSiteFile(c, u.hosts, u.picks)
	if err != nil {
		c.setFatal("[X] 임시 사이트 파일을 만들 수 없습니다: " + err.Error() + " — 노드는 바꾸지 않았습니다")
		return
	}
	c.siteFile, c.sitePicks = p, map[string]string{}
	for i, h := range u.hosts {
		c.sitePicks[h] = u.picks[i]
	}
	c.startDry()
}

// writeSiteFile: <임시 폴더>/picked_sites.txt (0600, 매번 새로 만듦)
func writeSiteFile(c *changeState, hosts, picks []string) (string, error) {
	d, err := c.ensureTmp()
	if err != nil {
		return "", err
	}
	p := filepath.Join(d, "picked_sites.txt")
	os.Remove(p)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for i, h := range hosts {
		b.WriteString(h + " " + picks[i] + "\n")
	}
	_, err = f.WriteString(b.String())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(p, 0600)
	}
	if err != nil {
		os.Remove(p)
		return "", err
	}
	return p, nil
}

// pickedSummary: "host=site, …" (대상 입력 순서) — 미리보기·기록용
func (c *changeState) pickedSummary() string {
	var parts []string
	for _, h := range c.hosts {
		if s, ok := c.sitePicks[h]; ok {
			parts = append(parts, h+"="+s)
		}
	}
	return strings.Join(parts, ", ")
}

// ldapSetLines: 미리보기·결과 화면의 안내 (일회성·CCC 번호·이번에 고른 사이트)
func (c *changeState) ldapSetLines() []string {
	var out []string
	if c.once {
		w := "설정 추가 화면의 '이번만 사용'"
		if c.onceFlat {
			w = "일회성 적용"
		}
		out = append(out, "인프라 '"+c.infra+"' 는 설정 파일에 저장하지 않고 이번만 사용합니다 ("+w+")")
	}
	if c.cccNum != "" {
		l := "CCC 번호 " + c.cccNum
		if a := cccAccount(c.ldapRunConf(), c.infra, c.cccNum); a != "" {
			l += " (binddn 계정 " + clip(a) + ")"
		}
		out = append(out, l)
	}
	if s := c.pickedSummary(); s != "" {
		out = append(out, "자산현황에 없어 이번에 고른 사이트: "+s)
	}
	return out
}
