// Package asset 는 자산현황 텍스트 파일을 읽습니다.
//
// 형식: 한 줄에 "hostname site" 하나씩. 구분자는 탭이든 공백이든(여러 개도) 됩니다.
// 셋째 칸부터는 설명·비고로 보고 무시합니다.
//
//	svr001	a1
//	svr002	a3
package asset

import (
	"bufio"
	"fmt"
	"net/netip"
	"os"
	"strings"
)

// 사이트를 어디서 찾았는지(Entry.Source). 기본 사이트나 이번에 고른 사이트를 쓴 노드는 나중에 노란색으로 표시합니다.
const (
	FromAsset    = "asset"     // 자산현황에 그 이름으로 적혀 있음
	FromBM       = "bm"        // ev01~ev03 을 뗀 물리 서버 이름으로 찾음
	FromDefault  = "default"   // 못 찾아 기본 사이트(default_site)를 적용함
	FromSiteFile = "site_file" // -site-file 로 이번 실행에만 지정함
	FromUndef    = "undef"     // 자산현황의 사이트가 인프라에 정의되어 있지 않아(예: SDS) 기본 사이트를 적용함
)

// Entry 는 자산현황 한 줄입니다.
type Entry struct {
	Host   string
	Site   string
	Line   int
	Source string // FromAsset, FromBM, FromDefault, FromSiteFile, FromUndef. 사이트가 없는 항목은 빈 문자열

	// AssetSite 는 FromUndef 일 때 자산현황에 적혀 있던 원래 사이트입니다.
	AssetSite string

	// IP 는 -host-file 의 두 번째 열로 받은 새 IP 입니다. 없으면 빈 문자열입니다.
	IP string
}

// Load 는 자산현황 파일을 읽어 호스트 목록을 돌려줍니다.
// 빈 줄과 '#' 주석 줄은 건너뜁니다.
func Load(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []Entry
	seen := map[string]int{} // host -> out 안의 위치
	sc := bufio.NewScanner(f)
	line := 0
	for sc.Scan() {
		line++
		s := strings.TrimRight(sc.Text(), " \t\r")
		if strings.TrimSpace(s) == "" || strings.HasPrefix(strings.TrimSpace(s), "#") {
			continue
		}

		// 탭과 공백을 모두 구분자로 봅니다(섞여 있거나 여러 개여도 됨).
		cols := strings.Fields(s)
		// 셋째 칸부터는 설명·비고라 무시합니다.
		if len(cols) < 2 {
			return nil, fmt.Errorf("%s:%d: \"hostname site\" 두 칸이 있어야 합니다(지금 %d칸). 구분자는 탭 또는 공백이고, 셋째 칸부터는 무시합니다.\n"+
				"  내용(스페이스=·, 탭=→로 표시): %s",
				path, line, len(cols), visualizeWhitespace(s))
		}
		host, site := cols[0], cols[1]
		// 같은 호스트가 여러 줄 있으면 마지막 줄을 최신 정보로 봅니다.
		// 자산현황은 사람이 이어 붙여 쓰는 파일이라, 나중에 적은 줄이 옳습니다.
		// (예전에는 중복을 오류로 막았지만, 그러면 갱신된 자산현황을 못 쓰게 됩니다.)
		if idx, dup := seen[host]; dup {
			fmt.Fprintf(os.Stderr,
				"경고: %s:%d 호스트 %q 중복 — %d 번째 줄 대신 이 줄의 site %q 를 씁니다\n",
				path, line, host, out[idx].Line, site)
			out[idx] = Entry{Host: host, Site: site, Line: line, Source: FromAsset}
			continue
		}
		seen[host] = len(out)
		out = append(out, Entry{Host: host, Site: site, Line: line, Source: FromAsset})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: 유효한 항목이 없습니다", path)
	}
	return out, nil
}

// LoadSiteFile 은 -site-file ('hostname 사이트', 탭 또는 공백 구분)을 읽습니다.
// 빈 줄과 '#' 주석 줄은 건너뛰며(셋째 칸부터는 무시), 칸이 하나뿐이거나 같은 호스트에 서로 다른 사이트가
// 적혀 있으면 줄 번호와 함께 오류를 돌려줍니다.
func LoadSiteFile(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []Entry
	seen := map[string]int{} // host -> out 안의 위치
	sc := bufio.NewScanner(f)
	line := 0
	for sc.Scan() {
		line++
		s := strings.TrimRight(sc.Text(), " \t\r")
		if strings.TrimSpace(s) == "" || strings.HasPrefix(strings.TrimSpace(s), "#") {
			continue
		}
		cols := strings.Fields(s)
		// 셋째 칸부터는 설명·비고라 무시합니다.
		if len(cols) < 2 {
			return nil, fmt.Errorf("%s:%d: \"hostname site\" 두 칸이 있어야 합니다(지금 %d칸). 구분자는 탭 또는 공백이고, 셋째 칸부터는 무시합니다.\n"+
				"  내용(스페이스=·, 탭=→로 표시): %s",
				path, line, len(cols), visualizeWhitespace(s))
		}
		host, site := cols[0], cols[1]
		if idx, dup := seen[host]; dup {
			prev := out[idx]
			if prev.Site != site {
				return nil, fmt.Errorf("%s:%d: 호스트 %q 가 %d번째 줄과 다른 사이트로 적혀 있습니다 (%s, %s)",
					path, line, host, prev.Line, prev.Site, site)
			}
			continue
		}
		seen[host] = len(out)
		out = append(out, Entry{Host: host, Site: site, Line: line, Source: FromSiteFile})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: 유효한 항목이 없습니다", path)
	}
	return out, nil
}

