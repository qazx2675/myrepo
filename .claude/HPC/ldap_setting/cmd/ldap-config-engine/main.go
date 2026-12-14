// ldap-config-engine 은 관리 노드에서 실행되며, 자산현황 파일의 사이트 지정에 따라
// 대상 노드들의 LDAP/DNS/NTP/autofs 설정을 gossh 로 일괄 적용합니다.
//
// 노드에 직접 접속하지 않고, 사이트별 apply 스크립트를 만들어 gossh 로 밀어넣습니다.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"ldap-automation/internal/asset"
	"ldap-automation/internal/config"
	"ldap-automation/internal/monitor"
	"ldap-automation/internal/remote"
	"ldap-automation/internal/render"
)

func main() {
	var (
		confPath         = flag.String("config", "./ldap_config.conf", "설정 파일 경로")
		assetPath        = flag.String("assets", "./assets.txt", "자산현황 파일 경로 (hostname site, 탭 또는 공백 구분)")
		infraName        = flag.String("infra", "", "대상 인프라 이름 (필수). 실수 방지를 위해 기본값 없음")
		cccNum           = flag.String("ccc-num", "", "CCC 전용 인프라(kind = ccc)에 넣을 번호(1~3자리 숫자, 예: 12). CCC 인프라는 필수, 일반 인프라는 지정 불가")
		onlySite         = flag.String("site", "", "이 사이트만 처리 (비우면 전체)")
		onlyHost         = flag.String("host", "", "이 호스트 하나만 처리 (비우면 전체)")
		hostListPath     = flag.String("host-file", "", "이 파일에 나열된 호스트만 처리 (한 줄에 'hostname' 또는 'hostname 새IP', site 정보 없음). 사이트는 -site-file 이 있으면 먼저 보고 없으면 -assets 에서 조회합니다. 새 IP 는 VIP 대역 판단에 씁니다")
		siteFilePath     = flag.String("site-file", "", "이번 실행에만 쓸 호스트별 사이트 파일 ('hostname 사이트', 탭 또는 공백 구분). 자산현황(-assets)보다 먼저 봅니다")
		listUnknownHosts = flag.Bool("list-unknown-hosts", false, "대상 중 자산현황에 없는 호스트와 인프라의 선택 가능 사이트, 기본 사이트만 출력하고 종료 (노드 접속 없음)")
		dryRun           = flag.Bool("dry-run", false, "실제로 바꾸지 않고 바뀔 내용만 보고")
		printScript      = flag.Bool("print-script", false, "apply 스크립트만 표준출력으로 찍고 종료 (-site 필요)")
		root             = flag.String("root", "", "원격에서 기록할 루트 (테스트용. 비우면 실제 /etc)")
		defaultSite      = flag.String("default-site", "", "자산현황에서 못 찾은 호스트에 적용할 site (conf 의 default_site 를 덮어씀)")
		withMonitor      = flag.Bool("monitor", false, "60초가 지나도 안 끝나면 /dev/tty 에 호스트별 진행 화면을 띄우고, Ctrl+C 는 5초 안에 3번 눌러야 종료 (통합 스크립트가 켬)")
		showNodes        = flag.Bool("show-nodes", false, "노드마다 NODE|호스트|site=..|site_src=..|ip=..|ip_src=..|vip=.. 줄을 출력 (VIP 대역이 있는 인프라는 항상 출력)")
		showSites        = flag.Bool("show-sites", false, "노드가 쓰는 사이트마다 SITE|사이트|order=..|uris=..|storage=..|mountpoint=..|wappl_mount=.. 줄을 출력 (ldap_change.sh 의 요약용)")
		noRestart        = flag.Bool("no-restart", false, "서비스를 재시작하지 않음(sss_cache -E 도 생략). 되돌린 파일의 서비스는 SKIP-RESTART 로만 기록 (auto_setup 이 원복 때 켬)")

		applMode = flag.String("appl-mode", "", "새 auto.appl 을 두는 방식: legacy(기본. /etc/auto.appl.bak 에 대기, /root/auto_appl_restore.sh 로 원복), inplace(/etc/auto.appl 에 바로 적용), move(/root/auto.appl 로 이동, /root/mv_appl.sh 로 원복과 재시작)")
		restart  = flag.Bool("restart", false, "적용한 뒤 노드의 서비스를 재시작 (바뀐 파일이 없어도 재시작, 파일 적용에 실패한 노드는 제외). -appl-mode inplace 에만 쓸 수 있음")

		check            = flag.Bool("check", false, "적용하지 않고, 고른 인프라의 값과 노드의 설정 파일, /appl 마운트가 같은지 확인 (-appl-file, -check-script 필요)")
		checkScript      = flag.String("check-script", "", "-check 에 쓸 ldap_check.sh 경로")
		applFile         = flag.String("appl-file", "", "-check 에서 비교할 auto.appl: etc(/etc/auto.appl, /appl 마운트도 확인), root(/root/auto.appl, 마운트는 확인하지 않고 보류)")
		appliedNoRestart = flag.Bool("applied-no-restart", false, "-check 를 '재시작도 이동도 하지 않은 적용' 직후에 실행함. 마운트가 달라도 FAIL 대신 WARN (-appl-file etc 에만 쓸 수 있음)")

		manualInput  = flag.Bool("manual-input", false, "새 인프라를 화면(/dev/tty)에서 입력해 설정 파일에 저장하거나 이번만 사용 (-config, -manual-out, -manual-kind, -mask-secret 과 미리보기의 표준본 불러오기(i/I)에 쓸 접속 옵션만 함께 쓸 수 있음)")
		manualKind   = flag.String("manual-kind", "full", "-manual-input 의 화면 종류: full(기본. 7단계 설정 추가), once(일회성 적용, 저장 안 함), ccc(CCC 설정 추가)")
		manualResult = flag.String("manual-out", "", "-manual-input 의 결과 파일(새로 만듦). 실행한 사용자만 쓰는 폴더(700) 안이어야 하고, '이번만 사용' 설정도 이 폴더에 만듦 (폴더는 부른 쪽이 삭제)")

		listBackups = flag.Bool("list-backups", false, "각 노드에 남아 있는 백업 시점 목록만 조회 (변경 없음)")
		rollback    = flag.Bool("rollback", false, "가장 최근 백업 시점으로 되돌리기")
		rollbackTo  = flag.String("rollback-to", "", "지정한 백업 시점(숫자 14자리)으로 되돌리기")

		gosshPath   = flag.String("gossh", "gossh", "gossh 실행 파일 경로")
		user        = flag.String("u", "root", "SSH 접속 계정")
		password    = flag.String("p", "", "SSH 접속 비밀번호")
		keyPath     = flag.String("i", "", "SSH 키 파일 경로")
		port        = flag.String("P", "22", "SSH 포트")
		concurrency = flag.Int("c", 0, "gossh 동시 접속 수 (0 이면 gossh 기본값)")
		timeoutSec  = flag.Int("t", 0, "gossh 접속 타임아웃 초 (0 이면 gossh 기본값)")
		remotePath  = flag.String("remote-path", "/root/ldap_apply.sh", "원격에 떨어뜨릴 스크립트 경로")

		importBase = flag.Bool("import-base", false, "운영 노드의 설정 파일을 읽어 <설정 파일 폴더>/base/ 에 표준본으로 저장 (-base-el8, -base-el7 중 하나 이상 필요. -config, -root, 접속 옵션만 함께 쓸 수 있음)")
		baseEl8    = flag.String("base-el8", "", "-import-base: 공통 파일과 RHEL 8·9 파일(sssd.conf, chrony.conf)을 읽을 노드")
		baseEl7    = flag.String("base-el7", "", "-import-base: RHEL 6·7 파일(nslcd.conf, ntp.conf)을 읽을 노드. -base-el8 이 없으면 공통 파일도 이 노드에서 읽음")

		previewInfra = flag.String("preview-infra", "", "저장된 인프라의 설정 파일 미리보기 화면을 띄움. 화면에서 e 로 공통 양식을 고치고 i/I 로 표준본을 불러올 수 있음 (-config, -mask-secret, -root 와 접속 옵션만 함께 쓸 수 있음. 없는 인프라면 종료 코드 2)")
		maskSecret   = flag.Bool("mask-secret", false, "미리보기에서 bindpw 를 ******** 로 가림 (-manual-input, -preview-infra 에서만 쓸 수 있음. 기본은 그대로 보임)")
	)
	flag.Parse()
	var setFlags []string
	flag.Visit(func(f *flag.Flag) { setFlags = append(setFlags, f.Name) })
	if err := checkImportFlags(*importBase, *baseEl8, *baseEl7, setFlags); err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(2)
	}
	// 표준본을 읽을 때의 접속 옵션(-import-base, 미리보기 화면의 i/I)
	baseOpts := importOpts{
		confPath: *confPath, el8: *baseEl8, el7: *baseEl7, root: *root,
		remote: remote.Options{
			GosshPath: *gosshPath, User: *user, Password: *password,
			KeyPath: *keyPath, Port: *port, Concurrency: *concurrency, TimeoutSec: *timeoutSec,
		},
	}
	if *importBase {
		os.Exit(runImportBase(baseOpts, os.Stdout))
	}
	if err := checkPreviewFlags(*previewInfra, setFlags); err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(2)
	}
	if *previewInfra != "" {
		os.Exit(runPreview(*confPath, *previewInfra, *maskSecret, baseOpts))
	}
	if err := checkMaskFlag(*manualInput, setFlags); err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(1)
	}
	if err := checkManualFlags(*manualInput, *manualResult, *manualKind); err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(1)
	}
	if *manualInput {
		os.Exit(runManual(*confPath, *manualResult, *manualKind, *maskSecret, baseOpts))
	}

	// 되돌리기 방식은 셋 중 하나만 지정할 수 있습니다.
	var rbMode render.RollbackMode
	rbCount := 0
	if *listBackups {
		rbMode, rbCount = render.RollbackList, rbCount+1
	}
	if *rollback {
		rbMode, rbCount = render.RollbackLatest, rbCount+1
	}
	if *rollbackTo != "" {
		rbMode, rbCount = render.RollbackStamp, rbCount+1
	}
	if rbCount > 1 {
		fmt.Fprintln(os.Stderr, "오류: -list-backups / -rollback / -rollback-to 중 하나만 지정하십시오.")
		os.Exit(1)
	}

	o := opts{
		confPath: *confPath, assetPath: *assetPath, infraName: *infraName, cccNum: *cccNum,
		onlySite: *onlySite, onlyHost: *onlyHost, hostListPath: *hostListPath, siteFilePath: *siteFilePath,
		listUnknownHosts: *listUnknownHosts, dryRun: *dryRun,
		printScript: *printScript, root: *root, defaultSite: *defaultSite, monitor: *withMonitor,
		noRestart: *noRestart, showNodes: *showNodes, showSites: *showSites, rbMode: rbMode, rbStamp: *rollbackTo,
		applMode: *applMode, restart: *restart,
		check: *check, checkScript: *checkScript, applFile: *applFile, appliedNoRestart: *appliedNoRestart,
		remote: remote.Options{
			GosshPath: *gosshPath, User: *user, Password: *password,
			KeyPath: *keyPath, Port: *port, Concurrency: *concurrency,
			TimeoutSec: *timeoutSec, RemotePath: *remotePath,
			Root: *root, DryRun: *dryRun,
		},
	}
	err := o.validate()
	if err == nil {
		err = run(o)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(1)
	}
}

