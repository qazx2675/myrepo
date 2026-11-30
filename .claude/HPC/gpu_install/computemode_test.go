package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCompareCMode(t *testing.T) {
	all := func(m string) map[int]string { return map[int]string{0: m, 1: m} }
	const P, T, D = cmodeProcess, cmodeThread, "Default"
	const p3, t1, d0 = P + "(3)", T + "(1)", D + "(0)"
	const unread = "확인 필요(설정을 읽을 수 없음)"
	old := "nvidia-smi -c 3 || nvidia-smi -c 1"
	cases := []struct {
		name         string
		cur          map[int]string
		lines        []string
		wcur, rc, rs string
	}{
		{"3||1 최신", all(P), []string{old}, p3, p3 + " || " + t1, cmodeSame},
		{"3||1 리다이렉션", all(P), []string{"/usr/bin/nvidia-smi -c 3 >/dev/null 2>&1 || /usr/bin/nvidia-smi -c 1 &>/dev/null"}, p3, p3 + " || " + t1, cmodeSame},
		{"3||1 Default", all(D), []string{old}, d0, p3 + " || " + t1, cmodeDiff},
		{"3||1 구형", all(T), []string{old}, t1, p3 + " || " + t1, cmodeOld},
		{"3||1 일부만 설정됨", map[int]string{0: P, 1: D}, []string{old}, "GPU0=" + p3 + " GPU1=" + d0, p3 + " || " + t1, cmodeDiff},
		{"1||3 최신", all(P), []string{"nvidia-smi -c 1||nvidia-smi -c 3"}, p3, t1 + " || " + p3, cmodeSame},
		{"1 최신은 3 으로 설정됨", all(P), []string{"nvidia-smi -c 1"}, p3, t1, cmodeSame},
		{"1 구형", all(T), []string{"nvidia-smi -c 1"}, t1, t1, cmodeSame},
		{"3 인데 현재 1", all(T), []string{"nvidia-smi -c 3"}, t1, p3, cmodeDiff},
		{"이름", all(P), []string{"nvidia-smi --compute-mode=EXCLUSIVE_PROCESS # nvidia-smi -c 0"}, p3, p3, cmodeSame},
		{"마지막 설정 우선", all(D), []string{old, "sleep 1; nvidia-smi -c 0"}, d0, d0, cmodeSame},
		{"|| 뒤가 설정이 아님", all(P), []string{"nvidia-smi -c 3 || echo fail"}, p3, p3, cmodeSame},
		{"GPU 지정", all(P), []string{"nvidia-smi -i 0 -c 3"}, p3, "nvidia-smi -i 0 -c 3", unread},
		{"변수", all(P), []string{"nvidia-smi -c $MODE"}, p3, "nvidia-smi -c $MODE", unread},
		{"설정 없음", all(D), nil, d0, "-", "rc.local 설정 없음"},
		{"드라이버 없음", nil, []string{old}, "-", p3 + " || " + t1, "비교 불가(현재 모드를 읽지 못함)"},
	}
	for _, c := range cases {
		cur, rc, rs := compareCMode(&HostStatus{CMode: c.cur, RcModes: c.lines})
		if cur != c.wcur || rc != c.rc || rs != c.rs {
			t.Errorf("%s: %q %q %q", c.name, cur, rc, rs)
		}
	}
}

func TestPrintComputeModes(t *testing.T) {
	so := "a: GI_BEGIN\na: GI_GPU=2\na: GI_CMODE=0, Exclusive_Process\na: GI_CMODE=1, Exclusive_Process\na: GI_RCMODE=nvidia-smi -c 3\na: GI_END\n" +
		"b: GI_BEGIN\nb: GI_GPU=1\nb: GI_CMODE=0, Default\nb: GI_RCMODE=nvidia-smi -c 3\nb: GI_END\n" +
		"c: GI_BEGIN\nc: GI_GPU=1\nc: GI_CMODE=NVIDIA-SMI has failed\nc: GI_END\n" +
		"d: GI_BEGIN\nd: GI_GPU=0\nd: GI_END\n"
	es := []Entry{{"a", "1"}, {"b", "1"}, {"c", "1"}, {"d", "1"}, {"e", "1"}}
	ts := BuildTargets(es, parseSurvey(so, "", []string{"a", "b", "c", "d", "e"}))
	var out bytes.Buffer
	PrintComputeModes(&out, ts)
	s := out.String()
	for _, want := range []string{"같음 1대, 매치 안 됨 1대, 그 외 1대", red + "b ", "rc.local 설정 없음"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q 없음:\n%s", want, s)
		}
	}
	if strings.Contains(s, red+"a ") || strings.Contains(s, "\nd ") || strings.Contains(s, "\ne ") {
		t.Errorf("%s", s)
	}
}
