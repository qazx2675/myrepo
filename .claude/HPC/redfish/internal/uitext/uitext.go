// Package uitext 는 화면에 보일 글자를 한곳에 모읍니다: 결과 코드의 한글 이름과 HTTP 코드의 뜻.
// biostool 과 auth_info 가 같은 표를 씁니다. 결과 파일(TSV·CSV·check.res)에는 영어 코드를 그대로 씁니다.
package uitext

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Names 는 BIOS 점검·비교·수정과 접속 결과 코드의 화면 이름입니다.
var Names = map[string]string{
	"OK":                 "정상",
	"difference":         "다름",
	"N/A":                "확인 불가",
	"SAME":               "기준과 같음",
	"FAIL":               "기준과 다름",
	"DIFF":               "기준과 다름",
	"UNVERIFIED":         "다름, 기준값이 확인 전이라 수정하지 않음",
	"PENDING_OK":         "재부팅하면 기준과 같아짐",
	"PENDING_EXISTS":     "다른 변경이 재부팅 대기 중",
	"PENDING_NO_JOB":     "예약 작업이 없어 재부팅해도 안 바뀔 수 있음",
	"MAPPING_MISSING":    "이 서버에 맞는 속성 없음",
	"ONLY_HOST":          "이 서버에만 있는 속성",
	"ONLY_REF":           "기준 서버에만 있는 속성",
	"REFERENCE":          "기준 서버",
	"NO_REFERENCE":       "기준 서버 없음",
	"REF_UNREACHABLE":    "기준 서버 접속 실패",
	"REF_CANCELED":       "기준 서버 조회를 취소함",
	"XML_READONLY":       "비교 제외 (Cisco, 읽기 전용)",
	"BIOS_VER_DIFF":      "기준 서버와 BIOS 버전이 다름",
	"MULTI_REF":          "기준 서버가 여러 대",
	"NO_DUMP":            "덤프 없음",
	"UNMAPPED":           "프로파일에 대응 속성이 없음",
	"UNREACHABLE":        "응답 없음",
	"TIMEOUT":            "시간 초과",
	"AUTH_FAIL":          "로그인 거부",
	"SKIPPED_AUTH_STOP":  "로그인 거부가 많아 접속하지 않음",
	"NO_HOSTS_ENTRY":     "hosts에 없음",
	"BMC_ERROR":          "BMC 내부 오류",
	"HTTP_ERROR":         "요청 오류",
	"XML_ERROR":          "XML 요청 오류",
	"UNSUPPORTED":        "Redfish를 지원하지 않음",
	"CANCELED":           "취소함",
	"INTERNAL_ERROR":     "툴 내부 오류",
	"ERROR":              "기타 오류",
	"PARTIAL":            "일부만 저장됨",
	"SAVE_FAIL":          "저장 실패",
	"LIMIT":              "크기 제한으로 중단",
	"NOT_ALLOWED":        "허용하지 않은 요청이라 보내지 않음",
	"APPLIED":            "적용됨",
	"ALREADY_OK":         "이미 기준과 같아 보내지 않음",
	"APPLY_UNCONFIRMED":  "보냈지만 적용 확인 안 됨",
	"SET_ERROR":          "연결이 끊겨 적용 결과를 모름",
	"REJECTED":           "거부됨",
	"CHANGED":            "점검 뒤 값이 바뀌어 보내지 않음",
	"PROTECTED_ATTR":     "보호 속성이라 보내지 않음",
	"SKIPPED_READONLY":   "읽기 전용 속성이라 보내지 않음",
	"INVALID_VALUE":      "허용하지 않는 값이라 보내지 않음",
	"DEPENDS_ON_PROFILE": "시스템 프로파일부터 바꿔야 함",
	"DUPLICATE_TARGET":   "같은 서버라 앞에서 처리함",
	"SET_UNSUPPORTED":    "서버에 수정 기능 없음",

	"SET_NOT_SUPPORTED_VENDOR": "수정을 지원하지 않는 벤더",
}