type opts struct {
	confPath         string
	assetPath        string
	infraName        string
	cccNum           string
	onlySite         string
	onlyHost         string
	hostListPath     string
	siteFilePath     string
	listUnknownHosts bool
	dryRun           bool
	printScript      bool
	root             string
	defaultSite      string
	monitor          bool
	noRestart        bool
	showNodes        bool
	showSites        bool
	rbMode           render.RollbackMode
	rbStamp          string
	remote           remote.Options

	applMode string // 지정하지 않으면 빈 문자열(기존 방식)
	restart  bool

	check            bool
	checkScript      string
	applFile         string
	appliedNoRestart bool
}

// validate 는 같이 쓸 수 없는 옵션을 노드에 접속하기 전에 막습니다.
func (o opts) validate() error {
	switch render.ApplMode(o.applMode) {
	case "", render.ApplLegacy, render.ApplInplace, render.ApplMove:
	default:
		return fmt.Errorf("-appl-mode 는 legacy, inplace, move 중 하나여야 합니다: %q", o.applMode)
	}
	if o.rbMode != "" && (o.applMode != "" || o.restart) {
		return fmt.Errorf("-appl-mode 와 -restart 는 적용할 때만 쓸 수 있습니다 (롤백에서는 -no-restart 만 쓸 수 있음)")
	}
	if o.rbMode != "" && o.cccNum != "" {
		return fmt.Errorf("-ccc-num 은 롤백과 함께 쓸 수 없습니다")
	}
	if o.rbMode != "" && o.siteFilePath != "" {
		return fmt.Errorf("-site-file 은 롤백과 함께 쓸 수 없습니다")
	}
	if o.listUnknownHosts {
		if o.rbMode != "" || o.check || o.printScript || o.dryRun || o.applMode != "" || o.restart || o.noRestart {
			return fmt.Errorf("-list-unknown-hosts 는 롤백, -check, -print-script, -dry-run, -appl-mode, -restart, -no-restart 와 함께 쓸 수 없습니다")
		}
		if o.checkScript != "" || o.applFile != "" || o.appliedNoRestart {
			return fmt.Errorf("-check-script, -appl-file, -applied-no-restart 는 -check 와 함께만 쓸 수 있습니다")
		}
		return nil
	}
	if o.restart && render.ApplMode(o.applMode) != render.ApplInplace {
		return fmt.Errorf("-restart 는 -appl-mode inplace 와 함께만 쓸 수 있습니다")
	}
	if o.restart && o.noRestart {
		return fmt.Errorf("-restart 와 -no-restart 는 함께 쓸 수 없습니다")
	}
	if !o.check {
		if o.checkScript != "" || o.applFile != "" || o.appliedNoRestart {
			return fmt.Errorf("-check-script, -appl-file, -applied-no-restart 는 -check 와 함께만 쓸 수 있습니다")
		}
		return nil
	}
	if o.rbMode != "" || o.applMode != "" || o.restart || o.noRestart || o.dryRun || o.printScript {
		return fmt.Errorf("-check 는 롤백, -appl-mode, -restart, -no-restart, -dry-run, -print-script 와 함께 쓸 수 없습니다")
	}
	if o.checkScript == "" {
		return fmt.Errorf("-check 에는 -check-script <ldap_check.sh 경로> 가 필요합니다")
	}
	if o.applFile != "" && o.applFile != "etc" && o.applFile != "root" {
		return fmt.Errorf("-check 에는 -appl-file etc 또는 -appl-file root 가 필요합니다")
	}
	if o.appliedNoRestart && o.applFile == "root" {
		return fmt.Errorf("-applied-no-restart 는 -appl-file etc 와 함께만 쓸 수 있습니다")
	}
	return nil
}

