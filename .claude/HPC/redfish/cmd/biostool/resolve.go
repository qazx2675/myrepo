package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// StatusNoHostsEntry 는 /etc/hosts 에서 관리망 이름(hostname-m)을 찾지 못한 상태입니다.
const StatusNoHostsEntry = "NO_HOSTS_ENTRY"

// Target 은 user.txt 한 줄을 해석한 결과입니다.
//
// Hostname 은 보고서·TSV 에 쓰는 이름으로, 입력 이름에서 관리망 접미사 -m 을
// 뗀 기본 이름입니다 (IP 로 입력했으면 IP 그대로). IP 는 접속 주소입니다.
// 해석에 실패하면 IP 는 비고 Err 에 상태 문자열(StatusNoHostsEntry)이 들어갑니다.
//
// 입력에 포트가 붙어 있으면(`127.0.0.1:8443`, `[::1]:8443`, `이름-m:8443`) Port 에 보관합니다.
// 이때 Hostname 에도 ":포트" 가 붙어 같은 IP 의 다른 포트 대상이 구분됩니다 (mock 여러 대 시험용).
// 포트가 없으면 Port 는 비고 접속은 기본 443 입니다.
type Target struct {
	Input    string // user.txt 에 적힌 호스트 칸 (태그 제외)
	Hostname string
	IP       string // 접속 주소 (포트·대괄호 없음)
	Port     string // 입력에 포트가 있을 때만
	Err      string
	// XML 은 bios 에서 Redfish 대신 XML API(UCSM/CIMC, 읽기 전용)로 점검할 대상입니다 (classifyTargets 가 정함).
	// XML 대상은 전체비교·설정에서 빠집니다.
	XML bool
	// Tag 는 user.txt 2번째 칸의 분류 태그입니다 (같은 태그 = 한 그룹). 없으면 빈 값.
	Tag string
	// group 은 계정 명령에서 둘째 칸을 태그로 읽었을 때의 그 값입니다 (호스트 이름으로 읽었으면 빈 값).
	group string
	// staleErr 는 fix 가 이름을 해석하지 못해 todo 파일의 예전 IP 를 쓴 대상의 원래 오류입니다 (확인받지 못하면 되돌림).
	staleErr string
	// names 는 계정 명령에서만 채웁니다 (nameTargets): 입력의 기본 이름과 hosts 에서 같은 IP 를 쓰는 이름들 (공백 구분).
	names string
}

// ListLine 은 대상 목록 파일(retry.txt 등)에 쓰는 한 줄입니다: 태그가 없으면 Input, 있으면 "Input 태그".
func (t Target) ListLine() string {
	line := t.Input
	if t.Tag != "" {
		line += " " + t.Tag
	}
	if t.XML { // -retry-from·-user 로 다시 읽으면 이 표시로 XML(읽기 전용) 대상임을 안다
		line += " " + retryXMLMark
	}
	return line
}

// retryXMLMark 는 재시도 목록에서 Cisco(XML) 대상 줄 끝에 붙는 표시입니다.
const retryXMLMark = "#user-xml"

// BaseURL 은 접속 기준 URL(`https://ip[:port]`)을 만듭니다. IPv6 는 대괄호로 감쌉니다.
// 해석 실패(IP 없음)면 빈 문자열입니다.
func (t Target) BaseURL() string {
	if t.IP == "" {
		return ""
	}
	host := t.IP
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if t.Port != "" {
		host += ":" + t.Port
	}
	return "https://" + host
}

// splitPort 는 입력 끝의 ":포트" 를 떼어 냅니다. 포트가 없어도 `[::1]` 의 대괄호는 벗깁니다.
// 맨몸 IPv6(`::1`)처럼 콜론이 여러 개인 값은 포트로 보지 않고 ok=false 입니다.
func splitPort(in string) (host, port string, ok bool) {
	if strings.HasPrefix(in, "[") {
		if strings.HasSuffix(in, "]") {
			return in[1 : len(in)-1], "", true
		}
		h, p, err := net.SplitHostPort(in)
		if err != nil || !validPort(p) {
			return "", "", false
		}
		return h, p, true
	}
	if strings.Count(in, ":") != 1 {
		return "", "", false
	}
	i := strings.Index(in, ":")
	if i == 0 || !validPort(in[i+1:]) {
		return "", "", false
	}
	return in[:i], in[i+1:], true
}

func validPort(p string) bool {
	n, err := strconv.Atoi(p)
	return err == nil && n >= 1 && n <= 65535 && p == strconv.Itoa(n)
}

