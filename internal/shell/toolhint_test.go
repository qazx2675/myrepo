package shell

import (
	"os"
	"strings"
	"testing"

	"gosh/internal/width"
)

// 새 도구를 넣고 안내를 빠뜨리면 실패한다.
func TestToolHintsCoverBundledTools(t *testing.T) {
	ents, err := os.ReadDir("../../dist/gosh/bin")
	if err != nil || len(ents) == 0 {
		t.Fatalf("dist/gosh/bin 을 읽지 못함: %v", err)
	}
	// mnc 는 설치할 때 만드는 링크라 dist 에 없다
	names := []string{"hl", "lk", "ghist", "ipinfo", "unzi", "mnc"}
	for _, e := range ents {
		switch e.Name() {
		case "gosh", "toolhub": // 셸 자체, mn 이 부르는 실행 파일
			continue
		}
		names = append(names, e.Name())
	}
	for _, n := range names {
		if h, ok := toolHints[n]; !ok || h.usage == "" || h.first == "" {
			t.Errorf("%s: toolhint.go 에 안내가 없음", n)
		}
	}
}

func TestHintInline(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"ipinfo", " [호스트... 또는 -w 호스트파일]"},
		{"ipinfo -w", " [호스트파일]"},
		{"ipinfo -w ", "[호스트파일]"},
		{"ipinfo -w hosts", ""},
		{"gossh", " [-w 호스트파일]"},
		{"gossh -w hosts.txt ", `["명령"]`},
		{"goscp -w h ", "[로컬파일 원격경로]"},
		{"unzi a.tar.gz -C ", "[폴더]"},
		{"ghist -l", " [낱말]"},
		{"mn -r", " [도구]"},
		{"mn", " " + hintTUIInline},
		{"cmdpick ", hintTUIInline},
		{"fastfind", " ['검색어']"},
		{"fastfind -C ", "[N]"},
		{"fastfind daemon", " [옵션]"},
		{"fastfind daemon -roots ", "[폴더,폴더]"},
		{"kspart", " " + hintTUIInline},
		{"kspart hosts", ""},
		{"ipinf", ""},
		{"ipinfox", ""},
		{"ls ipinfo", ""},
		{"ipinfo a | grep b", ""},
		{`gossh -w h "grep -c `, ""},
		{`gossh -w h "ls -l`, ""},
	} {
		if got := hintInline(c.line); got != c.want {
			t.Errorf("%q: %q, want %q", c.line, got, c.want)
		}
	}
}

func TestHintLines(t *testing.T) {
	plain := func(line string, cols int) string {
		return width.StripANSI(strings.Join(hintLines(line, cols), "\n"))
	}
	for _, c := range []struct {
		line      string
		has, none []string
	}{
		{"ipinfo", []string{"ipinfo 호스트... | -w 호스트파일", "-w 호스트파일"}, nil},
		{"ipinfo -w ", []string{"-w 호스트파일 파일의 호스트 전부 조회"}, []string{"-mac", "ipinfo 호스트"}},
		{"ipinfo -mac ", []string{"-w 호스트파일"}, []string{"-mac"}},
		{"ipinfo -m", []string{"-mac"}, []string{"-all", "-w "}},
		{"mn", []string{hintTUIUsage, "mn 번호"}, []string{"-r"}},
		{"ghist", []string{hintTUIUsage, "ghist -l [낱말]"}, nil},
		{"ghist abc", nil, []string{"-l"}},
		{"cmdpick 'df -h'", nil, []string{"cmdpick"}},
		{"ls", nil, []string{" "}},
		{"fastfind", []string{"색인 먼저: fastfind daemon|index", "-i 대소문자 무시"}, []string{"-roots 폴더,폴더"}},
		{"fastfind daemon ", []string{"-roots 폴더,폴더"}, []string{"-i 대소문자"}},
		{"fastfind reindex ", []string{"-wait"}, []string{"-i 대소문자"}},
		{`gossh -w h "ls -l`, nil, []string{"-lu", "-limit"}},
	} {
		got := plain(c.line, 80)
		for _, h := range c.has {
			if !strings.Contains(got, h) {
				t.Errorf("%q: %q 없음:\n%s", c.line, h, got)
			}
		}
		for _, h := range c.none {
			if strings.Contains(got, h) {
				t.Errorf("%q: %q 있으면 안 됨:\n%s", c.line, h, got)
			}
		}
	}
	for name := range toolHints {
		for _, cols := range []int{10, 40, 80, 200} {
			for _, line := range []string{name, name + " ", name + " -"} {
				ls := hintLines(line, cols)
				if len(ls) > 1+hintMaxRows {
					t.Errorf("%q cols=%d: %d줄", line, cols, len(ls))
				}
				for _, l := range ls {
					if width.String(width.StripANSI(l)) > cols-1 {
						t.Errorf("%q cols=%d 넘침: %q", line, cols, l)
					}
				}
			}
		}
	}
}
