package main

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var hostRangeRegex = regexp.MustCompile(`(.*?)\[([^\]]+)\](.*)`)
var foldedTokenRegex = regexp.MustCompile(`^(.*?)(\d+)(\D*)\[([^\]]+)\]$`)
var winDriveRegex = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// preprocessArgs는 pdsh 스타일 "-w^file", "-wfile" 붙여쓰기를 "-w" "값" 으로 분리한다.
func preprocessArgs(args []string) []string {
	var out []string
	for _, a := range args {
		if strings.HasPrefix(a, "-w") && len(a) > 2 && a[2] != '=' {
			out = append(out, "-w", a[2:])
			continue
		}
		out = append(out, a)
	}
	return out
}

// expandHostLine은 esxi[0001-0020], qwer[2660,2671,2826-2829], hostname[0001-0002]ev[01-03] 같은 범위식을 확장한다.
func expandHostLine(line string) []string {
	matches := hostRangeRegex.FindStringSubmatch(line)
	if matches == nil {
		return []string{line}
	}

	prefix := matches[1]
	content := matches[2]
	suffix := matches[3]

	var results []string
	for _, item := range strings.Split(content, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if idx := strings.Index(item, "-"); idx > 0 {
			startStr := item[:idx]
			endStr := item[idx+1:]
			start, err1 := strconv.Atoi(startStr)
			end, err2 := strconv.Atoi(endStr)
			if err1 != nil || err2 != nil {
				results = append(results, expandHostLine(prefix+item+suffix)...)
				continue
			}
			if start > end {
				start, end = end, start
			}
			padLen := 0
			if len(startStr) > 1 && startStr[0] == '0' {
				padLen = len(startStr)
			}
			for i := start; i <= end; i++ {
				results = append(results, expandHostLine(prefix+formatNum(i, padLen)+suffix)...)
			}
			continue
		}
		results = append(results, expandHostLine(prefix+item+suffix)...)
	}
	return results
}

func formatNum(n, width int) string {
	if width > 0 {
		return fmt.Sprintf("%0*d", width, n)
	}
	return strconv.Itoa(n)
}

func splitTrailingDigits(host string) (prefix string, numStr string, ok bool) {
	i := len(host)
	for i > 0 && host[i-1] >= '0' && host[i-1] <= '9' {
		i--
	}
	if i == len(host) {
		return "", "", false
	}
	return host[:i], host[i:], true
}

func dedupeSortedInts(nums []int) []int {
	sort.Ints(nums)
	out := nums[:0]
	for i, n := range nums {
		if i == 0 || n != out[len(out)-1] {
			out = append(out, n)
		}
	}
	return out
}

