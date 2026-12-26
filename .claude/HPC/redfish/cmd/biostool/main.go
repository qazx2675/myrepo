// biostool 은 관리망 BMC 에 Redfish 로 접속해 BIOS 표준값(프로파일별)을 점검하고,
// 승인된 FAIL 항목만 Pending 으로 설정하는 도구입니다. 재부팅은 하지 않습니다.
//
// 사용법:
//
//	biostool check   -profile VM [-conf bios.conf] [-user user.txt] [-from-dump 디렉터리] [-no-prompt] [-stdin-ok] [-list-max N] [-fail-max N] [-dry-run] [-hosts /etc/hosts] [-retry-from 이전결과폴더]
//	biostool allcheck [-diff diff.txt] [-ignore ignore_attrs.txt] [-conf bios.conf] [-user user.txt] [-from-dump 디렉터리] [-list-max N] [-diff-max N] [-hosts /etc/hosts] [-retry-from 이전결과폴더]
//	biostool bios    -profile VM [-ref 호스트 | -ref-json refs/x.json | -diff diff.txt] [-ignore ignore_attrs.txt] [-plain] [공통 옵션]
//	biostool bios    -auto-check|-auto <user> <targets.txt> [-profile VM] [공통 옵션]
//	biostool profile add -profile VM (-tag 태그 | -model "벤더/모델") -set "속성=값" [-set ...] [-user user.txt] [-force] [-dry-run]
//	biostool dump    [-targets 대상,대상...] [-conf bios.conf] [-user user.txt] [-hosts /etc/hosts] [-out dumps] [-compact]
//	printf '%s' "$pw" | biostool encrypt [-key key.bin] [-out pass.enc]
//	biostool encrypt -rf <벤더> [-key key.bin] [-out rf.enc]
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"biostool/internal/uitext"
	"biostool/internal/via"
)

// notImplementedError 는 아직 구현되지 않은 서브커맨드를 나타냅니다 (종료코드 2).
type notImplementedError struct {
	cmd   string
	stage int
}

func (e notImplementedError) Error() string {
	return fmt.Sprintf("%s 은(는) 아직 구현되지 않았습니다 (단계 %d)", e.cmd, e.stage)
}

