package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// fallback.go 는 "2순위(예비) 계정" 기능입니다.
//
// 공용(1순위) 계정이 일부 BMC 에 없을 때를 위해, 1순위 로그인이 AUTH_FAIL(401·로그인 403)일 때만
// 비인증 ServiceRoot 로 BMC 벤더를 식별하고 rf.conf 에 적힌 그 벤더의 예비 계정으로 정확히 1회 다시 로그인합니다.
//   - 1순위 성공: 기존과 같음 (ServiceRoot 비인증 조회도, 예비 계정 조회도 하지 않음)
//   - AUTH_FAIL 이 아닌 실패(UNREACHABLE·TIMEOUT·BMC_ERROR·HTTP_ERROR 등): 예비 계정을 시도하지 않음
//   - 벤더를 식별하지 못하거나 rf.conf 에 그 벤더 계정이 없으면 시도하지 않음 (다른 벤더 계정을 돌려가며 시험하지 않음)
//   - 예비 계정 로그인은 Retries=0 (재시도 없음) → 같은 BMC 에 로그인 시도는 최대 2회
//
// rf.conf 에는 계정명(<vendor>_user)만 두고 비밀번호는 암호화 파일 rf.enc(rfenc.go, key.bin 으로 복호화)에 둡니다.
// rf.conf 의 평문 <vendor>_pass 는 과도기 호환으로 경고 후 씁니다 (rf.enc 우선).
// 비밀번호는 클로저 안에만 두고 어떤 출력·로그·결과 파일·오류 메시지에도 싣지 않습니다.

// rf.conf 경로: 플래그 -rf-conf > 환경변수 RF_TOOL_CONF > 기본값.
const (
	defaultRFConf = "/etc/rf_tool/rf.conf"
	envRFConf     = "RF_TOOL_CONF"
)

// 로그인에 성공한 계정 출처 (hostCheck.CredSource).
const (
	credPrimary  = "primary"
	credFallback = "fallback"
)

// fallbackVendors 는 rf.conf 키의 벤더 이름(소문자)입니다. normalizeVendor 결과를 소문자로 바꾼 값과 같습니다.
var fallbackVendors = []string{"dell", "hpe", "lenovo", "supermicro", "cisco", "cray"}

type fallbackAcct struct{ user, pass string }

// fallbackCreds 는 rf.conf 의 벤더별 예비 계정입니다. 계정은 클로저 안에만 두어
// fmt 로 구조체를 통째로 찍어도 함수 주소만 나옵니다 (redfish.go 의 credentials 와 같은 방식).
type fallbackCreds struct {
	accts func() map[string]fallbackAcct // 소문자 벤더 → 계정 (user 가 빈 벤더는 없음)
	// hosts 는 특정 서버만 쓰는 관리자 계정입니다 (rf.conf 의 host:<호스트>_user, 키는 normalizeAcctKey(호스트)).
	// 벤더 계정은 처음 자동 생성에, 서버별 계정은 그 벤더 계정이 안 되는 서버(공장 기본값 등)를 나중에 손으로 적을 때 씁니다.
	hosts func() map[string]fallbackAcct
	host  *fallbackAcct // forTarget 으로 고른 이 서버의 계정 (있으면 벤더 계정보다 우선)
	// hostNoPass 는 host:<호스트>_user 는 있는데 비밀번호가 없어 건너뛴 서버들입니다 (경고용, 이름만).
	// 서버 한 대 설정 실수로 전체(점검·cron)가 멈추지 않게 오류 대신 경고로 둡니다.
	hostNoPass []string
}

// rfHostPrefix 는 rf.conf·rf.enc 의 서버별 계정 키 앞부분입니다: host:<호스트>_user=ID, rf.enc 는 host:<호스트>=암호문.
const rfHostPrefix = "host:"

// isRFHostKey 는 k 가 서버별 계정 키(host:<호스트>, 소문자)인지 봅니다.
func isRFHostKey(k string) bool {
	return strings.HasPrefix(k, rfHostPrefix) && fixInputOK(k[len(rfHostPrefix):])
}

// forTarget 은 t 에 서버별 계정이 있으면 그것을 쓰는 사본을, 없으면 f 그대로를 돌려줍니다.
// user.txt 에 적은 입력·hostname·IP·<hostname>-m·hosts 에서 그 IP 를 쓰는 이름 중 하나가 키와 같으면(Target.keys) 그 서버로 봅니다
// (rf.conf 에는 BMC 이름 srv01-m 으로 적고, 재실행 목록에는 결과 파일의 hostname srv01 이 적히는 경우).
func (f *fallbackCreds) forTarget(t Target) *fallbackCreds {
	if f == nil || f.hosts == nil {
		return f
	}
	m := f.hosts()
	for _, k := range t.keys() {
		if a, ok := m[k]; ok {
			return &fallbackCreds{accts: f.accts, hosts: f.hosts, host: &a, hostNoPass: f.hostNoPass}
		}
	}
	return f
}