// evSuffixes 는 VM 이름 끝에 붙는 가상화 인스턴스 접미사입니다(구분자 없음).
//
// 자산현황에는 물리 호스트(BM)만 등재되어 있고 그 위에 올라간 VM 은 없을 수
// 있습니다. site 는 VM 이 올라가 있는 BM 기준으로 판정하면 되므로, VM 이름으로
// 조회가 안 될 때 이 접미사만 떼고 한 번 더 찾습니다 (svr001ev01 -> svr001).
//
// 목록을 ev01~ev03 세 개로 못박아 둔 것은 의도적입니다. "ev + 숫자" 를 통째로
// 지우면, 이름에 우연히 그런 조각이 들어간 호스트를 엉뚱한 BM 으로 축약할 수
// 있습니다.
var evSuffixes = []string{"ev01", "ev02", "ev03"}

// StripEV 는 호스트 이름 끝의 ev01~ev03 을 떼어냅니다.
// 해당 접미사가 없거나 떼면 빈 문자열이면 두 번째 반환값이 false 입니다.
func StripEV(host string) (string, bool) {
	for _, s := range evSuffixes {
		if base, ok := strings.CutSuffix(host, s); ok && base != "" {
			return base, true
		}
	}
	return "", false
}

// HostIP 는 -host-file 의 한 줄입니다. IP 는 두 번째 열(새 IP)이며 없으면 빈 문자열입니다.
type HostIP struct {
	Host string
	IP   string
	Line int
}

// LoadHostList 는 순수 호스트 목록을 읽습니다. 한 줄에 hostname 하나, site 정보는
// 없습니다. -host-file 로 "이 호스트들만 처리" 를 지정할 때 씁니다 — site 판정은
// 항상 자산현황(-assets)에서 이뤄지고, 이 목록은 그중 어떤 호스트를 고를지만 정합니다.
// 두 번째 열(새 IP)이 있어도 호스트 이름만 돌려줍니다(LoadHostIPs 참고).
func LoadHostList(path string) ([]string, error) {
	list, err := LoadHostIPs(path)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(list))
	for _, h := range list {
		out = append(out, h.Host)
	}
	return out, nil
}

// LoadHostIPs 는 -host-file 을 읽습니다. 한 줄에 "hostname" 또는 "hostname 새IP" 입니다
// (공백이나 탭으로 구분). 빈 줄과 '#' 줄은 건너뛰고, 같은 호스트가 여러 줄이면 한 번만 돌려줍니다.
//
// 형식이 틀리면 줄 번호와 함께 오류로 돌려주므로, 노드를 건드리기 전에 멈출 수 있습니다.
//   - IP 가 IPv4 주소가 아님, 열이 세 개 이상
//   - 같은 호스트가 서로 다른 IP 로 적힘, 같은 호스트가 IP 있는 줄과 없는 줄로 섞여 적힘
func LoadHostIPs(path string) ([]HostIP, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []HostIP
	seen := map[string]int{} // host -> out 안의 위치
	sc := bufio.NewScanner(f)
	line := 0
	for sc.Scan() {
		line++
		h := strings.TrimSpace(sc.Text())
		if h == "" || strings.HasPrefix(h, "#") {
			continue
		}
		cols := strings.Fields(h)
		if len(cols) > 2 {
			return nil, fmt.Errorf("%s:%d: 열이 %d개입니다. 한 줄에 'hostname' 또는 'hostname 새IP' 만 쓸 수 있습니다: %q",
				path, line, len(cols), h)
		}
		host, ip := cols[0], ""
		if len(cols) == 2 {
			a, err := netip.ParseAddr(cols[1])
			if err != nil || !a.Is4() {
				return nil, fmt.Errorf("%s:%d: 호스트 %q 의 IP %q 가 올바른 IPv4 주소가 아닙니다", path, line, host, cols[1])
			}
			ip = a.String()
		}
		if idx, dup := seen[host]; dup {
			prev := out[idx]
			if prev.IP != ip {
				return nil, fmt.Errorf("%s:%d: 호스트 %q 가 %d번째 줄과 다른 IP 로 적혀 있습니다 (%s, %s)",
					path, line, host, prev.Line, ipLabel(prev.IP), ipLabel(ip))
			}
			continue
		}
		seen[host] = len(out)
		out = append(out, HostIP{Host: host, IP: ip, Line: line})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: 유효한 호스트가 없습니다", path)
	}
	return out, nil
}

func ipLabel(ip string) string {
	if ip == "" {
		return "IP 없음"
	}
	return ip
}

// visualizeWhitespace 는 스페이스와 탭을 눈에 보이는 기호로 바꿔, 칸 수가 틀린 줄을
// 에러 메시지만 보고 바로 알 수 있게 합니다.
func visualizeWhitespace(s string) string {
	return strings.NewReplacer(" ", "·", "\t", "→").Replace(s)
}

// GroupBySite 는 사이트별로 호스트를 묶습니다. 배포는 사이트 단위로 나가기 때문입니다.
func GroupBySite(entries []Entry) map[string][]string {
	out := map[string][]string{}
	for _, e := range entries {
		out[e.Site] = append(out[e.Site], e.Host)
	}
	return out
}