const usageText = `사용법:
  biostool check   -profile <이름> [공통 옵션]    BIOS 표준값 점검
  biostool allcheck [-diff diff.txt] [옵션]       모델별 BIOS 전체 Attribute 비교 (읽기 전용)
  biostool bios    -profile <이름> [-ref 호스트 | -ref-json 파일 | -diff diff.txt] [-user-xml 파일] [-plain] [옵션]
                                                 호스트당 1회 조회로 프로파일 점검 + 전체비교 (읽기 전용)
                                                 xml_host_prefix(기본 c) 이름·-user-xml 대상은 XML API 점검만 (전체비교·설정 제외)
  biostool bios    -auto-check|-auto <user> <targets.txt> [-profile <이름>]
                                                 비대화형 점검만 → ./check.res_<user> (-auto 는 _postapply 도, 설정 없음)
  biostool dump    [-targets 대상,...] [-out 디렉터리] [-compact] [공통 옵션]  사전조사 덤프 (GET 전용)
  biostool ucsm    [-profile <이름>] [-list-max N] [-conf] [-user] [-hosts]  Cisco UCSM XML API BIOS 점검 (읽기 전용, 대상=UCSM 주소, 기대값=프로파일 # [xml] 구역, 기본 VM)
  biostool encrypt [-key key.bin] [-out pass.enc]  표준입력의 비밀번호를 암호화
  biostool encrypt -rf <벤더> [-key key.bin] [-out rf.enc]  2순위 계정 비밀번호를 rf.enc 의 그 벤더 항목에만 저장 (bash encrypt.sh rf)
  biostool encrypt -rf host:<호스트> ...                   서버별 관리자 비밀번호를 rf.enc 의 그 서버 항목에만 저장 (bash encrypt.sh rf-host)
  biostool account create|change [옵션]          1순위 계정 생성 / 비밀번호 변경 (biostool account -h)
  biostool profile add -profile <이름> (-tag <태그> | -model "벤더/모델") -set "속성=값" [-set "std_name:속성=값" ...] [-force] [-dry-run]
                                                 프로파일에 태그·모델별 설정 행 추가 (verified 는 항상 N, 충돌은 -force 없으면 중단, -tag 는 읽기 전용 1회 접속)
  biostool trs     [-targets 대상,...] [-path 경로,...] [공통 옵션]  BMC 접속 장애(403 등) 단계별 진단 (읽기 전용, 인증 시도 최소)
  biostool trs-cisco [-targets 대상,...] [-path 경로,...] [공통 옵션]  Cisco(UCSX 등) UNSUPPORTED·XML 실패 원인 진단 (Redfish Bios 구조 + XML API, 읽기 전용)

공통 옵션:
  -conf <파일>        설정 파일 (기본 bios.conf)
  -user <파일>        대상 목록 파일 (기본 user.txt). BMC 계정 ID 는 conf 의 user
  -user-xml <파일>    (bios·check·allcheck) Cisco(XML) 대상 목록. hostname 이 xml_host_prefix(기본 c)로 시작하는 대상과 함께
                      XML API 로 점검만 (설정·전체비교 제외, allcheck 는 접속하지 않고 XML_READONLY)
  -profile <이름>     프로파일 이름 (profile_dir/<이름>.tsv)
  -from-dump <디렉터리> 접속 대신 덤프에서 읽기
  -retry-from <폴더경로> 이전 결과 폴더 경로 또는 그 안의 retry.txt 경로 (재시도 모드, -user 와 함께 쓸 수 없음)
  -dry-run            (check) 설정 없이 호스트별로 보낼 PATCH 경로·본문만 출력 (미검증 모델은 시험 출력, Y/N 묻지 않음)
  -no-prompt          (check) FAIL 이 있어도 설정 여부를 묻지 않고 종료
  -stdin-ok           (check) 자동화용: 표준입력이 터미널이 아니어도(파이프·파일) Y/N 을 읽음. 없으면 비대화형 입력은 N 처리
  -list-max <N>       (check) [OK] 호스트 이름을 나열할 최대 대수 (기본 100, 넘으면 개수와 ok.txt 경로만)
  -fail-max <N>       (check) [FAIL 상세]·[설정 불가] 에 보여 줄 최대 줄 수 (기본 200, 넘으면 fail.tsv 안내)
  -diff <파일>        (allcheck) 기준(정상 설정값) 호스트 목록 (기본 diff.txt, 한 줄에 hostname)
  -ignore <파일>      (allcheck) 비교에서 제외할 속성 목록 (기본 ignore_attrs.txt, 없으면 내장 기본 목록)
  -diff-max <N>       (allcheck) 호스트당 터미널에 보일 차이 속성 수 (기본 30, 넘으면 all_diff.tsv 안내)
  -list-max <N>       (allcheck) 차이 상세·특이사항·오류에 나열할 호스트 수 (기본 20)
  -hosts <파일>       이름 해석에 쓸 hosts 파일 (기본 /etc/hosts)
  -J <경유서버>       BMC 에 직접 닿지 않을 때 이 서버의 SSH 통로로 접속 (root, 포트 22, SSH 키. 없으면 직접 접속)
  -rf-conf <파일>     2순위(예비) 계정 파일 (없으면 환경변수 RF_TOOL_CONF, 저장한 선택, /etc/rf_tool/rf.conf, bios.sh 폴더 순서로 찾음)
`

