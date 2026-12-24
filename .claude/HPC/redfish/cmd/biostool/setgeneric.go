package main

// setgeneric.go — Dell·HPE·Lenovo 가 아닌 서버(Supermicro, 조립 서버 등)의 BIOS 설정 조건.
//
// 제조사 이름을 하나씩 더하지 않고 BMC 가 스스로 알려 주는 것으로 쓸 수 있는지 정합니다. 하나라도 모자라면 쓰지 않고 사유를 남깁니다.
// Dell·HPE·Lenovo 는 이 파일의 조건·헤더를 타지 않습니다 (예전 동작 그대로). Cisco 는 설정하지 않습니다.
//
//  호스트 (접속 전 점검 때 정보로 한 번, 재조회한 정보로 한 번 더 — genericBlock):
//   1. 제조사·모델 이름을 BMC 가 보고한다 (비었거나 "To Be Filled By O.E.M." 같은 자리표시면 거부).
//   2. Bios 의 @Redfish.Settings.SettingsObject 로 수정 경로를 알려 준다 (추정한 경로에는 쓰지 않음).
//      그 경로가 같은 Bios 아래의 Settings·Pending·SD 이다. (Supermicro·AMI 계열은 SD, OpenBMC 파생은 Settings)
//   3. SupportedApplyTimes 가 있으면 OnReset 이 들어 있다 (즉시 적용만 되는 BMC 에는 쓰지 않음).
//   4. 속성 레지스트리를 읽을 수 있다 (없으면 형식·ReadOnly·보호 대상 여부를 확인할 수 없음).
//   5. Settings 응답에 Allow 헤더가 있으면 PATCH 가 들어 있다.
//  속성 (그 서버의 레지스트리로, genericAttrWhy):
//   6. 이름이 뜻을 드러내지 않는 BMC 가 있어(AMI 계열 "ABCD001") 화면 이름(DisplayName)·메뉴(MenuPath)로도 보호 대상을 가린다.
//   7. ReadOnly 외에 GrayOut·Hidden·Immutable·WriteOnly 인 속성도 보내지 않는다.
//  전송:
//   8. PATCH 직전에 Settings 를 한 번 더 읽어 계획 때와 같은지 보고, If-Match 를 붙인다 (ifMatchFor). 412·428 이면 쓰이지 않은 것이다.
//   9. 403 은 로그인 실패가 아니라 권한·라이선스 거부로 본다 (Supermicro 는 BIOS 설정에 SFT-DCMS-SINGLE 이 필요하다고 문서에 있음).

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// settingsPoll 은 PATCH 뒤 Pending 이 아직 안 보일 때 다시 읽는 간격, settingsPolls 는 다시 읽는 최대 횟수입니다 (GET 만).
var settingsPoll = 2 * time.Second

const settingsPolls = 5

// genericVendor 는 이 파일의 조건으로 쓰기를 정하는 서버인지 봅니다 (Dell·HPE·Lenovo·Cisco 가 아님).
func genericVendor(info *SystemInfo) bool {
	return info != nil && !setVendors[info.Vendor] && info.Vendor != "Cisco"
}

// placeholderName 은 제조사·모델 자리에 들어 있는 자리표시 글자입니다 (영숫자만 남긴 소문자).
var placeholderNames = map[string]bool{
	"": true, "tobefilledbyoem": true, "tobefilledbyoemm": true, "defaultstring": true, "systemproductname": true, "systemmanufacturer": true,
	"notspecified": true, "notavailable": true, "notapplicable": true, "na": true, "none": true, "null": true, "unknown": true, "undefined": true,
	"oem": true, "empty": true, "default": true, "productname": true, "manufacturer": true, "model": true, "xxx": true, "123456789": true, "0123456789": true, "0": true,
}

func placeholderName(s string) bool { return placeholderNames[alnumLower(s, false)] }

// isSD 는 Settings 경로가 Bios/SD 인지 봅니다 (Supermicro·AMI 계열).
func isSD(p string) bool { return strings.EqualFold(path.Base(path.Clean(p)), "sd") }

// setBlock 은 이 호스트에 쓸 수 없으면 (상태, 사유)를 돌려줍니다 (쓸 수 있으면 "", ""). 접속하지 않습니다.
// Dell·HPE·Lenovo 는 벤더만 봅니다 (나머지 검사는 예전부터 있던 자리에서 그대로 함).
func setBlock(info *SystemInfo) (st, why string) {
	switch {
	case info == nil:
		return StatusSetNotSupportedVendor, "시스템 정보를 읽지 못해 설정하지 않음"
	case setVendors[info.Vendor]:
		return "", ""
	case info.Vendor == "Cisco":
		return StatusSetNotSupportedVendor, "쓰기 대상 벤더가 아님 — Cisco 는 점검만 합니다"
	}
	return genericBlock(info)
}

