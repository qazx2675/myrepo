package main

import (
	"fmt"
	"os"
	"strings"

	"ldap-automation/internal/asset"
	"ldap-automation/internal/config"
	"ldap-automation/internal/remote"
	"ldap-automation/internal/render"
)

// 파일, 마운트, 최종 결과에 쓰는 값입니다.
const (
	stOK   = "OK"
	stWarn = "WARN"
	stHold = "HOLD" // 보류
	stFail = "FAIL"
)

// reasonNoResult 는 노드의 체크 결과를 받지 못했을 때의 마운트 이유입니다(나머지 이유는 ldap_check.sh 에 있음).
const reasonNoResult = "noresult"

// checkResult 는 노드 한 대의 체크 결과입니다.
type checkResult struct {
	node *node

	files    string   // OK, FAIL
	diff     []string // 다른 파일
	why      []string // "<파일>: <다른 항목>" (값은 들어 있지 않음)
	nodeSite string   // 노드의 auto.appl 이 같은 인프라의 다른 사이트 값이면 그 사이트

	mount                          string // OK, WARN, HOLD, FAIL
	reason, current, want, message string

	problem string   // 결과를 받지 못한 이유. 비어 있지 않으면 files 와 mount 모두 FAIL
	raw     []string // problem 이 있을 때 노드가 보낸 줄
}

// status 는 노드의 최종 결과입니다. 파일과 마운트 중 하나라도 FAIL 이면 FAIL 입니다.
func (c checkResult) status() string {
	if c.files != stOK || c.mount == stFail {
		return stFail
	}
	return c.mount
}

// noResult 는 체크 결과를 받지 못한 노드의 결과입니다. 확인하지 못한 것은 FAIL 입니다.
func noResult(n *node, problem string) checkResult {
	return checkResult{node: n, files: stFail, mount: stFail, reason: reasonNoResult, problem: problem}
}

// parseCheck 는 노드의 체크 출력(형식은 ldap_check.sh 의 기대값 지정 모드 설명)을 읽습니다.
// 파일, 마운트, 최종 결과 줄이 정확히 하나씩 있고 서로 맞을 때만 그 결과를 쓰고, 아니면 FAIL 입니다.
func parseCheck(n *node, lines []string, in config.Infra) checkResult {
	c := checkResult{node: n}
	final, nFiles, nMount, nFinal := "", 0, 0, 0
	for _, l := range lines {
		f := strings.Split(l, "|")
		switch {
		case len(f) >= 3 && f[0] == "RESULT":
			final = f[2]
			nFinal++
		case f[0] != "NCHK" || len(f) < 3:
		case f[1] == "WHY" && len(f) == 4:
			c.why = append(c.why, f[2]+": "+f[3])
		case f[1] == "STORAGE":
			// storage 가 같은 사이트가 여럿일 수 있으므로, 노드의 사이트 storage 와 다를 때만 다른 사이트로 봅니다.
			if !in.IsCCC() && in.Sites[n.Site].Storage != f[2] {
				for _, name := range in.SiteNames() {
					if in.Sites[name].Storage == f[2] {
						c.nodeSite = name
						break
					}
				}
			}
		case f[1] == "FILES" && len(f) == 4:
			nFiles++
			c.files = f[2]
			if f[3] != "-" {
				c.diff = strings.Split(f[3], ",")
			}
		case f[1] == "MOUNT" && len(f) == 7:
			nMount++
			c.mount, c.reason, c.current, c.want, c.message = f[2], f[3], f[4], f[5], f[6]
		}
	}
	ok := nFiles == 1 && nMount == 1 && nFinal == 1 && final == c.status() &&
		(c.files == stOK) == (len(c.diff) == 0)
	switch c.files {
	case stOK, stFail:
	default:
		ok = false
	}
	switch c.mount {
	case stOK, stWarn, stHold, stFail:
	default:
		ok = false
	}
	if !ok {
		r := noResult(n, "체크 결과를 받지 못했습니다 (노드에서 체크가 끝까지 실행되지 않음)")
		r.raw = lines
		return r
	}
	if c.files == stOK {
		c.nodeSite = "" // 파일이 모두 같으면 사이트도 같습니다.
	}
	return c
}