// AcctNames 는 계정 결과 코드의 화면 이름입니다. 여기에 없으면 Names 를 봅니다.
var AcctNames = map[string]string{
	"NEED_CREATE":             "생성 필요",
	"FALLBACK":                "생성 필요",
	"CREATED":                 "생성됨",
	"PRIMARY_OK":              "user1 로그인 정상",
	"LOGIN_OK":                "user2 로그인 정상",
	"LOGIN_FAIL":              "user2 로그인 거부",
	"LOGIN_UNKNOWN":           "user2 로그인 확인 안 됨",
	"PRESENT":                 "계정이 이미 있음",
	"SKIP_EXISTS":             "같은 이름이 있어 만들지 않음",
	"MISSING":                 "계정 없음",
	"NO_ACCOUNT":              "계정 없음",
	"UNKNOWN":                 "계정 확인 안 됨",
	"ACCT_DISABLED":           "계정이 비활성",
	"NAME_CASE_DIFF":          "대소문자만 다른 계정이 있음",
	"NEED_RESET":              "비밀번호 재설정 필요",
	"PASS_RESET":              "비밀번호 재설정됨",
	"RESET_FAIL":              "재설정했지만 로그인 안 됨",
	"CHANGED":                 "비밀번호 변경됨",
	"NEED_ROLE_UPDATE":        "권한 변경 필요",
	"ROLE_UPDATED":            "권한 변경됨",
	"ROLE_UPDATE_FAIL":        "권한 변경 실패",
	"NO_ADMIN":                "rf.conf에 관리자 계정 없음",
	"NO_FREE_SLOT":            "계정을 더 만들 자리 없음",
	"REJECTED":                "거부됨",
	"VERIFY_UNKNOWN":          "만들었지만 로그인 확인 못 함",
	"VERIFY_FAIL_ROLLED_BACK": "로그인이 안 돼 되돌림",
	"ROLLBACK_FAILED":         "되돌리기 실패, 직접 확인 필요",
	"SKIPPED_WARMUP_FAIL":     "앞 서버가 많이 실패해 건너뜀",
	"WOULD_CREATE":            "생성 예정 (실행 안 함)",
	"WOULD_CHANGE":            "비밀번호 변경 예정 (실행 안 함)",
	"WOULD_RESET":             "비밀번호 재설정 예정 (실행 안 함)",
	"WOULD_ROLE_UPDATE":       "권한 변경 예정 (실행 안 함)",
}

// Status 는 BIOS·접속 코드의 화면 이름입니다. 표에 없으면 그대로 돌려줍니다.
func Status(code string) string {
	if n, ok := Names[code]; ok {
		return n
	}
	if n, ok := AcctNames[code]; ok {
		return n
	}
	return code
}

// Acct 는 계정 코드의 화면 이름입니다.
func Acct(code string) string {
	if n, ok := AcctNames[code]; ok {
		return n
	}
	return Status(code)
}

var reCode = regexp.MustCompile(`[A-Z][A-Z]*(?:_[A-Z]+)+`)

// Text 는 툴이 만든 설명 글 안의 코드(밑줄이 있는 대문자)를 화면 이름으로 바꿉니다.
// 밑줄 없는 낱말(ERROR, LIMIT 등)은 BMC 가 보낸 원문일 수 있어 두고, 맨 앞의 코드만 바꿉니다: "DIFF [재부팅하면 ...]".
func Text(s string, name func(string) string) string {
	s = Net(s)
	head, rest := s, ""
	if i := strings.IndexAny(s, " ;,:("); i > 0 {
		head, rest = s[:i], s[i:]
	}
	return name(head) + reCode.ReplaceAllStringFunc(rest, name)
}

// 통신 오류의 원문(Go 가 만든 글)과 화면 이름입니다.
var netErrs = []struct {
	re *regexp.Regexp
	ko string
}{
	{regexp.MustCompile(`(?:Get "[^"]*": )?dial tcp [^ ]+: (?:connect: )?connection refused`), "연결 거부 (포트가 닫혀 있음)"},
	{regexp.MustCompile(`(?:Get "[^"]*": )?dial tcp [^ ]+: (?:connect: )?(?:i/o timeout|connection timed out)`), "시간 초과 (응답 없음)"},
	{regexp.MustCompile(`(?:Get "[^"]*": )?dial tcp [^ ]+: (?:connect: )?no route to host`), "가는 길 없음 (서버가 꺼졌거나 망이 다름)"},
	{regexp.MustCompile(`(?:Get "[^"]*": )?dial tcp [^ ]+: (?:connect: )?network is unreachable`), "가는 길 없음 (이 서버의 망 설정 확인)"},
	{regexp.MustCompile(`context deadline exceeded(?: \([^)]*\))?`), "시간 초과"},
	{regexp.MustCompile(`read: connection reset by peer`), "상대가 연결을 끊음"},
}

