// main.go - command line of cmdpick.
package main

import (
	"fmt"
	"os"
)

const usage = `cmdpick - 명령 결과를 드래그해서 필요한 부분만 출력하는 명령과 반복문을 만듭니다

사용법:
  cmdpick                    화면을 엽니다
  cmdpick '명령'             지금 서버에서 명령을 실행한 결과로 화면을 엽니다
  cmdpick 서버이름 '명령'    그 서버에서 명령을 실행한 결과로 화면을 엽니다
  cmdpick -h, --help         이 도움말을 출력합니다

예:
  cmdpick 'df -h'
  cmdpick node01 'df -h'

공용 기록 파일: 환경 변수 HISTORY_FILE (없으면 실행 파일 옆의 cmdpick_history.tsv)
`

func main() {
	args := os.Args[1:]
	bad := len(args) > 2
	for _, a := range args {
		if a == "-h" || a == "--help" {
			fmt.Print(usage)
			return
		}
		bad = bad || a == ""
	}
	if bad {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	// The screen uses /dev/tty, so standard output has only the selected command.
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cmdpick: 터미널이 없어서 화면을 열 수 없습니다. 터미널에서 직접 실행하십시오")
		os.Exit(1)
	}
	picked, code, err := runTUI(tty, func(a *app) {
		if len(args) == 2 {
			a.target.SetText(args[0])
		}
		if len(args) > 0 {
			a.openCommand(args[len(args)-1])
		}
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "cmdpick:", err)
		os.Exit(1)
	}
	if picked != "" {
		fmt.Println(picked)
	}
	os.Exit(code)
}
