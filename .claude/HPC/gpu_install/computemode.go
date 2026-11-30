// computemode.go - 현재 GPU 컴퓨트 모드와 /etc/rc.local 의 컴퓨트 모드 설정 비교(보여 주기만 한다)
package main

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
)

// cmodeScript 는 현재 모드를 "GI_CMODE=번호, 모드", rc.local 의 설정 줄을 "GI_RCMODE=줄" 로 찍는다(현황 수집에 넣는다).
// 주석 줄은 빼고, 줄 끝의 \ 나 || 로 이어진 줄은 한 줄로 합친다.
const cmodeScript = `if command -v nvidia-smi >/dev/null 2>&1; then
  timeout 30 nvidia-smi --query-gpu=index,compute_mode --format=csv,noheader 2>/dev/null | sed 's/^/GI_CMODE=/'
fi
grep -v '^[[:space:]]*#' /etc/rc.local 2>/dev/null | sed -e ':a' -e '/\\$/{N;s/\\\n/ /;ba' -e '}' -e '/||[[:space:]]*$/{N;s/\n/ /;ba' -e '}' | grep nvidia-smi | grep -E -- '[[:space:]](-c|--compute-mode)([[:space:]=]|$)' | sed 's/^/GI_RCMODE=/'
`

// 컴퓨트 모드 이름 (nvidia-smi -c 의 0~3)
const (
	cmodeThread  = "Exclusive_Thread" // NVML 에서 지원이 끝난 모드. 최신 드라이버는 -c 1 을 Exclusive_Process 로 설정한다
	cmodeProcess = "Exclusive_Process"
)

var cmodeNames = []string{"Default", cmodeThread, "Prohibited", cmodeProcess}

// cmodeName 은 "3", "EXCLUSIVE_PROCESS" 등을 nvidia-smi 가 보여 주는 이름으로 바꾼다. 모르는 값이면 "".
func cmodeName(s string) string {
	s = strings.TrimSpace(s)
	for i, n := range cmodeNames {
		if s == strconv.Itoa(i) || strings.EqualFold(s, n) {
			return n
		}
	}
	return ""
}

// cmodeShow 는 표에 쓸 "Exclusive_Process(3)" 이다.
func cmodeShow(n string) string {
	return fmt.Sprintf("%s(%d)", n, slices.Index(cmodeNames, n))
}

// 리다이렉션(2>&1, &>파일, >파일)은 먼저 지우고, 명령을 ; && & | 로 나눈다. || 는 앞이 실패할 때만 실행되므로
// 따로 나눈다(orMark 로 바꿔 둔다).
var (
	redirRe   = regexp.MustCompile(`[0-9]*>&[0-9-]|&>>?\s*[^\s;&|]+|[0-9]*>>?\s*[^\s;&|]+`)
	commentRe = regexp.MustCompile(`(^|\s)#.*`)
	cmdSepRe  = regexp.MustCompile(`[;&|(){}]+`)
)

const orMark = "\x00"

// parseRcMode 는 rc.local 줄들에서 마지막에 적용되는 설정을 읽는다. "nvidia-smi -c 3 || nvidia-smi -c 1" 이면
// [Exclusive_Process Exclusive_Thread] 처럼 시도하는 순서로 돌려준다. 모든 GPU 에 설정하는 것만 읽고,
// -i/--id 로 GPU 를 고르거나 변수처럼 값을 알 수 없는 것이 하나라도 있으면 nil 이다.
func parseRcMode(lines []string) []string {
	var last []string
	for _, line := range lines {
		line = redirRe.ReplaceAllString(commentRe.ReplaceAllString(line, ""), " ")
		line = strings.NewReplacer(`"`, "", "'", "").Replace(line)
		for _, stmt := range cmdSepRe.Split(strings.ReplaceAll(line, "||", orMark), -1) {
			var chain []string
			for _, cmd := range strings.Split(stmt, orMark) {
				args := strings.Fields(cmd)
				start := slices.IndexFunc(args, func(a string) bool {
					return a == "nvidia-smi" || strings.HasSuffix(a, "/nvidia-smi")
				})
				if start < 0 {
					continue
				}
				mode, set, id := "", false, false
				for i := start + 1; i < len(args); i++ {
					k, v, eq := strings.Cut(args[i], "=")
					switch k {
					case "-i", "--id":
						id = true
					case "-c", "--compute-mode":
						if !eq && i+1 < len(args) {
							i++
							v = args[i]
						}
						mode, set = cmodeName(v), true
					}
				}
				if !set {
					continue
				}
				if id || mode == "" {
					return nil
				}
				chain = append(chain, mode)
			}
			if len(chain) > 0 {
				last = chain
			}
		}
	}
	return last
}

