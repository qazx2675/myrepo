//go:build acctonly

package main

// account_names.go — 계정 명령이 user.txt 의 둘째 칸을 태그와 호스트 이름으로 구별합니다.
//
// bios.sh 에서는 둘째 칸이 늘 분류 태그지만, 계정 명령은 예전부터 호스트 이름으로 읽었습니다. 같은 user.txt 를 함께 쓰므로
// 값을 보고 정합니다: 숫자가 없으면 태그(svr, ser), hosts 파일에서 그 이름이 이 서버를 가리키면 호스트 이름(svr001),
// 나머지는 애매하므로 값마다 한 번 묻고 답을 저장합니다. 물을 수 없는 실행은 저장한 답을 쓰고, 없으면 태그로 봅니다.
// 어느 쪽으로 읽어도 접속은 첫 칸으로 하므로 서버가 빠지지 않습니다.

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const colAnswerName = "second_column.tsv" // state 폴더. 형식: 값<탭>tag|host (# 주석). 고치거나 지우면 다시 묻습니다

// colReader 는 둘째 칸을 읽는 방법입니다. nil 이면 묻지도 저장하지도 않습니다.
type colReader struct {
	path  string    // 저장한 답 파일
	ask   *rfAsk    // nil 이면 묻지 않음 (cron, 터미널 아님, -y)
	out   io.Writer // 구별한 결과를 보일 곳 (nil 이면 안 보임)
	notes []string  // 묻지 못해 태그로 읽은 값 (cron 로그용)
}

func newColReader(home string, noAsk bool, out io.Writer) *colReader {
	c := &colReader{path: filepath.Join(home, "state", colAnswerName), out: out}
	if !noAsk {
		c.ask = newRFAsk()
	}
	return c
}

func (c *colReader) load() map[string]string {
	m := map[string]string{}
	if c == nil {
		return m
	}
	b, _ := os.ReadFile(c.path)
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) == 2 && !strings.HasPrefix(f[0], "#") && (f[1] == "tag" || f[1] == "host") {
			m[strings.ToLower(f[0])] = f[1]
		}
	}
	return m
}

func (c *colReader) save(v, kind string) error {
	b, err := os.ReadFile(c.path)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		b = []byte("# user.txt 둘째 칸을 무엇으로 읽을지 저장한 답: 값<탭>tag(태그) 또는 host(호스트 이름). 줄을 지우면 다시 묻습니다\n")
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	if n := len(b); n > 0 && b[n-1] != '\n' {
		b = append(b, '\n')
	}
	return replaceFile(c.path, append(b, (v+"\t"+kind+"\n")...), 0o600)
}

// nameTargets 는 계정 명령의 hostname 과 태그를 정합니다. 접속 대상(IP)은 바꾸지 않습니다.
//
//   - 둘째 칸이 호스트 이름이면 그것. -from·fix 처럼 다른 파일에서 읽은 대상은 userFile(user.txt)의 같은 줄에서 찾는다.
//   - 태그이거나 없으면 이름 입력은 -m 을 뗀 이름, IP 입력은 hosts 파일에서 거꾸로 찾은 이름(-m 뗌). 못 찾으면 IP 그대로.
func nameTargets(ts []Target, hostsPath, userFile string, c *colReader) {
	tags := map[string]string{}
	if lines, err := loadList(userFile); err == nil {
		for _, l := range lines {
			if f := strings.Fields(l); len(f) == 2 {
				tags[normalizeAcctKey(f[0])] = f[1]
			}
		}
	}
	byIP, byName := map[string][]string{}, map[string]string{}
	if data, err := os.ReadFile(hostsPath); err == nil {
		byIP, byName = parseHostNames(string(data)), parseHosts(string(data))
	}
	// 1) 값마다 무엇인지 정한다
	uses := map[string][]*Target{} // 소문자 값 → 그 값을 적은 대상
	var order []string
	for i := range ts {
		t := &ts[i]
		if t.Tag == "" {
			t.Tag = tags[normalizeAcctKey(t.Input)]
		}
		if t.Tag != "" {
			k := strings.ToLower(t.Tag)
			if uses[k] == nil {
				order = append(order, k)
			}
			uses[k] = append(uses[k], t)
		}
	}
	kind := c.classify(order, uses, byName)
	// 2) 이름을 채운다
	for i := range ts {
		t := &ts[i]
		base, ip := targetBaseName(*t), net.ParseIP(t.IP)
		var names []string
		if ip != nil {
			names = byIP[ip.String()]
		}
		t.names = strings.Join(append([]string{base}, names...), " ")
		host := ""
		if t.Tag != "" {
			if colIsHost(*t, byName) || kind[strings.ToLower(t.Tag)] == "host" {
				host = t.Tag
			} else {
				t.group = t.Tag
			}
		}
		if host == "" && net.ParseIP(base) != nil {
			host = mgmtBase(names)
		}
		if host == "" {
			continue
		}
		if t.Hostname = host; t.Port != "" {
			t.Hostname += ":" + t.Port
		}
	}
}

func hasDigit(s string) bool { return strings.IndexFunc(s, unicode.IsDigit) >= 0 }

// colIsHost 는 숫자가 있는 둘째 칸이 hosts 파일에서 이 서버를 가리키는지 봅니다 (이름 또는 이름-m).
func colIsHost(t Target, byName map[string]string) bool {
	if !hasDigit(t.Tag) {
		return false
	}
	if strings.EqualFold(trimMgmt(t.Tag), trimMgmt(targetBaseName(t))) {
		return true
	}
	ip := net.ParseIP(t.IP)
	return ip != nil && (ip.Equal(net.ParseIP(hostsLookup(t.Tag, byName, "-m"))) || ip.Equal(net.ParseIP(hostsLookup(t.Tag, byName, ""))))
}