func run(o opts) error {
	// 되돌리기는 인프라·사이트 값이 필요 없습니다.
	// 노드에 남아 있는 백업 파일만 보고 판단하므로 설정 파일도 읽지 않습니다.
	if o.rbMode != "" {
		return runRollback(o)
	}

	cfg, err := config.Load(o.confPath)
	if err != nil {
		return fmt.Errorf("설정 파일: %w", err)
	}

	if o.infraName == "" {
		return fmt.Errorf("-infra 를 지정하십시오. 정의된 인프라: %s",
			strings.Join(cfg.InfraNames(), ", "))
	}
	in, ok := cfg.Infras[o.infraName]
	if !ok {
		return fmt.Errorf("인프라 %q 가 설정에 없습니다. 정의된 인프라: %s",
			o.infraName, strings.Join(cfg.InfraNames(), ", "))
	}

	// URI 순서를 정할 수 없는 사이트가 있으면 한 대도 건드리기 전에 입력할 항목을 알리고 멈춥니다.
	if err := in.Ready(); err != nil {
		return err
	}
	in, err = resolveCCC(in, o.cccNum, o.applMode)
	if err != nil {
		return err
	}
	if o.listUnknownHosts {
		return runListUnknownHosts(o, cfg, in)
	}
	if o.check {
		if in.IsCCC() {
			if o.applFile == "root" {
				return fmt.Errorf("인프라 %q 는 CCC 전용 인프라(/appl 미사용)여서 -appl-file root 를 쓸 수 없습니다", in.Name)
			}
		} else if o.applFile == "" {
			return fmt.Errorf("-check 에는 -appl-file etc 또는 -appl-file root 가 필요합니다")
		}
	}

	// 자산현황에 없는 호스트에 쓸 사이트: -default-site → 인프라별 default_site → 공통 default_site.
	// 이 값을 쓰는 대상이 있을 때만 아래 checkDefaultSite 에서 검사합니다.
	// (통합 스크립트는 -default-site 로 운영자 conf 를 건드리지 않고 값을 넘깁니다)
	defaultSite := cfg.DefaultSiteFor(in, o.defaultSite)

	// -print-script 는 자산현황 없이도 동작합니다(스크립트 확인·테스트용).
	if o.printScript {
		if o.onlySite == "" {
			return fmt.Errorf("-print-script 에는 -site 가 필요합니다. 정의된 사이트: %s",
				strings.Join(in.SiteNames(), ", "))
		}
		s, err := applyScript(in, cfg.S4, o.onlySite, o)
		if err != nil {
			return err
		}
		if in.HasVIP() {
			fmt.Fprintln(os.Stderr, "참고: 이 인프라에는 VIP 대역이 있습니다. -print-script 는 노드 IP 를 알 수 없어 기본 DNS/NTP 로 만든 스크립트를 출력합니다.")
		}
		fmt.Print(s)
		return nil
	}

	targets, err := loadTargets(o, defaultSite, false)
	if err != nil {
		return err
	}
	if err := checkSiteFile(targets, in); err != nil {
		return err
	}

	// 자산현황의 사이트가 인프라에 정의되어 있지 않으면(예: SDS) 기본 사이트를 따릅니다. 멈추지 않고 경고만 냅니다.
	fallbackUndefSites(targets, in, defaultSite)
	if err := checkDefaultSite(targets, in); err != nil {
		return err
	}

	// 기본 사이트도 없어 남은 모르는 사이트가 있으면 아무것도 건드리지 않고 멈춥니다.
	bySite := asset.GroupBySite(targets)
	sites := make([]string, 0, len(bySite))
	for s := range bySite {
		if _, ok := in.Sites[s]; !ok {
			return fmt.Errorf("자산현황의 사이트 %q 가 인프라 %q 에 정의되어 있지 않고 쓸 수 있는 기본 사이트(default_site)도 없습니다 (정의된 사이트: %s). infra.%s.default_site, 공통 default_site 또는 -default-site 로 지정하십시오",
				s, in.Name, strings.Join(in.SiteNames(), ", "), in.Name)
		}
		sites = append(sites, s)
	}
	sort.Strings(sites)

	// VIP 대역이 있는 인프라만 노드 IP 를 확인합니다. 없는 인프라는 IP 가 필요 없으므로 접속하지 않습니다.
	// (확인은 읽기만 하고 아무것도 바꾸지 않으므로 dry-run 에서도 합니다)
	nodes := newNodes(targets)
	if in.HasVIP() {
		resolveVIPs(nodes, in, o.remote)
	}

	if o.check {
		return runCheck(o, cfg, in, nodes, sites)
	}

	mode := "적용"
	if o.dryRun {
		mode = "DRY-RUN (실제 변경 없음)"
	}
	if in.IsCCC() {
		fmt.Printf("인프라=%s (CCC 번호=%s)  대상=%d대  사이트=%s  모드=%s\n",
			in.Name, o.cccNum, len(targets), strings.Join(sites, ","), mode)
	} else {
		fmt.Printf("인프라=%s  대상=%d대  사이트=%s  모드=%s\n",
			in.Name, len(targets), strings.Join(sites, ","), mode)
	}
	if o.applMode != "" {
		fmt.Println(applSummary(in, o))
	}
	if o.root != "" {
		fmt.Printf("경고: -root=%s 로 실제 /etc 가 아닌 곳에 기록합니다 (테스트 모드)\n", o.root)
	}
	var tmplPaths []string
	for _, p := range config.TemplatePaths {
		if in.IsCCC() && p == "/etc/auto.appl" {
			continue
		}
		if _, ok := in.Templates[p]; ok {
			tmplPaths = append(tmplPaths, p)
		}
	}
	if len(tmplPaths) > 0 {
		fmt.Println("양식으로 전체를 바꾸는 파일 (OS 와 s4 예외에 따라 그 노드가 쓰는 파일만 적용):")
		for _, p := range tmplPaths {
			t := in.Templates[p]
			fmt.Printf("  %s (%s 양식)\n", p, t.Scope())
		}
	}
	if in.HasVIP() || o.showNodes {
		for _, n := range nodes {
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
		return applyScript(gin, cfg.S4, site, o)
	})
	if err != nil {
		return fmt.Errorf("%w. 한 대도 바꾸지 않고 멈춥니다", err)
	}
	execRuns(runs, "LDAP 설정", o)

	totals := map[string]int{}
	status := map[string]string{} // 호스트별 결과 (NODERESULT 줄)
	for _, sr := range runs {
		site, hosts, results, raw, runErr := sr.label, sr.hosts, sr.results, sr.raw, sr.runErr

		if len(results) == 0 {
			fmt.Printf("[%s] gossh 출력이 비어 있습니다.\n", site)
			if runErr != nil {
				fmt.Printf("[%s] gossh 오류: %v\n", site, runErr)
			}
			if strings.TrimSpace(raw) != "" {
				fmt.Println(indent(raw))
			}
			totals["NORESULT"] += len(hosts)
			for _, h := range hosts {
				status[h] = "NORESULT"
			}
			continue
		}

		reported := map[string]bool{}
		for _, r := range results {
			st := r.Summary()
			reported[r.Host] = true
			totals[st]++
			status[r.Host] = st
			if st == "FAIL" || st == "NORESULT" {
				fmt.Println(red(fmt.Sprintf("  %-24s %s", r.Host, st)))
				for _, l := range r.Lines {
					fmt.Printf("      %s\n", l)
				}
			} else {
				fmt.Printf("  %-24s %s\n", r.Host, st)
				if o.applMode != "" {
					printNotes(r.Lines, append(restartNotes, pendingNotes...)...)
				}
			}
		}
		for _, h := range hosts {
			if !reported[h] {
				totals["UNREACHABLE"]++
				status[h] = "UNREACHABLE"
				fmt.Println(red(fmt.Sprintf("  %-24s UNREACHABLE (gossh 응답 없음)", h)))
			}
		}
		if o.dryRun && len(tmplPaths) > 0 {
			printTemplateDiff(site, results)
		}
	}

	// IP 를 확인하지 못한 노드는 바꾸지 않고 실패로 알립니다(기본 DNS/NTP 로 대신 적용하지 않습니다).
	for _, n := range nodes {
		if n.failMsg != "" {
			totals["FAIL"]++
			status[n.Host] = "FAIL"
			fmt.Printf("%s\n      %s\n", red(fmt.Sprintf("  %-24s FAIL", n.Host)), n.failMsg)
		}
	}

	if o.applMode != "" {
		// 다른 프로그램이 읽는 줄입니다. 형식을 바꾸지 마십시오(README 3.1-b).
		for _, n := range nodes {
			fmt.Printf("NODERESULT|%s|status=%s|appl_mode=%s|restart=%s|dry_run=%s\n",
				n.Host, status[n.Host], o.applMode, yesNo(o.restart), yesNo(o.dryRun))
		}
	}

	fmt.Println(strings.Repeat("-", 70))
	keys := make([]string, 0, len(totals))
	for k := range totals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("%-12s %d대\n", k, totals[k])
	}

	if !o.dryRun {
		fmt.Println()
		fmt.Println("★ 적용이 끝났습니다. 대상 서버 중 무작위로 몇 대에 직접 접속해")
		fmt.Println("  설정이 실제로 반영됐는지 반드시 눈으로 확인하십시오.")
	}

	if totals["FAIL"] > 0 || totals["UNREACHABLE"] > 0 || totals["NORESULT"] > 0 {
		os.Exit(2)
	}
	return nil
}