func genericBlock(info *SystemInfo) (st, why string) {
	no := func(f string, a ...interface{}) (string, string) { return StatusSetUnsupported, fmt.Sprintf(f, a...) }
	if placeholderName(info.Manufacturer) {
		return StatusSetNotSupportedVendor, "제조사 이름을 확인할 수 없어 설정하지 않음 (" + planVal(info.Manufacturer) + ")"
	}
	if placeholderName(info.Model) || normalizeModel(info.Model) == "" {
		return StatusUnverified, "모델명을 확인할 수 없어 설정하지 않음 (" + planVal(info.Model) + ")"
	}
	if info.SettingsPath == "" || info.SettingsFrom != "SettingsObject" {
		return no("BMC 가 BIOS 수정 경로(SettingsObject)를 알려 주지 않음 — 이 BMC 는 점검만 됨")
	}
	sc, _, err := normalizePath(info.SettingsPath)
	bc, _, berr := normalizePath(info.BiosPath)
	if err != nil || berr != nil || !strings.EqualFold(path.Dir(sc), bc) || !reBiosSet.MatchString(strings.ToLower(sc)) {
		return no("BMC 가 알려 준 수정 경로(%s)가 허용목록(Bios/Settings·Bios/Pending·Bios/SD) 밖이라 보내지 않음", bv(info.SettingsPath))
	}
	if len(info.ApplyTimes) > 0 && !inList(info.ApplyTimes, "OnReset") {
		return no("재부팅 때 반영(OnReset)을 지원하지 않음 (%s) — 바로 적용될 수 있어 보내지 않음", bv(strings.Join(info.ApplyTimes, ", ")))
	}
	if info.RegistryPath == "" {
		return no("속성 레지스트리 위치를 알 수 없어 형식·보호 대상을 확인할 수 없음 — 설정하지 않음")
	}
	return "", ""
}

// regKey 는 레지스트리 캐시 키입니다. 조립 서버는 벤더·모델·BIOS 버전이 같아도 레지스트리가 다를 수 있어 위치까지 넣습니다.
func regKey(info *SystemInfo) string {
	k := info.Vendor + "|" + info.Model + "|" + info.BiosVersion
	if genericVendor(info) {
		k += "|" + info.RegistryPath
	}
	return strings.ToLower(k)
}

// ---- 속성 ----

// 화면 이름·메뉴로 보호 대상을 가리는 낱말. protWords 는 낱말의 앞부분이 같을 때(nic, nics, nic1), protParts 는 영숫자만 남긴
// 글자 안에 있을 때 걸립니다 ("Communication" 이 nic 에 걸리지 않게 짧은 것은 낱말로 봄).
var (
	protWords = []string{"nic", "lan", "lom", "wol", "ocp", "vmd", "vroc", "sgx", "tpm", "tcm", "tcg", "hdd", "url", "pxe", "ipxe", "iqn", "nqn",
		"dns", "sata", "ssata", "raid", "nvme", "csm", "kms", "psid", "uuid", "sas"}
	protParts = []string{"boot", "secur", "password", "passwd", "passphrase", "certificate", "trustedcomputing", "iscsi", "initiator", "ipv4", "ipv6",
		"ipaddress", "subnet", "gateway", "dhcp", "vlan", "macaddr", "hostname", "servername", "assettag", "servicetag", "serialnumber", "network",
		"storage", "erase", "optionrom", "oprom", "pcieslot", "wakeonlan", "guardian", "keymanagement", "http", "factory", "restoredefault",
		"clearcmos", "clearnvram", "administrator"}
	// menuExempt 는 이름은 부팅이지만 부팅 순서·모드가 아닌 일반 설정이 모인 메뉴입니다 (Supermicro "Boot Feature").
	menuExempt = map[string]bool{"bootfeature": true, "bootfeatures": true}
	// reOpaqueAttr 는 뜻을 알 수 없는 속성 이름입니다 (짧은 글자 + 숫자: IPMI002, Q00302).
	reOpaqueAttr = regexp.MustCompile(`^[A-Za-z]{1,6}[0-9][0-9A-Fa-f]{1,}$`)
)

// protText 는 사람이 읽는 글자(화면 이름·메뉴 이름)가 보호 대상이면 걸린 낱말을 돌려줍니다.
func protText(s string) string {
	joined := alnumLower(s, false)
	for _, p := range protParts {
		if strings.Contains(joined, p) {
			return p
		}
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		for _, p := range protWords {
			if strings.HasPrefix(w, p) && (len(w) <= len(p)+2 || p == "nvme") {
				return p
			}
		}
	}
	return ""
}

