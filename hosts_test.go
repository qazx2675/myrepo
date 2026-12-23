package main

import (
	"fmt"
	"io"
	"math/rand"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// hostsOf 는 -w 목록 파일 내용(text)을 본 실행과 같은 함수로 읽는다.
func hostsOf(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		out = append(out, hostsFromLine(line, ",")...)
	}
	return out
}

func sortedSet(hosts []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, h := range hosts {
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	sort.Strings(out)
	return out
}

func TestHostsFromLine(t *testing.T) {
	cases := []struct {
		line string
		want []string
	}{
		{"q[2660,2671]", []string{"q2660", "q2671"}},
		{"q[2660, 2671]", []string{"q2660", "q2671"}},
		{"q[1,3-4],db1 web[01-02,05]", []string{"q1", "q3", "q4", "db1", "web01", "web02", "web05"}},
		{"h[01-02]ev[1,3]", []string{"h01ev1", "h01ev3", "h02ev1", "h02ev3"}},
		{"10.0.0.[1,3]:2222", []string{"10.0.0.1:2222", "10.0.0.3:2222"}},
		{"svr1 svr2,svr3\tsvr4", []string{"svr1", "svr2", "svr3", "svr4"}},
		{"svr[1,2", []string{"svr[1", "2"}},         // 닫히지 않은 괄호는 예전처럼 나눈다
		{"a[1 b[2,3]", []string{"a[1", "b2", "b3"}}, // 앞의 닫히지 않은 괄호가 뒤 묶음을 삼키지 않는다
		{"  # svr[1-3]", nil},          // 주석
		{strings.Repeat("-", 20), nil}, // -b 가 이름 줄 위아래에 찍는 구분선
		{"node-a", []string{"node-a"}},
		{"", nil},
	}
	for _, c := range cases {
		if got := hostsFromLine(c.line, ","); !reflect.DeepEqual(got, c.want) {
			t.Errorf("hostsFromLine(%q) = %q, want %q", c.line, got, c.want)
		}
	}
}

func TestCompressHostsKeepsWidths(t *testing.T) {
	cases := []struct {
		hosts, want string
	}{
		{"svr1 svr01", "svr1,svr01"},
		{"svr01 svr1 svr2 svr02", "svr[01-02],svr[1-2]"},
		{"a1 a02 a3", "a[1,3],a02"},
		{"n1 n01 n001 n10 n100", "n1,n[01,10],n[001,100]"},
		{"h1ev01 h1ev02 h01ev01 h01ev02 h2ev01 h2ev02", "h[1-2]ev[01-02],h01ev[01-02]"},
		// 예전에도 맞던 표기는 그대로
		{"a9 a10 a11", "a[9-11]"},
		{"svr009 svr010 svr100", "svr[009-010,100]"},
		{"svr99 svr100 svr01", "svr[01,99-100]"},
		{"h0001ev01 h0001ev02 h0002ev01 h0002ev02", "h[0001-0002]ev[01-02]"},
		{"q2660 q2671 q2826 q2827", "q[2660,2671,2826-2827]"},
	}
	for _, c := range cases {
		if got := strings.Join(compressHosts(strings.Fields(c.hosts)), ","); got != c.want {
			t.Errorf("compressHosts(%s) = %s, want %s", c.hosts, got, c.want)
		}
	}
}

// 요약한 줄을 목록 파일로 다시 읽으면 언제나 같은 서버 집합이어야 한다.
func TestCompressRoundTripRandom(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	num := func(max int) string { return fmt.Sprintf("%0*d", rng.Intn(5), rng.Intn(max)) }
	shapes := []func() string{
		func() string { return "svr" + num(120) },
		func() string { return "h" + num(4) + "ev" + num(4) },
		func() string { return "r" + num(3) + "c" + num(3) + "n" + num(3) },
		func() string { return "node" + num(3) + "-" + num(12) },
		func() string { return "web" + num(12) + ".lab.example.com" },
		func() string { return fmt.Sprintf("10.0.%d.%d", rng.Intn(3), rng.Intn(20)) },
		func() string { return fmt.Sprintf("db%s:%d", num(4), 2220+rng.Intn(4)) },
		func() string { return num(30) },
		func() string { return "gw-" + string(rune('a'+rng.Intn(5))) },
	}
	for i := 0; i < 20000; i++ {
		var hosts []string
		a, b := shapes[rng.Intn(len(shapes))], shapes[rng.Intn(len(shapes))]
		for n := 1 + rng.Intn(25); n > 0; n-- {
			if rng.Intn(3) == 0 {
				hosts = append(hosts, b())
			} else {
				hosts = append(hosts, a())
			}
		}
		hosts = sortedSet(hosts) // 목록 파일은 중복을 뺀 뒤 요약한다
		rng.Shuffle(len(hosts), func(i, j int) { hosts[i], hosts[j] = hosts[j], hosts[i] })
		line := strings.Join(compressHosts(hosts), ",")
		got := hostsOf(line)
		if !reflect.DeepEqual(sortedSet(got), sortedSet(hosts)) {
			t.Fatalf("요약이 다른 서버로 풀림\n 입력 %q\n 요약 %s\n 다시 %q", hosts, line, got)
		}
		if len(got) != len(sortedSet(got)) {
			t.Fatalf("요약에 같은 서버가 두 번: %s", line)
		}
	}
}

func TestParseConfirmHostsBracketComma(t *testing.T) {
	got := parseConfirmHosts([]string{strings.Repeat("-", 20), "q[2660,2671]|db1", "q2660"})
	if want := []string{"q2660", "q2671", "db1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// 접속불가 서버는 묶지 않고 목록 파일 순서대로 한 줄에 한 대씩 보인다.
func TestUnreachableGroupOnePerLine(t *testing.T) {
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	printUnreachableGroup([]string{"svr1", "svr2", "svr3", "svr01"}, []string{"svr3", "svr01"}, []string{"svr1"})
	os.Stderr = old
	w.Close()
	got, _ := io.ReadAll(r)
	div := strings.Repeat("-", 20) + "\n"
	want := div + "svr1\nsvr3\nsvr01\n" + div + "접속불가 (Timeout/Refused)\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// -rpm 보고서의 확인불가·접속불가 목록도 한 줄에 한 대씩, 결과가 같은 서버(동일)는 지금처럼 요약 표기다.
func TestRPMReportFailedHostsOnePerLine(t *testing.T) {
	dir := t.TempDir()
	report := dir + "/r"
	old := os.Stdout
	os.Stdout, _ = os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	writeRPMReport("ref", map[string]bool{"a.x86_64": true}, []string{"s1", "s2", "s3", "s4", "s5", "s6"},
		map[string]string{"s1": "a.x86_64", "s2": "a.x86_64"}, []string{"s6", "s5"}, report, dir+"/t", dir+"/d", time.Now())
	os.Stdout.Close()
	os.Stdout = old
	b, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"받지 못함)\n   s3\n   s4\n", "] 접속불가\n   s5\n   s6\n", "] 동일\n   s[1-2]\n"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("보고서에 %q 없음:\n%s", want, b)
		}
	}
}
