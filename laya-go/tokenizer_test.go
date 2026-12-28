package main

import (
	"os"
	"testing"
)

func TestBPETokenizerMatchesPython(t *testing.T) {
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
	cases := []struct {
		text    string
		wantLen int
		prefix  []int64
	}{
		{
			text:    "choice question: 인시던트 상세 내용을 읽고 가장 알맞은 기준표 후보 번호 하나를 선택하세요.",
			wantLen: 28,
			prefix:  []int64{6241, 2872, 235292, 30743, 236569, 240080, 236859, 230268, 196582, 236392},
		},
		{
			text:    " 서버운영 / OS 재설치 / OO 등 N대 OS 재설치",
			wantLen: 18,
			prefix:  []int64{55154, 238364, 238138, 237759, 1148, 14837, 90869, 238551, 237924, 1148},
		},
		{
			text:    "가상 서버 web01 등 12대 Rocky 8.10 OS 재설치 요청드립니다.",
			wantLen: 27,
			prefix:  []int64{23248, 237047, 55154, 238364, 2744, 235276, 235274, 73143, 235248, 235274},
		},
	}
	for _, tc := range cases {
		got := tok.Encode(tc.text)
		if len(got) != tc.wantLen {
			t.Errorf("Encode(%q): len=%d want=%d got=%v", tc.text, len(got), tc.wantLen, got)
			continue
		}
		for i, w := range tc.prefix {
			if got[i] != w {
				t.Errorf("Encode(%q)[%d]: got=%d want=%d (full=%v)", tc.text, i, got[i], w, got)
				break
			}
		}
	}
}