// Net 은 통신 오류 원문을 짧은 한글로 바꿉니다. 모르는 글은 그대로 둡니다.
func Net(s string) string {
	if !strings.Contains(s, ": ") && !strings.Contains(s, "deadline") {
		return s
	}
	for _, e := range netErrs {
		s = e.re.ReplaceAllString(s, e.ko)
	}
	return s
}

// HTTPNote 는 HTTP 오류 코드의 뜻입니다: 짧은 이름과 설명. write 는 값을 바꾸는 요청에서 나온 것인지입니다 (403 의 뜻이 다름).
func HTTPNote(code int, write bool) (name, why string) {
	switch code {
	case 301, 302, 303, 307, 308:
		return "다른 주소로 안내됨", "주소나 포트가 다를 가능성"
	case 400:
		return "잘못된 요청", "값이나 형식을 BMC가 받지 않음"
	case 401:
		return "로그인 거부", "ID나 비밀번호가 다르거나 계정이 잠겼을 가능성"
	case 402:
		return "라이선스 필요", "라이선스가 필요할 가능성"
	case 403:
		if write {
			return "권한 없음", "계정 권한이나 라이선스 부족 가능성"
		}
		return "로그인 거부", "계정이 비활성이거나 접속 권한이 없을 가능성"
	case 404:
		return "없는 주소", "이 모델이나 펌웨어에 없는 기능일 가능성"
	case 405:
		return "지원하지 않음", "BMC가 이 동작을 지원하지 않음"
	case 406, 415:
		return "형식 거부", "요청 형식을 BMC가 받지 않음"
	case 407:
		return "프록시 응답", "중간 프록시가 응답함. 관리망 경로 확인"
	case 408:
		return "요청 시간 초과", "BMC가 요청을 기다리다 끊음"
	case 409:
		return "다른 작업과 충돌", "대기 중인 변경이나 세션 한도 초과 가능성"
	case 412:
		return "읽은 뒤 값이 바뀜", "보내지 않은 것으로 처리됨. 다시 점검"
	case 422:
		return "규칙에 맞지 않는 값", "값이 BMC 규칙에 맞지 않음"
	case 423:
		return "잠겨 있음", "계정 잠금이나 진행 중인 작업 가능성"
	case 428:
		return "확인 값 필요", "변경 전 확인 값이 필요함"
	case 429:
		return "요청이 너무 많음", "동시 접속 수를 줄이고 잠시 뒤 다시 실행"
	case 500:
		return "BMC 내부 오류", "잠시 뒤 다시 점검, 반복되면 BMC 확인"
	case 501:
		return "없는 기능", "BMC에 없는 기능"
	case 502, 504:
		return "응답 못 받음", "중간 장비나 BMC 내부에서 응답을 받지 못함"
	case 503:
		return "BMC가 바쁨", "준비 중이거나 세션 한도 초과 가능성"
	}
	switch code / 100 {
	case 3:
		return "다른 주소로 안내됨", "주소나 포트가 다를 가능성"
	case 4:
		return "요청 오류", "BMC가 요청을 받지 않음"
	case 5:
		return "BMC 오류", "BMC가 요청을 처리하지 못함"
	}
	return "", ""
}

// HTTPHit 은 화면에 나온 HTTP 오류 코드 하나입니다.
type HTTPHit struct {
	Code  int
	Write bool
	N     int
}

var reHTTP = regexp.MustCompile(`HTTP (?:status )?([3-5][0-9][0-9])\b`)

