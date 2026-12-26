//go:build acctonly

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// account_handoff.go — bios.sh 점검이 넘긴 목록(authlink.go)을 받아 계정을 만듭니다 (auth_info handoff).
//
// 대상 해석을 다시 하지 않고 넘겨받은 접속 주소를 그대로 씁니다 (태그를 호스트 이름으로 잘못 읽을 일이 없음).
// 이미 user1 이 거부된 서버에 user1 로 다시 로그인해 보지 않습니다 (거부가 쌓여 계정이 잠기지 않게).
// bios.sh 에서 이미 만들지 물었으므로 같은 질문은 하지 않고, 관리자 직접 입력·user2 권한·비밀번호 오입력 확인만 묻습니다.

// acctHome 은 계정 기능의 기록(state·조치 목록·cron 로그)이 있는 폴더입니다. auth_info 는 자기 설치 폴더(AUTH_INFO_HOME)를 쓰고
// 설정 파일만 bios.sh 폴더 것을 읽습니다. 환경변수가 없으면 예전처럼 설정 파일이 있는 폴더입니다.
func acctHome(conf string) string {
	if d := os.Getenv("AUTH_INFO_HOME"); d != "" {
		return d
	}
	return toolDir(conf)
}

func cmdHandoff(args []string) error {
	fs := flag.NewFlagSet("handoff", flag.ContinueOnError)
	o := &commonOpts{}
	list := fs.String("list", "", "bios.sh 가 만든 목록")
	changedFile := fs.String("changed", "", "바뀐 서버를 적을 파일")
	fs.StringVar(&o.conf, "conf", "bios.conf", "설정 파일")
	fs.StringVar(&o.rfConf, "rf-conf", "", "관리자 계정 파일")
	fs.StringVar(&o.hosts, "hosts", "/etc/hosts", "이름 해석에 쓴 hosts 파일")
	user2 := fs.Bool("user2", false, "user2 도 확인·생성")
	role := fs.Bool("role", false, "user2 권한도 비교")
	fs.BoolVar(&o.dryRun, "dry-run", false, "계획만 출력")
	stdinOK := fs.Bool("stdin-ok", false, "터미널이 아닌 입력도 읽음")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := noExtraArgs(fs); err != nil {
		return err
	}
	if *list == "" {
		return errors.New("handoff 는 bios.sh 가 부르는 명령입니다. 직접 만들려면 auth_info create 를 쓰십시오")
	}
	rows, err := readHandoff(*list)
	if err != nil {
		return err
	}
	conf, err := loadConf(o.conf)
	if err != nil {
		return err
	}
	rc := &runContext{Conf: conf, ToolDir: acctHome(o.conf)}
	if err := o.loadCreds(rc); err != nil {
		return err
	}
	startLogs(o.conf, conf)
	dir, err := newRunDir(absPath(conf.ResultDir), time.Now())
	if err != nil {
		return fmt.Errorf("결과 폴더: %w", err)
	}
	fmt.Printf("\nauth_info create   bios.sh 에서 받은 대상 %d대\n  설정·비밀번호   %s\n", len(rows), filepath.Dir(absPath(o.conf)))
	if c := o.rfPicked; c != nil && c.Path != "" {
		fmt.Printf("  관리자 계정     %s (%s)\n", c.Path, c.Why)
	}
	src := acctScope(rc, *user2, *role)
	run := &checkRun{Dir: dir, Hosts: handoffChecks(rows)}
	ts := make([]Target, len(run.Hosts))
	for i, h := range run.Hosts {
		ts[i] = h.Target
	}
	addHistory(runHome(o.conf), o.hosts, ts, time.Now())
	if src.Conf.User2 != "" {
		probeHandoffUser2(src, run.Hosts, acctWorkers(0, conf.Concurrency), os.Stdout)
	}
	changed, err := offerAccountCreateP(src, run, o.dryRun, false, newTermPrompter(os.Stdin, uiOut(os.Stdout), *stdinOK), reportOpts{Color: useColor(), Asked: true})
	file := filepath.Join(dir, "account_result.tsv")
	if _, serr := os.Stat(file); serr != nil {
		file = ""
	}
	if *changedFile != "" {
		if werr := writeLinkResult(*changedFile, file, changed); err == nil {
			err = werr
		}
	}
	return err
}

// handoffChecks 는 넘겨받은 줄을 계정 단계가 읽는 점검 결과 모양으로 바꿉니다.
func handoffChecks(rows []handoffRow) []*hostCheck {
	out := make([]*hostCheck, len(rows))
	for i, r := range rows {
		h := newHostCheck(r.Target)
		h.Detail, h.authVendor = r.Ex, r.AuthVendor
		if r.Vendor != "" || r.Model != "" {
			h.Info = &SystemInfo{Vendor: r.Vendor, Model: r.Model}
		}
		switch r.Why {
		case linkFallback:
			h.CredSource = credFallback
		case linkPrimary:
			h.CredSource = credPrimary
		default:
			h.Status = StatusAuthFail
		}
		out[i] = h
	}
	return out
}

// probeHandoffUser2 는 user1 로 로그인되는 서버의 계정 목록을 읽어 user2 가 있는지 봅니다 (읽기 전용).
func probeHandoffUser2(rc *runContext, hs []*hostCheck, workers int, w io.Writer) {
	var ps []*hostCheck
	for _, h := range hs {
		if h.Status == "" && h.CredSource == credPrimary {
			ps = append(ps, h)
		}
	}
	if len(ps) == 0 {
		return
	}
	pg := newAcctProgress()
	pg.start(1, "user2 확인", len(ps), "확인", "안 됨")
	pool := newPool(workers, len(ps))
	defer pool.done()
	var wg sync.WaitGroup
	for _, h := range ps {
		wg.Add(1)
		pool.acquire()
		go func(h *hostCheck) {
			defer func() { pool.release(); wg.Done() }()
			c := NewClient(ClientOpts{BaseURL: h.Target.BaseURL(), User: rc.Conf.User, Pass: rc.Password, Insecure: rc.Conf.Insecure,
				Timeout: rc.Conf.Timeout, Retries: rc.Conf.Retries, Mode: ModeReadOnly, Gap: checkClientGap})
			defer c.Close()
			if err := c.Login(); err == nil {
				h.user2, h.user2Role = probeUser2(c, rc.Conf.User2)
			}
			if h.user2 == "" {
				pg.add(acctTagFail)
			} else {
				pg.add(acctTagOK)
			}
		}(h)
	}
	wg.Wait()
	pg.stop()
	n := 0
	for _, h := range ps {
		if h.user2 == "" {
			n++
		}
	}
	if n > 0 {
		fmt.Fprintf(w, "user2 가 있는지 확인하지 못한 서버 %d대는 건드리지 않습니다. 다시 확인: auth_info verify -user2\n", n)
	}
}
