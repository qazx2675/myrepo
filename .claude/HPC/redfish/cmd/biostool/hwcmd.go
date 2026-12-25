//go:build hwonly

package main

// hwcmd.go — hw_info 의 명령, 화면, 결과 파일입니다. 서버에 쓰는 요청은 로그인 세션 만들기·지우기뿐입니다.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"biostool/internal/ucsmxml"
	"biostool/internal/uitext"
	"biostool/internal/via"
)

const hwUsage = `사용법: hw_info [옵션]
  서버의 BMC 에 접속해 하드웨어 상태(CPU·메모리·디스크·팬·온도·전원)와 BMC 장애 기록을 모읍니다. 읽기만 합니다.

  -user <파일>       대상 목록 (기본 user.txt). 한 줄에 hostname / hostname-m / IP. bios.sh 와 같은 규칙
  -user-xml <파일>   Cisco UCSM/CIMC(XML) 대상 목록. hostname 이 xml_host_prefix(기본 c)로 시작하면 자동
  -J <경유서버>      BMC 에 직접 닿지 않을 때 이 서버의 SSH 통로로 접속 (root, 포트 22, SSH 키. 없으면 직접 접속)
  -days <N>          최근 N일의 장애 기록을 봄 (기본 30)
  -full              부품을 모두 하나씩 읽음 (기본은 묶음 상태가 정상이 아닐 때만. 느려짐)
  -j <N>             동시에 접속할 서버 수 (기본 bios.conf 의 concurrency, 최대 100)
  -conf <파일>       설정 파일 (기본 bios.conf)
  -hosts <파일>      이름 해석에 쓸 hosts 파일 (기본 /etc/hosts)
  -rf-conf <파일>    2순위(관리자) 계정 파일
  -out <폴더>        결과를 둘 폴더 (기본 results)

다른 일은 맡은 툴로 넘어갑니다:
  hw_info bios ...      BIOS 값 점검·수정      = bash bios.sh ...
  hw_info account ...   계정 만들기·확인       = auth_info ... (create, verify, fix, passwd 도 같음)
  hw_info log ...       OS 로그 점검           = health_check.sh ...
`

type hwOpts struct {
	Days int
	Full bool
	Out  string
	Now  time.Time
}

func cmdHW(args []string) error {
	o := &commonOpts{noHistory: true, routeXML: true}
	var h hwOpts
	fs := flag.NewFlagSet("hw_info", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, hwUsage) }
	fs.StringVar(&o.conf, "conf", "bios.conf", "")
	fs.StringVar(&o.user, "user", "user.txt", "")
	fs.StringVar(&o.userXML, "user-xml", "", "")
	fs.StringVar(&o.hosts, "hosts", "/etc/hosts", "")
	fs.StringVar(&o.rfConf, "rf-conf", "", "")
	fs.IntVar(&h.Days, "days", 30, "")
	fs.BoolVar(&h.Full, "full", false, "")
	fs.StringVar(&h.Out, "out", "results", "")
	workers := fs.Int("j", 0, "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("모르는 인자: %s (hw_info -h)", fs.Arg(0))
	}
	if h.Days < 1 {
		return errors.New("-days 는 1 이상이어야 합니다")
	}
	if *workers < 0 || *workers > 100 {
		return errors.New("-j 는 1~100 입니다")
	}
	userXMLOnly(fs, o)
	rc, err := prepare(o, "", "")
	if err != nil {
		return err
	}
	if *workers > 0 {
		rc.Conf.Concurrency = *workers
	}
	h.Now = time.Now()
	pg := hostProgress("하드웨어 상태 조회", len(rc.Targets), "읽음")
	hosts := hwSweep(rc, h, func(x *hwHost) { pg.Add(okTag(x.Status == "")) })
	pg.Stop()
	hwReport(os.Stdout, hosts, h, painter{useColor()})
	dir, err := hwSave(hosts, h)
	if err != nil {
		return fmt.Errorf("결과 저장: %w", err)
	}
	fmt.Printf("\n결과 폴더: %s (hw_summary.tsv, hw_parts.tsv, hw_events.tsv)\n", filepath.ToSlash(dir))
	return nil
}

func hwSweep(rc *runContext, o hwOpts, done func(*hwHost)) []*hwHost {
	out := make([]*hwHost, len(rc.Targets))
	put := func(i int, h *hwHost) {
		out[i] = h
		if done != nil {
			done(h)
		}
	}
	sweepHosts(len(rc.Targets), rc.Conf.Concurrency, rc.Conf.AuthFailStop,
		func(i int) hostOutcome {
			h := hwCheck(rc, rc.Targets[i], o)
			put(i, h)
			if h.XML {
				switch {
				case h.Status == StatusAuthFail:
					return outAuthFail
				case h.Target.Err != "":
					return outNone
				case h.loggedIn:
					return outLoggedIn
				}
				return outOther
			}
			return outcomeOf(h.Status, h.stats, h.Target.Err == "")
		},
		func(i int) {
			put(i, &hwHost{Target: rc.Targets[i], Status: orDefault(rc.Targets[i].Err, StatusSkippedAuthStop)})
		},
		func(i int, v interface{}) {
			put(i, &hwHost{Target: rc.Targets[i], Status: StatusBMCError, Detail: panicDetail(v)})
		})
	return out
}

