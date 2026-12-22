package main

import (
	"flag"
	"fmt"
	"os"
)

const version = "0.1.0"

func main() {
	runSh := flag.String("run-sh", "", "run.sh 경로")
	runTxt := flag.String("run-txt", "", "run.txt 경로")
	dir := flag.String("dir", "", "체크 스크립트 폴더")
	list := flag.Bool("list", false, "목록만 출력")
	result := flag.String("result", "", "서버 한 대의 실행 결과 파일")
	ver := flag.Bool("version", false, "버전 출력")
	flag.Parse()
	if *ver {
		fmt.Println("chkscan " + version)
		return
	}
	for _, c := range []struct{ val, name, what string }{
		{*runSh, "RUN_SH", "run.sh 파일"},
		{*runTxt, "RUN_TXT", "run.txt 파일"},
		{*dir, "SCRIPT_DIR", "체크 스크립트 폴더"},
	} {
		if c.val == "" {
			fmt.Fprintf(os.Stderr, "오류: %s 가 비어 있습니다. chkscan.sh 의 %s 변수에 %s 경로를 적으세요.\n", c.name, c.name, c.what)
			os.Exit(2)
		}
		if _, err := os.Stat(c.val); err != nil {
			fmt.Fprintf(os.Stderr, "오류: %s 경로가 없습니다 (%s). chkscan.sh 의 %s 변수를 확인하세요.\n", c.name, c.val, c.name)
			os.Exit(2)
		}
	}
	if *list || *result != "" {
		items, err := Load(*runSh, *runTxt, *dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "오류:", err)
			os.Exit(2)
		}
		if *result != "" {
			b, err := os.ReadFile(*result)
			if err == nil {
				var tsv string
				if tsv, err = ResultText(DecodeText(b), items); err == nil {
					fmt.Print(tsv)
					return
				}
			}
			fmt.Fprintln(os.Stderr, "오류:", err)
			os.Exit(2)
		}
		for _, it := range items {
			for _, l := range SummaryLines(it) {
				fmt.Println(l)
			}
		}
		return
	}
	entries, err := LoadList(*runTxt, *dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(2)
	}
	for _, e := range entries {
		if e.Err != "" {
			fmt.Printf("%d %s  [%s]\n", e.No, e.Name, e.Err)
		} else {
			fmt.Printf("%d %s\n", e.No, e.Name)
		}
	}
}
