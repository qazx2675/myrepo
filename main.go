// main.go - command line of cmdpick.
package main

import (
	"fmt"
	"os"
)

const usage = `cmdpick - 명령 결과(또는 붙여넣은 글)를 드래그해서 필요한 부분만 뽑는 명령을 만듭니다

사용법:
  cmdpick                    화면을 엽니다 (명령 칸을 비워 두면 결과 칸에 글을 붙여 넣을 수 있습니다)
  cmdpick '명령'             지금 서버에서 명령을 실행한 결과로 화면을 엽니다
  cmdpick -h, --help         이 도움말을 출력합니다

화면에서:
  드래그(또는 방향키+Space)  필요한 글자 선택. Ctrl 누른 채 끌면(또는 A) 떨어진 영역 추가
  ↑↓ / Enter                 후보 고르기 / 고른 명령을 셸 입력줄에 넣고 닫기 (실행은 셸에서 Enter)
  R                          gossh·pdsh 로 보낼 모양(명령 전체를 따옴표 없는 한 단어)으로 넣기, 커서는 맨 앞
  Esc / Q / F2               선택 취소 / 끝 / 한·영

예:
  cmdpick 'df -h'
`

func main() {
	args := os.Args[1:]
	bad := len(args) > 1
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
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cmdpick: 터미널이 없어서 화면을 열 수 없습니다. 터미널에서 직접 실행하십시오")
		os.Exit(1)
	}
	picked, pasted, code, err := runTUI(tty, func(a *app) {
		if len(args) == 1 {
			a.openCommand(args[0])
		}
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "cmdpick:", err)
		os.Exit(1)
	}
	if picked != "" {
		if how, ierr := putOnCommandLine(tty, picked, pasted); ierr != nil {
			// 입력줄에 넣지 못하면 예전처럼 화면에 출력한다 (복사해서 쓰기)
			fmt.Fprintln(os.Stderr, "cmdpick: 셸 입력줄에 넣지 못해 명령을 출력합니다 ("+ierr.Error()+")")
			fmt.Println(picked)
		} else if how != "" {
			fmt.Fprintln(os.Stderr, how)
		}
	}
	os.Exit(code)
}