func foldRangeSet(nums []int, width int) string {
	var parts []string
	i := 0
	for i < len(nums) {
		j := i
		for j+1 < len(nums) && nums[j+1] == nums[j]+1 {
			j++
		}
		if j > i {
			parts = append(parts, formatNum(nums[i], width)+"-"+formatNum(nums[j], width))
		} else {
			parts = append(parts, formatNum(nums[i], width))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}

func foldRangeSetBracketed(nums []int, width int) string {
	nums = dedupeSortedInts(nums)
	if len(nums) == 1 {
		return formatNum(nums[0], width)
	}
	return "[" + foldRangeSet(nums, width) + "]"
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// numSet은 자릿수를 섞지 않고 묶을 수 있는 번호들이다. width 0 은 앞자리 0 이 없는 번호다.
type numSet struct {
	width int
	nums  []int
}

// splitByWidth는 번호 문자열들을 자릿수별로 나눈다. 01 과 1 은 다른 이름이므로 섞으면 안 되고,
// 앞자리 0 이 없는 10 은 01~09 와 같은 두 자리 묶음에 넣어도 이름이 바뀌지 않는다.
func splitByWidth(numStrs []string) []numSet {
	var sets []numSet
	add := func(width, n int) {
		for i := range sets {
			if sets[i].width == width {
				sets[i].nums = append(sets[i].nums, n)
				return
			}
		}
		sets = append(sets, numSet{width, []int{n}})
	}
	padded := map[int]bool{}
	for _, s := range numStrs {
		if len(s) > 1 && s[0] == '0' {
			padded[len(s)] = true
		}
	}
	for _, s := range numStrs {
		n, _ := strconv.Atoi(s)
		width := len(s)
		if width == 1 || s[0] != '0' {
			for width > 0 && !padded[width] {
				width--
			}
		}
		add(width, n)
	}
	return sets
}

// compressHosts는 호스트 목록을 clush NodeSet 스타일(예: svr[01-10])로 압축한다.
func compressHosts(hosts []string) []string {
	groups := map[string][]string{}
	var order []string
	var singles []string

	for _, h := range hosts {
		prefix, numStr, ok := splitTrailingDigits(h)
		if ok {
			_, err := strconv.Atoi(numStr)
			ok = err == nil
		}
		if !ok {
			singles = append(singles, h)
			continue
		}
		if _, exists := groups[prefix]; !exists {
			order = append(order, prefix)
		}
		groups[prefix] = append(groups[prefix], numStr)
	}

	var out []string
	for _, prefix := range order {
		for _, set := range splitByWidth(groups[prefix]) {
			out = append(out, prefix+foldRangeSetBracketed(set.nums, set.width))
		}
	}
	out = mergeRangeTokens(out)
	out = append(out, singles...)
	return out
}

func mergeRangeTokens(tokens []string) []string {
	type key struct {
		a, b, bracket string
	}
	numsOf := map[key][]string{}
	keyOf := map[string]key{}
	var order []key
	for _, t := range tokens {
		m := foldedTokenRegex.FindStringSubmatch(t)
		if m == nil || !hasLetter(m[3]) {
			continue
		}
		if _, err := strconv.Atoi(m[2]); err != nil {
			continue
		}
		k := key{a: m[1], b: m[3], bracket: m[4]}
		if _, ok := numsOf[k]; !ok {
			order = append(order, k)
		}
		numsOf[k] = append(numsOf[k], m[2])
		keyOf[t] = k
	}

	merged := map[key][]string{}
	for _, k := range order {
		for _, set := range splitByWidth(numsOf[k]) {
			merged[k] = append(merged[k], k.a+foldRangeSetBracketed(set.nums, set.width)+k.b+"["+k.bracket+"]")
		}
	}

	var out []string
	for _, t := range tokens {
		k, ok := keyOf[t]
		if !ok {
			out = append(out, t)
			continue
		}
		out = append(out, merged[k]...)
		merged[k] = nil
	}
	return out
}

// splitHostTokens는 줄을 공백과 seps 문자로 나누되, 닫힌 대괄호 안(qwer[2660,2671])에서는 나누지 않는다.
func splitHostTokens(line, seps string) []string {
	var out []string
	start, inBracket := 0, false
	for i, r := range line {
		switch {
		case r == '[':
			inBracket = strings.IndexByte(line[i:], ']') > 0
		case r == ']':
			inBracket = false
		case !inBracket && (unicode.IsSpace(r) || strings.ContainsRune(seps, r)):
			if i > start {
				out = append(out, line[start:i])
			}
			start = i + utf8.RuneLen(r)
		}
	}
	if start < len(line) {
		out = append(out, line[start:])
	}
	return out
}

// listLine은 목록 파일에서 빈 줄·주석을 뺀 한 줄이다.
type listLine struct {
	no   int
	text string
}

// listLineText는 한 줄의 앞뒤 공백과 윈도우 메모장이 붙이는 BOM 을 떼고, 빈 줄·주석이면 ok=false 를 돌려준다.
func listLineText(raw string) (text string, ok bool) {
	text = strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	return text, text != "" && !strings.HasPrefix(text, "#")
}

func readListLines(path string) ([]listLine, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var lines []listLine
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 64*1024*1024)
	for no := 1; scanner.Scan(); no++ {
		if text, ok := listLineText(scanner.Text()); ok {
			lines = append(lines, listLine{no, text})
		}
	}
	return lines, scanner.Err()
}

// loadHostsFile은 호스트 파일을 읽고 범위 확장 및 중복 제거 후 호스트 목록을 반환한다.
func loadHostsFile(path string) ([]string, error) {
	lines, err := readListLines(path)
	if err != nil {
		return nil, err
	}
	var hosts []string
	for _, l := range lines {
		for _, token := range splitHostTokens(l.text, ",") {
			hosts = append(hosts, expandHostLine(token)...)
		}
	}

	hostMap := make(map[string]bool)
	var uniqueHosts []string
	for _, h := range hosts {
		if !hostMap[h] {
			hostMap[h] = true
			uniqueHosts = append(uniqueHosts, h)
		}
	}
	return uniqueHosts, nil
}

// writeHostsToFile은 결과 파일에 호스트명을 압축 없이 한 줄에 하나씩 저장한다.
func writeHostsToFile(filename string, hosts []string) {
	if len(hosts) == 0 {
		return
	}
	file, err := os.Create(filename)
	if err != nil {
		fmt.Fprintf(os.Stderr, "결과 파일 생성 실패 (%s): %v\n", filename, err)
		return
	}
	defer file.Close()
	for _, h := range hosts {
		file.WriteString(h + "\n")
	}
}

// remoteTarget은 단일 scp 모드([user@]host[:port]:path 또는 scp://...) 파싱 결과다.
type remoteTarget struct {
	User string
	Host string // 호스트 또는 host:port (표준 -P 오버라이드용 포트 포함 가능)
	Port string // scp:// 에서만 명시적 포트가 있을 때 설정
	Path string
}

// parseRemoteTarget은 마지막 인자가 원격 scp 대상인지 판별하고 파싱한다.
// Windows 드라이브 경로(C:\...)나 콜론 없는 로컬 경로는 ok=false 를 돌려준다.
func parseRemoteTarget(arg string) (remoteTarget, bool) {
	if arg == "" || winDriveRegex.MatchString(arg) {
		return remoteTarget{}, false
	}

	if strings.HasPrefix(arg, "scp://") {
		u, err := url.Parse(arg)
		if err != nil || u.Hostname() == "" {
			return remoteTarget{}, false
		}
		var rt remoteTarget
		if u.User != nil {
			rt.User = u.User.Username()
		}
		rt.Host = u.Hostname()
		rt.Port = u.Port()
		p := u.Path
		if strings.HasPrefix(p, "/") && len(p) > 1 && p[1] == '~' {
			p = p[1:]
		}
		if p == "" {
			p = "."
		}
		rt.Path = p
		return rt, true
	}

	// [user@]host:path 형식 ([ipv6]:path 포함)
	var userPart, rest string
	if at := strings.Index(arg, "@"); at > 0 {
		// '@' 앞에 '/'나 ':'가 없어야 user@host:path로 본다.
		prefix := arg[:at]
		if !strings.ContainsAny(prefix, "/:") {
			userPart = prefix
			rest = arg[at+1:]
		} else {
			rest = arg
		}
	} else {
		rest = arg
	}

	var hostPart, pathPart string
	if strings.HasPrefix(rest, "[") {
		end := strings.Index(rest, "]")
		if end < 0 || end+1 >= len(rest) || rest[end+1] != ':' {
			return remoteTarget{}, false
		}
		hostPart = rest[1:end]
		pathPart = rest[end+2:]
	} else {
		colon := strings.Index(rest, ":")
		if colon <= 0 {
			return remoteTarget{}, false
		}
		// 콜론 앞에 '/'가 있으면 로컬 경로로 간주 (예: dir/a:b)
		if strings.Contains(rest[:colon], "/") {
			return remoteTarget{}, false
		}
		hostPart = rest[:colon]
		pathPart = rest[colon+1:]
	}

	if hostPart == "" {
		return remoteTarget{}, false
	}
	if pathPart == "" {
		pathPart = "."
	}
	return remoteTarget{
		User: userPart,
		Host: hostPart,
		Path: pathPart,
	}, true
}