func main() {
	initScreen()
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, mainUsage)
		os.Exit(1)
	}
	switch os.Args[1] {
	case "-h", "--help", "help":
		fmt.Print(mainUsage)
		return
	}
	args := os.Args[2:]
	if os.Args[1] != "screen" { // screen 의 인자는 다시 실행할 명령이라 건드리지 않는다
		var err error
		if args, err = takeJump(args); err != nil {
			fmt.Fprintln(os.Stderr, "오류: "+err.Error())
			os.Exit(1)
		}
	}
	known, err := dispatch(os.Args[1], args)
	fmt.Fprint(os.Stderr, takeFileNote(ttyIsTerminal(int(os.Stderr.Fd())))) // 진행 줄이 없던 명령
	if n := via.Notice(); n != "" {
		fmt.Fprintln(os.Stderr, n)
	}
	if !known {
		fmt.Fprintf(os.Stderr, "알 수 없는 서브커맨드: %s\n\n%s", os.Args[1], mainUsage)
		os.Exit(1)
	}
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return
	}
	var ni notImplementedError
	if errors.As(err, &ni) {
		fmt.Fprintln(os.Stderr, ni.Error())
		os.Exit(2)
	}
	if !errors.Is(err, errSilent) {
		fmt.Fprintln(os.Stderr, "오류: "+err.Error())
	}
	os.Exit(1)
}

// takeJump 는 -J <경유서버> 를 떼어 내 BMC 접속 경로를 정합니다. 래퍼나 앞 툴이 정했으면 환경변수로 받습니다.
// 이어서 실행하는 툴(auth_info 등)도 같은 서버를 거치도록 환경변수에 남깁니다.
func takeJump(args []string) ([]string, error) {
	rest, host, err := via.TakeArg(args)
	if err != nil {
		return nil, err
	}
	if v := os.Getenv(via.Env); host == "" && v != "" {
		if host, err = via.ParseHost(v); err != nil {
			return nil, fmt.Errorf("-J: %w", err)
		}
	}
	via.Set(host)
	if host != "" {
		err = os.Setenv(via.Env, host)
	}
	return rest, err
}

// checkJump 는 BMC 에 접속하기 전에 경유 서버부터 접속해 봅니다 (-J 가 없으면 아무것도 하지 않음).
func checkJump() error {
	if via.Name() == "" {
		return nil
	}
	fmt.Fprintf(prepareWarnOut, "경유 서버: %s (모든 BMC 를 이 서버를 거쳐 접속)\n", via.Name())
	return via.Check()
}

// commonOpts 는 check/dump 가 공유하는 플래그입니다.
type commonOpts struct {
	conf      string
	user      string // 대상 목록 파일 (BMC 계정 ID 가 아님)
	profile   string
	fromDump  string
	retryFrom string // 이전 결과 폴더 (단계 7 재시도)
	hosts     string
	dryRun    bool
	rfConf    string // 2순위 계정 파일 (-rf-conf). 비면 rfselect.go 의 순서로 찾음
	noAsk     bool   // 물으면 안 되는 실행 (cron, -auto): rf.conf 를 골라야 하면 멈춤
	noHistory bool   // 실행 로그를 여기서 쓰지 않음 (cron 은 확인한 서버만 따로 씀)
	rfPicked  *rfChoice
	// routeXML 이 true 면 prepare 가 classifyTargets 로 XML 대상(xml_host_prefix, -user-xml)을 나눈다 (bios·check·allcheck 가 켬).
	routeXML bool
	userXML  string // -user-xml: 모두 XML 로 점검할 대상 목록 파일 (bios 만, 비면 없음)
	// userXMLArg 는 TUI 에서 붙여넣은 Cisco(XML) 대상입니다 (비어 있지 않으면 userXML 파일 대신 씀).
	userXMLArg string
	// targetsPaste 가 true 면 prepare 의 targetsArg 를 줄 단위(user.txt 형식: "hostname" 또는 "hostname 태그")로 읽는다
	// (TUI 붙여넣기용 — 태그 유지). false(-targets 플래그)면 공백·쉼표로 쪼갠 hostname 목록이라 태그가 없다.
	targetsPaste bool
}