// applyScript 는 옵션에 맞는 apply 스크립트를 만듭니다.
func applyScript(in config.Infra, s4 config.S4Rule, site string, o opts) (string, error) {
	mode := render.ApplMode(o.applMode)
	if mode == "" {
		mode = render.ApplLegacy
	}
	return render.ApplyScriptMode(in, s4, site, o.noRestart, mode, o.restart)
}

// resolveCCC 는 CCC 인프라와 -ccc-num 조합을 검사하고, CCC 인프라면 {N} 을 번호로 바꾼 사본을 돌려줍니다.
func resolveCCC(in config.Infra, cccNum, applMode string) (config.Infra, error) {
	if in.IsCCC() {
		if cccNum == "" {
			return config.Infra{}, fmt.Errorf("인프라 %q 는 CCC 전용 인프라(kind = ccc)이므로 -ccc-num <1~3자리 숫자> 를 지정해야 합니다", in.Name)
		}
		if render.ApplMode(applMode) == render.ApplMove {
			return config.Infra{}, fmt.Errorf("인프라 %q 는 CCC 전용 인프라(/appl 미사용)여서 -appl-mode move 를 쓸 수 없습니다", in.Name)
		}
		return in.WithCCCNumber(cccNum)
	}
	if cccNum != "" {
		return config.Infra{}, fmt.Errorf("인프라 %q 는 일반 인프라여서 -ccc-num 을 지정할 수 없습니다", in.Name)
	}
	return in, nil
}