// 비교 결과
const (
	cmodeSame = "같음(정상)"
	cmodeDiff = "매치 안 됨"
	cmodeOld  = "확인 필요(구형이면 정상)"
)

// matchCMode 는 GPU 하나의 현재 모드를 rc.local 설정(시도 순서)과 비교한다.
func matchCMode(cur string, chain []string) string {
	switch {
	case cur == chain[0], cur == cmodeProcess && chain[0] == cmodeThread:
		return cmodeSame
	case cur == cmodeThread && slices.Contains(chain[1:], cmodeThread):
		return cmodeOld
	}
	return cmodeDiff
}

// cmodeText 는 현재 모드다. GPU 가 모두 같으면 모드만, 아니면 "GPU0,1=A GPU2=B" 로 쓴다.
func cmodeText(m map[int]string) string {
	by := map[string][]int{}
	for g, mode := range m {
		by[mode] = append(by[mode], g)
	}
	var parts []string
	for mode, gs := range by {
		if len(by) == 1 {
			return cmodeShow(mode)
		}
		sort.Ints(gs)
		parts = append(parts, "GPU"+strings.ReplaceAll(strings.Trim(fmt.Sprint(gs), "[]"), " ", ",")+"="+cmodeShow(mode))
	}
	sort.Strings(parts)
	return dash(strings.Join(parts, " "))
}

// compareCMode 는 표에 쓸 (현재 모드, rc.local 설정, 비교 결과)다.
func compareCMode(st *HostStatus) (cur, rc, res string) {
	cur = cmodeText(st.CMode)
	if len(st.RcModes) == 0 {
		return cur, "-", "rc.local 설정 없음"
	}
	chain := parseRcMode(st.RcModes)
	if chain == nil {
		return cur, strings.Join(st.RcModes, " / "), "확인 필요(설정을 읽을 수 없음)"
	}
	var s []string
	for _, m := range chain {
		s = append(s, cmodeShow(m))
	}
	rc = strings.Join(s, " || ")
	if len(st.CMode) == 0 {
		return cur, rc, "비교 불가(현재 모드를 읽지 못함)"
	}
	res = cmodeSame
	for _, m := range st.CMode {
		switch r := matchCMode(m, chain); {
		case r == cmodeDiff:
			return cur, rc, r
		case r == cmodeOld:
			res = r
		}
	}
	return cur, rc, res
}

// PrintComputeModes 는 서버별 컴퓨트 모드 비교를 표로 보여 준다. 매치 안 되는 줄은 빨간색이다.
// 현황을 못 읽었거나 GPU 가 없는 서버는 뺀다.
func PrintComputeModes(out io.Writer, ts []*Target) {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "HOST\t현재 모드\trc.local 설정\t비교")
	var results []string
	same, diff := 0, 0
	for _, t := range ts {
		if t.Fail != "" || t.Status.GPUs == 0 {
			continue
		}
		cur, rc, res := compareCMode(t.Status)
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", t.Host, cur, strings.ReplaceAll(rc, "\t", " "), res)
		results = append(results, res)
		switch res {
		case cmodeSame:
			same++
		case cmodeDiff:
			diff++
		}
	}
	if len(results) == 0 {
		return
	}
	w.Flush()
	fmt.Fprintln(out, "\nGPU 컴퓨트 모드 비교 (현재 GPU ↔ /etc/rc.local)")
	for i, line := range strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n") {
		if i > 0 && results[i-1] == cmodeDiff {
			line = red + line + reset
		}
		fmt.Fprintln(out, line)
	}
	fmt.Fprintf(out, "같음 %d대, 매치 안 됨 %d대, 그 외 %d대\n\n", same, diff, len(results)-same-diff)
}