// link 는 계정 단계에 넘길 옵션입니다. rf.conf 는 이번 실행에서 정한 파일(-rf-conf, 환경변수, "이번만")일 때만 넘깁니다 (나머지는 auth_info 도 같은 순서로 찾음).
func (o *commonOpts) link(user2, role bool) linkOpts {
	l := linkOpts{Conf: o.conf, Hosts: o.hosts, User2: user2, Role: role, DryRun: o.dryRun}
	if c := o.rfPicked; c != nil && (c.Why == rfWhyFlag || c.Why == rfWhyEnv || c.Why == rfWhyOnce) {
		l.RFConf = c.Path
	}
	return l
}

func newFlagSet(name string) (*flag.FlagSet, *commonOpts) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	o := &commonOpts{}
	fs.StringVar(&o.conf, "conf", "bios.conf", "설정 파일")
	fs.StringVar(&o.user, "user", "user.txt", "대상 목록 파일 (BMC 계정 ID 는 conf 의 user)")
	fs.StringVar(&o.profile, "profile", "", "프로파일 이름 (profile_dir/<이름>.tsv)")
	fs.StringVar(&o.fromDump, "from-dump", "", "접속 대신 읽을 덤프 디렉터리")
	fs.StringVar(&o.retryFrom, "retry-from", "", "이전 결과 폴더 경로 또는 retry.txt 경로 (재시도 모드)")
	fs.StringVar(&o.hosts, "hosts", "/etc/hosts", "이름 해석에 쓸 hosts 파일")
	fs.BoolVar(&o.dryRun, "dry-run", false, "설정하지 않고 보낼 요청만 출력")
	fs.StringVar(&o.rfConf, "rf-conf", "", "2순위(예비) 계정 파일 (없으면 환경변수 "+envRFConf+", 저장한 선택, "+defaultRFConf+", bios.sh 폴더 순서로 찾음)")
	return fs, o
}

// userXMLUsage 는 -user-xml 옵션 설명입니다 (bios·check·allcheck 공통).
const userXMLUsage = "XML API(UCSM/CIMC, 읽기 전용)로만 점검할 Cisco 대상 목록 파일 (hostname·IP, 전체비교·설정 제외). Cisco 장비는 XML 선택: hostname 이 xml_host_prefix(기본 c)로 시작하면 자동, IP 는 이 파일에"

// addXMLRouting 은 -user-xml 을 붙이고 대상을 Redfish / XML 로 나누게 합니다 (classifyTargets, bios 와 같은 규칙).
func addXMLRouting(fs *flag.FlagSet, o *commonOpts) {
	fs.StringVar(&o.userXML, "user-xml", "", userXMLUsage)
	o.routeXML = true
}

// retryXMLInputs 는 재시도 때의 XML 대상을 정합니다: 재시도 목록의 XML 표시 줄에, -user-xml 중 재시도 목록에 있는 것만
// 더합니다. -user-xml 이 재시도 목록 밖의 서버를 더하면 지정한 재시도 대상보다 많은 서버에 접속하게 됩니다.
func retryXMLInputs(inputs, marked, userXML []string) []string {
	inRetry := map[string]bool{}
	for _, in := range inputs {
		inRetry[listHost(in)] = true
	}
	out := append([]string(nil), marked...)
	have := map[string]bool{}
	for _, in := range marked {
		have[listHost(in)] = true
	}
	skipped := 0
	for _, in := range userXML {
		switch h := listHost(in); {
		case !inRetry[h]:
			skipped++
		case !have[h]:
			have[h] = true
			out = append(out, in)
		}
	}
	if skipped > 0 {
		fmt.Fprintf(prepareWarnOut, "-user-xml 의 %d대는 재시도 목록에 없어 제외합니다\n", skipped)
	}
	return out
}

// addXMLInputs 는 목록의 XML 표시 줄에 -user-xml 대상을 더합니다 (같은 호스트는 한 번).
func addXMLInputs(marked, userXML []string) []string {
	if len(marked) == 0 {
		return userXML
	}
	out := append([]string(nil), marked...)
	have := map[string]bool{}
	for _, in := range marked {
		have[listHost(in)] = true
	}
	for _, in := range userXML {
		if !have[listHost(in)] {
			out = append(out, in)
		}
	}
	return out
}