// parseList 는 대상 목록 텍스트를 해석합니다.
// 빈 줄과 # 주석은 무시하고 앞뒤 공백을 제거합니다. 한 줄은 "호스트" 또는 "호스트 태그"(공백·탭 구분)이며,
// 중복은 첫 칸(호스트) 기준으로 처음 줄만 남깁니다. 남긴 줄은 "호스트" / "호스트 태그" 한 가지 모양으로 정리합니다.
// 칸이 3개 이상인 줄은 그대로 남겨 resolveTargets 가 오류로 알리게 합니다.
func parseList(text string) []string {
	text = strings.TrimPrefix(text, "\ufeff")
	var out []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(text, "\n") {
		line := raw
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line) // CRLF 의 \r 도 함께 제거
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		if len(f) == 2 {
			line = f[0] + " " + f[1]
		}
		if seen[f[0]] {
			continue
		}
		seen[f[0]] = true
		out = append(out, line)
	}
	return out
}

// loadList 는 user.txt 같은 대상 목록 파일을 읽습니다.
func loadList(path string) ([]string, error) {
	inputs, _, err := loadListXML(path)
	return inputs, err
}

// loadListXML 은 loadList 와 같고, XML 표시(retryXMLMark)가 붙은 줄도 함께 돌려줍니다 (retry.txt 를 -user 로 다시 줄 때).
func loadListXML(path string) ([]string, []string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("대상 목록 %s 이(가) 없습니다. user.txt.example 을 복사해 만드십시오", path)
		}
		return nil, nil, fmt.Errorf("대상 목록 %s: %w", path, err)
	}
	inputs := parseList(string(data))
	return inputs, xmlMarked(string(data), inputs), nil
}

// loadRetryList 는 이전 결과 폴더의 재시도 목록을 읽습니다 (-retry-from).
// pathOrDir 는 폴더 경로 또는 retry.txt 파일 경로를 받습니다. 폴더에 merged_retry.txt 가 있으면(재시도 결과 폴더)
// 이번 재시도뿐 아니라 병합본 전체의 남은 대상이 들어 있으므로 그쪽을 읽고, 없으면 retry.txt 를 읽습니다.
// 목록이 없거나 비어 있으면 errNoRetryTargets 를 감싼 오류("재시도할 대상이 없습니다 ...")를 돌려줍니다 (호출자가 정상 종료로 처리).
// 폴더/파일 자체가 없는 것은 일반 오류입니다.
func loadRetryList(pathOrDir string) ([]string, error) {
	inputs, _, err := loadRetryTargets(pathOrDir)
	return inputs, err
}

// loadRetryTargets 는 loadRetryList 와 같고, XML 표시(retryXMLMark)가 붙은 줄도 함께 돌려줍니다.
func loadRetryTargets(pathOrDir string) ([]string, []string, error) {
	var retryPath string

	// 경로가 폴더인지 파일인지 판단
	fi, err := os.Stat(pathOrDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("결과 폴더/파일 %s 이(가) 없습니다", pathOrDir)
		}
		return nil, nil, fmt.Errorf("결과 폴더/파일 %s: %w", pathOrDir, err)
	}

	if fi.IsDir() {
		retryPath = filepath.Join(pathOrDir, "retry.txt")
		if _, err := os.Stat(filepath.Join(pathOrDir, "merged_retry.txt")); err == nil {
			retryPath = filepath.Join(pathOrDir, "merged_retry.txt")
		}
	} else {
		retryPath = pathOrDir // 파일이면 그대로 사용 (이름은 따지지 않음)
	}

	data, err := os.ReadFile(retryPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("%w (%s 없음)", errNoRetryTargets, retryPath)
		}
		return nil, nil, fmt.Errorf("재시도 목록 %s: %w", retryPath, err)
	}

	inputs := parseList(string(data))
	if len(inputs) == 0 {
		return nil, nil, fmt.Errorf("%w (%s 비어 있음)", errNoRetryTargets, retryPath)
	}
	return inputs, xmlMarked(string(data), inputs), nil
}

// xmlMarked 는 inputs 중 목록의 첫 줄에 XML 표시가 있는 것을 돌려줍니다 (parseList 도 첫 줄만 남깁니다).
func xmlMarked(text string, inputs []string) []string {
	marked := map[string]bool{}
	for _, raw := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		line, comment, _ := strings.Cut(raw, "#")
		if f := strings.Fields(line); len(f) > 0 {
			if _, ok := marked[f[0]]; !ok {
				marked[f[0]] = strings.HasPrefix("#"+comment, retryXMLMark)
			}
		}
	}
	var out []string
	for _, in := range inputs {
		if marked[listHost(in)] {
			out = append(out, in)
		}
	}
	return out
}