// hostSet 은 forTarget 으로 서버별 계정을 골랐는지 봅니다.
func (f *fallbackCreds) hostSet() bool { return f != nil && f.host != nil }

// hostCount 는 서버별 계정 수입니다 (안내용).
func (f *fallbackCreds) hostCount() int {
	if f == nil || f.hosts == nil {
		return 0
	}
	return len(f.hosts())
}

// lookup 은 벤더(소문자 키)의 예비 계정입니다. forTarget 으로 서버별 계정을 골랐으면 벤더와 무관하게 그 계정입니다.
func (f *fallbackCreds) lookup(vendor string) (user, pass string, ok bool) {
	if f == nil {
		return "", "", false
	}
	if f.host != nil {
		return f.host.user, f.host.pass, true
	}
	a, ok := f.accts()[vendor]
	return a.user, a.pass, ok
}

// vendors 는 예비 계정이 있는 벤더 목록입니다 (fallbackVendors 순서, 계정명 없음).
// 서버별 계정을 골랐으면 모든 벤더를 돌려줍니다 (어느 벤더로 식별되든 그 계정을 씀).
func (f *fallbackCreds) vendors() []string {
	var out []string
	if f == nil {
		return out
	}
	if f.host != nil {
		return append(out, fallbackVendors...)
	}
	m := f.accts()
	for _, v := range fallbackVendors {
		if _, ok := m[v]; ok {
			out = append(out, v)
		}
	}
	return out
}

// rfConfPath 는 사용할 rf.conf 경로와 그것이 명시(플래그·환경변수)된 것인지를 돌려줍니다.
func rfConfPath(flagVal string) (string, bool) {
	if flagVal != "" {
		return flagVal, true
	}
	if v := os.Getenv(envRFConf); v != "" {
		return v, true
	}
	return defaultRFConf, false
}

// rfConfMaxBytes 는 rf.conf 크기 상한입니다 (벤더 5개 계정에는 충분).
const rfConfMaxBytes = 1024 * 1024 // 서버별 계정(host:<호스트>_user)을 수천 줄 적을 수 있게

// reRFKeyShape 는 rf.conf 의 키 모양(소문자·숫자·밑줄)입니다. 오류 메시지에 키를 보여 줄지 정할 때만 씁니다.
var reRFKeyShape = regexp.MustCompile(`^[a-z0-9]{1,16}(_[a-z0-9]{1,16})?$`)

// loadRFConf 는 rf.conf 만 읽습니다 (rf.enc 미사용, 평문 경고 없음 — 예전 동작). 실제 실행은 loadRFConfEnc 를 씁니다.
// 파일이 없으면 (nil, "", nil) — 기능 꺼짐. 읽을 수 없거나 형식 오류면 오류입니다.
// warn 은 그룹/기타 권한이 열려 있을 때의 경고 한 줄입니다 (비밀번호 없음).
func loadRFConf(path string) (fb *fallbackCreds, warn string, err error) {
	fb, warns, err := loadRFConfEnc(path, "", "")
	return fb, strings.Join(warns, "\n"), err
}