// noExtraArgs 는 옵션이 아닌 남은 인자를 오류로 알립니다 (Parse 뒤에 부름).
// flag 는 처음 만난 그런 인자에서 멈춰 뒤의 옵션까지 말없이 버리므로, 그대로 두면 지정한 것과 다른 대상(user.txt)으로 실행됩니다.
func noExtraArgs(fs *flag.FlagSet) error {
	if fs.NArg() == 0 {
		return nil
	}
	return fmt.Errorf("알 수 없는 인자: %s — 옵션은 - 로 시작합니다. 이 인자와 그 뒤의 옵션이 적용되지 않아 실행하지 않았습니다", strings.Join(fs.Args(), " "))
}

// userXMLOnly 는 -user-xml 만 주고 -user·-retry-from 은 주지 않았으면 기본 user.txt 를 읽지 않게 합니다 (Parse 뒤에 부름).
func userXMLOnly(fs *flag.FlagSet, o *commonOpts) {
	if o.userXML == "" || o.retryFrom != "" {
		return
	}
	explicit := false
	fs.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "user" })
	if !explicit {
		o.user = ""
	}
}

func cmdCheck(args []string) error {
	fs, o := newFlagSet("check")
	noPrompt := fs.Bool("no-prompt", false, "FAIL 이 있어도 설정 여부를 묻지 않고 종료")
	stdinOK := fs.Bool("stdin-ok", false, "자동화용: 표준입력이 터미널이 아니어도 Y/N 을 읽음")
	listMax := fs.Int("list-max", 100, "[OK] 호스트 이름을 나열할 최대 대수")
	failMax := fs.Int("fail-max", 200, "[FAIL 상세]·[설정 불가] 에 보여 줄 최대 줄 수")
	user2 := fs.Bool("user2", false, "점검 끝 계정 단계에서 user2 도 확인·생성·재설정 (없으면 user1 만)")
	role := fs.Bool("role", false, "점검 끝 계정 단계에서 (-user2 와 함께) user2 권한도 비교·변경 (없으면 권한 조사 없음)")
	addXMLRouting(fs, o) // xml_host_prefix 이름·-user-xml 대상은 XML API 로 점검만 (설정 제외)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := noExtraArgs(fs); err != nil {
		return err
	}
	userXMLOnly(fs, o)
	if err := validProfileName(o.profile); err != nil {
		return err
	}
	if *listMax < 0 || *failMax < 0 {
		return fmt.Errorf("-list-max, -fail-max 는 0 이상이어야 합니다")
	}

	if *stdinOK {
		fmt.Fprintln(os.Stderr, "경고: -stdin-ok — 표준입력이 터미널이 아니어도 Y/N 을 읽습니다 (자동화 전용, 미리 넣은 Y 로도 실제 설정됨)")
	}

	if proceed, err := retryPreflight(fs, o, os.Stdout); err != nil || !proceed {
		return err
	}

	rc, err := prepare(o, "", o.retryFrom)
	if err != nil {
		return err
	}
	profilePath := filepath.Join(rc.Conf.ProfileDir, o.profile+".tsv")
	prof, err := loadProfile(profilePath, o.profile)
	if err != nil {
		return err
	}
	printSummary(rc, o, profilePath)

	pg := hostProgress("접속·조회", len(rc.Targets), "정상")
	run, err := doCheck(rc, checkOpts{Profile: prof, FromDump: o.fromDump, ResultDir: rc.Conf.ResultDir, RetryFromDir: o.retryFrom,
		OnHost: func(_ int, h *hostCheck) { pg.Add(okTag(h.Status == "")) }})
	pg.Stop()
	if run == nil {
		return err
	}
	ropts := reportOpts{ListMax: *listMax, FailMax: *failMax, Color: useColor()}
	fmt.Println()
	writeReport(uiOut(os.Stdout), run, ropts)
	var hits []uitext.HTTPHit
	for _, h := range run.Hosts {
		if h.HTTP >= 300 {
			hits = append(hits, uitext.HTTPHit{Code: h.HTTP, N: 1})
		}
	}
	printNotesFor(os.Stdout, hits)
	if run.Retry != nil {
		// 재시도 병합 블록은 dry-run·설정(Y/N) 출력까지 끝난 터미널 맨 끝에 둔다.
		defer writeRetryMergeSection(uiOut(os.Stdout), run.Retry, run.Dir, painter{ropts.Color})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "경고: 결과 파일 기록 중 오류: "+err.Error())
	}
	// user1 으로 로그인되지 않은 서버가 있으면 만들지 묻고 auth_info 로 넘긴다 (터미널일 때만 묻는다).
	lo := o.link(*user2, *role)
	lo.NoAsk, lo.StdinOK = *noPrompt, *stdinOK
	if aerr := offerAccountLink(rc, run, lo, os.Stdin, uiOut(os.Stdout), ropts.Color); aerr != nil {
		fmt.Fprintln(os.Stderr, "경고: 계정 생성 단계 오류: "+aerr.Error())
	}
	if o.dryRun {
		// dry-run: 보낼 요청만 출력하고 Y/N 을 묻지 않는다 (쓰기 없음).
		if derr := doDryRun(rc, run, os.Stdout); derr != nil {
			return derr
		}
		return err
	}
	if aerr := confirmApplyStdin(rc, run, os.Stdin, *stdinOK, uiOut(os.Stdout), *noPrompt, ropts); aerr != nil {
		return aerr
	}
	return err
}