func (h *hwHost) setErr(err error) {
	st, code := errStatus(err)
	h.Status, h.HTTP = st, code
	var rf *RFError
	var xe *ucsmxml.Error
	switch {
	case errors.As(err, &rf):
		h.Detail = rf.Detail
	case errors.As(err, &xe):
		h.Status, h.HTTP, h.Detail = xe.Status, xe.HTTP, xe.Detail
	default:
		h.Detail = err.Error()
	}
}

func hwCheck(rc *runContext, t Target, o hwOpts) *hwHost {
	if t.Err != "" {
		return &hwHost{Target: t, Status: t.Err}
	}
	if t.XML {
		h := hwCheckXML(rc, t)
		if h.loggedIn || h.Status == StatusAuthFail {
			return h
		}
		// XML 로그인 전에 실패한 Cisco 는 bios.sh 처럼 Redfish 로 한 번 더 읽는다
		h2 := hwCheckRedfish(rc, t, o)
		h2.Notes = append(h2.Notes, "XML 실패 → Redfish ("+h.Status+")")
		return h2
	}
	return hwCheckRedfish(rc, t, o)
}

func hwCheckRedfish(rc *runContext, t Target, o hwOpts) *hwHost {
	h := &hwHost{Target: t}
	c, li, err := loginWithFallback(ClientOpts{
		BaseURL: t.BaseURL(), User: rc.Conf.User, Pass: rc.Password, Insecure: rc.Conf.Insecure,
		Timeout: rc.Conf.Timeout, Retries: rc.Conf.Retries, Mode: ModeHW, Gap: checkClientGap,
	}, rc.Fallback.forTarget(t))
	defer func() {
		if cerr := c.Close(); cerr != nil {
			h.Notes = append(h.Notes, "세션 삭제: "+errBrief(cerr))
		}
		h.stats = li.stats(c)
	}()
	if err != nil {
		h.setErr(err)
		return h
	}
	h.loggedIn, h.Fallback = true, li.Source == credFallback
	memo := newMemoGet(c.GetRaw)
	r := &hwReader{get: memo.fetch, log: c.GetLogEntries, full: o.Full, since: o.Now.AddDate(0, 0, -o.Days), h: h}
	if err := r.run(); err != nil {
		h.setErr(err)
	}
	return h
}

// ---- Cisco XML ----

// hwFault 는 UCSM/CIMC 장애 등급을 상태로 바꿉니다. 해결됨(cleared)·정보(info)·상태 변화(condition)는 "" 입니다.
func hwFault(sev string) string {
	switch strings.ToLower(sev) {
	case "critical", "major":
		return hwCrit
	case "minor", "warning":
		return hwWarn
	}
	return ""
}