// loadRFConfEnc 는 rf.conf(계정명)와 rf.enc(암호화된 비밀번호, keyFile 로 복호화)를 합쳐 2순위 계정을 만듭니다.
// rf.conf 가 없으면 (nil, nil, nil) — 기능 꺼짐 (rf.enc 는 읽지 않음). encPath 가 "" 이면 rf.enc 를 쓰지 않고 평문 경고도 하지 않습니다.
// rf.enc 가 없으면 rf.conf 의 평문 <vendor>_pass 만 씁니다. 둘 다 있으면 rf.enc 가 우선입니다.
// warns 는 경고 줄들입니다 (권한, 평문 비밀번호 줄 — 비밀번호 값은 없음).
func loadRFConfEnc(path, encPath, keyFile string) (fb *fallbackCreds, warns []string, err error) {
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("2순위 계정 파일 %s: %w", path, err)
	}
	if !st.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("2순위 계정 파일 %s 은(는) 일반 파일이 아닙니다", path)
	}
	if st.Size() > rfConfMaxBytes {
		return nil, nil, fmt.Errorf("2순위 계정 파일 %s 이(가) 너무 큽니다 (%d 바이트 초과)", path, rfConfMaxBytes)
	}
	if st.IsDir() {
		return nil, nil, fmt.Errorf("2순위 계정 파일 %s 이(가) 폴더입니다", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("2순위 계정 파일 %s 을(를) 읽을 수 없습니다: %w", path, err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 {
		warns = append(warns, fmt.Sprintf("2순위 계정 파일 %s 권한이 그룹/기타에 열려 있습니다 (%04o). chmod 600 을 권장합니다", path, st.Mode().Perm()))
	}
	var enc map[string]string
	if encPath != "" {
		var w string
		if enc, w, err = loadRFEnc(encPath, keyFile); err != nil {
			return nil, warns, err
		}
		if w != "" {
			warns = append(warns, w)
		}
	}
	fb, plain, err := parseRFConfEnc(string(data), path, enc)
	if err == nil && len(fb.hostNoPass) > 0 {
		shown := fb.hostNoPass
		more := ""
		if len(shown) > 5 {
			shown, more = shown[:5], fmt.Sprintf(" 외 %d대", len(fb.hostNoPass)-5)
		}
		warns = append(warns, fmt.Sprintf("2순위 계정 파일 %s: 서버별 계정 비밀번호가 없어 그 서버는 벤더 계정으로 시도합니다 (%s%s) — bash encrypt.sh rf-host <호스트> 로 저장",
			path, sanitizeDetail(strings.Join(shown, ", ")), more))
	}
	if err == nil && encPath != "" && len(plain) > 0 {
		keys := make([]string, len(plain))
		for i, v := range plain {
			keys[i] = v + "_pass"
		}
		warns = append(warns, fmt.Sprintf("2순위 계정 파일 %s 에 평문 비밀번호 줄이 있습니다 (%s). bash encrypt.sh rf (서버별은 rf-host) 로 %s 에 저장한 뒤 그 줄을 지우십시오 (%s 에 있는 항목은 그것을 씁니다)",
			path, strings.Join(keys, ", "), encPath, encPath))
	}
	return fb, warns, err
}

// parseRFConf 는 rf.conf 텍스트를 해석합니다 (순수 함수, rf.enc 없이 평문 <vendor>_pass 만 씀).
func parseRFConf(text, name string) (*fallbackCreds, error) {
	fb, _, err := parseRFConfEnc(text, name, nil)
	return fb, err
}

// parseRFConfEnc 는 rf.conf 텍스트를 해석합니다 (순수 함수). 형식은 bios.conf 와 같은 key=value, # 주석.
// 키는 <vendor>_user, <vendor>_pass (vendor 는 fallbackVendors, 대소문자 무시)와 서버별 계정 host:<호스트>_user,
// host:<호스트>_pass (호스트는 user.txt 에 적은 그대로 또는 hostname·IP)이고 그 밖의 키는 오류입니다.
// 비밀번호는 enc(rf.enc 복호화 결과)에 그 벤더가 있으면 그것을, 없으면 평문 <vendor>_pass 를 씁니다.
// user 가 빈 벤더는 예비 계정이 없습니다. user 가 있는데 비밀번호가 둘 다 없으면 오류입니다.
// plain 은 평문 <vendor>_pass 값이 적힌 벤더 목록입니다 (fallbackVendors 순서, 경고용).
// 오류 메시지에는 키 이름과 줄 번호만 넣고 값은 넣지 않습니다.
func parseRFConfEnc(text, name string, enc map[string]string) (fb *fallbackCreds, plain []string, err error) {
	known := map[string]bool{}
	for _, v := range fallbackVendors {
		known[v] = true
	}
	users, passes := map[string]string{}, map[string]string{}
	text = strings.TrimPrefix(text, "\xef\xbb\xbf") // 윈도우 메모장 BOM
	for i, raw := range strings.Split(text, "\n") {
		lineNo := i + 1
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.Index(line, "=")
		if eq < 0 {
			return nil, nil, fmt.Errorf("%s:%d: key=value 형식이 아닙니다", name, lineNo)
		}
		key := strings.ToLower(strings.TrimSpace(line[:eq]))
		val := strings.TrimSpace(line[eq+1:])
		vendor, field := key, ""
		if j := strings.LastIndex(key, "_"); j > 0 {
			vendor, field = key[:j], key[j+1:]
		}
		if !(known[vendor] || isRFHostKey(vendor)) || (field != "user" && field != "pass") {
			shown := "(표시 안 함)" // 키 자리에 비밀번호가 섞였을 수 있어 키 모양일 때만 이름을 보여 준다
			if reRFKeyShape.MatchString(key) {
				shown = fmt.Sprintf("%q", key)
			}
			return nil, nil, fmt.Errorf("%s:%d: 알 수 없는 키 %s (<vendor>_user, <vendor>_pass, host:<호스트>_user 만, vendor=%s)", name, lineNo, shown, strings.Join(fallbackVendors, ","))
		}
		if field == "user" {
			users[vendor] = val
		} else {
			passes[vendor] = val
		}
	}
	m := map[string]fallbackAcct{}
	for _, v := range fallbackVendors {
		if passes[v] != "" {
			plain = append(plain, v)
		}
		if users[v] == "" {
			continue
		}
		pass := enc[v] // rf.enc 우선
		if pass == "" {
			pass = passes[v]
		}
		if pass == "" {
			return nil, nil, fmt.Errorf("%s: %s_user 가 있는데 %s_pass 가 비어 있고 rf.enc 에도 없습니다 (bash encrypt.sh rf %s 로 저장)", name, v, v, v)
		}
		m[v] = fallbackAcct{user: users[v], pass: pass}
	}
	hm := map[string]fallbackAcct{}
	var hostKeys, noPass []string
	for k := range users {
		if isRFHostKey(k) {
			hostKeys = append(hostKeys, k)
		}
	}
	sort.Strings(hostKeys)
	for _, k := range hostKeys {
		if passes[k] != "" {
			plain = append(plain, k)
		}
		if users[k] == "" {
			continue
		}
		pass := enc[k]
		if pass == "" {
			pass = passes[k]
		}
		h := k[len(rfHostPrefix):]
		if pass == "" {
			noPass = append(noPass, h)
			continue
		}
		hm[normalizeAcctKey(h)] = fallbackAcct{user: users[k], pass: pass}
	}
	fb = &fallbackCreds{accts: func() map[string]fallbackAcct { return m }, hostNoPass: noPass}
	if len(hm) > 0 {
		fb.hosts = func() map[string]fallbackAcct { return hm }
	}
	return fb, plain, nil
}

// fallbackVendorKey 는 벤더 문자열을 rf.conf 벤더 키(소문자)로 바꿉니다. 5개 벤더가 아니면 "".
func fallbackVendorKey(s string) string {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "hp") { // HPE iLO4 의 Oem 키
		return "hpe"
	}
	k := strings.ToLower(normalizeVendor(s))
	if strings.Contains(k, "cray") { // Cray XD2000(AMI 기반) — "Cray Inc." 등
		return "cray"
	}
	for _, v := range fallbackVendors {
		if k == v {
			return v
		}
	}
	return ""
}

// vendorFromServiceRoot 는 비인증 ServiceRoot 응답에서 벤더 키를 찾습니다 (순수 함수).
// Vendor → Oem 키(5개 벤더 중 정확히 하나일 때만) → Product → Name 순서로 보고, 식별하지 못하면 "".
func vendorFromServiceRoot(b []byte) string {
	var root struct {
		Vendor, Product, Name string
		Oem                   map[string]json.RawMessage
	}
	if json.Unmarshal(b, &root) != nil {
		return ""
	}
	if v := fallbackVendorKey(root.Vendor); v != "" {
		return v
	}
	oem := ""
	for k := range root.Oem {
		v := fallbackVendorKey(k)
		if v == "" {
			continue
		}
		if oem != "" && oem != v {
			return "" // 여러 벤더 Oem → 판단하지 않음
		}
		oem = v
	}
	if oem != "" {
		return oem
	}
	if v := fallbackVendorKey(root.Product); v != "" {
		return v
	}
	return fallbackVendorKey(root.Name)
}

// vendorLabel 은 벤더 키의 표시 이름입니다 (dell → Dell).
func vendorLabel(key string) string {
	if strings.HasPrefix(key, rfHostPrefix) {
		return "서버별 계정 " + key[len(rfHostPrefix):]
	}
	return normalizeVendor(key)
}

// loginInfo 는 loginWithFallback 의 결과 정보입니다 (계정명·비밀번호 없음).
type loginInfo struct {
	Source string    // credPrimary / credFallback / "" (로그인 실패)
	Vendor string    // 2순위 계정을 시도한 벤더 키 (시도하지 않았으면 "")
	prior  CallStats // 2순위로 바꿨을 때 1순위 Client 가 쓴 호출 수
}

// stats 는 1순위·2순위 Client 의 호출 수를 합친 값입니다 (AuthMode 는 최종 Client 기준).
func (li loginInfo) stats(c *Client) CallStats {
	s := c.Stats()
	s.Gets += li.prior.Gets
	s.Posts += li.prior.Posts
	s.Patches += li.prior.Patches
	s.Deletes += li.prior.Deletes
	s.Sessions += li.prior.Sessions
	s.Fallback = li.Source == credFallback
	return s
}

// loginChecked 는 로그인합니다. 세션이 없는(Basic 인증만 되는) BMC 는 Login 이 비밀번호를 보내지 않고 끝나므로,
// 인증이 필요한 GET 을 한 번 해서 맞는지 확인합니다. 그 GET 의 인증 거부(401)만 실패로 보고 다른 오류는 로그인됨으로 둡니다.
func loginChecked(c *Client) error {
	if err := c.Login(); err != nil {
		return err
	}
	if c.Stats().AuthMode != "basic" {
		return nil
	}
	var v struct{}
	if err := c.GetJSON("/redfish/v1/AccountService", &v); err != nil {
		if st, _ := errStatus(err); st == StatusAuthFail {
			return err
		}
	}
	return nil
}

// loginWithFallback 은 o(1순위 계정)로 로그인하고, AUTH_FAIL 이면 fb 의 벤더 예비 계정으로 1회 다시 로그인합니다.
// 돌려주는 Client 는 항상 nil 이 아니며(실패해도) 호출자가 Close 합니다. err 는 최종 로그인 오류입니다.
// fb 가 nil(rf.conf 없음)이면 NewClient(o)+loginChecked() 와 완전히 같습니다.
// 2순위 Client 는 TLS·타임아웃·간격·모드가 1순위와 같고 Retries 만 0 입니다.
func loginWithFallback(o ClientOpts, fb *fallbackCreds) (*Client, loginInfo, error) {
	c := NewClient(o)
	err := loginChecked(c)
	if err == nil {
		return c, loginInfo{Source: credPrimary}, nil
	}
	if fb == nil {
		return c, loginInfo{}, err
	}
	var rf *RFError
	if !errors.As(err, &rf) || rf.Status != StatusAuthFail {
		return c, loginInfo{}, err
	}
	const primary = primaryAuthFail
	if len(fb.vendors()) == 0 {
		return c, loginInfo{}, &RFError{Status: StatusAuthFail, HTTP: rf.HTTP, Detail: primary + " — rf.conf 에 예비 계정 없음"}
	}
	vendor := ""
	if b, gerr := c.ServiceRootNoAuth(); gerr == nil {
		vendor = vendorFromServiceRoot(b)
	}
	if vendor == "" && !fb.hostSet() { // 서버별 계정은 벤더를 몰라도 쓴다
		return c, loginInfo{}, &RFError{Status: StatusAuthFail, HTTP: rf.HTTP, Detail: primary + " — BMC 벤더를 식별하지 못해 2순위 계정은 시도하지 않음"}
	}
	user, pass, ok := fb.lookup(vendor)
	if !ok {
		return c, loginInfo{}, &RFError{Status: StatusAuthFail, HTTP: rf.HTTP, Detail: primary + " — rf.conf 에 " + vendorLabel(vendor) + " 예비 계정 없음"}
	}
	li := loginInfo{Vendor: vendor, prior: c.Stats()}
	_ = c.Close() // 세션이 없으므로 DELETE 는 나가지 않는다
	o2 := o
	o2.User, o2.Pass, o2.Retries = user, pass, 0
	c2 := NewClient(o2)
	if err2 := loginChecked(c2); err2 != nil {
		return c2, li, bothFailedErr(rf.HTTP, vendor, fb.hostSet(), err2)
	}
	li.Source = credFallback
	return c2, li, nil
}

const primaryAuthFail = "1순위 계정 인증 실패"

// bothFailedErr 는 1순위가 인증 거부(HTTP http)되고 2순위(벤더 vendor 또는 서버별 계정)도 err2 로 실패했을 때의 오류입니다.
// 2순위가 인증이 아닌 이유(타임아웃 등)로 실패해도 최종 상태는 AUTH_FAIL 입니다 (1순위가 이미 인증 거부됨).
func bothFailedErr(http int, vendor string, hostAcct bool, err2 error) *RFError {
	st, code := errStatus(err2)
	which := vendorLabel(vendor)
	if hostAcct {
		which = "서버별 계정"
	}
	detail := primaryAuthFail + ", 2순위 계정도 실패 (" + which + ")"
	if st != StatusAuthFail {
		detail = primaryAuthFail + ", 2순위 계정도 실패 (" + which + ", " + errBrief(err2) + ")"
		code = http
	}
	return &RFError{Status: StatusAuthFail, HTTP: code, Detail: detail}
}