func cmdEncrypt(args []string) error {
	fs := flag.NewFlagSet("encrypt", flag.ContinueOnError)
	key := fs.String("key", "key.bin", "AES-256 키 파일 (없으면 생성)")
	out := fs.String("out", "pass.enc", "암호문 출력 경로 (-rf 이면 기본 rf.enc)")
	rfVendor := fs.String("rf", "", "2순위 계정 벤더(dell|hpe|lenovo|supermicro|cisco|cray) 또는 서버별 계정 host:<호스트>: rf.enc 의 그 항목만 갱신")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := noExtraArgs(fs); err != nil {
		return err
	}
	if *rfVendor != "" {
		outSet := false
		fs.Visit(func(f *flag.Flag) { outSet = outSet || f.Name == "out" })
		if !outSet {
			*out = "rf.enc"
		}
		v := normRFVendor(*rfVendor)
		if err := encryptRFVendor(os.Stdin, os.Stderr, v, *out, *key); err != nil {
			return err
		}
		fmt.Printf("암호화 완료: %s 의 %s 항목 (키: %s, 다른 항목은 그대로)\n", *out, v, *key)
		return nil
	}
	// 비밀번호는 인자로 받지 않고 표준입력으로만 받는다 (ps/히스토리 노출 방지).
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		return fmt.Errorf("표준입력이 터미널/장치입니다. 비밀번호는 파이프로 전달해야 합니다 (encrypt.sh 사용)")
	}
	if err := encryptFromReader(os.Stdin, *out, *key); err != nil {
		return err
	}
	fmt.Printf("암호화 완료: %s (키: %s)\n", *out, *key)
	return nil
}

// runContext 는 check/dump 가 공통으로 준비하는 실행 상태입니다.
type runContext struct {
	Conf     *Config
	Targets  []Target
	Password string         // 메모리에서만 사용. 출력 금지.
	Fallback *fallbackCreds // rf.conf 의 2순위 계정 (nil 이면 기능 꺼짐). 출력 금지.
	ToolDir  string         // 툴 폴더 (bios.conf 가 있는 곳). 점검 끝 계정 생성의 비밀번호 의심 판정이 상태 파일을 읽을 때만 씀.
}

// prepareWarnOut 은 prepare 의 경고·알림(rf.conf) 출력 곳입니다. TUI 가 열려 있는 동안에는 흐름(tui_flow.go)이
// 버퍼로 바꿔 두었다가 TUI 를 닫은 뒤 표준에러에 찍는다.
var prepareWarnOut io.Writer = os.Stderr