// Count 는 글 texts 에서 "HTTP 403" 모양의 오류 코드를 세어 많은 순으로 돌려줍니다 (같은 수면 번호 순). 한 글 안의 같은 코드는 한 번만 셉니다.
func Count(write bool, texts ...string) []HTTPHit {
	n := map[int]int{}
	for _, t := range texts {
		seen := map[int]bool{}
		for _, m := range reHTTP.FindAllStringSubmatch(t, -1) {
			c, _ := strconv.Atoi(m[1])
			if !seen[c] {
				seen[c] = true
				n[c]++
			}
		}
	}
	var out []HTTPHit
	for c, k := range n {
		out = append(out, HTTPHit{c, write, k})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		return out[i].Code < out[j].Code
	})
	return out
}

// Merge 는 같은 코드를 합쳐 많은 순으로 돌려줍니다.
func Merge(hits []HTTPHit) []HTTPHit {
	type key struct {
		c int
		w bool
	}
	at := map[key]int{}
	var out []HTTPHit
	for _, h := range hits {
		k := key{h.Code, h.Write && h.Code == 403} // 쓰기·읽기의 뜻이 다른 코드는 403 뿐
		i, ok := at[k]
		if !ok {
			i, at[k] = len(out), len(out)
			out = append(out, HTTPHit{h.Code, k.w, 0})
		}
		out[i].N += h.N
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		return out[i].Code < out[j].Code
	})
	return out
}

// MaxNotes 는 화면에 함께 설명할 코드 수입니다. 더 있으면 많이 나온 것만 보이고 나머지는 도움말로 안내합니다.
const MaxNotes = 3

// HTTPLines 는 오른쪽 아래에 보일 설명 줄들입니다 (코드마다 두 줄: 이름, 설명). 코드가 없으면 빈 목록입니다.
func HTTPLines(hits []HTTPHit) []string {
	var out []string
	for i, h := range hits {
		if i == MaxNotes {
			out = append(out, fmt.Sprintf("그 밖의 코드 %d가지는 ? 도움말", len(hits)-MaxNotes))
			break
		}
		name, why := HTTPNote(h.Code, h.Write)
		out = append(out, fmt.Sprintf("HTTP %d  %s", h.Code, name), "          "+why)
	}
	return out
}

// HTTPTable 은 도움말과 문서에 쓰는 전체 표입니다.
func HTTPTable() []string {
	var out []string
	for _, c := range []int{301, 400, 401, 402} {
		out = append(out, httpRow(c, false, ""))
	}
	out = append(out, httpRow(403, false, " (로그인할 때)"), httpRow(403, true, " (값을 바꿀 때)"))
	for _, c := range []int{404, 405, 406, 407, 408, 409, 412, 422, 423, 428, 429, 500, 501, 502, 503} {
		out = append(out, httpRow(c, false, ""))
	}
	return out
}

func httpRow(c int, write bool, when string) string {
	name, why := HTTPNote(c, write)
	num := strconv.Itoa(c)
	switch c {
	case 301:
		num = "3xx"
	case 406:
		num = "406, 415"
	case 502:
		num = "502, 504"
	}
	return fmt.Sprintf("%-9s %s%s: %s", num, name, when, why)
}

// ---- 글 전체 바꾸기 (리포트·미리보기) ----

// words 는 밑줄이 없는 코드입니다. 흔한 낱말이라 코드로 쓰인 자리(대괄호 안, = 뒤, 두 칸으로 나뉜 열, 숫자 앞)에서만 바꿉니다.
var reWord = regexp.MustCompile(`(^|\[|  |/ |\| |, |: |· |→ |\()([A-Z]{2,}|difference|N/A)(\]| [0-9]|  |$| 상세\]|,|\))`)
var reUserCode = regexp.MustCompile(` (CREATED)(,|:| —|$)`) // "mgmt1 CREATED, mgmt2 CREATED — …"
var reUser = regexp.MustCompile(`\b(user[12])=([A-Z][A-Z_]*)`)

