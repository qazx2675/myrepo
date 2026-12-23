package main

import (
	"reflect"
	"testing"
)

func kinds(s []Slot) []SlotKind {
	var k []SlotKind
	for _, x := range s {
		k = append(k, x.Kind)
	}
	return k
}

func TestSplitTemplate(t *testing.T) {
	tests := []struct {
		tpl     string
		want    []SlotKind
		markers []string
	}{
		{"OO 등 OO대 OO인프라 OS재설치 (OO)", []SlotKind{"target", "count", "infra", "paren"}, []string{"OO", "OO", "OO", "OO"}},
		{"BOOT 설정 OO대", []SlotKind{"count"}, []string{"OO"}},
		{"OO대상 점검", []SlotKind{"other"}, []string{"OO"}},
		{"ㅇㅇ 등 ㅇㅇ대 ○○인프라 (○○)", []SlotKind{"target", "count", "infra", "paren"}, []string{"ㅇㅇ", "ㅇㅇ", "○○", "○○"}},
		{"설정 OO", []SlotKind{"other"}, []string{"OO"}},
		{"OO 재설치", []SlotKind{"target"}, []string{"OO"}},
		{"서버 OO대를 점검", []SlotKind{"count"}, []string{"OO"}},
		{"OO대비 점검", []SlotKind{"other"}, []string{"OO"}},
		{"O 한 글자 점검", nil, nil},
		{"OO1 OO2 점검", nil, nil},
		{"점검 (OO 포함)", []SlotKind{"paren"}, []string{"OO"}},
		{"OOO대 점검", []SlotKind{"count"}, []string{"OOO"}},
		{"마커 없음", nil, nil},
		{"Rocky O.O 재설치", []SlotKind{"version"}, []string{"O.O"}},
		{"버전 O.O.O 적용", []SlotKind{"version"}, []string{"O.O.O"}},
		{"OO.OO 적용", []SlotKind{"version"}, []string{"OO.OO"}},
		{"○.○ 적용", []SlotKind{"version"}, []string{"○.○"}},
		{"Rocky vO.O 재설치", []SlotKind{"version"}, []string{"O.O"}},
		{"점검 (O.O)", []SlotKind{"version"}, []string{"O.O"}},
		{"O.O대 점검", []SlotKind{"version"}, []string{"O.O"}},
		{"OO. 점검", []SlotKind{"target"}, []string{"OO"}},
		{"I/O 점검 OS 점검", nil, nil},
		{"OO 인프라 OO 서버 OS 패치(OO대 O.O -> O.O)", []SlotKind{"infra", "target", "count", "version", "version"}, []string{"OO", "OO", "OO", "O.O", "O.O"}},
		{"인프라 OO 서버 OS 패치(OO대)", []SlotKind{"target", "count"}, []string{"OO", "OO"}},
		{"OO인프라 OO서버를 점검", []SlotKind{"infra", "target"}, []string{"OO", "OO"}},
		{"설정 OO 서버실 점검", []SlotKind{"other"}, []string{"OO"}},
		{"점검 (OO 서버)", []SlotKind{"paren"}, []string{"OO"}},
		{"OO 등 OO대 OO서버 재설치", []SlotKind{"target", "count", "other"}, []string{"OO", "OO", "OO"}},
		{"OO 등 OO대 OS재설치 (OO.OO)", []SlotKind{"target", "count", "version"}, []string{"OO", "OO", "OO.OO"}},
	}
	for _, tc := range tests {
		t.Run(tc.tpl, func(t *testing.T) {
			parts, slots := SplitTemplate(tc.tpl)
			if len(parts) != len(slots)+1 {
				t.Fatalf("parts %d slots %d", len(parts), len(slots))
			}
			if !reflect.DeepEqual(kinds(slots), tc.want) {
				t.Errorf("kinds got %v want %v", kinds(slots), tc.want)
			}
			var m []string
			for _, s := range slots {
				m = append(m, s.Marker)
			}
			if !reflect.DeepEqual(m, tc.markers) {
				t.Errorf("markers got %v want %v", m, tc.markers)
			}
		})
	}
}