// runCheck 는 고른 인프라의 기대값과 노드를 비교합니다. 대상, 사이트, VIP 대역, 묶음은 적용과 같습니다.
func runCheck(o opts, cfg *config.Config, in config.Infra, nodes []*node, sites []string) error {
	checkSh, err := os.ReadFile(o.checkScript)
	if err != nil {
		return fmt.Errorf("-check-script: %w", err)
	}
	applPath, mount := "/etc/auto.appl", render.MountStrict
	switch {
	case in.IsCCC():
		applPath, mount = "-", render.MountSkip
	case o.applFile == "root":
		applPath, mount = "/root/auto.appl", render.MountHold
	case o.appliedNoRestart:
		mount = render.MountSoft
	}
	// 적용 스크립트와 동시에 실행돼도 서로 덮어쓰지 않게 다른 이름을 씁니다.
	if o.remote.RemotePath == "" {
		o.remote.RemotePath = "/root/ldap_apply.sh"
	}
	o.remote.RemotePath += ".check"

	if in.IsCCC() {
		fmt.Printf("인프라=%s (CCC 번호=%s)  대상=%d대  사이트=%s  모드=체크 (변경 없음)  auto.appl=미사용 (CCC)\n",
			in.Name, o.cccNum, len(nodes), strings.Join(sites, ","))
	} else {
		fmt.Printf("인프라=%s  대상=%d대  사이트=%s  모드=체크 (변경 없음)  auto.appl=%s\n",
			in.Name, len(nodes), strings.Join(sites, ","), applPath)
	}
	if o.root != "" {
		fmt.Printf("경고: -root=%s 로 실제 /etc 가 아닌 곳을 확인합니다 (테스트 모드)\n", o.root)
	}
	for _, n := range nodes {
		if in.HasVIP() || o.showNodes {
			fmt.Println(n.line())
		}
	}
	if o.showSites {
		for _, l := range siteLines(in, nodes) {
			fmt.Println(l)
		}
	}
	fmt.Println(strings.Repeat("-", 70))

	runs, err := buildRuns(in, nodes, o.remote, func(gin config.Infra, site string) (string, error) {
		return render.CheckScript(string(checkSh), gin, cfg.S4, site, applPath, mount)
	})
	if err != nil {
		return fmt.Errorf("%w. 체크를 시작하지 않고 멈춥니다", err)
	}
	execRuns(runs, "LDAP 체크", o)

	byHost := map[string]checkResult{}
	hostNode := map[string]*node{}
	for _, n := range nodes {
		hostNode[n.Host] = n
		if n.failMsg != "" {
			byHost[n.Host] = noResult(n, n.failMsg)
		}
	}
	for _, sr := range runs {
		if len(sr.results) == 0 {
			fmt.Printf("[%s] gossh 출력이 비어 있습니다.\n", sr.label)
			if sr.runErr != nil {
				fmt.Printf("[%s] gossh 오류: %v\n", sr.label, sr.runErr)
			}
			if strings.TrimSpace(sr.raw) != "" {
				fmt.Println(indent(sr.raw))
			}
		}
		lines := map[string]remote.Result{}
		for _, r := range sr.results {
			lines[r.Host] = r
		}
		for _, h := range sr.hosts {
			if r, ok := lines[h]; ok {
				byHost[h] = parseCheck(hostNode[h], r.Lines, in)
			} else {
				byHost[h] = noResult(hostNode[h], "gossh 응답 없음 (접속하지 못했습니다)")
			}
		}
	}

	results := make([]checkResult, 0, len(nodes))
	for _, n := range nodes {
		results = append(results, byHost[n.Host])
	}
	if printCheck(results, in, o.cccNum, applPath, mount, o.appliedNoRestart) {
		os.Exit(2)
	}
	return nil
}