// splitTargets 는 -targets 인자(쉼표 또는 공백 구분)를 대상 목록으로 바꿉니다.
func splitTargets(s string) []string {
	return parseList(strings.NewReplacer(",", "\n", " ", "\n", "\t", "\n").Replace(s))
}

// parseHosts 는 hosts 파일 텍스트에서 별칭(소문자) → IP 표를 만듭니다.
// 한 줄에 별칭이 여러 개여도 모두 등록하고, 같은 이름이 또 나오면 먼저 나온 줄을 씁니다.
func parseHosts(text string) map[string]string {
	m := map[string]string{}
	for _, raw := range strings.Split(text, "\n") {
		if i := strings.Index(raw, "#"); i >= 0 {
			raw = raw[:i]
		}
		f := strings.Fields(raw)
		if len(f) < 2 || net.ParseIP(f[0]) == nil {
			continue
		}
		for _, name := range f[1:] {
			key := strings.ToLower(name)
			if _, ok := m[key]; !ok {
				m[key] = f[0]
			}
		}
	}
	return m
}

// resolveTargets 는 입력 목록을 접속 대상으로 해석합니다.
//
//   - IP 리터럴            → 그대로
//   - 이름-m               → hosts 에서 그 이름 조회
//   - 이름 (접미사 없음)   → hosts 에서 이름-m 조회
//   - FQDN (이름.도메인)   → 위로 없으면 hosts 에서 이름-m.도메인 조회 (짧은 이름으로는 찾지 않음)
//
// 각 형태 뒤에 ":포트" 를 붙일 수 있습니다 (`127.0.0.1:8443`, `[::1]:8443`, `이름-m:8443`).
// 못 찾은 대상은 Err=StatusNoHostsEntry 로 표시해 목록에 남깁니다.
// hosts 파일은 이름 입력이 하나라도 있을 때만 읽습니다.
func resolveTargets(inputs []string, hostsPath string) ([]Target, error) {
	var hosts map[string]string
	out := make([]Target, 0, len(inputs))
	for _, line := range inputs {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) > 2 {
			return nil, fmt.Errorf("대상 목록 줄 %q: 칸이 3개 이상입니다 (hostname 또는 \"hostname 태그\" 만 허용)", line)
		}
		in, tag := f[0], ""
		if len(f) == 2 {
			tag = f[1]
		}
		if net.ParseIP(in) != nil {
			out = append(out, Target{Input: in, Hostname: in, IP: in, Tag: tag})
			continue
		}
		name, port := in, ""
		if h, p, ok := splitPort(in); ok {
			name, port = h, p
		}
		if net.ParseIP(name) != nil {
			out = append(out, Target{Input: in, Hostname: in, IP: name, Port: port, Tag: tag})
			continue
		}
		if hosts == nil {
			data, err := os.ReadFile(hostsPath)
			if err != nil {
				return nil, fmt.Errorf("hosts 파일 %s: %w", hostsPath, err)
			}
			hosts = parseHosts(string(data))
		}
		name = strings.TrimSuffix(name, ".")
		mgmt := name
		base := name
		if hasSuffixFold(name, "-m") {
			base = name[:len(name)-2]
		} else {
			mgmt = name + "-m"
		}
		t := Target{Input: in, Hostname: base, Port: port, Tag: tag}
		if port != "" {
			t.Hostname = base + ":" + port
		}
		ip, ok := hosts[strings.ToLower(mgmt)]
		if short, domain, dot := strings.Cut(name, "."); !ok && dot {
			ip, ok = hosts[strings.ToLower(trimMgmt(short)+"-m."+domain)]
		}
		if ok {
			t.IP = ip
		} else {
			t.Err = StatusNoHostsEntry
		}
		out = append(out, t)
	}
	return out, nil
}

// trimMgmt 는 BMC 이름 접미사 "-m" 을 뗍니다.
func trimMgmt(s string) string {
	if hasSuffixFold(s, "-m") {
		return s[:len(s)-2]
	}
	return s
}

func hasSuffixFold(s, suffix string) bool {
	return len(s) >= len(suffix) && strings.EqualFold(s[len(s)-len(suffix):], suffix)
}

