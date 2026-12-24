package main

import (
	"regexp"
	"strings"
	"testing"
)

func setKO(t *testing.T) {
	t.Helper()
	old, memo := uiKO, refNameMemo
	uiKO, refNameMemo = true, map[string]string{}
	t.Cleanup(func() { uiKO, refNameMemo = old, memo })
}

func koLines() []ResultLine {
	base := ResultLine{Kind: KindCompare, IP: "10.0.0.2", Vendor: "Dell", Model: "PowerEdge R660", BiosVersion: "2.1", MgmtModel: "iDRAC9", RefHost: "192.0.2.11", RefIP: "192.0.2.11"}
	l := func(host, tag, attr, exp, cur, note string) ResultLine {
		x := base
		x.Host, x.Tag, x.Attr, x.Expected, x.Current, x.Note = host, tag, attr, exp, cur, note
		return x
	}
	e := func(host, note string, code int) ResultLine {
		x := l(host, TagNA, "-", naValue, naValue, note)
		x.HostError, x.HTTP, x.RefHost, x.RefIP = true, code, "", ""
		return x
	}
	return []ResultLine{
		l("svr002", TagOK, "LogicalProc", "Enabled", "Enabled", StatusSame),
		l("svr002", TagDiff, "ProcCStates", "Disabled", "Enabled", attrDiff+" [XML]"),
		l("svr002", TagNA, "SYS_ONLY", "OK", naValue, attrOnlyRef),
		e("svr003", StatusUnreachable, 0),
		e("svr004", StatusHTTPError, 503),
		e("svr005", StatusHTTPError, 503),
		e("svr006", StatusAuthFail, 401),
	}
}

var reLeftCode = regexp.MustCompile(`difference|N/A|\bDIFF\b|\bSAME\b|UNREACHABLE|HTTP_ERROR|AUTH_FAIL|ONLY_REF|\bhost\b|\bvendor\b|\bmodel\b|\bmgmt\b|\battr\b`)

// 한글 화면에는 상태 코드와 영어 열 이름이 남지 않고, BIOS 속성 이름과 값은 그대로다. 기준값 옆에는 기준 서버의 이름이 나온다.
func TestKoreanScreen(t *testing.T) {
	setKO(t)
	hosts := writeHosts(t, "192.0.2.11 svr001-m\n")
	ls := koLines()
	learnRefNames(ls, hosts)
	u := &TUI{env: tuiEnv{}}
	u.SetResults("전체비교 — "+refTitle("비교서버 192.0.2.11", ls), groupLines(ls))
	for _, f := range []rune{tuiFilterAll, tuiFilterSum} {
		u.filter = f
		for g := range u.vgs {
			u.vi = g
			s := strings.Join(u.frame(180, 40), "\n")
			if m := reLeftCode.FindString(s); m != "" {
				t.Errorf("코드가 남음 %q\n%s", m, s)
			}
		}
	}
	u.filter, u.vi = tuiFilterAll, 0
	s := strings.Join(u.frame(180, 40), "\n")
	for _, w := range []string{"기준 서버 svr001 (192.0.2.11)", "기준값(svr001)", "[다름]", "기준과 다름 [XML]", "SYS_ONLY", "(값 없음)", "기준 서버에만 있는 속성", "f 다름만"} {
		if !strings.Contains(s, w) {
			t.Errorf("%q 없음\n%s", w, s)
		}
	}
	if h := strings.Join(tuiHelpLines(), "\n"); !strings.Contains(h, "UNREACHABLE") || !strings.Contains(h, "BMC가 바쁨") || !strings.Contains(h, "다름만") {
		t.Errorf("도움말에 코드표나 HTTP 표가 없음\n%s", h)
	}
}

// HTTP 코드 설명은 지금 보이는 표에 나온 코드만, 오른쪽 아래에. 오류가 없으면 자리를 차지하지 않는다.
func TestHTTPNotesPlace(t *testing.T) {
	setKO(t)
	ls := koLines()
	u := &TUI{env: tuiEnv{}}
	u.SetResults("x", groupLines(ls))
	for i, vg := range u.vgs { // 접속 오류 줄이 있는 벤더 탭
		for _, l := range vg.Groups[0].Lines {
			if l.HTTP == 503 {
				u.vi = i
			}
		}
	}
	f := u.frame(140, 40)
	all := strings.Join(f, "\n")
	if strings.Count(all, "HTTP 503  BMC가 바쁨") != 1 || !strings.Contains(all, "HTTP 401  로그인 거부") || !strings.Contains(all, "요청 오류 (HTTP 503)") {
		t.Errorf("설명이 없음\n%s", all)
	}
	for _, l := range f {
		if strings.Contains(l, "BMC가 바쁨") && !strings.HasPrefix(l, strings.Repeat(" ", 60)) {
			t.Errorf("오른쪽이 아님: %q", l)
		}
	}
	for _, l := range u.frame(90, 40) {
		if strings.Contains(l, "BMC가 바쁨") && !strings.HasPrefix(l, " HTTP") {
			t.Errorf("좁은 화면에서 왼쪽이 아님: %q", l)
		}
	}
	u.filter = tuiFilterDiff // 다름만 보면 접속 오류가 없다
	if s := strings.Join(u.frame(140, 40), "\n"); strings.Contains(s, "HTTP ") {
		t.Errorf("오류가 없는데 설명이 나옴\n%s", s)
	}
	// 수정 결과의 403 은 로그인 거부가 아니라 권한 없음
	u.SetText("설정 결과", []string{"  A → B  " + setStatusShown(StatusAuthFail, "권한이 없어 바꾸지 않음 (HTTP 403)") + " (HTTP 403)"})
	if s := strings.Join(u.frame(140, 40), "\n"); !strings.Contains(s, "HTTP 403  권한 없음") || !strings.Contains(s, "라이선스 부족") {
		t.Errorf("403 설명\n%s", s)
	}
}

// 파일·파이프로 받는 출력은 코드 그대로다.
func TestPlainKeepsCodes(t *testing.T) {
	l := formatLine(koLines()[1], false)
	if !strings.HasPrefix(l, "[difference] svr002\t") || !strings.HasSuffix(l, "DIFF [XML]") {
		t.Errorf("%q", l)
	}
	setKO(t)
	if l := formatLine(koLines()[1], false); !strings.HasPrefix(l, "[다름] svr002\t") || !strings.Contains(l, "ProcCStates\tDisabled\tEnabled\t기준과 다름 [XML]") {
		t.Errorf("%q", l)
	}
}