// printCheck 는 체크 결과를 사람이 읽는 줄과 다른 프로그램이 읽는 줄로 출력하고, FAIL 이 있으면 true 를 돌려줍니다.
func printCheck(results []checkResult, in config.Infra, cccNum, applPath string, mount render.MountMode, appliedNoRestart bool) bool {
	count := map[string]int{}
	byReason := map[string]int{}
	byDefault, byUndef := 0, 0
	restartPending := mount == render.MountSoft || mount == render.MountHold || (mount == render.MountSkip && appliedNoRestart)
	for _, c := range results {
		count["files"+c.files]++
		count["mount"+c.mount]++
		count["final"+c.status()]++
		if c.mount == stFail {
			byReason[c.reason]++
		}
		if c.node.Source == asset.FromDefault {
			byDefault++
		}
		if c.node.Source == asset.FromUndef {
			byUndef++
		}
		fmt.Println(c.filesLine(in, cccNum, applPath))
		for _, w := range c.why {
			fmt.Printf("      %s\n", w)
		}
		for _, l := range c.raw {
			fmt.Printf("      %s\n", l)
		}
	}
	fmt.Println()
	for _, c := range results {
		if c.problem == "" {
			fmt.Println(c.mountLine(mount))
		}
	}

	fmt.Println(strings.Repeat("-", 70))
	for _, c := range results {
		fmt.Println(c.line(in.Name, applPath))
	}
	// 형식을 바꾸지 마십시오(README 3.1-b).
	fmt.Printf("CHECKSUM|nodes=%d|files_ok=%d|files_fail=%d|mount_ok=%d|mount_warn=%d|mount_hold=%d|mount_fail=%d|ok=%d|warn=%d|hold=%d|fail=%d|default_site=%d|restart_pending=%s\n",
		len(results), count["filesOK"], count["filesFAIL"],
		count["mountOK"], count["mountWARN"], count["mountHOLD"], count["mountFAIL"],
		count["finalOK"], count["finalWARN"], count["finalHOLD"], count["finalFAIL"],
		byDefault, yesNo(restartPending))

	fmt.Println(strings.Repeat("-", 70))
	fmt.Printf("설정 파일  OK %d대, FAIL %d대\n", count["filesOK"], count["filesFAIL"])
	fmt.Printf("마운트     OK %d대, WARN %d대, 보류 %d대, FAIL %d대\n",
		count["mountOK"], count["mountWARN"], count["mountHOLD"], count["mountFAIL"])
	fmt.Printf("최종 결과  OK %d대, WARN %d대, 보류 %d대, FAIL %d대\n",
		count["finalOK"], count["finalWARN"], count["finalHOLD"], count["finalFAIL"])
	if byDefault > 0 {
		fmt.Println(yellow(fmt.Sprintf("assets.txt 에 없어 기본 사이트를 적용한 노드 %d대: 사이트가 맞는지 확인하십시오.", byDefault)))
	}
	if byUndef > 0 {
		fmt.Println(yellow(fmt.Sprintf("assets.txt 의 사이트가 인프라에 없어 기본 사이트를 적용한 노드 %d대: 사이트가 맞는지 확인하십시오.", byUndef)))
	}
	if restartPending {
		fmt.Println(yellow("서비스에 아직 반영되지 않음: 재시작하지 않은 상태입니다."))
	}
	if n := count["mountWARN"]; n > 0 {
		fmt.Println(yellow(fmt.Sprintf("WARN %d대: 서비스를 재시작한 뒤 -check 로 다시 확인하십시오.", n)))
	}
	if n := count["mountHOLD"]; n > 0 {
		fmt.Println(yellow(fmt.Sprintf("보류 %d대: mv_appl.sh 를 실행한 뒤 /etc/auto.appl 기준으로 다시 -check 하십시오.", n)))
	}
	if byReason["mismatch"] > 0 {
		fmt.Println(red("마운트가 설정과 다른 노드: 재시작한 뒤에도 다르면 /appl 을 사용 중이어서 이전 마운트가 남았을 수 있습니다. 강제로 해제하거나 다시 시작하지 않았습니다."))
	}
	if byReason["timeout"] > 0 || count["mountWARN"] > 0 && anyReason(results, "timeout") {
		fmt.Println("응답 없는 노드: df 또는 이름 조회에 종료 신호를 보냈습니다. 커널에서 대기 중이면 바로 종료되지 않을 수 있습니다.")
	}
	if in.IsCCC() {
		fmt.Println("설정 파일과 auto.appl/auto.master 정리를 확인했습니다. 실제 LDAP 로그인은 확인하지 않습니다.")
	} else {
		fmt.Println("설정 파일과 /appl 마운트를 확인했습니다. 실제 LDAP 로그인은 확인하지 않습니다.")
	}
	if len(results) > 0 && count["finalOK"] == len(results) {
		fmt.Println("모두 OK")
	}
	return count["finalFAIL"] > 0
}

func anyReason(results []checkResult, reason string) bool {
	for _, c := range results {
		if c.reason == reason {
			return true
		}
	}
	return false
}