// hostsLookup 은 이름(+접미사)의 IP 입니다. 도메인이 붙은 이름은 짧은 이름 뒤에 접미사를 넣습니다.
func hostsLookup(name string, byName map[string]string, suffix string) string {
	short, domain, dot := strings.Cut(strings.ToLower(trimMgmt(name)), ".")
	if short += suffix; dot {
		short += "." + domain
	}
	return byName[short]
}

// classify 는 값마다 tag / host 를 정합니다. 화면에는 값마다 한 줄, 애매한 값은 한 번만 묻습니다.
func (c *colReader) classify(order []string, uses map[string][]*Target, byName map[string]string) map[string]string {
	kind, saved := map[string]string{}, c.load()
	type item struct{ what, val, why string }
	var show []item
	var unsure []string
	lines := 0
	for _, k := range order {
		us := uses[k]
		lines += len(us)
		var rest []*Target
		for _, t := range us {
			if !colIsHost(*t, byName) {
				rest = append(rest, t)
			}
		}
		val := sanitizeDetail(us[0].Tag)
		if n := len(us) - len(rest); n > 0 {
			show = append(show, item{"호스트 이름", val, fmt.Sprintf("%d대   hosts 에서 확인", n)})
		}
		if len(rest) == 0 {
			continue
		}
		uses[k] = rest
		n := fmt.Sprintf("%d대   ", len(rest))
		switch s := saved[k]; {
		case !hasDigit(k):
			kind[k] = "tag"
			show = append(show, item{"태그", val, n + "숫자 없음"})
		case s == "tag":
			kind[k] = s
			show = append(show, item{"태그", val, n + "저장한 답"})
		case s == "host":
			kind[k] = s
			show = append(show, item{"호스트 이름", val, n + "저장한 답"})
		default:
			unsure = append(unsure, k)
		}
	}
	if c == nil {
		return kind
	}
	w := c.out
	if w == nil {
		w = io.Discard
	}
	if len(show)+len(unsure) > 0 {
		fmt.Fprintf(w, "둘째 칸 %d줄 확인\n", lines)
		for i, s := range show {
			if i == 10 {
				fmt.Fprintf(w, "  ... 외 %d개 값\n", len(show)-i)
				break
			}
			fmt.Fprintf(w, "  %s %s %s\n", padDisp(s.what, 12), padDisp(s.val, 12), s.why)
		}
	}
	for _, k := range unsure {
		val := sanitizeDetail(uses[k][0].Tag)
		if c.ask == nil {
			c.notes = append(c.notes, fmt.Sprintf("%s(%d대)", val, len(uses[k])))
			continue
		}
		fmt.Fprintf(c.ask.out, "\n둘째 칸 \"%s\": %s. 무엇인가요?\n  1) 태그\n  2) 호스트 이름\n", val, unsureWhy(uses[k], byName))
		what := ""
		switch c.ask.pick(2) {
		case 1:
			kind[k], what = "tag", "태그"
		case 2:
			kind[k], what = "host", "호스트 이름"
		default:
			fmt.Fprintf(c.ask.out, "답이 없어 이번에는 태그로 읽습니다: %s\n", val)
			continue
		}
		if err := c.save(uses[k][0].Tag, kind[k]); err != nil {
			fmt.Fprintf(c.ask.out, "\"%s\": %s(으)로 읽습니다. 답을 저장하지 못했습니다: %v\n", val, what, err)
		} else {
			fmt.Fprintf(c.ask.out, "\"%s\": %s(으)로 저장했습니다. 다음부터 묻지 않습니다\n", val, what)
		}
	}
	if len(c.notes) > 0 {
		fmt.Fprintf(w, "  %s\n", c.noteText())
	}
	return kind
}

// noteText 는 묻지 못해 태그로 읽은 값의 안내입니다 (없으면 빈 값).
func (c *colReader) noteText() string {
	if c == nil || len(c.notes) == 0 {
		return ""
	}
	list := c.notes
	more := ""
	if len(list) > 10 {
		list, more = list[:10], fmt.Sprintf(" 외 %d개", len(c.notes)-10)
	}
	return "태그로 읽음: " + strings.Join(list, ", ") + more + " — 태그인지 호스트 이름인지 물을 수 없어 이름은 hosts 나 IP 로 표시 (터미널에서 auth_info verify 를 한 번 실행하면 물어보고 저장)"
}

// unsureWhy 는 왜 물어보는지입니다.
func unsureWhy(us []*Target, byName map[string]string) string {
	ip := hostsLookup(us[0].Tag, byName, "-m")
	if ip == "" {
		ip = hostsLookup(us[0].Tag, byName, "")
	}
	where := sanitizeDetail(us[0].Input)
	if len(us) > 1 {
		where = fmt.Sprintf("%d대", len(us))
	}
	if ip != "" {
		return where + "에 적혀 있는데 hosts 에서는 다른 서버(" + ip + ")입니다"
	}
	return where + "에 적혀 있고 hosts 에 없습니다"
}

// shownName 은 서버 목록에 보일 이름입니다: 둘째 칸을 태그로 읽었으면 뒤에 [태그] 를 붙입니다.
func shownName(t Target) string {
	n := sanitizeDetail(t.Hostname)
	if t.group != "" {
		n += " [" + sanitizeDetail(t.group) + "]"
	}
	return n
}