// genericProtected 는 레지스트리의 이름·화면 이름·메뉴로 본 보호 대상 사유입니다 (아니면 "").
func genericProtected(ra *regAttr) string {
	if ra == nil {
		return ""
	}
	hit := func(where, text, w string) string {
		return "보호 속성 (" + where + " " + bv(text) + ", " + w + ") — 서버 고유값·부팅·보안·RAID·PXE·NIC 관련은 설정하지 않음"
	}
	if w := protText(ra.Name); w != "" {
		return hit("속성 이름", ra.Name, w)
	}
	if w := protText(ra.Display); w != "" {
		return hit("화면 이름", ra.Display, w)
	}
	for _, seg := range strings.FieldsFunc(ra.Menu, func(r rune) bool { return r == '/' || r == '\\' || r == '>' }) {
		if menuExempt[alnumLower(seg, false)] {
			continue
		}
		if w := protText(seg); w != "" {
			return hit("메뉴", ra.Menu, w)
		}
	}
	return ""
}

// genericAttrWhy 는 이 속성을 보내면 안 되는 (상태, 사유)입니다 (보내도 되면 "", ""). 값·형식 검사는 typedValue 가 합니다.
func genericAttrWhy(reg *attrRegistry, attr string) (st, why string) {
	ra := reg.lookup(attr)
	if ra == nil {
		return StatusInvalidValue, "레지스트리에 없는 속성"
	}
	if w := genericProtected(ra); w != "" {
		return StatusProtectedAttr, w
	}
	if strings.TrimSpace(ra.Display) == "" && reOpaqueAttr.MatchString(attr) {
		return StatusInvalidValue, "속성 이름만으로 무엇을 바꾸는지 알 수 없고 레지스트리에 화면 이름도 없음"
	}
	var off []string
	for _, f := range []struct {
		on   bool
		name string
	}{{ra.ReadOnly, "ReadOnly"}, {ra.GrayOut, "GrayOut"}, {ra.Hidden, "Hidden"}, {ra.Immutable, "Immutable"}, {ra.WriteOnly, "WriteOnly"}} {
		if f.on {
			off = append(off, f.name)
		}
	}
	if len(off) > 0 {
		return StatusSkippedReadOnly, "레지스트리에서 지금 바꿀 수 없는 속성 (" + strings.Join(off, ", ") + ")"
	}
	return "", ""
}

// genericLabel 은 속성 이름 뒤에 붙일 화면 이름입니다 (이름과 사실상 같거나 없으면 "").
func genericLabel(reg *attrRegistry, attr string) string {
	ra := reg.lookup(attr)
	if ra == nil {
		return ""
	}
	d := strings.TrimSpace(ra.Display)
	if d == "" || alnumLower(d, false) == alnumLower(attr, false) {
		return ""
	}
	return bv(d)
}

// planGeneric 은 미리보기 단계의 검사입니다 (접속하지 않음, 점검 때 받은 레지스트리만 씀). 보낼 수 없는 항목은 수정제외로 옮기고
// 남은 항목에 화면 이름을 붙입니다. GrayOut 등 서버마다 바뀔 수 있는 표시는 적용 때 그 서버의 레지스트리로 봅니다.
func (p *setPlan) planGeneric(hc *hostCheck, items []setItem) []setItem {
	var out []setItem
	for _, it := range items {
		it.Label = genericLabel(hc.reg, it.Attr)
		switch ra := hc.reg.lookup(it.Attr); {
		case ra == nil:
			p.exclude(it, "레지스트리에 없는 속성")
		case genericProtected(ra) != "":
			it.Reason = genericProtected(ra)
			p.Protected = append(p.Protected, it)
		default:
			out = append(out, it)
		}
	}
	return out
}

// ---- 전송 ----

// ifMatchFor 는 PATCH 에 붙일 If-Match 값입니다 ("" 이면 붙이지 않음).
//   - AMI 계열(Bios/SD, Supermicro 아님): "*". 헤더가 없으면 428 로 거부하고(Lenovo TSM 문서), 대기 중인 변경이 없으면 SD 가 404 라
//     ETag 를 얻을 수 없으며, 공식 예시(NVIDIA DGX H100)가 "*" 를 쓴다.
//   - 그 밖: Settings 를 직접 GET 한 ETag. (Bios 의 @Redfish.Settings.ETag 는 Settings 의 ETag 와 다를 수 있어 쓰지 않음)
//   - ETag 를 주지 않는 BMC: 붙이지 않음 (Supermicro 문서의 예시에는 헤더가 없음).
func ifMatchFor(info *SystemInfo, hdr http.Header, body []byte) string {
	if isSD(info.SettingsPath) && info.Vendor != "Supermicro" {
		return "*"
	}
	if hdr != nil {
		if v := strings.TrimSpace(hdr.Get("ETag")); validETag(v) {
			return v
		}
	}
	var od struct {
		ETag string `json:"@odata.etag"`
	}
	if json.Unmarshal(body, &od) == nil && validETag(strings.TrimSpace(od.ETag)) {
		return strings.TrimSpace(od.ETag)
	}
	return ""
}