func hwCheckXML(rc *runContext, t Target) *hwHost {
	h := &hwHost{Target: t, XML: true, Vendor: "Cisco"}
	c := ucsmxml.New(ucsmxml.Options{BaseURL: t.BaseURL(), User: rc.Conf.User, Pass: rc.Password,
		Insecure: rc.Conf.Insecure, Timeout: rc.Conf.Timeout, Faults: true})
	defer func() { _ = c.Logout() }()
	if err := c.Login(); err != nil {
		h.setErr(err)
		return h
	}
	h.loggedIn = true
	var servers []*ucsmServer
	state := map[string]map[string]string{}
	for _, cls := range []string{ucsmxml.BladeClass, ucsmxml.RackClass} {
		objs, err := c.ResolveClass(cls)
		if err != nil {
			if ucsmAPIError(err) { // 그 장비에 없는 클래스
				continue
			}
			h.setErr(err)
			return h
		}
		for _, b := range objs {
			if dn := b.Attrs["dn"]; dn != "" && state[dn] == nil {
				state[dn] = b.Attrs
				servers = append(servers, &ucsmServer{DN: dn, Model: b.Attrs["model"]})
			}
		}
	}
	if len(servers) == 0 {
		h.Status, h.Detail = StatusUnsupported, "computeBlade·computeRackUnit 서버가 없습니다"
		return h
	}
	if len(servers) > 1 {
		sps, err := c.ResolveClass(ucsmxml.ServiceProfileClass)
		if err != nil && !ucsmAPIError(err) {
			h.setErr(err)
			return h
		}
		for _, sp := range sps {
			for _, s := range servers {
				if s.DN == sp.Attrs["pnDn"] {
					s.SP = sp.Attrs["name"]
				}
			}
		}
		servers = xmlPickServers(servers, targetBaseName(t))
	}
	h.Model, h.Power = servers[0].Model, state[servers[0].DN]["operPower"]
	faults, err := c.ResolveClass(ucsmxml.FaultClass)
	if err != nil {
		h.setErr(err) // 장애 목록이 곧 상태라, 못 읽으면 정상이라고 말할 수 없다
		return h
	}
	for _, s := range servers {
		worst := hwOK
		for _, f := range faults {
			a := f.Attrs
			sev := hwFault(a["severity"])
			if sev == "" || !strings.HasPrefix(a["dn"], s.DN+"/") || strings.EqualFold(a["type"], "fsm") {
				continue
			}
			worst = hwWorst(worst, sev)
			where := strings.TrimPrefix(a["dn"], s.DN+"/")
			if i := strings.LastIndex(where, "/fault-"); i >= 0 {
				where = where[:i]
			} else if strings.HasPrefix(where, "fault-") {
				where = "서버"
			}
			h.Events = append(h.Events, hwEvent{Time: hwTime(strings.TrimSuffix(a["created"], ".000")), Created: a["created"], Severity: sev,
				Log: orDefault(a["code"], "faultInst"), Message: hwClean(where + ": " + a["descr"]), Active: true})
		}
		name := "서버 전체"
		if len(servers) > 1 {
			name = s.DN
		}
		h.Parts = append(h.Parts, hwPart{Kind: "SYSTEM", Name: name, Health: worst, Detail: state[s.DN]["operState"]})
	}
	return h
}

// ---- 화면 ----

var hwNames = map[string]string{hwOK: "정상", hwWarn: "주의", hwCrit: "이상", hwUnknown: "확인 불가", hwPartial: "일부만 확인"}

var hwKinds = map[string]string{"SYSTEM": "서버", "CPU": "CPU", "MEMORY": "메모리", "STORAGE": "저장장치", "DISK": "디스크", "FAN": "팬",
	"TEMPERATURE": "온도", "POWER": "전원", "CHASSIS": "섀시", "BMC": "BMC", "BATTERY": "배터리", "NETWORK": "네트워크", "VOLTAGE": "전압"}

func hwName(code string) string {
	if n := hwNames[code]; n != "" {
		return uiPick(n, code)
	}
	return uiPick(uitext.Status(code), code)
}

func hwKind(k string) string {
	if n := hwKinds[k]; n != "" {
		return uiPick(n, k)
	}
	return k
}

func hwPaint(p painter, code, s string) string {
	switch code {
	case hwOK:
		return p.green(s)
	case hwWarn, hwPartial, hwUnknown:
		return p.yellow(s)
	}
	return p.red(s)
}

const hwShowEvents = 5 // 서버마다 화면에 보일 장애 기록 수 (나머지는 hw_events.tsv)

func hwReport(w io.Writer, hosts []*hwHost, o hwOpts, p painter) {
	count := map[string]int{}
	var okNames []string
	fmt.Fprintf(w, "\n== 하드웨어 상태 (대상 %d대, 장애 기록은 최근 %d일) ==\n", len(hosts), o.Days)
	for _, want := range []string{hwCrit, hwWarn, hwUnknown, hwPartial} {
		for _, h := range hosts {
			if st := h.health(); st == want {
				hwHostBlock(w, h, st, p)
			}
		}
	}
	var failed []*hwHost
	for _, h := range hosts {
		st := h.health()
		count[st]++
		switch {
		case h.Status != "":
			failed = append(failed, h)
		case st == hwOK:
			okNames = append(okNames, h.Target.Hostname)
		}
	}
	if len(failed) > 0 {
		fmt.Fprintf(w, "\n%s\n", p.red(fmt.Sprintf("읽지 못한 서버 %d대", len(failed))))
		for _, h := range failed {
			fmt.Fprintf(w, "  %s  %s", h.Target.Hostname, hwName(h.Status))
			if h.HTTP >= 300 {
				fmt.Fprintf(w, " (HTTP %d)", h.HTTP)
			}
			if h.Detail != "" {
				fmt.Fprintf(w, "  %s", h.Detail)
			}
			fmt.Fprintln(w)
		}
	}
	if len(okNames) > 0 {
		show := okNames
		more := ""
		if len(show) > 100 {
			show, more = show[:100], fmt.Sprintf(" ... 외 %d대", len(okNames)-100)
		}
		fmt.Fprintf(w, "\n%s %s%s\n", p.green(fmt.Sprintf("%s %d대:", hwName(hwOK), len(okNames))), strings.Join(show, " "), more)
	}
	fmt.Fprintf(w, "\n합계 %d대: %s %d / %s %d / %s %d", len(hosts), hwName(hwCrit), count[hwCrit], hwName(hwWarn), count[hwWarn], hwName(hwOK), count[hwOK])
	for _, st := range []string{hwPartial, hwUnknown} {
		if count[st] > 0 {
			fmt.Fprintf(w, " / %s %d", hwName(st), count[st])
		}
	}
	if len(failed) > 0 {
		fmt.Fprintf(w, " / 읽지 못함 %d", len(failed))
	}
	fmt.Fprintln(w)
	if j := via.Name(); j != "" {
		fmt.Fprintf(w, "경유 서버: %s\n", j)
	}
}

