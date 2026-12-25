package main

import (
	"flag"
	"os"
	"strings"
	"testing"
)

func TestUsageOptionTable(t *testing.T) {
	txt := buildUsageText("goscp")
	if !strings.Contains(txt, "[옵션 표]") {
		t.Fatalf("-h 출력에 [옵션 표] 헤더가 없음:\n%s", txt)
	}
	if strings.Contains(txt, "[옵션 상세]") {
		t.Fatalf("-h 기본 출력은 간결한 옵션 표여야 함:\n%s", txt)
	}
	for _, d := range optionDocs {
		if !strings.Contains(txt, "-"+d.flag) {
			t.Errorf("-h 옵션 표에 -%s 누락", d.flag)
		}
		if !strings.Contains(txt, d.def) {
			t.Errorf("-h 옵션 표에 -%s 기본값(%s) 누락", d.flag, d.def)
		}
	}

	// main.go 의 실제 CLI 플래그가 optionDocs 에서 빠지지 않았는지 검증
	fs := flag.NewFlagSet("goscp", flag.ContinueOnError)
	fs.String("w", "", "")
	fs.Bool("r", false, "")
	fs.String("u", "root", "")
	fs.String("p", "", "")
	fs.Bool("askpass", false, "")
	fs.String("i", "", "")
	fs.String("P", "22", "")
	fs.Int("c", defaultConcurrency, "")
	fs.Int("cf", 0, "")
	fs.Int("t", 15, "")
	fs.String("J", "", "")
	fs.Bool("mkdir", false, "")
	fs.Bool("no-bak", false, "")
	fs.Bool("allow-empty", false, "")
	fs.Bool("b", false, "")
	fs.Bool("m", false, "")
	fs.Bool("pm", false, "")
	fs.Bool("script", false, "")
	fs.Bool("dnlgjawkrdjqghkrdls", false, "")

	docMap := map[string]bool{}
	for _, d := range optionDocs {
		docMap[d.flag] = true
	}
	fs.VisitAll(func(f *flag.Flag) {
		if !docMap[f.Name] {
			t.Errorf("CLI 플래그 -%s 가 optionDocs(옵션 표)에 누락됨", f.Name)
		}
	})
}

func TestHelpExampleAllOptions(t *testing.T) {
	cwd, _ := os.Getwd()
	before, _ := os.ReadDir(".")
	ex := helpExamples()
	for _, d := range optionDocs {
		if len(ex[d.flag]) == 0 {
			t.Errorf("-%s: 예시가 정의되지 않음", d.flag)
			continue
		}
		text := helpExampleText("goscp", d, false)
		if !strings.Contains(text, "사용법:") || !strings.Contains(text, "출력결과:") {
			t.Errorf("-%s: 사용법/출력결과 없음:\n%s", d.flag, text)
		}
		if strings.Contains(text, "\033") {
			t.Errorf("-%s: 색상 끔인데 이스케이프 코드가 있음", d.flag)
		}
		out := text[strings.LastIndex(text, "출력결과:")+len("출력결과:"):]
		if strings.TrimSpace(out) == "" {
			t.Errorf("-%s: 출력결과가 비어 있음", d.flag)
		}
	}

	// scp 단일 모드 주제도 정상 출력되어야 함
	scpDoc, ok := findOptionDoc("scp")
	if !ok {
		t.Fatalf("scp 주제를 찾지 못함")
	}
	scpTxt := helpExampleText("goscp", scpDoc, false)
	if !strings.Contains(scpTxt, "svr1:/root") || !strings.Contains(scpTxt, "사용법:") {
		t.Errorf("scp 예시 누락:\n%s", scpTxt)
	}

	if now, _ := os.Getwd(); now != cwd {
		t.Errorf("작업 폴더가 바뀜: %s -> %s", cwd, now)
	}
	if after, _ := os.ReadDir("."); len(after) != len(before) {
		t.Errorf("예시 실행 후 현재 폴더 파일 수가 바뀜: %d -> %d", len(before), len(after))
	}
}

func TestHelpExampleBunchAndScript(t *testing.T) {
	d, _ := findOptionDoc("b")
	text := helpExampleText("goscp", d, false)
	for _, want := range []string{"svr[1-5]", "svr[6-10]", "(백업 app.conf.261225_0920.bak)", "접속불가 (Timeout/Refused/인증실패)", "작업 요약", exampleHostFile + sufResOff} {
		if !strings.Contains(text, want) {
			t.Errorf("-b 예시에 %q 없음:\n%s", want, text)
		}
	}

	d, _ = findOptionDoc("-script")
	st := helpExampleText("goscp", d, false)
	if strings.Contains(st[strings.Index(st, "출력결과:"):], "작업 요약") {
		t.Errorf("-script 예시에 작업 요약이 있음")
	}

	d, _ = findOptionDoc("c")
	ct := helpExampleText("goscp", d, false)
	if !strings.Contains(ct, "[안전장치]") || !strings.Contains(ct, "10대로 자동 제한") {
		t.Errorf("-c 예시에 용량 안전장치 제한 안내가 없음:\n%s", ct)
	}
}

func TestHelpExampleArgsAndHighlight(t *testing.T) {
	for _, a := range []string{"-h", "-help", "--help"} {
		if !isHelpArg(a) {
			t.Errorf("%q isHelpArg false", a)
		}
	}
	for _, a := range []string{"-b", "b", "--b", "-dnlgjawkrdjqghkrdls", "mkdir", "scp"} {
		if _, ok := findOptionDoc(a); !ok {
			t.Errorf("%q 를 옵션으로 인식하지 못함", a)
		}
	}
	if code := runHelpExamples("goscp", []string{"-xyz"}); code != 1 {
		t.Errorf("모르는 옵션 종료코드 = %d, want 1", code)
	}
	if code := runHelpExamples("goscp", []string{"-b", "-xyz"}); code != 1 {
		t.Errorf("모르는 옵션이 섞인 경우 종료코드 = %d, want 1", code)
	}
	if code := runCLI([]string{"goscp", "-h"}); code != 0 {
		t.Errorf("goscp -h 종료코드 = %d, want 0", code)
	}
	if code := runCLI([]string{"goscp", "-h", "-b", "r"}); code != 0 {
		t.Errorf("goscp -h -b r 종료코드 = %d, want 0", code)
	}

	d, _ := findOptionDoc("P")
	got := usageLine("goscp", []string{"-w", "hostnamefile", "-P", "2222", "./app.conf", "/tmp/app.conf"}, d, true)
	want := "goscp -w hostnamefile " + colorHelpOpt + "-P 2222" + colorReset + " ./app.conf /tmp/app.conf"
	if got != want {
		t.Errorf("usageLine = %q, want %q", got, want)
	}
	if gotPlain := usageLine("goscp", []string{"-w", "f", "-P", "2222"}, d, false); gotPlain != "goscp -w f -P 2222" {
		t.Errorf("색상 끔 usageLine = %q", gotPlain)
	}
}