// prepare 는 conf 로드 → 대상 해석 → 비밀번호 복호화를 수행합니다.
// targetsArg 가 비어 있지 않으면 대상 목록 파일 대신 그 값을 씁니다.
// retryFromPath 가 비어 있지 않으면 그 폴더의 retry.txt 에서 대상을 읽습니다.
// -from-dump 일 때는 접속하지 않으므로 비밀번호를 복호화하지 않습니다.
func prepare(o *commonOpts, targetsArg string, retryFromPath string) (*runContext, error) {
	conf, err := loadConf(o.conf)
	if err != nil {
		return nil, err
	}
	var inputs, listXML []string // listXML: 읽은 목록에서 XML 표시가 붙은 줄
	if targetsArg != "" {
		if o.targetsPaste {
			inputs = parseList(targetsArg)
		} else {
			inputs = splitTargets(targetsArg)
		}
	} else if retryFromPath != "" {
		inputs, listXML, err = loadRetryTargets(retryFromPath)
		if err != nil {
			return nil, err
		}
	} else if o.user != "" || o.userXML == "" {
		if inputs, listXML, err = loadListXML(o.user); err != nil {
			return nil, err
		}
	}
	var xmlInputs []string
	if o.routeXML && o.userXMLArg != "" {
		xmlInputs = parseList(o.userXMLArg) // TUI 붙여넣기 전용이라 user_xml.txt 와 같은 줄 형식 (태그 유지)
	} else if o.routeXML && o.userXML != "" {
		if xmlInputs, err = loadList(o.userXML); err != nil {
			return nil, err
		}
	}
	switch {
	case !o.routeXML:
	case retryFromPath != "":
		xmlInputs = retryXMLInputs(inputs, listXML, xmlInputs)
	default:
		xmlInputs = addXMLInputs(listXML, xmlInputs)
	}
	if len(inputs)+len(xmlInputs) == 0 {
		return nil, fmt.Errorf("대상이 비어 있습니다")
	}
	var targets []Target
	if o.routeXML {
		targets, err = classifyTargets(conf, inputs, xmlInputs, o.hosts)
	} else {
		targets, err = resolveTargets(inputs, o.hosts)
	}
	if err != nil {
		return nil, err
	}
	rc := &runContext{Conf: conf, Targets: targets, ToolDir: toolDir(o.conf)}
	if o.fromDump == "" {
		if err := o.loadCreds(rc); err != nil {
			return nil, err
		}
		if !o.dryRun || accountBuild { // auth_info 의 미리보기는 로그인까지는 한다
			holdRun(retryFromPath)
			startLogs(o.conf, conf)
			if !o.noHistory {
				addHistory(runHome(o.conf), o.hosts, targets, time.Now())
			}
		}
	}
	return rc, nil
}

// loadCreds 는 user1 비밀번호와 관리자 계정(rf.conf)을 rc 에 채웁니다.
func (o *commonOpts) loadCreds(rc *runContext) (err error) {
	if err := checkJump(); err != nil {
		return err
	}
	conf := rc.Conf
	if rc.Password, err = readPassword(conf.PassFile, conf.KeyFile); err != nil {
		return err
	}
	rf, err := o.pickRF(conf)
	if err != nil || rf.Path == "" {
		return err
	}
	fb, warns, err := loadRFConfEnc(rf.Path, conf.RFEncFile, conf.KeyFile)
	if err != nil {
		return err
	}
	for _, warn := range warns {
		fmt.Fprintln(prepareWarnOut, "경고: "+warn)
	}
	rc.Fallback = fb
	return nil
}

// pickRF 는 쓸 rf.conf 를 한 번만 정하고(같은 실행에서 다시 묻지 않음) 어느 파일인지 알립니다.
func (o *commonOpts) pickRF(conf *Config) (rfChoice, error) {
	if o.rfPicked != nil {
		return *o.rfPicked, nil
	}
	var ask *rfAsk
	if !o.noAsk {
		ask = newRFAsk()
	}
	c, err := pickRFConf(o.rfConf, conf, o.conf, ask, prepareWarnOut)
	if err != nil {
		return c, err
	}
	o.rfPicked = &c
	if c.Path != "" {
		fmt.Fprintf(prepareWarnOut, "%s%s (%s)\n", rfNotePrefix, c.Path, c.Why)
	}
	return c, nil
}