// filesLine 은 설정 파일 결과를 사람이 읽는 줄입니다. FAIL 은 빨간색, 기본 사이트를 적용한 노드는 노란색입니다.
func (c checkResult) filesLine(in config.Infra, cccNum, applPath string) string {
	n := c.node
	if c.problem != "" {
		return red(fmt.Sprintf("%-16s FAIL  %s", n.Host, c.problem))
	}
	set := n.vip
	if set == "" {
		set = "기본"
	}
	var s string
	if in.IsCCC() {
		s = fmt.Sprintf("infra=%s (CCC 번호 %s) site=%s  dns/ntp=%s  auto.appl: 미사용 (CCC)", in.Name, cccNum, n.Site, set)
	} else {
		s = fmt.Sprintf("infra=%s site=%s  dns/ntp=%s  auto.appl: %s 기준", in.Name, n.Site, set, applPath)
		if applPath != "/etc/auto.appl" {
			s += "으로 체크 (/etc 로 원복 전)"
		}
	}
	if n.Source == asset.FromDefault {
		s += "  assets.txt 에 없음 → 기본 사이트 " + n.Site + " 적용"
	} else if n.Source == asset.FromSiteFile {
		s += "  이번에 고른 사이트 " + n.Site + " 적용"
	} else if n.Source == asset.FromUndef {
		s += "  자산현황 사이트 " + n.AssetSite + " 는 인프라에 없음 → 기본 사이트 " + n.Site + " 적용"
	}
	if c.files != stOK {
		what := "다른 파일: " + strings.Join(c.diff, ", ")
		if c.nodeSite != "" {
			what += fmt.Sprintf("  다른 사이트: auto.appl 은 %s 의 값 (기대 %s)", c.nodeSite, n.Site)
		}
		return red(fmt.Sprintf("%-16s FAIL  %s  (%s)", n.Host, what, s))
	}
	s = fmt.Sprintf("%-16s OK    %s", n.Host, s)
	if n.Source == asset.FromDefault || n.Source == asset.FromSiteFile || n.Source == asset.FromUndef {
		return yellow(s)
	}
	return s
}

// mountLine 은 마운트 결과를 사람이 읽는 줄입니다. WARN 과 보류는 노란색, FAIL 은 빨간색입니다.
func (c checkResult) mountLine(mount render.MountMode) string {
	host := fmt.Sprintf("%-16s ", c.node.Host)
	detail := c.message
	if c.current != "-" || c.want != "-" {
		cur := c.current
		if cur == "-" {
			cur = "없음"
		}
		detail = fmt.Sprintf("현재 %s, 설정 %s", cur, c.want)
		if c.message != "" {
			detail = c.message + ": " + detail
		}
	}
	switch c.mount {
	case stOK:
		if c.reason == "ccc" {
			return host + "마운트 OK    (CCC: /appl 미사용)"
		}
		return host + "마운트 OK    /appl = " + c.current
	case stHold:
		return yellow(host + "마운트 보류  " + detail)
	case stWarn:
		return yellow(host + "마운트 WARN  재시작 전: " + detail)
	}
	return red(host + "마운트 FAIL  " + detail)
}

// line 은 노드의 체크 결과를 한 줄로 나타냅니다. 다른 프로그램이 읽으므로 형식을 바꾸지 마십시오(README 3.1-b).
//
//	CHECK|<호스트>|status=<OK|WARN|HOLD|FAIL>|files=<OK|FAIL>|diff=<파일,파일 또는 ->|infra=..|site=..|
//	site_src=<asset|bm|default|site_file>|node_site=<다른 사이트 또는 ->|vip=<default|VIP 이름|none>|appl=<경로>|
//	mount=<OK|WARN|HOLD|FAIL>|mount_reason=..|mount_cur=<현재 또는 ->|mount_want=<설정 또는 ->
//
// site, site_src, vip 의 값은 NODE 줄과 같습니다. (실제로는 줄을 나누지 않습니다)
func (c checkResult) line(infra, applPath string) string {
	dash := func(s string) string {
		if s == "" {
			return "-"
		}
		return s
	}
	return fmt.Sprintf("CHECK|%s|status=%s|files=%s|diff=%s|infra=%s|site=%s|site_src=%s|node_site=%s|vip=%s|appl=%s|mount=%s|mount_reason=%s|mount_cur=%s|mount_want=%s",
		c.node.Host, c.status(), c.files, dash(strings.Join(c.diff, ",")), infra, c.node.Site, c.node.Source,
		dash(c.nodeSite), c.node.vipName(), applPath, c.mount, c.reason, dash(c.current), dash(c.want))
}

// 터미널 색. 터미널이 아니거나 NO_COLOR 가 설정돼 있으면 색을 쓰지 않습니다.
const (
	colorRed    = "31"
	colorYellow = "33"
)

func colorize(f *os.File, code, s string) string {
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 || os.Getenv("NO_COLOR") != "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func red(s string) string    { return colorize(os.Stdout, colorRed, s) }
func yellow(s string) string { return colorize(os.Stdout, colorYellow, s) }
