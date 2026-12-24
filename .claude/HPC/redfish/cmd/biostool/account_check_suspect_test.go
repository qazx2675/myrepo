package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// 점검(bios.sh) 끝의 계정 생성 질문: user1 비밀번호를 잘못 저장한 채 Enter(기본 Y)하면, user1 이 없는 서버에 틀린 비밀번호로
// 계정이 생기던 문제의 회귀 시험.

// checkSuspectRun 은 ss 를 점검한 뒤 계정 생성 질문에 input 으로 답합니다. toolDir 은 상태 파일 폴더, fb 는 rf.conf 내용("" 이면 없음).
func checkSuspectRun(t *testing.T, input, toolDir, fb string, stop int, ss ...*mockbmc.Server) string {
	t.Helper()
	fastCheck(t)
	var urls []string
	for _, s := range ss {
		urls = append(urls, s.URL())
	}
	rc := checkRCFor(t, 1, "", urls...)
	if fb != "" {
		rc.Fallback = fbCreds(t, fb)
	}
	run, err := doCheck(rc, checkOpts{Profile: testProf(t), ResultDir: t.TempDir(), Now: checkNow})
	must(t, err)
	rc.Conf.AuthFailStop = stop // 점검의 차단기가 아니라 의심 판정만 본다
	rc.ToolDir = toolDir
	var out bytes.Buffer
	must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, input), &out, reportOpts{}))
	return out.String()
}

func TestCheckOfferSuspectBlocks(t *testing.T) {
	for _, input := range []string{"\n", "y\n", "3\n"} {
		ss, _ := fixSuspectFleet(t, 3, 1)
		out := checkSuspectRun(t, input, "", fbConf("hpe"), 3, ss...)
		if n := fixWrites(ss); n != 0 || !strings.Contains(out, fixWarnText) {
			t.Errorf("입력 %q: 쓰기 %d건\n%s", input, n, out)
		}
	}
}

func TestCheckOfferSuspectCountProceeds(t *testing.T) {
	ss, _ := fixSuspectFleet(t, 3, 1)
	out := checkSuspectRun(t, "4\n", "", fbConf("hpe"), 3, ss...)
	if a, ok := findMockAcct(ss[3], testUser); !ok || a.Password != testPass {
		t.Errorf("서버 수를 입력했는데 user1 이 없음\n%s", out)
	}
	if a, _ := findMockAcct(ss[0], testUser); a.Password != "different" {
		t.Errorf("이미 있는 계정이 바뀜")
	}
}

// 관리자 직접 입력(rf.conf 도 없음)도 의심되면 서버 수를 먼저 받는다.
func TestCheckOfferSuspectGuardsManual(t *testing.T) {
	ss, _ := fixSuspectFleet(t, 3, 1)
	out := checkSuspectRun(t, "\n"+fbUser+"\n"+fbPass+"\n\n", "", "", 3, ss...)
	if n := fixWrites(ss); n != 0 || !strings.Contains(out, fixWarnText) || strings.Contains(out, "관리자 비밀번호: ") {
		t.Errorf("쓰기 %d건\n%s", n, out)
	}
}

// 비밀번호가 맞으면 평소처럼 Enter 로 만든다: 되는 서버가 있거나, 전에 정상이던 서버에 로그인되거나, 새 서버뿐일 때.
func TestCheckOfferNoSuspectPlainYes(t *testing.T) {
	for _, c := range []struct {
		name      string
		bad, none int
		loggedIn  bool
		canary    bool
	}{{"되는 서버 있음", 3, 1, true, false}, {"전에 정상이던 서버 로그인됨", 3, 1, false, true}, {"모두 새 서버", 0, 4, false, false}} {
		t.Run(c.name, func(t *testing.T) {
			ss, _ := fixSuspectFleet(t, c.bad, c.none)
			all, dir := ss, ""
			if c.loggedIn {
				all = append(all[:len(all):len(all)], fixMockOK(t))
			}
			if c.canary {
				dir = t.TempDir()
				fixSeedOK(t, dir, fixMockOK(t))
			}
			out := checkSuspectRun(t, "\n", dir, fbConf("hpe"), 3, all...)
			if _, ok := findMockAcct(ss[len(ss)-1], testUser); !ok || strings.Contains(out, fixWarnText) {
				t.Errorf("평소처럼 만들지 않음\n%s", out)
			}
		})
	}
}