// applSummary 는 auto.appl 처리 방식과 재시작 여부를 보여주는 줄입니다.
func applSummary(in config.Infra, o opts) string {
	var appl string
	if in.IsCCC() {
		appl = "사용 안 함 (CCC: 기존 /etc/auto.appl 백업 이동, /etc/auto.master 정리)"
	} else {
		appl = map[render.ApplMode]string{
			render.ApplLegacy:  "/etc/auto.appl.bak 에 대기 (원복: /root/auto_appl_restore.sh)",
			render.ApplInplace: "/etc/auto.appl 에 바로 적용",
			render.ApplMove:    "/root/auto.appl 로 이동 (원복과 재시작: /root/mv_appl.sh)",
		}[render.ApplMode(o.applMode)]
	}
	restart := "안 함"
	if o.restart {
		restart = "함"
	}
	return fmt.Sprintf("auto.appl: %s, 서비스 재시작: %s", appl, restart)
}

// 성공한 노드에서도 보여줄 노드 출력의 종류입니다.
var (
	pendingNotes = []string{"NOTE", "RETIRED", "WOULD-RETIRE"} // 안내, 치운 대기 파일
	restartNotes = []string{"RESTARTED", "WOULD-RESTART", "SKIP-RESTART"}
)

func printNotes(lines []string, kinds ...string) {
	for _, l := range lines {
		for _, k := range kinds {
			if strings.HasPrefix(l, "APPLY|"+k+"|") {
				fmt.Printf("      %s\n", l)
			}
		}
	}
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// siteRun 은 노드 묶음 하나에 보낼 명령과 그 결과입니다.
type siteRun struct {
	label    string
	hosts    []string
	hostFile string
	cleanup  func()
	cmdline  string
	results  []remote.Result
	raw      string
	runErr   error
}

// buildRuns 는 (사이트, VIP 대역)마다 명령을 전부 만들고 크기까지 확인합니다.
// 하나라도 실패하면 gossh 를 한 번도 부르지 않고 오류를 돌려줍니다. 적용과 체크가 같이 씁니다.
func buildRuns(in config.Infra, nodes []*node, ro remote.Options, script func(config.Infra, string) (string, error)) ([]*siteRun, error) {
	var runs []*siteRun
	fail := func(err error) ([]*siteRun, error) {
		for _, r := range runs {
			r.cleanup()
		}
		return nil, err
	}
	for _, g := range groupNodes(nodes) {
		gin := in
		if g.vip != "" {
			gin = in.WithVIP(vipByName(in, g.vip))
		}
		s, err := script(gin, g.site)
		if err != nil {
			return fail(err)
		}
		cmdline := remote.BuildCommand(s, ro)
		if err := remote.CheckSize(cmdline); err != nil {
			return fail(fmt.Errorf("사이트 %q: %w. 설정 파일의 양식 내용을 줄이십시오", g.label(), err))
		}
		hostFile, cleanup, err := remote.WriteHostFile(g.hosts)
		if err != nil {
			return fail(fmt.Errorf("호스트 목록 임시파일: %w", err))
		}
		runs = append(runs, &siteRun{label: g.label(), hosts: g.hosts, hostFile: hostFile,
			cleanup: cleanup, cmdline: cmdline})
	}
	return runs, nil
}

// execRuns 는 묶음들을 동시에 실행합니다. 예전에는 사이트를 하나씩 순서대로 돌려서, 한
// 사이트에 CPU 를 거의 못 받는 VM 이 있으면(몇 시간~며칠 걸릴 수 있음) 다른
// 사이트는 시작조차 못 했습니다. 결과 출력은 예전과 같은 사이트 순서로 합니다.
// VIP 대역이 없는 인프라는 묶음이 사이트와 같아서 예전과 똑같이 동작합니다.
func execRuns(runs []*siteRun, title string, o opts) {
	var allHosts []string
	for _, r := range runs {
		allHosts = append(allHosts, r.hosts...)
	}
	if o.monitor && len(allHosts) > 0 {
		o.remote.Monitor = monitor.New(title, allHosts, ldapMonitorLabel, os.Stdout)
		o.remote.Monitor.Start()
	}
	var wg sync.WaitGroup
	for _, r := range runs {
		fmt.Printf("[%s] %d대 → gossh 전송\n", r.label, len(r.hosts))
		wg.Add(1)
		go func(r *siteRun) {
			defer wg.Done()
			r.results, r.raw, r.runErr = remote.Run(r.hostFile, r.cmdline, o.remote)
			r.cleanup()
		}(r)
	}
	wg.Wait()
	o.remote.Monitor.Stop() // 부른 쪽에서 os.Exit 할 수 있으므로 여기서 화면 원복
}

// fallbackUndefSites 는 자산현황의 사이트가 인프라에 정의되어 있지 않은 대상(예: SDS)에 기본 사이트를 적용하고 경고합니다.
// 기본 사이트가 없으면 그대로 두어, 뒤의 사이트 확인에서 멈추게 합니다.
func fallbackUndefSites(targets []asset.Entry, in config.Infra, defaultSite string) {
	if defaultSite == "" {
		return
	}
	bySite := map[string][]string{}
	var order []string
	for i := range targets {
		e := &targets[i]
		if e.Source != asset.FromAsset && e.Source != asset.FromBM {
			continue
		}
		if _, ok := in.Sites[e.Site]; ok {
			continue
		}
		if _, ok := bySite[e.Site]; !ok {
			order = append(order, e.Site)
		}
		bySite[e.Site] = append(bySite[e.Site], e.Host)
		e.AssetSite, e.Site, e.Source = e.Site, defaultSite, asset.FromUndef
	}
	for _, s := range order {
		fmt.Fprintln(os.Stderr, colorize(os.Stderr, colorYellow, fmt.Sprintf(
			"경고: 자산현황의 사이트 %q 가 인프라 %q 에 정의되어 있지 않아 기본 사이트(%q) 적용 (%d대): %s",
			s, in.Name, defaultSite, len(bySite[s]), strings.Join(bySite[s], ", "))))
	}
}

// checkDefaultSite 는 기본 사이트를 쓰는 대상이 있을 때, 그 사이트가 인프라에 있는지 봅니다.
// 조용히 적용되는 값이므로 틀렸으면 한 대도 건드리기 전에 멈춰야 합니다.
func checkDefaultSite(targets []asset.Entry, in config.Infra) error {
	site := ""
	var hosts []string
	for _, e := range targets {
		if _, ok := in.Sites[e.Site]; (e.Source == asset.FromDefault || e.Source == asset.FromUndef) && !ok {
			site = e.Site
			hosts = append(hosts, e.Host)
		}
	}
	if len(hosts) == 0 {
		return nil
	}
	return fmt.Errorf("default_site %q 가 인프라 %q 에 정의되어 있지 않습니다 (정의된 사이트: %s, 기본 사이트가 필요한 호스트: %s)",
		site, in.Name, strings.Join(in.SiteNames(), ", "), strings.Join(hosts, ", "))
}

// checkSiteFile 은 -site-file 로 지정한 사이트가 인프라에 정의되어 있는지 확인합니다.
func checkSiteFile(targets []asset.Entry, in config.Infra) error {
	for _, e := range targets {
		if e.Source == asset.FromSiteFile {
			if _, ok := in.Sites[e.Site]; !ok {
				return fmt.Errorf("-site-file 의 호스트 %q 에 지정한 사이트 %q 가 인프라 %q 에 정의되어 있지 않습니다 (정의된 사이트: %s)",
					e.Host, e.Site, in.Name, strings.Join(in.SiteNames(), ", "))
			}
		}
	}
	return nil
}

// runListUnknownHosts 는 대상 중 자산현황에서 찾을 수 없는 호스트와
// 선택한 인프라에서 쓸 수 있는 사이트, 기본 사이트를 출력하고 종료합니다(노드 접속 없음).
//
//	UNKNOWN|<호스트>
//	SITES|<사이트1,사이트2,...>
//	DEFAULT_SITE|<기본 사이트 또는 빈 값>
func runListUnknownHosts(o opts, cfg *config.Config, in config.Infra) error {
	unknowns, err := findUnknownHosts(o)
	if err != nil {
		return err
	}
	for _, h := range unknowns {
		fmt.Printf("UNKNOWN|%s\n", h)
	}
	fmt.Printf("SITES|%s\n", strings.Join(orderedSiteNames(in.SiteNames()), ","))
	ds := cfg.DefaultSiteFor(in, o.defaultSite)
	if _, ok := in.Sites[ds]; !ok {
		ds = ""
	}
	fmt.Printf("DEFAULT_SITE|%s\n", ds)
	return nil
}

// orderedSiteNames 는 표준 사이트(MR, DSR-B, DSR-C, HPC)를 먼저 두고 나머지는 이름순으로 정렬합니다.
func orderedSiteNames(names []string) []string {
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	var out, rest []string
	for _, std := range config.StandardSites {
		if have[std] {
			out = append(out, std)
			delete(have, std)
		}
	}
	for n := range have {
		rest = append(rest, n)
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// findUnknownHosts 는 -host-file 대상 중 -site-file 과 자산현황(-assets, ev01~03 BM 이름 조회 포함)
// 어디에서도 찾을 수 없는 호스트를 입력 순서대로 돌려줍니다.
func findUnknownHosts(o opts) ([]string, error) {
	entries, err := asset.Load(o.assetPath)
	if err != nil {
		return nil, fmt.Errorf("자산현황 파일: %w", err)
	}
	overrides, _, err := loadSiteOverrides(o.siteFilePath)
	if err != nil {
		return nil, err
	}
	if o.hostListPath == "" {
		return nil, nil
	}
	wanted, err := asset.LoadHostIPs(o.hostListPath)
	if err != nil {
		return nil, fmt.Errorf("작업 대상 목록(-host-file): %w", err)
	}
	byAll := map[string]asset.Entry{}
	for _, e := range entries {
		byAll[e.Host] = e
	}
	var unknown []string
	for _, w := range wanted {
		h := w.Host
		if o.onlyHost != "" && h != o.onlyHost {
			continue
		}
		if _, ok := overrides[h]; ok {
			continue
		}
		if _, ok := byAll[h]; ok {
			continue
		}
		if base, ok := asset.StripEV(h); ok {
			if _, ok := byAll[base]; ok {
				continue
			}
		}
		unknown = append(unknown, h)
	}
	return unknown, nil
}

func loadSiteOverrides(path string) (map[string]asset.Entry, []asset.Entry, error) {
	if path == "" {
		return nil, nil, nil
	}
	list, err := asset.LoadSiteFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("임시 사이트 파일(-site-file): %w", err)
	}
	m := make(map[string]asset.Entry, len(list))
	for _, e := range list {
		m[e.Host] = e
	}
	return m, list, nil
}

// templateDiffPrefix 는 노드가 양식 파일의 diff(비밀번호를 가린 것)를 보낼 때 줄 앞에 붙입니다.
const templateDiffPrefix = "TDIFF|"

// printTemplateDiff 는 같은 값을 적용하는 노드 묶음에서 대표 1대의 양식 파일 diff 를 보여줍니다.
// dry-run 에 성공한 노드 중 바뀔 내용이 있는 첫 노드를 대표로 하고, 없으면 성공한 첫 노드로 합니다.
func printTemplateDiff(group string, results []remote.Result) {
	host := ""
	var diff []string
	for _, r := range results {
		if st := r.Summary(); st != "OK" && st != "NOCHANGE" {
			continue
		}
		if host == "" {
			host = r.Host
		}
		for _, l := range r.Lines {
			if strings.HasPrefix(l, templateDiffPrefix) {
				diff = append(diff, strings.TrimPrefix(l, templateDiffPrefix))
			}
		}
		if len(diff) > 0 {
			host = r.Host
			break
		}
	}
	if host == "" {
		fmt.Printf("[%s] 양식 파일 변경 내용: dry-run 에 성공한 노드가 없어 표시할 수 없습니다.\n", group)
		return
	}
	fmt.Printf("[%s] 양식 파일 변경 내용 (대표 노드 %s, 비밀번호는 **** 로 가림):\n", group, host)
	if len(diff) == 0 {
		fmt.Println("    바뀌는 내용 없음")
		return
	}
	for _, l := range diff {
		fmt.Printf("    %s\n", l)
	}
}

// ldapMonitorLabel 은 진행 화면에 보일 호스트 상태입니다(apply_body.sh 의 RESULT 줄 기준).
func ldapMonitorLabel(lines []string) (string, bool) {
	switch st := (remote.Result{Lines: lines}).Summary(); st {
	case "OK":
		return "완료(OK)", false
	case "NOCHANGE":
		return "완료(이미 같은 값)", false
	case "WARN", "HOLD": // 체크 결과
		return "완료(" + st + ")", false
	default:
		return "실패(" + st + ")", true
	}
}

// loadTargets 는 -site-file(있으면 우선)과 자산현황(-assets)을 사이트 판정 기준으로 읽고,
// -site / -host / -host-file 필터를 적용합니다.
//
// -host-file 은 "어떤 호스트를 고를지" 만 정할 뿐, site 는 절대 이 파일에서
// 가져오지 않습니다 — site 는 항상 -site-file → -assets(자산현황) → defaultSite 순서로 옵니다.
//
// -host-file 의 호스트를 찾는 순서:
//  1. -site-file (이번 실행에만 지정한 사이트)
//  2. 자산현황(-assets) 이름 그대로 조회
//  3. ev01~ev03 접미사를 떼고 BM 이름으로 재조회 (site 만 BM 것을 쓰고,
//     SSH 대상 이름은 원래 VM 이름을 유지)
//  4. defaultSite 적용 (경고 출력)
//  5. keepUnmatched 면 site 없이 그대로 포함(롤백용), 아니면 아무것도 바꾸기 전에 오류로 멈춤
//
// 각 항목의 Source 에는 사이트를 어디서 찾았는지(site_file, 자산현황, BM 이름, 기본 사이트)를 남깁니다.
func loadTargets(o opts, defaultSite string, keepUnmatched bool) ([]asset.Entry, error) {
	entries, err := asset.Load(o.assetPath)
	if err != nil {
		return nil, fmt.Errorf("자산현황 파일: %w", err)
	}
	overrides, overrideList, err := loadSiteOverrides(o.siteFilePath)
	if err != nil {
		return nil, err
	}

	var targets []asset.Entry
	if o.hostListPath == "" {
		usedOverride := map[string]bool{}
		for _, e := range entries {
			if ov, ok := overrides[e.Host]; ok {
				e = ov
				usedOverride[e.Host] = true
			}
			if o.onlySite != "" && e.Site != o.onlySite {
				continue
			}
			if o.onlyHost != "" && e.Host != o.onlyHost {
				continue
			}
			targets = append(targets, e)
		}
		for _, ov := range overrideList {
			if usedOverride[ov.Host] {
				continue
			}
			if o.onlySite != "" && ov.Site != o.onlySite {
				continue
			}
			if o.onlyHost != "" && ov.Host != o.onlyHost {
				continue
			}
			targets = append(targets, ov)
		}
	} else {
		wanted, err := asset.LoadHostIPs(o.hostListPath)
		if err != nil {
			return nil, fmt.Errorf("작업 대상 목록(-host-file): %w", err)
		}
		// byHost: -site/-host 필터가 걸린 대상 (정확 일치용)
		byHost := map[string]asset.Entry{}
		for _, e := range entries {
			if o.onlySite != "" && e.Site != o.onlySite {
				continue
			}
			if o.onlyHost != "" && e.Host != o.onlyHost {
				continue
			}
			byHost[e.Host] = e
		}
		// byAll: 필터 전 전체 자산현황 (ev 축약 BM 조회용 — 필터를 우회하는
		// 이유는, host-file 이 "이 호스트를 처리하라" 고 이미 명시했기 때문)
		byAll := map[string]asset.Entry{}
		for _, e := range entries {
			byAll[e.Host] = e
		}

		var filtered []asset.Entry
		var viaEV, viaDefault, missing []string
		for _, w := range wanted {
			h := w.Host
			if ov, ok := overrides[h]; ok {
				if (o.onlyHost == "" || h == o.onlyHost) && (o.onlySite == "" || ov.Site == o.onlySite) {
					ov.IP = w.IP
					filtered = append(filtered, ov)
				}
				continue
			}
			if e, ok := byHost[h]; ok {
				e.IP = w.IP
				filtered = append(filtered, e)
				continue
			}
			// 자산현황에는 있지만 -site/-host 로 걸러진 호스트는 이번 처리 대상이 아닙니다.
			// (기본 사이트가 필요한 호스트와 섞이면 안 됩니다)
			if _, ok := byAll[h]; ok {
				continue
			}
			if base, ok := asset.StripEV(h); ok {
				if e, ok := byAll[base]; ok {
					filtered = append(filtered, asset.Entry{Host: h, Site: e.Site, Line: e.Line, Source: asset.FromBM, IP: w.IP})
					viaEV = append(viaEV, h+"→"+base)
					continue
				}
			}
			if defaultSite != "" {
				filtered = append(filtered, asset.Entry{Host: h, Site: defaultSite, Source: asset.FromDefault, IP: w.IP})
				viaDefault = append(viaDefault, h)
				continue
			}
			if keepUnmatched {
				filtered = append(filtered, asset.Entry{Host: h, IP: w.IP})
				continue
			}
			missing = append(missing, h)
		}
		if len(viaEV) > 0 {
			fmt.Fprintf(os.Stderr,
				"정보: 자산현황에 VM 이 없어 BM 기준으로 site 판정: %s\n", strings.Join(viaEV, ", "))
		}
		if len(viaDefault) > 0 {
			fmt.Fprintln(os.Stderr, colorize(os.Stderr, colorYellow, fmt.Sprintf(
				"경고: 자산현황에서 못 찾아 default_site(%q) 적용 (%d대): %s",
				defaultSite, len(viaDefault), strings.Join(viaDefault, ", "))))
		}
		if len(missing) > 0 {
			return nil, fmt.Errorf("다음 호스트는 자산현황(%s)에 없고 쓸 수 있는 기본 사이트(default_site)도 없습니다: %s\n"+
				"  infra.%s.default_site, 공통 default_site 또는 -default-site 로 지정하거나 자산현황에 추가하십시오. 한 대도 바꾸지 않고 멈춥니다",
				o.assetPath, strings.Join(missing, ", "), o.infraName)
		}
		targets = filtered
	}

	if len(targets) == 0 {
		return nil, fmt.Errorf("조건에 맞는 대상 호스트가 없습니다")
	}
	return targets, nil
}

// runRollback 은 백업 조회 또는 되돌리기를 수행합니다.
//
// 적용과 달리 사이트별로 스크립트가 갈리지 않으므로 gossh 를 한 번만 호출합니다.
func runRollback(o opts) error {
	script, err := render.RollbackScript(o.rbMode, o.rbStamp, o.noRestart)
	if err != nil {
		return err
	}

	// -print-script 는 자산현황 없이도 동작합니다(스크립트 확인·테스트용).
	if o.printScript {
		fmt.Print(script)
		return nil
	}

	// 롤백은 site 가 필요 없으므로, 자산현황에 없는 호스트도 대상에 남깁니다.
	// (적용 때 default_site 로만 포함됐던 호스트가 롤백에서 빠지면, 그 호스트만
	//  원복이 안 되는 구멍이 생깁니다.)
	targets, err := loadTargets(o, "", true)
	if err != nil {
		return err
	}

	hosts := make([]string, 0, len(targets))
	for _, e := range targets {
		hosts = append(hosts, e.Host)
	}
	sort.Strings(hosts)

	switch o.rbMode {
	case render.RollbackList:
		fmt.Printf("백업 시점 조회  대상=%d대\n", len(hosts))
	case render.RollbackLatest:
		fmt.Printf("되돌리기(가장 최근 시점)  대상=%d대  모드=%s\n", len(hosts), modeLabel(o.dryRun))
	case render.RollbackStamp:
		fmt.Printf("되돌리기(시점 %s)  대상=%d대  모드=%s\n", o.rbStamp, len(hosts), modeLabel(o.dryRun))
	}
	if o.root != "" {
		fmt.Printf("경고: -root=%s 로 실제 /etc 가 아닌 곳을 대상으로 합니다 (테스트 모드)\n", o.root)
	}
	fmt.Println(strings.Repeat("-", 70))

	hostFile, cleanup, err := remote.WriteHostFile(hosts)
	if err != nil {
		return fmt.Errorf("호스트 목록 임시파일: %w", err)
	}
	defer cleanup()

	cmdline := remote.BuildCommand(script, o.remote)
	if err := remote.CheckSize(cmdline); err != nil {
		return err
	}
	results, raw, runErr := remote.Run(hostFile, cmdline, o.remote)
	if len(results) == 0 {
		if runErr != nil {
			fmt.Printf("gossh 오류: %v\n", runErr)
		}
		if strings.TrimSpace(raw) != "" {
			fmt.Println(indent(raw))
		}
		return fmt.Errorf("gossh 출력이 비어 있습니다")
	}

	totals := map[string]int{}
	reported := map[string]bool{}
	for _, r := range results {
		reported[r.Host] = true
		st := r.Summary()
		totals[st]++

		if o.rbMode == render.RollbackList {
			// BACKUP|<시점>|<파일들> 줄만 보여줍니다.
			fmt.Printf("  %s\n", r.Host)
			shown := false
			for _, l := range r.Lines {
				if strings.HasPrefix(l, "BACKUP|") {
					f := strings.SplitN(l, "|", 3)
					fmt.Printf("      %s   %s\n", f[1], f[2])
					shown = true
				}
			}
			if !shown {
				fmt.Printf("      (백업 없음)\n")
			}
			continue
		}

		fmt.Printf("  %-24s %s\n", r.Host, st)
		if st == "FAIL" || st == "NORESULT" {
			for _, l := range r.Lines {
				fmt.Printf("      %s\n", l)
			}
		} else {
			printNotes(r.Lines, pendingNotes...)
		}
	}
	for _, h := range hosts {
		if !reported[h] {
			totals["UNREACHABLE"]++
			fmt.Printf("  %-24s UNREACHABLE (gossh 응답 없음)\n", h)
		}
	}

	fmt.Println(strings.Repeat("-", 70))
	keys := make([]string, 0, len(totals))
	for k := range totals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("%-12s %d대\n", k, totals[k])
	}

	if o.rbMode != render.RollbackList && !o.dryRun {
		fmt.Println()
		fmt.Println("★ 되돌리기가 끝났습니다. 대상 서버 중 무작위로 몇 대에 직접 접속해")
		fmt.Println("  설정이 실제로 복원됐는지 반드시 눈으로 확인하십시오.")
	}

	if totals["FAIL"] > 0 || totals["UNREACHABLE"] > 0 || totals["NORESULT"] > 0 {
		os.Exit(2)
	}
	return nil
}

func modeLabel(dryRun bool) string {
	if dryRun {
		return "DRY-RUN (실제 변경 없음)"
	}
	return "적용"
}

func indent(s string) string {
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		b.WriteString("    ")
		b.WriteString(l)
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
