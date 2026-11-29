package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const colorHelpOpt = "\033[1;35m"

func isHelpArg(a string) bool {
	switch a {
	case "-h", "-help", "--h", "--help":
		return true
	}
	return false
}

func findOptionDoc(name string) (optionDoc, bool) {
	name = strings.TrimPrefix(strings.TrimPrefix(name, "-"), "-")
	for _, d := range optionDocs {
		if d.flag == name {
			return d, true
		}
	}
	return optionDoc{}, false
}

func runHelpExamples(args []string) int {
	var docs []optionDoc
	for _, a := range args {
		d, ok := findOptionDoc(a)
		if !ok {
			var names []string
			for _, d := range optionDocs {
				names = append(names, "-"+d.flag)
			}
			fmt.Fprintf(os.Stderr, "알 수 없는 옵션입니다: %s\n", a)
			fmt.Fprintf(os.Stderr, "사용 가능한 옵션: %s\n", strings.Join(names, " "))
			return 1
		}
		docs = append(docs, d)
	}
	color := isCharDevice(os.Stdout)
	for i, d := range docs {
		if i > 0 {
			fmt.Println("\n" + strings.Repeat("=", 60) + "\n")
		}
		fmt.Print(helpExampleText(d, color))
	}
	return 0
}

func helpExampleText(d optionDoc, color bool) string {
	name := filepath.Base(os.Args[0])
	var b strings.Builder
	label := "-" + d.flag
	if d.arg != "" {
		label += " " + d.arg
	}
	b.WriteString(label + "\n")
	b.WriteString("    " + d.summary + "\n")
	for _, line := range d.detail {
		b.WriteString("    " + line + "\n")
	}
	if ex, ok := helpExampleMap(name)[d.flag]; ok {
		b.WriteString("\n사용 예:\n  " + ex.usage + "\n")
		if ex.output != "" {
			b.WriteString("\n출력 예시:\n" + ex.output + "\n")
		}
	}
	return b.String()
}

type helpExample struct {
	usage  string
	output string
}

func helpExampleMap(name string) map[string]helpExample {
	hi := func(opt string) string {
		if isCharDevice(os.Stdout) {
			return colorHelpOpt + opt + colorReset
		}
		return opt
	}
	return map[string]helpExample{
		"w": {
			usage: fmt.Sprintf("%s %s ./app.conf /etc/myapp/app.conf", name, hi("-w hosts.txt")),
			output: "svr1: 완료 -> /etc/myapp/app.conf (1.2KB, sha256:9f86d081884c) (.bak 백업)\n" +
				"svr2: 완료 -> /etc/myapp/app.conf (1.2KB, sha256:9f86d081884c) (.bak 백업)",
		},
		"r": {
			usage: fmt.Sprintf("%s -w hosts.txt %s ./pkg_dir /opt/pkg_dir", name, hi("-r")),
			output: "svr1: 완료 -> /opt/pkg_dir (파일 4개, 12.40MB)",
		},
		"P": {
			usage: fmt.Sprintf("%s -w hosts.txt %s ./app.conf /tmp/app.conf", name, hi("-P 2222")),
			output: "svr1: 완료 -> /tmp/app.conf (1.2KB, sha256:9f86d081884c)",
		},
		"p": {
			usage: fmt.Sprintf("%s -w hosts.txt %s ./app.conf /tmp/app.conf", name, hi("-p '비밀번호'")),
			output: "(SSH 키 인증을 먼저 시도하고, 키 인증이 실패한 호스트만 비밀번호로 접속합니다.)",
		},
		"b": {
			usage: fmt.Sprintf("%s -w hosts.txt %s ./app.conf /etc/myapp/app.conf", name, hi("-b")),
			output: "--------------------\nsvr[1-10]\n--------------------\n완료 -> /etc/myapp/app.conf (1.2KB, sha256:9f86d081884c)",
		},
		"cf": {
			usage: fmt.Sprintf("%s -w hosts.txt %s ./driver.iso /tmp/driver.iso", name, hi("-cf 20")),
			output: "(500MB 이상 파일의 기본 제한 3대를 무시하고 20대 병렬 전송)",
		},
		"mkdir": {
			usage: fmt.Sprintf("%s -w hosts.txt %s ./app.conf /opt/newdir/app.conf", name, hi("-mkdir")),
			output: "svr1: 완료 -> /opt/newdir/app.conf (1.2KB, sha256:9f86d081884c)",
		},
	}
}