// 거부가 적어도 전에 정상이던 서버가 거부하면 멈춘다.
func TestCheckOfferCanary(t *testing.T) {
	ss, _ := fixSuspectFleet(t, 0, 1)
	dir := t.TempDir()
	fixSeedOK(t, dir, fixMockBadU1(t))
	if out := checkSuspectRun(t, "\n", dir, fbConf("hpe"), 3, ss...); fixWrites(ss) != 0 || !strings.Contains(out, fixWarnText) {
		t.Errorf("쓰기 %d건\n%s", fixWrites(ss), out)
	}
}

// -stdin-ok 로 파이프에 넣은 Y 는 뒤의 BIOS 설정 질문이 읽어야 한다: 비밀번호는 터미널에서만 받으므로 관리자 ID 를 묻지 않는다.
// (예전에는 "Y" 가 관리자 ID 로 읽혀, 인증 실패 서버가 한 대라도 있으면 자동 설정이 늘 취소됐음)
func TestCheckOfferManualSkippedWhenPiped(t *testing.T) {
	fastCheck(t)
	s := fixMockBadU1(t)
	rc := checkRCFor(t, 1, "", s.URL())
	run, err := doCheck(rc, checkOpts{Profile: testProf(t), ResultDir: t.TempDir(), Now: checkNow})
	must(t, err)
	in := feedStdin(t, "Y\n")
	stdinIsTerminal = func(*os.File) bool { return false } // feedStdin 이 끝에 되돌림
	var out bytes.Buffer
	must(t, offerAccountCreate(rc, run, false, false, true, in, &out, reportOpts{}))
	if rest := readRawLine(in); rest != "Y\n" || strings.Contains(out.String(), "관리자 ID (") {
		t.Errorf("남은 입력 %q\n%s", rest, out.String())
	}
}

// TUI 에서도 같은 확인을 받는다: y 로는 만들지 않고, 서버 수를 넣으면 만든다.
func TestCheckOfferSuspectTUI(t *testing.T) {
	fastCheck(t)
	for _, c := range []struct {
		keys string
		made bool
	}{{"y\r", false}, {"4\r", true}} {
		ss, urls := fixSuspectFleet(t, 3, 1)
		rc := checkRCFor(t, 1, "", urls...)
		rc.Fallback = fbCreds(t, fbConf("hpe"))
		run, err := doCheck(rc, checkOpts{Profile: testProf(t), ResultDir: t.TempDir(), Now: checkNow})
		must(t, err)
		rc.Conf.AuthFailStop = 3
		pr, pw := io.Pipe()
		sent := false
		u, _ := newTUIRigReader(t, pr, func(e *tuiEnv, r *tuiRig) {
			e.Ready = func() {
				if !sent && strings.Contains(r.out.String(), "서버 수 4") { // 질문이 화면에 나온 뒤에 누른다
					sent = true
					go func() { _, _ = pw.Write([]byte(c.keys)); pw.Close() }()
				}
			}
		})
		u.SetResults("점검", nil)
		_, err = offerAccountCreateP(rc, run, false, false, newTUIPrompter(u), reportOpts{})
		must(t, err)
		if _, ok := findMockAcct(ss[3], testUser); ok != c.made {
			t.Errorf("입력 %q: 만들어짐 %v (기대 %v)\n%s", c.keys, ok, c.made, strings.Join(u.text, "\n"))
		}
	}
}