func hwHostBlock(w io.Writer, h *hwHost, st string, p painter) {
	fmt.Fprintf(w, "\n%s %s  %s  %s %s", hwPaint(p, st, "["+hwName(st)+"]"), h.Target.Hostname, h.Target.IP, h.Vendor, h.Model)
	if strings.EqualFold(h.Power, "off") {
		fmt.Fprint(w, "  (전원 꺼짐)")
	}
	fmt.Fprintln(w)
	for _, x := range h.Parts {
		if hwRank(x.Health) < 2 {
			continue
		}
		fmt.Fprintf(w, "  %s  %s: %s", hwPaint(p, x.Health, hwName(x.Health)), hwKind(x.Kind), x.Name)
		if x.Detail != "" {
			fmt.Fprintf(w, " (%s)", x.Detail)
		}
		fmt.Fprintln(w)
	}
	for i, e := range h.Events {
		if i == hwShowEvents {
			fmt.Fprintf(w, "  기록  외 %d건 (hw_events.tsv)\n", len(h.Events)-i)
			break
		}
		when := "시각 모름"
		if !e.Time.IsZero() {
			when = e.Time.Format("2006-01-02 15:04")
		}
		now := ""
		if e.Active {
			now = " [지금 이어지는 장애]"
		}
		fmt.Fprintf(w, "  기록  %s  %s%s  %s\n", when, hwPaint(p, e.Severity, hwName(e.Severity)), now, e.Message)
	}
	for _, n := range h.Notes {
		fmt.Fprintf(w, "  참고  %s\n", n)
	}
}

// ---- 결과 파일 (코드는 영어 그대로) ----

func hwSave(hosts []*hwHost, o hwOpts) (string, error) {
	dir, err := newRunDir(o.Out, o.Now)
	if err != nil {
		return "", err
	}
	cell := func(s string) string { return orDefault(sanitizeDetail(s), "-") }
	var sum, parts, events [][]string
	var retry []string
	for _, h := range hosts {
		id := []string{cell(h.Target.Hostname), cell(h.Target.IP), cell(h.Vendor), cell(h.Model)}
		bad := 0
		for _, x := range h.Parts {
			if hwRank(x.Health) > 1 {
				bad++
			}
			parts = append(parts, append(append([]string(nil), id...), x.Kind, cell(x.Name), x.Health, cell(x.State), cell(x.Detail)))
		}
		for _, e := range h.Events {
			when := "-"
			if !e.Time.IsZero() {
				when = e.Time.Format(time.RFC3339)
			}
			events = append(events, append(append([]string(nil), id...), when, e.Severity, cell(e.Log), fmt.Sprintf("%t", e.Active), cell(e.Message)))
		}
		note := strings.Join(h.Notes, "; ")
		if h.Detail != "" {
			note = h.Detail
		}
		sum = append(sum, append(append([]string(nil), id...), h.health(), cell(h.Power), fmt.Sprint(bad), fmt.Sprint(len(h.Events)), cell(note)))
		if h.Status != "" && h.Status != StatusNoHostsEntry {
			retry = append(retry, h.Target.ListLine())
		}
	}
	host := []string{"hostname", "ip", "vendor", "model"}
	with := func(c ...string) []string { return append(append([]string(nil), host...), c...) }
	if err := writeTSV(filepath.Join(dir, "hw_summary.tsv"), with("status", "power", "bad_parts", "events", "note"), sum); err != nil {
		return dir, err
	}
	if err := writeTSV(filepath.Join(dir, "hw_parts.tsv"), with("kind", "name", "health", "state", "detail"), parts); err != nil {
		return dir, err
	}
	if err := writeTSV(filepath.Join(dir, "hw_events.tsv"), with("created", "severity", "log", "active", "message"), events); err != nil {
		return dir, err
	}
	if len(retry) > 0 { // -user 로 다시 줄 수 있는 목록
		return dir, writeLines(filepath.Join(dir, "retry.txt"), retry)
	}
	return dir, nil
}