func TestExtractValues(t *testing.T) {
	_, slots := SplitTemplate("OO 등 OO대 OO인프라 OS재설치 (OO)")
	tests := []struct {
		work string
		want []string // target, count, infra, paren
	}{
		{"web01 등 12대 Rocky 8.10 재설치 완료", []string{"web01", "12", "", "Rocky 8.10"}},
		{"web01, web02 재설치 완료", []string{"web01", "2", "", ""}},
		{"web01 등 재설치 완료", []string{"web01", "", "", ""}},
		{"12대 중 3대 재설치 완료", []string{"", "", "", ""}},
		{"rocky8 재설치 완료", []string{"", "", "", "rocky8"}},
		{"10.0.0.5 점검 완료", []string{"10.0.0.5", "1", "", ""}},
		{"db03 교체 완료 (메모리)", []string{"db03", "1", "", "메모리"}},
		// 직접 추가한 경우
		{"web01~web12 재설치 완료", []string{"web01", "", "", ""}},
		{"web01 ~ web12 재설치 완료", []string{"web01", "", "", ""}},
		{"web01-web12 재설치 완료", []string{"web01", "", "", ""}},
		{"web01~web12 12대 재설치 완료", []string{"web01", "12", "", ""}},
		{"web01 외 2대 재설치 완료", []string{"web01", "", "", ""}},
		{"Rocky 8.10 3대 재설치 완료", []string{"", "3", "", "Rocky 8.10"}},
		{"Rocky 8대 재설치 완료", []string{"", "", "", "Rocky 8"}},
		{"ubuntu 22.04 web01 3대 재설치", []string{"web01", "", "", "ubuntu 22.04"}},
		{"2대상 점검 완료", []string{"", "", "", ""}},
		{"2대상 web01 점검 완료", []string{"web01", "1", "", ""}},
		{"3대 점검, 3대 재기동 완료", []string{"", "3", "", ""}},
		{"web-01 교체 완료", []string{"web-01", "1", "", ""}},
		{"gpu-node-12 교체 완료", []string{"gpu-node-12", "1", "", ""}},
		{"REQ-1001 건 web01 교체 완료", []string{"web01", "1", "", ""}},
		{"REQ-1001 건 처리 완료", []string{"", "", "", ""}},
		{"web01 점검 후 web01 재기동 완료", []string{"web01", "1", "", ""}},
		{"web01, web02 등 12대 재설치", []string{"web01", "12", "", ""}},
		{"web01, web02 3대 재설치", []string{"web01", "", "", ""}},
		{"서버 등록 완료", []string{"", "", "", ""}},
		{"ens192 설정 변경 완료", []string{"", "", "", ""}},
		{"raid10 구성 완료 x86 서버", []string{"", "", "", ""}},
		{"Rocky 8.10 → 9.4 업그레이드 완료", []string{"", "", "", ""}},
		{"256.1.1.1 점검 완료", []string{"", "", "", ""}},
		{"", []string{"", "", "", ""}},
	}
	for _, tc := range tests {
		t.Run(tc.work, func(t *testing.T) {
			got := ExtractValues(tc.work, slots)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestExtractValuesLength(t *testing.T) {
	if got := ExtractValues("web01 점검", nil); len(got) != 0 {
		t.Errorf("슬롯이 없으면 빈 값: %v", got)
	}
}

func TestRender(t *testing.T) {
	parts, slots := SplitTemplate("OO 등 OO대 OO인프라 OS재설치 (OO)")
	tests := []struct {
		name   string
		values []string
		want   string
	}{
		{"전부", []string{"web01", "12", "", "Rocky 8.10"}, "web01 등 12대 OO인프라 OS재설치 (Rocky 8.10)"},
		{"인프라는 값이 있어도 마커", []string{"web01", "12", "Z", "Rocky 8.10"}, "web01 등 12대 OO인프라 OS재설치 (Rocky 8.10)"},
		{"빈 값은 마커", []string{"", "", "", ""}, "OO 등 OO대 OO인프라 OS재설치 (OO)"},
		{"값이 모자라면 마커", []string{"web01"}, "web01 등 OO대 OO인프라 OS재설치 (OO)"},
	}
	for _, tc := range tests {
		if got := Render(parts, slots, tc.values); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
	p2, s2 := SplitTemplate("ㅇㅇ대 ○○ 점검")
	if got := Render(p2, s2, nil); got != "ㅇㅇ대 ○○ 점검" {
		t.Errorf("마커 보존: %q", got)
	}
	if got := Render(p2, s2, []string{"3", "x"}); got != "3대 x 점검" {
		t.Errorf("got %q", got)
	}
}

func TestExtractHostAndOSNames(t *testing.T) {
	_, slots := SplitTemplate("OO 등 OO대 OO인프라 OS재설치 (OO)")
	for work, want := range map[string][]string{
		"web1 재설치 완료":                         {"web1", "1", "", ""},
		"WEB01/WEB02 Rocky Linux 8.10 재설치 완료": {"WEB01", "2", "", "Rocky Linux 8.10"},
		"eth0 설정 후 node-3 재기동 완료":             {"node-3", "1", "", ""},
		"db03 disk2 교체 완료":                    {"db03", "1", "", ""},
		"a01 디스크 교체 완료":                       {"a01", "1", "", ""},
	} {
		if got := ExtractValues(work, slots); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q, 기대 %q", work, got, want)
		}
	}
}

func TestSplitTemplateDotParts(t *testing.T) {
	parts, slots := SplitTemplate("Rocky vO.O 재설치")
	if len(slots) != 1 || parts[0] != "Rocky v" || parts[1] != " 재설치" {
		t.Errorf("v 는 본문에 남는다: %q %v", parts, slots)
	}
	parts, slots = SplitTemplate("패치 OO.")
	if len(slots) != 1 || slots[0].Marker != "OO" || parts[1] != "." {
		t.Errorf("끝 점은 문장의 점: %q %v", parts, slots)
	}
	if _, s := SplitTemplate("OO 등 재설치"); !s[0].Etc {
		t.Error("등이 이어지면 Etc")
	}
	if _, s := SplitTemplate("OO 재설치"); s[0].Etc {
		t.Error("Etc 아님")
	}
}

func TestExtractDetail(t *testing.T) {
	_, slots := SplitTemplate("OO 등 OO대 OO인프라 OS재설치 (OO) vO.O")
	_, noEtc := SplitTemplate("OO 재설치 OO.OO")
	tests := []struct {
		name   string
		detail string
		slots  []Slot
		want   []string
	}{
		{"호스트 하나", "안녕하세요.\nweb01 서버 재설치 요청드립니다.\n감사합니다.", slots, []string{"web01", "1", "", "", ""}},
		{"호스트 둘 등 있음", "web01, web02 재설치", slots, []string{"web01", "2", "", "", ""}},
		{"호스트 둘 등 없음", "web01, web02 재설치", noEtc, []string{"", ""}},
		{"외도 허용", "web01 외 web02 재설치", func() []Slot { _, s := SplitTemplate("OO 외 OO.OO"); return s }(), []string{"web01", ""}},
		{"버전 하나", "Rocky 8.10 재설치", slots, []string{"", "", "", "Rocky 8.10", "8.10"}},
		{"버전 두개", "Rocky 8.8 → 8.10 업그레이드", slots, []string{"", "", "", "", ""}},
		{"에서", "8.8에서 8.10 으로", noEtc, []string{"", ""}},
		{"IP는 버전 아님", "10.0.0.5 점검", noEtc, []string{"10.0.0.5", ""}},
		{"날짜 연도", "2026.12.18 에 작업", noEtc, []string{"", ""}},
		{"날짜 단어", "12.18 까지 처리 부탁", noEtc, []string{"", ""}},
		{"시각", "10.30시 작업", noEtc, []string{"", ""}},
		{"자리수 달라도", "패치 4.18.0 적용", noEtc, []string{"", "4.18.0"}},
		{"괄호 잡담", "web01 점검 (긴급)", slots, []string{"web01", "1", "", "", ""}},
		{"괄호 내선", "web01 점검 (내선 1234)", slots, []string{"web01", "1", "", "", ""}},
		{"괄호 OS", "web01 (Rocky 8.10) 점검", slots, []string{"web01", "1", "", "Rocky 8.10", "8.10"}},
		{"이메일은 호스트 아님", "문의 user01@corp.example.com web01 점검", slots, []string{"web01", "1", "", "", ""}},
		{"인시던트번호는 호스트 아님", "REQ1112222 관련 web01 서버 재기동 요청", slots, []string{"web01", "1", "", "", ""}},
		{"인시던트번호만", "REQ1112222 관련 요청", slots, []string{"", "", "", "", ""}},
		{"한글이 붙은 번호", "REQ1112222건 REQ1112223의 web03 점검", slots, []string{"web03", "1", "", "", ""}},
		{"하이픈 번호", "REQ-1001 건 web01 교체", slots, []string{"web01", "1", "", "", ""}},
		{"인프라는 늘 빈 값", "web01 인프라 점검", slots, []string{"web01", "1", "", "", ""}},
		{"빈 글", "", slots, []string{"", "", "", "", ""}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractDetail(tc.detail, tc.slots); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestExtractValuesKeepsVersionEmpty(t *testing.T) {
	_, slots := SplitTemplate("Rocky O.O")
	if got := ExtractValues("Rocky 8.10", slots); got[0] != "" {
		t.Errorf("옛 함수는 버전을 채우지 않는다: %q", got)
	}
}

// 띄어 쓴 "OO 인프라" 에 서버명이 들어가고 "OO 서버" 가 비던 문제
func TestFillInfraServer(t *testing.T) {
	const tpl = "OO 인프라 OO 서버 OS 패치(OO대 O.O -> O.O)"
	for detail, want := range map[string]string{
		"web01 서버 OS 패치 요청드립니다.":        "OO 인프라 web01 서버 OS 패치(1대 O.O -> O.O)",
		"web01, web02 서버 OS 패치 요청드립니다.": "OO 인프라 OO 서버 OS 패치(2대 O.O -> O.O)",
	} {
		if got := fillSlots(detail, tpl).Text; got != want {
			t.Errorf("%s: got %q want %q", detail, got, want)
		}
	}
}