// Line 은 툴이 만든 글에서 결과 코드를 화면 이름으로 바꿉니다. 뒤가 빈칸으로 맞춘 열이면 늘어난 만큼 빈칸을 줄여 줄을 맞춥니다.
// BIOS 속성 이름과 값, BMC 원문은 코드 자리에 오지 않는 한 그대로입니다.
func Line(s string, name func(string) string) string {
	if !strings.ContainsAny(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZd") {
		return s
	}
	s = Net(s)
	s = reUser.ReplaceAllStringFunc(s, func(m string) string {
		u, c := m[:5], m[6:]
		switch c {
		case "OK":
			return u + " 정상"
		case "FAIL":
			return u + " 로그인 거부"
		case "FALLBACK":
			return u + " 생성 필요"
		}
		n := name(c)
		if n == c {
			return m
		}
		return u + " " + strings.TrimPrefix(n, u+" ")
	})
	s = pendingKO(strings.ReplaceAll(s, "Pending 목표값 확인", "예약값 확인"))
	s = reUserCode.ReplaceAllStringFunc(s, func(m string) string { return " " + name("CREATED") + m[len(" CREATED"):] })
	s = strings.ReplaceAll(s, "다시 확인 OK", "다시 확인 정상")
	s = replaceKeep(s, reCode.FindAllStringIndex(s, -1), name)
	for i := 0; i < 2; i++ { // 붙어 있는 두 코드가 구분자를 나눠 쓰는 경우
		var at [][]int
		for _, m := range reWord.FindAllStringSubmatchIndex(s, -1) {
			at = append(at, m[4:6])
		}
		s = replaceKeep(s, at, name)
	}
	return s
}

// pendingKO 는 Redfish 용어 Pending(다음 재부팅 때 들어갈 값)을 "예약값" 으로 바꿉니다. 경로(Bios/Pending)는 그대로 둡니다.
func pendingKO(s string) string {
	const w = "Pending"
	var b strings.Builder
	for {
		i := strings.Index(s, w)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		pre, rest := s[:i], s[i+len(w):]
		if (i > 0 && (s[i-1] == '/' || isWord(s[i-1]))) || (rest != "" && isWord(rest[0])) {
			b.WriteString(pre + w)
			s = rest
			continue
		}
		ko := "예약값"
		if p, ok := strings.CutSuffix(pre, "남의 "); ok {
			pre, ko = p, "남이 예약한 값"
		}
		for _, j := range []string{" 이 ", " 은 ", " 을 ", " 으로 ", " 으로만 ", " 까지", " 에 "} { // 툴의 글은 영어 뒤 조사를 띄어 쓴다
			if strings.HasPrefix(rest, j) {
				rest = rest[1:]
				break
			}
		}
		b.WriteString(pre + ko)
		s = rest
	}
}

func isWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

// replaceKeep 은 at 자리의 코드를 바꾸고, 바로 뒤에 두 칸 이상 빈칸이 있으면 늘어난 폭만큼 빈칸을 줄입니다 (한 칸은 남김).
func replaceKeep(s string, at [][]int, name func(string) string) string {
	var b strings.Builder
	last := 0
	for _, m := range at {
		old := s[m[0]:m[1]]
		n := name(old)
		if n == old {
			continue
		}
		b.WriteString(s[last:m[0]] + n)
		last = m[1]
		grow := Width(n) - Width(old)
		for ; grow > 0 && last+1 < len(s) && s[last] == ' ' && s[last+1] == ' '; grow-- {
			last++
		}
		if grow < 0 && last+1 < len(s) && s[last] == ' ' && s[last+1] == ' ' {
			b.WriteString(strings.Repeat(" ", -grow))
		}
	}
	b.WriteString(s[last:])
	return b.String()
}

// Width 는 터미널 칸 수입니다 (한글 등 넓은 글자는 2칸).
func Width(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r >= 0x1100 && (r <= 0x115f || r >= 0x2e80 && r <= 0xa4cf || r >= 0xac00 && r <= 0xd7a3 || r >= 0xf900 && r <= 0xfaff || r >= 0xfe30 && r <= 0xfe4f || r >= 0xff00 && r <= 0xff60) {
			n++
		}
	}
	return n
}

// Writer 는 쓰는 글의 결과 코드를 Line 으로 바꿔 w 로 넘깁니다.
type Writer struct {
	W    interface{ Write([]byte) (int, error) }
	Name func(string) string
}

func (w Writer) Write(b []byte) (int, error) {
	lines := strings.Split(string(b), "\n")
	for i := range lines {
		lines[i] = Line(lines[i], w.Name)
	}
	if _, err := w.W.Write([]byte(strings.Join(lines, "\n"))); err != nil {
		return 0, err
	}
	return len(b), nil
}