// printSummary 는 해석된 설정·대상 요약을 출력합니다 (비밀번호는 출력하지 않는다).
func printSummary(rc *runContext, o *commonOpts, profilePath string) {
	c := rc.Conf
	if uiKO {
		printSummaryKO(rc, o, profilePath)
		return
	}
	fmt.Printf("설정: %s (user=%s, concurrency=%d, timeout=%s, insecure=%t, retries=%d, auth_fail_stop=%d)\n",
		o.conf, c.User, c.Concurrency, c.Timeout, c.Insecure, c.Retries, c.AuthFailStop)

	var noEntry []string
	for _, t := range rc.Targets {
		if t.Err == StatusNoHostsEntry {
			noEntry = append(noEntry, t.Input)
		}
	}
	fmt.Printf("대상: %d개 중 해석 %d개, %s %d개\n",
		len(rc.Targets), len(rc.Targets)-len(noEntry), StatusNoHostsEntry, len(noEntry))
	for i, in := range noEntry {
		if i == 10 {
			fmt.Printf("  ... 외 %d개\n", len(noEntry)-10)
			break
		}
		fmt.Printf("  %s\n", in)
	}

	if profilePath != "" {
		fmt.Printf("프로파일: %s (%s)\n", o.profile, profilePath)
	}
	switch {
	case o.fromDump != "":
		fmt.Printf("모드: 덤프 읽기 (%s), 접속 안 함\n", o.fromDump)
	case o.dryRun:
		fmt.Printf("모드: dry-run (비밀번호 복호화 성공: %s)\n", c.PassFile)
	default:
		fmt.Printf("모드: 실제 접속 (비밀번호 복호화 성공: %s)\n", c.PassFile)
	}
}

// printSummaryKO 는 터미널 화면에 쓰는 한글 요약입니다 (파이프·파일 출력은 printSummary 의 예전 형식 그대로).
func printSummaryKO(rc *runContext, o *commonOpts, profilePath string) {
	c := rc.Conf
	cert, stop := "인증서 확인", "멈추지 않음"
	if c.Insecure {
		cert = "인증서 확인 안 함"
	}
	if c.AuthFailStop > 0 {
		stop = fmt.Sprintf("%d대 거부되면 멈춤", c.AuthFailStop)
	}
	fmt.Printf("설정    %s (계정 %s, 동시 %s, 대기 %s, %s, 재시도 %d번, 로그인 %s)\n",
		o.conf, c.User, c.concText(), c.Timeout, cert, c.Retries, stop)
	var noEntry []string
	for _, t := range rc.Targets {
		if t.Err == StatusNoHostsEntry {
			noEntry = append(noEntry, t.Input)
		}
	}
	fmt.Printf("대상    %d대", len(rc.Targets))
	if len(noEntry) > 0 {
		show := noEntry
		if len(show) > 10 {
			show = show[:10]
		}
		fmt.Printf("  (hosts 에 없음 %d대: %s", len(noEntry), strings.Join(show, ", "))
		if n := len(noEntry) - len(show); n > 0 {
			fmt.Printf(" 외 %d대", n)
		}
		fmt.Print(")")
	}
	fmt.Println()
	if profilePath != "" {
		fmt.Printf("프로파일 %s (%s)\n", o.profile, profilePath)
	}
	switch {
	case o.fromDump != "":
		fmt.Printf("방식    저장한 덤프 읽기 (%s), 접속 안 함\n", o.fromDump)
	case o.dryRun:
		fmt.Println("방식    미리보기 (-dry-run), 접속 안 함")
	default:
		fmt.Println("방식    서버에 접속해서 읽기")
	}
}
