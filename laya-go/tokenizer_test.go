package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func loadTestTokenizer(t *testing.T) *BPETokenizer {
	t.Helper()
	tokPath := os.Getenv("LAYA_TOKENIZER_JSON")
	if tokPath == "" {
		tokPath = "/home/antigravity/laya-rhel8-build/pkg/models/multilingual/tokenizer/tokenizer.json"
	}
	if _, err := os.Stat(tokPath); err != nil {
		t.Skipf("tokenizer.json not present at %s", tokPath)
	}
	tok, err := LoadBPETokenizer(tokPath)
	if err != nil {
		t.Fatalf("LoadBPETokenizer: %v", err)
	}
	return tok
}

func TestBPETokenizerExactParity(t *testing.T) {
	tok := loadTestTokenizer(t)

	cases := []struct {
		text string
		want []int64
	}{
		{
			"가상 서버 web01 등 12대, Rocky 8.10 재설치 부탁드립니다.",
			[]int64{23248, 237047, 55154, 238364, 2744, 235276, 235274, 73143, 235248, 235274, 235284, 236800, 235269, 45235, 235248, 235321, 235265, 235274, 235276, 90869, 238551, 237924, 43761, 243019, 237135, 239837, 12957, 235265},
		},
		{
			"안녕하세요.\n\n가상 서버  web01\t등 12대\n감사합니다.",
			[]int64{70685, 243415, 204551, 235265, 109, 23248, 237047, 55154, 238364, 235248, 2744, 235276, 235274, 226, 238650, 235248, 235274, 235284, 236800, 108, 99091, 236417, 43395, 235265},
		},
		{
			"   앞공백  중간  두칸   뒤공백   ",
			[]int64{235248, 235248, 192757, 237495, 239506, 235248, 47250, 238264, 235248, 93828, 243157, 235248, 235248, 212174, 237495, 239506, 235248, 235248, 235248},
		},
		{
			"LDAP 계정 변경 요청\t탭포함\n줄바꿈 <mask> 태그포함",
			[]int64{139984, 74715, 236864, 170116, 227038, 226, 245434, 238199, 238467, 108, 184434, 238131, 242772, 4, 143401, 236671, 238199, 238467},
		},
		{
			"방화벽 10.1.2.3 -> 10.2.3.4 443/tcp (inbound/outbound) [긴급]",
			[]int64{51806, 236817, 241271, 235248, 235274, 235276, 235265, 235274, 235265, 235284, 235265, 235304, 3978, 235248, 235274, 235276, 235265, 235284, 235265, 235304, 235265, 235310, 235248, 235310, 235310, 235304, 235283, 40728, 591, 198616, 235283, 213386, 235275, 892, 241615, 240115, 235307},
		},
		{
			"CPU 95% 알람 / /var/log 정리 & 서비스 재기동 (nginx, php-fpm)",
			[]int64{22638, 235248, 235315, 235308, 235358, 78183, 238912, 1148, 1148, 1155, 235283, 937, 35467, 236432, 724, 206586, 90869, 236386, 237358, 591, 96500, 235269, 50851, 235290, 213549, 235275},
		},
		{
			"① 항목 점검 · 「보안」 ‘패치’ 완료 — 100%",
			[]int64{90853, 122201, 238743, 131901, 239740, 5109, 23927, 237036, 238179, 235580, 3031, 239460, 237924, 235349, 123248, 239077, 2062, 235248, 235274, 235276, 235276, 235358},
		},
		{
			"표 테스트<table><tr><td>값1</td></tr></table>\t\t탭두개",
			[]int64{100280, 108214, 50691, 169, 174, 176, 147342, 235274, 184, 182, 177, 255969, 235248, 245434, 238928, 237936},
		},
		{
			"unknown emoji 😀 end",
			[]int64{12417, 52810, 79937, 1580},
		},
	}

	for _, tc := range cases {
		got := tok.Encode(tc.text)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Encode(%q):\n  got =%v\n  want=%v", tc.text, got, tc.want)
		}
	}
}

func TestBuildChoiceSequenceExactParity(t *testing.T) {
	tok := loadTestTokenizer(t)
	refSeqPath := "/home/antigravity/laya-rhel8-build/ref_seq.json"
	data, err := os.ReadFile(refSeqPath)
	if err != nil {
		t.Skipf("ref_seq.json not present: %v", err)
	}
	var want struct {
		IDs     []int64 `json:"ids"`
		Markers []int64 `json:"markers"`
	}
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatalf("unmarshal ref_seq.json: %v", err)
	}
	keys := []string{"0", "1", "2", "3", "4", "5", "-1"}
	descs := []string{
		"서버운영 / OS 재설치 / OO 등 N대 OS 재설치",
		"서버운영 / OS 패치 / OO 서버 OS 보안 패치",
		"계정관리 / 권한 변경 / OO 계정 권한 변경",
		"네트워크 / 방화벽 오픈 / OO 방화벽 정책 추가",
		"스토리지 / 볼륨 증설 / OO 볼륨 용량 증설",
		"백업복구 / 파일 복구 / OO 백업 데이터 복구",
		"해당 없음 (후보에 맞는 항목 없음)",
	}
	seq := BuildChoiceSequence(
		tok,
		"가상 서버 web01 등 12대, Rocky 8.10 재설치 부탁드립니다.",
		"인시던트 상세 내용을 읽고 가장 알맞은 기준표 후보 번호 하나를 선택하세요.",
		keys, descs, 1024, 256,
	)
	if !reflect.DeepEqual(seq.InputIDs, want.IDs) {
		t.Errorf("InputIDs mismatch:\n  got len=%d %v\n  want len=%d %v", len(seq.InputIDs), seq.InputIDs, len(want.IDs), want.IDs)
	}
	if !reflect.DeepEqual(seq.MarkerPos, want.Markers) {
		t.Errorf("MarkerPos mismatch:\n  got =%v\n  want=%v", seq.MarkerPos, want.Markers)
	}
}

func TestOrderedCriteriaPreservesOrder(t *testing.T) {
	raw := `{"model":"laya","state":"s","questions":{"pick":{"type":"choice","instructions":"i","criteria":{"5":"five","1":"one","0":"zero","-1":"none"}},"arr":{"type":"choice","instructions":"i","criteria":["z","a","m"]}}}`
	var req SystemOneRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(req.Questions) != 2 {
		t.Fatalf("expected 2 questions, got %d", len(req.Questions))
	}
	wantKeys := []string{"5", "1", "0", "-1"}
	for i, wk := range wantKeys {
		if req.Questions[0].Criteria[i].Key != wk {
			t.Errorf("pick[%d].Key = %q, want %q", i, req.Questions[0].Criteria[i].Key, wk)
		}
	}
	wantArr := []string{"z", "a", "m"}
	for i, wk := range wantArr {
		if req.Questions[1].Criteria[i].Key != wk || req.Questions[1].Criteria[i].Desc != "" {
			t.Errorf("arr[%d] = %+v, want {%q, \"\"}", i, req.Questions[1].Criteria[i], wk)
		}
	}
}