// classifyTargets 는 bios 의 대상을 해석하고 프로토콜을 정합니다 (rfInputs 다음 xmlInputs 순서로 한 목록).
//
//   - rfInputs(-user / 붙여넣기): IP 대상은 항상 Redfish. 이름 대상은 기본 이름(-m·포트를 뗀 것)이
//     conf.XMLHostPrefix 중 하나로 시작하면(대소문자 무시) XML, 아니면 Redfish.
//   - xmlInputs(-user-xml): 이름·IP 모두 XML.
//
// 같은 입력이 두 목록에 다 있으면 xmlInputs 쪽 하나만 남깁니다.
func classifyTargets(conf *Config, rfInputs, xmlInputs []string, hostsPath string) ([]Target, error) {
	inXML := map[string]bool{}
	for _, in := range xmlInputs {
		inXML[listHost(in)] = true
	}
	var rfIn []string
	for _, in := range rfInputs {
		if !inXML[listHost(in)] {
			rfIn = append(rfIn, in)
		}
	}
	rf, err := resolveTargets(rfIn, hostsPath)
	if err != nil {
		return nil, err
	}
	xml, err := resolveTargets(xmlInputs, hostsPath)
	if err != nil {
		return nil, err
	}
	for i := range rf {
		rf[i].XML = !isIPInput(rf[i].Input) && hasXMLPrefix(conf, targetBaseName(rf[i]))
	}
	for i := range xml {
		xml[i].XML = true
	}
	return dropSameServer(prepareWarnOut, rf, xml), nil
}

// dropSameServer 는 rf 다음 xml 순서의 한 목록에서 같은 서버를 처음 것만 남깁니다. 대수는 대상 서버 수로 세므로,
// IP 와 이름으로 두 번 적은 서버도 한 대입니다 (관리 IP 기준, 포트를 적었으면 포트까지). 호스트 이름만 같은 것("srv1" 과 "srv1-m")도
// 결과가 이름으로 합쳐져 건수가 두 배가 되므로 뺍니다. 두 목록에 다 있으면 xml 쪽을 남깁니다.
// XML 대상은 이름으로만 봅니다: 서비스 프로파일 여러 개가 UCSM 주소 하나를 같이 씁니다.
func dropSameServer(w io.Writer, rf, xml []Target) []Target {
	inXML := map[string]bool{}
	for _, t := range xml {
		inXML[t.Hostname] = true
	}
	var red, own []Target
	for _, t := range rf {
		switch {
		case inXML[t.Hostname]:
		case t.XML:
			own = append(own, t)
		default:
			red = append(red, t)
		}
	}
	keep := map[string]bool{}
	kept, _ := dedupeTargets(w, red)
	for _, t := range kept {
		keep[t.Input] = true
	}
	for _, t := range own {
		keep[t.Input] = true
	}
	tag := map[string]string{}
	for _, t := range kept {
		tag[t.Input] = t.Tag // 뒤에 적은 줄에만 태그가 있으면 이어받은 것
	}
	seen := map[string]bool{}
	var out []Target
	add := func(t Target) {
		if !seen[t.Hostname] {
			seen[t.Hostname] = true
			out = append(out, t)
		}
	}
	for _, t := range rf {
		if !inXML[t.Hostname] && keep[t.Input] {
			if !t.XML {
				t.Tag = tag[t.Input]
			}
			add(t)
		}
	}
	for _, t := range xml {
		add(t)
	}
	return out
}

// isIPInput 은 입력이 IP(포트 붙은 것 포함)인지 봅니다.
func isIPInput(in string) bool {
	if net.ParseIP(in) != nil {
		return true
	}
	h, _, ok := splitPort(in)
	return ok && net.ParseIP(h) != nil
}

// targetBaseName 은 Hostname 에서 ":포트" 를 뗀 기본 이름입니다 (접두어 판정·서비스 프로파일 이름 비교용).
func targetBaseName(t Target) string {
	if t.Port != "" {
		return strings.TrimSuffix(t.Hostname, ":"+t.Port)
	}
	return t.Hostname
}

// hasXMLPrefix 는 이름이 xml_host_prefix 중 하나로 시작하는지 봅니다 (대소문자 무시, 목록이 비면 false).
func hasXMLPrefix(conf *Config, name string) bool {
	name = strings.ToLower(name)
	for _, p := range conf.XMLHostPrefix {
		if p != "" && strings.HasPrefix(name, strings.ToLower(p)) {
			return true
		}
	}
	return false
}

// listHost 는 대상 목록 줄("호스트" 또는 "호스트 태그")의 호스트 칸입니다.
func listHost(line string) string {
	if f := strings.Fields(line); len(f) > 0 {
		return f[0]
	}
	return line
}