func validETag(s string) bool {
	if s == "" || len(s) > 256 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] >= 0x7f {
			return false
		}
	}
	return true
}

// allowsPatch 는 Settings 응답의 Allow 헤더가 PATCH 를 막는지 봅니다 (헤더가 없으면 모르는 것이라 true).
func allowsPatch(hdr http.Header) bool {
	vs := hdr.Values("Allow")
	if len(vs) == 0 {
		return true
	}
	for _, v := range strings.Split(strings.Join(vs, ","), ",") {
		if strings.EqualFold(strings.TrimSpace(v), http.MethodPatch) {
			return true
		}
	}
	return false
}

// settingsApplyTime 은 Settings 리소스에 이미 정해져 있는 반영 시점입니다 (없으면 "").
func settingsApplyTime(b []byte) string {
	var d struct {
		At struct{ ApplyTime string } `json:"@Redfish.SettingsApplyTime"`
	}
	_ = json.Unmarshal(b, &d)
	return d.At.ApplyTime
}

// readSettings 는 Settings 를 헤더와 함께 읽습니다. Bios/SD 는 대기 중인 변경이 없으면 404 인 BMC 가 있어(AMI 문서) 빈 Pending 으로 봅니다.
func readSettings(c *Client, p string) (http.Header, []byte, error) {
	hdr, b, err := c.GetWithHeader(p)
	if _, code := errStatus(err); err != nil && code == http.StatusNotFound && isSD(p) {
		return http.Header{}, []byte(`{"Attributes":{}}`), nil
	}
	return hdr, b, err
}

func sameAttrs(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// genericRecheck 는 PATCH 직전에 Settings 를 다시 읽어 계획 때와 같은지 보고 If-Match 값을 정합니다. 다르면 (상태, 사유).
func (h *setHost) genericRecheck(c *Client, info *SystemInfo) (ifMatch, st, why string) {
	hdr, b, err := readSettings(c, info.SettingsPath)
	if err != nil {
		s, _ := errStatus(err)
		return "", s, "보내기 직전 Settings 재조회 실패 (" + errBrief(err) + ") — 보내지 않음"
	}
	pend, err := parseAttrs(b)
	if err != nil {
		return "", StatusHTTPError, "보내기 직전 Settings 응답을 해석할 수 없음 — 보내지 않음"
	}
	if !sameAttrs(pend, h.pend) {
		return "", StatusChanged, "확인하는 사이에 Pending 이 바뀜 (다른 사람이 설정 중일 수 있음) — 보내지 않음"
	}
	return ifMatchFor(info, hdr, b), "", ""
}

// genericWriteErr 는 PATCH 실패를 설정 결과 상태로 분류합니다 (Dell·HPE·Lenovo 와 다른 것만 여기서, 나머지는 writeErrStatus).
func genericWriteErr(info *SystemInfo, code int, err error) (string, string) {
	if errors.Is(err, ErrNotAllowed) {
		return writeErrStatus(code, err)
	}
	switch code {
	case http.StatusPreconditionFailed, http.StatusPreconditionRequired:
		return StatusChanged, fmt.Sprintf("BMC 가 If-Match 조건으로 거부 (HTTP %d) — 쓰이지 않았음. 그 사이 다른 변경이 있었거나 이 BMC 가 다른 ETag 를 요구함", code)
	case http.StatusForbidden:
		why := "BMC 가 권한 없음으로 거부 (HTTP 403)"
		if info.Vendor == "Supermicro" {
			why += " — 계정 권한이나 라이선스(SFT-DCMS-SINGLE)를 확인하십시오"
		} else {
			why += " — 계정 권한이나 BMC 라이선스를 확인하십시오"
		}
		return StatusRejected, why + ": " + bmcMessage(err)
	}
	st, why := writeErrStatus(code, err)
	if code == http.StatusServiceUnavailable {
		why += " (서버가 부팅 중이면 BMC 가 설정을 받지 않습니다)"
	}
	return st, why
}

// readBack 은 PATCH 뒤 Pending 을 읽습니다. 받아들였지만(202 등) 아직 안 보이면 settingsPoll 간격으로 다시 읽습니다 (GET 만, 다시 쓰지 않음).
func (h *setHost) readBack(c *Client, p *hostPlan) (pend map[string]string, err error) {
	for i := 0; ; i++ {
		var b []byte
		if _, b, err = readSettings(c, p.Path); err == nil {
			pend, err = parseAttrs(b)
		}
		seen := err == nil
		for _, it := range p.Items {
			seen = seen && pend[it.Attr] == it.Value
		}
		if st, _ := errStatus(err); seen || i >= settingsPolls || (err != nil && st == StatusAuthFail) {
			return pend, err
		}
		time.Sleep(settingsPoll)
	}
}
