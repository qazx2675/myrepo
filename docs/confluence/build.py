#!/usr/bin/env python3
"""gosh 사용 안내를 Confluence 에 올릴 파일로 만든다 (표준 라이브러리만 씀).

  python3 docs/confluence/build.py

만드는 것 (docs/confluence/ 아래):
  gosh-confluence.xhtml          본문(저장 형식). 그림은 첨부 파일 이름으로 연결 → images/ 의 파일을 페이지에 첨부
  images/gosh-NN-*.png           위 본문이 쓰는 그림 (영문 이름, 겹치지 않음)
  gosh-confluence-noimage.xhtml  그림이 안 될 때 쓰는 본문: 그림 자리마다 첨부한 gosh-guide.html 의 번호를 가리킴
  gosh-guide.html                그림까지 한 파일에 든 HTML 안내 (위 두 본문과 같은 번호·그림 번호)

본문은 아래 SECTIONS 하나에서 세 파일을 만들므로 번호가 서로 어긋나지 않는다.
"""
import base64
import html
import os
import re
import shutil
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
SHOW = os.path.join(REPO, "docs", "showcase", "img")
SRC = os.path.join(HERE, "src")
IMG_OUT = os.path.join(HERE, "images")

VERSION = open(os.path.join(REPO, "VERSION")).read().strip()
GUIDE = "gosh-guide.html"

# 문단 안의 표기: `코드`, **굵게**
# 그림: (원본 파일, 영문 이름, 설명)
SECTIONS = [
    {
        "slug": "start",
        "title": "gosh 시작하기와 설치",
        "lead": [
            "gosh 는 지금 쓰는 csh·tcsh 를 그대로 띄우고 그 위에서 입력을 도와주는 셸입니다. csh 설정 파일과 시스템 파일은 고치지 않고, `gosh` 로 들어가 `exit` 로 원래 셸로 돌아옵니다.",
            "설치는 한 파일 설치본을 풀고 `install.sh` 를 실행합니다. 여러 서버에서 같이 쓰려면 NFS 공유 경로에 설치합니다. 다시 실행하면 바뀐 파일만 바꾸는 업그레이드이고, 명령 기록·lk 목록·고친 설정은 그대로 둡니다.",
        ],
        "code": "tar xzf gosh-linux-amd64.tar.gz\nbash gosh/install.sh /NFS/경로/gosh      # 경로를 빼면 물어봄, -y 면 확인 없이\nsource /NFS/경로/gosh/.cshrc              # 그다음\ngosh",
        "items": [
            "**경유 서버 질문 (v1.12)**: 설치 끝에 `경유 서버 이름 (Enter=넣지 않음):` 을 한 번 묻습니다. 이름(예: `jumphost`)을 적으면 실행한 계정의 `~/.cshrc` 끝에 `setenv GOSH_SSH_JUMP 이름` 한 줄만 더하고, 먼저 `~/.cshrc.gosh-bak.날짜` 로 백업합니다. 그냥 Enter 하면 넣지 않습니다.",
            "이미 `GOSH_SSH_JUMP` 줄이 있거나(주석 포함) `-y`·터미널 없이 실행하면 묻지 않습니다. `~/.tcshrc` 가 있으면 tcsh 는 그것만 읽으므로 그쪽에 넣습니다. 공용 계정이면 그냥 Enter 합니다.",
            "**서버의 gossh·goscp (v1.14.2)**: `/usr/local/bin` 에 gossh·goscp 가 있고 번들과 다르면 설치 끝에 날짜·크기를 보여 주고 바꿀지 한 번 묻습니다. `y` 일 때만 백업(`.gossh.gosh-bak.날짜`, 실행 권한 뺌)을 남기고 권한·소유자 그대로 바꿉니다. Enter·`-y`·권한 없음은 바꾸지 않고 root 로 칠 명령만 보여 줍니다.",
            "점검: `<설치경로>/bin/gosh -doctor`",
        ],
        "figs": [
            ("src/i1_question.png", "install-jump-question", "설치 끝에 경유 서버 이름을 한 번 묻습니다. 쓰지 않거나 공용 계정이면 그냥 Enter."),
            ("src/i2_added.png", "install-jump-added", "jumphost 를 적자 ~/.cshrc 에 setenv GOSH_SSH_JUMP jumphost 한 줄이 들어갔습니다 (이 예에서는 파일이 없어 새로 만듦)."),
        ],
    },
    {
        "slug": "suggest",
        "title": "상태줄, 회색 제안, 기록 검색",
        "lead": [
            "화면 맨 아래 상태줄에 한영 상태와 지금 쓸 수 있는 키가 나옵니다. 예전에 친 명령이 회색으로 이어지면 `→` 로 넣고, `Ctrl+R` 로 글자 몇 개만 쳐서 예전 명령을 찾습니다.",
        ],
        "figs": [
            ("c01_ghost.png", "ghost-suggestion", "회색 제안: ip 까지 치면 예전에 친 ipinfo localhost 가 회색으로 이어집니다."),
            ("c02_ghost_taken.png", "ghost-taken", "→ 를 누르면 회색 글자가 그대로 입력됩니다."),
            ("c08_ctrlr.png", "ctrl-r-search", "Ctrl+R 기록 검색: 글자 몇 개로 예전 명령을 찾고, 상태줄도 '기록 검색 중' 으로 바뀝니다."),
        ],
    },
    {
        "slug": "tab",
        "title": "Tab 완성: 이름, 옵션, 하위 명령",
        "lead": [
            "Tab 은 언제나 csh 처럼 파일·명령 이름을 완성합니다. 명령 뒤에서는 하위 명령·옵션·서비스 이름도 완성하고(v1.7), 후보 옆에 짧은 설명이 붙습니다(v1.8). 명령을 실행하지 않고 표·유닛 폴더·man 파일만 읽습니다.",
        ],
        "items": [
            "`systemctl st` → `status`, `systemctl status ss` → `sshd`, `ls -la` 처럼 붙인 옵션도 Tab 으로 확정",
            "**gossh·pdsh·ssh 로 보내는 명령 (v1.16)**: `gossh -w hosts.txt \"systemc` 에서 Tab 을 누르면 `\"systemctl` 로 완성됩니다. 큰따옴표·작은따옴표 안이나 따옴표 없이도 되고, 그 뒤의 하위 명령·옵션·서비스 이름·경로와 `|` `;` `&&` 뒤의 명령도 완성합니다.",
            "이때 후보는 gosh 가 도는 서버의 명령과 파일입니다. 원격 서버에 접속하지 않으므로 원격에만 있는 명령이나 파일은 나오지 않습니다. 그대로 끝까지 치면 됩니다.",
            "이미 친 옵션은 목록에서 빠지고, 짧은 옵션이 먼저 나옵니다. 설명은 `<설치경로>/etc/complete.conf` 에 `desc off` 한 줄로 끕니다.",
            "줄 끝 `Ctrl+D` 는 tcsh 처럼 후보만 보여 주고, `Esc` 두 번은 이름 완성입니다.",
        ],
        "figs": [
            ("src/t1_desc.png", "tab-option-desc", "ls - 뒤 Tab: 옵션마다 짧은 설명이 붙습니다."),
            ("src/t2_sub.png", "tab-subcommand", "systemctl st 뒤 Tab: 하위 명령 status 로 완성됩니다."),
            ("src/t3_remote.png", "37:tab-remote-quote", "gossh -w hosts.txt \"systemc 뒤 Tab: 따옴표 안에서도 명령 이름이 완성되고, 이어서 st 뒤 Tab 은 하위 명령 목록을 보여 줍니다."),
            ("t1_tab_list.png", "tab-file-list", "회색 제안이 떠 있어도 Tab 은 이 폴더의 파일 목록을 보여 줍니다."),
            ("t2_ctrld.png", "ctrl-d-list", "줄 끝 Ctrl+D: 후보만 보고 입력줄은 그대로입니다."),
        ],
    },
    {
        "slug": "history",
        "title": "Ctrl+R 은 예전 기록 전체에서",
        "lead": [
            "`history` 출력이 몇 줄로 제한돼 있어도 `Ctrl+R` 은 gosh 기록 전체와 tcsh `~/.history` 까지 찾습니다.",
        ],
        "figs": [
            ("l5_ctrlr_old.png", "ctrl-r-old-history", "history 3 에는 안 보이는 예전 rsync 명령을 ~/.history 에서 찾았습니다."),
        ],
    },
    {
        "slug": "paste",
        "title": "여러 줄 붙여넣기 안전장치",
        "lead": [
            "엑셀·메모장에서 복사한 여러 줄은 바로 실행하지 않고 줄 수와 처음 3줄을 보여 주고 묻습니다. `y` 차례로 실행(줄마다 위험 명령 확인 그대로), `e` 한 줄로 합쳐 넣기, `Esc`·`n`·Enter 는 취소이고 취소가 기본입니다.",
            "한 줄 + 줄바꿈은 입력줄에만 넣고 Enter 를 기다립니다. vim 같은 전체 화면 프로그램 안에서는 그대로 들어갑니다. 예전처럼 바로 실행하려면 `setenv GOSH_PASTE run`.",
        ],
        "figs": [
            ("p1_paste_excel.png", "paste-excel", "엑셀 4줄 붙여넣기: 표 데이터로 보인다고 알리고 아무것도 실행하지 않았습니다."),
            ("p2_paste_join.png", "paste-join", "e 한 줄로 넣기: 탭·줄바꿈을 공백으로 바꿔 입력줄에 넣었습니다."),
            ("p3_paste_cancel.png", "paste-cancel", "Esc 취소: rm -rf 가 섞인 3줄을 붙여넣었다가 취소했습니다."),
            ("r1_running_paste.png", "paste-while-running", "실행 중 붙여넣기: 프로그램이 도는 동안 붙여넣은 줄을 상태줄에서 묻습니다."),
        ],
    },
    {
        "slug": "guard",
        "title": "위험 명령 확인",
        "lead": [
            "root 에서 `rm -rf /`, `dd of=/dev/sd*`, `mkfs` 같은 명령은 `yes` 와 명령을 그대로 입력해야 실행됩니다. 공백 수나 옵션 순서가 달라도 같은 명령이면 실행합니다.",
        ],
        "figs": [
            ("c05_guard.png", "danger-confirm", "yes 만 치거나 장치 이름이 다르면 이유를 보여 주고 다시 묻습니다 (시험용 가짜 명령)."),
        ],
    },
    {
        "slug": "help",
        "title": "F2 경로 및 도움말",
        "lead": [
            "프롬프트에서 `F2` 를 누르면 gosh 사용법과 toolhub 경로 목록이 나옵니다. 사용법은 `<설치경로>/etc/help.txt`, 경로 목록은 `dir.conf` 에서 읽으며 두 파일 위치도 화면에 적혀 있습니다. `help` 명령도 같습니다.",
        ],
        "figs": [
            ("src/f2_full.png", "f2-help", "F2 화면 (v" + VERSION + "): 키는 노란색, 경유 서버·lk·hl·도구·Vim 키까지 한 화면에 나옵니다."),
        ],
    },
    {
        "slug": "lk",
        "title": "바로가기 lk (Esc+번호)",
        "lead": [
            "자주 가는 폴더에서 `lk -s 이름` 으로 등록하면 상태줄 바로 아래 줄에 번호와 함께 나옵니다. `lk 이름`, 또는 빈 줄에서 `Esc` 를 누른 뒤 3초 안에 번호를 누르면 이동합니다. 10번째부터는 대문자 A~Z 입니다.",
        ],
        "items": [
            "`lk -n 이름 칸` 으로 칸을 바꾸고, `lk -d 이름` 으로 지웁니다. 이름은 2~6글자를 권장합니다.",
            "목록은 NFS 설치 폴더에 있어 다른 서버의 gosh 에도 다음 명령부터 반영됩니다.",
            "Alt+번호는 GNOME Terminal·ETX 가 먼저 가져가는 경우가 많아 Esc+번호를 씁니다.",
        ],
        "figs": [
            ("l1_lk_list.png", "lk-list", "lk -n log 2 로 번호를 바꾼 뒤 lk 목록. 지금 있는 폴더는 반전으로 보입니다."),
            ("l2_esc_wait.png", "lk-esc-wait", "Esc 를 누르면 상태줄에 '번호를 누르면 이동' 이 3초 동안 뜹니다."),
            ("l4_alt2.png", "lk-jump", "Esc 누르고 2 → /var/log, Esc 누르고 3 → /data/backup/daily."),
        ],
    },
    {
        "slug": "hl",
        "title": "hl 강조",
        "lead": [
            "`hl 이름` 으로 지정한 파일·폴더·명령을 그 디렉토리에서만 종류별 한 가지 색으로 강조합니다. 화면에 바로 나오는 `ls` 위에는 그 폴더의 hl 항목을 `★ hl:` 한 줄로 먼저 보여 줍니다. 지정 목록은 exit 뒤에도 남고 다른 창에도 반영됩니다.",
        ],
        "figs": [
            ("c03_hl.png", "hl-color", "지정한 폴더에서만 칠하고, 다른 폴더의 같은 이름은 칠하지 않습니다."),
            ("h1_ls_hl_line.png", "hl-ls-line", "ls 위에 ★ hl: 한 줄. ls 출력과 파이프는 그대로입니다."),
        ],
    },
    {
        "slug": "remote",
        "title": "다른 서버로 gosh 이어 가기",
        "lead": [
            "우리 서버의 gosh 안에서 `ssh 호스트` 를 치면, 그 서버에 아무 설정 없이 같은 NFS 경로의 gosh 가 이어서 뜹니다. 이어 갈 호스트는 `<설치경로>/etc/autostart.conf` 에 패턴(예 `svr*`)으로 적습니다. 접속 하나에 gosh 하나이고, NFS 에 닿지 않으면 평소 셸이 뜹니다.",
            "패턴이 아닌 서버로 ssh 해도 그동안 아래 상태줄을 내리고, 돌아오면 다시 띄웁니다. `ssh 호스트 명령`·`scp` 는 그대로입니다.",
        ],
    },
    {
        "slug": "jump",
        "title": "경유 서버 (ssh -J) 와 F3 켜기/끄기",
        "lead": [
            "`~/.cshrc` 에 `setenv GOSH_SSH_JUMP jumphost` 가 있으면, gosh 안에서 친 `ssh`·`scp` 를 실행하기 전에 ping 한 번(1초)으로 직접 닿는지 봅니다. 안 닿으면 ssh 는 `-J jumphost`, scp 는 `-o ProxyJump=jumphost` 를 붙이고 두 줄로 알려 줍니다(v1.10).",
            "프롬프트에서 `F3` 을 누르면 그 창만 경유를 끄고, 한 번 더 누르면 다시 켭니다(v1.11). 치던 줄과 커서는 그대로이고, 새 창은 켜진 상태로 시작합니다.",
        ],
        "items": [
            "그대로 두는 것: 변수가 없을 때, `gossh`·`goscp`, 이미 `-J`·ProxyJump·ProxyCommand 를 쓴 줄, 경유 서버 자신, ssh·scp alias",
            "ping 을 막아 둔 서버는 직접 닿아도 경유합니다 (경유 서버에서 닿으면 접속은 됨).",
            "번들 `gossh` 는 따로 `gossh -w 호스트파일 -J 경유서버 \"명령\"` 으로 모든 대상을 경유 서버(계정 root·포트 22)를 거쳐 접속합니다 (v1.14). F3 은 gossh 에 영향이 없습니다.",
            "번들 `gossh -b` 가 묶어 준 요약 줄(`svr[01-10],db1`)은 그대로 `-w` 목록에 넣어 쓸 수 있고, 번들 `goscp -w 목록` 은 한 줄에 \"서버 파일 /목적지\" 세 칸을 적으면 서버마다 다른 파일을 보냅니다 (v1.15).",
            "vim·less·top·원격 ssh 가 떠 있을 때 F3 은 그 프로그램 몫입니다 (vim 의 F3 표 정렬 그대로).",
        ],
        "figs": [
            ("src/j1_notice.png", "jump-notice", "node07 은 직접 닿지 않아 ssh·scp 가 jumphost 경유로, 닿는 web01 은 그대로 (시험용 ssh 로 찍음)."),
            ("src/j2_f3_off.png", "jump-f3-off", "ssh node07 uptime 을 치다가 F3: 경유 끔 안내가 나오고 치던 줄은 그대로입니다."),
            ("src/j3_f3_on.png", "jump-f3-on", "끈 상태로 Enter 하면 직접 접속, 다시 F3 을 누르면 경유 켬."),
        ],
    },
    {
        "slug": "cmdpick",
        "title": "cmdpick: 결과에서 끌어서 명령 만들기",
        "lead": [
            "`cmdpick '명령'` 으로 결과를 띄우고 필요한 글자를 마우스로 끌면 awk·grep·sed 후보가 나옵니다. Enter 하면 그 명령이 gosh 입력줄에 들어가고, 실행은 Enter 한 번 더입니다.",
        ],
        "items": [
            "Ctrl 누른 채 끌면(또는 A) 영역을 더합니다. 명령 없이 `cmdpick` 만 치고 결과를 붙여 넣어도 됩니다.",
            "후보에서 `R`(화면 아래 노란 칸) 은 gossh·pdsh 로 보낼 모양(명령 전체를 따옴표 없는 한 단어)으로 넣고 커서를 맨 앞에 둡니다. 앞에 `gossh -w 호스트파일` 을 쳐서 보냅니다. Enter 로 넣은 줄은 이 터미널용입니다.",
            "창이 80x24 보다 넓어야 열립니다. gosh 상태줄이 한 줄을 쓰므로 터미널을 조금 크게 띄웁니다.",
        ],
        "figs": [
            ("src/k1_drag.png", "cmdpick-drag", "Use% 칸을 끌자 awk 후보가 나왔습니다 (예시 파일)."),
            ("src/k2_inserted.png", "cmdpick-inserted", "Enter: 명령이 입력줄에 들어가고 실행은 기다립니다."),
        ],
    },
    {
        "slug": "mn",
        "title": "mn (toolhub) 경로 이동과 자주 검색됨",
        "lead": [
            "`mn 번호`·`mn 키워드` 로 dir.conf 에 적은 경로로 이동하고, `mn` 만 치면 화면에서 고릅니다. 번들 toolhub 가 함께 설치됩니다.",
            "mn 의 번호 이동·더블클릭과 lk 의 Esc 이동이 '자주 검색됨' 횟수에 쌓입니다. 기록 파일은 `<설치경로>/etc/mn_stats.log` 이고 install.sh 가 없을 때만 만듭니다. 끄기: `setenv GOSH_MN_STATS off`.",
        ],
    },
    {
        "slug": "vim",
        "title": "Vim: 치트시트와 F3~F6",
        "lead": [
            "gosh 안에서 vim 을 열면 오른쪽에 치트시트가 자동으로 열리고 맨 위 노란 줄이 `F6 = 닫기` 입니다. 한글 입력 상태에서도 `i`·`dd`·`u` 가 동작하고 마우스 휠로 스크롤됩니다. 시스템 vimrc 는 고치지 않습니다.",
        ],
        "items": [
            "`F3` 표 정렬, `F4` 펴기/합치기(두 번이면 처음 모양), `F5`·`:Find 단어` 명령 찾기, `F2` 경로 창",
            "`:Cheat 아래`·`:Cheat 오른쪽`·`:Cheat 자동끔`, 창이 열려 있어도 `:q` 한 번에 종료",
        ],
        "figs": [
            ("l6_vim_auto.png", "vim-cheatsheet", "vim 을 열면 오른쪽 치트시트, 노란 줄로 F6 닫기."),
            ("c09_vim_before.png", "vim-before-align", "정렬 전: 칸이 들쭉날쭉한 호스트 목록."),
            ("c10_vim_f3.png", "vim-f3-align", "F3 표 정렬: 커서 문단만 열이 맞춰집니다."),
            ("c11_vim_f4_insert.png", "vim-f4-insert", "입력 모드에서 F4: 한 줄이 1줄 1항목으로 펴집니다."),
            ("d1_f4_spread.png", "vim-f4-spread", "F4 한 번: 1줄 1항목."),
            ("d2_f4_back.png", "vim-f4-back", "F4 한 번 더: 들여쓰기까지 처음 모양."),
            ("e1_find.png", "vim-f5-find", "F5 명령 찾기: '줄 삭제' 를 치면 맞는 명령을 보여 줍니다."),
            ("e3_f1.png", "vim-f1-cheatsheet", "F1(또는 F6) 치트시트 팝업."),
            ("c13_vim_f2.png", "vim-f2-paths", "vim 안 F2: 경로 목록 창."),
            ("c14_after_q.png", "vim-quit-once", "F2 창을 연 채로 :q! 한 번에 셸로 돌아옵니다."),
        ],
    },
    {
        "slug": "ssh-min",
        "title": "멈춘 서버: 최소 셸(ssh -min)과 접속 취소",
        "lead": [
            "서버의 autofs·NFS 가 멈추면 ssh 로그인은 되는데 셸이 뜨지 않고 Ctrl+C 도 듣지 않습니다. `ssh -min 서버` 는 로그인 설정을 거의 읽지 않는 최소 셸(`/bin/sh`)로 들어갑니다(v1.18). 프롬프트는 `[min] 서버#`, 나가기는 `exit` 입니다.",
            "평소처럼 친 `ssh 서버` 가 로그인 뒤 10초 넘게 셸을 못 띄우면 gosh 가 최소 셸로 들어갈지 묻습니다. `y` 최소 셸, `n` 계속 기다리기, Ctrl+C 취소입니다. 원인이 autofs·NFS 대기로 확인될 때만 그렇게 적습니다. 저절로 들어가지는 않습니다.",
        ],
        "items": [
            "셸이 뜨기 전 Ctrl+C 는 이쪽 ssh 만 끊고 묻지 않고 프롬프트로 돌아옵니다. 셸이 뜬 뒤의 Ctrl+C 는 예전처럼 서버로 갑니다.",
            "프롬프트에서 `F4` 를 누르면 이 창의 감지와 물음을 끄고 켭니다. 새 창은 켜진 상태입니다. 꺼도 `ssh -min` 과 Ctrl+C 취소는 됩니다. vim 의 F4 는 그대로입니다.",
            "로그인도 끝나지 않고 멈추면 응답이 없다고 한 번 알려 주기만 합니다. `Connection refused` 처럼 ssh 가 스스로 끝나면 아무것도 하지 않습니다.",
            "경유(`-J`) 접속과, gosh 가 이어서 뜬 경유 서버 안에서 친 ssh 에서도 됩니다.",
            "최소 셸은 로컬 폴더(`/usr/sbin:/usr/bin:/sbin:/bin`)에서만 명령을 찾습니다. `/usr/bin/uptime` 처럼 전체 경로도 됩니다. 멈춘 폴더로 `cd`·`ls` 하거나 `df` 를 치면 다시 멈춥니다.",
            "안 되는 경우: `/etc/csh.cshrc` 나 `~/.cshrc` 의 앞부분에서 멈추거나 홈 폴더가 멈춘 곳에 있으면 최소 셸도 안 열리고, gosh 가 그렇게 알려 줍니다. `~/.login` 이나 프롬프트용 설정에서 멈추면 열립니다.",
            "이미 쓰던 셸이 멈추면 Enter 를 누르고 `~.` 을 쳐서 ssh 를 끊습니다.",
        ],
    },
]


def inline(s):
    """`코드`·**굵게** 를 태그로 (나머지는 이스케이프)."""
    out = []
    for part in re.split(r"(`[^`]+`|\*\*[^*]+\*\*)", s):
        if part.startswith("`") and part.endswith("`") and len(part) > 1:
            out.append("<code>" + html.escape(part[1:-1], quote=False) + "</code>")
        elif part.startswith("**") and part.endswith("**"):
            out.append("<strong>" + html.escape(part[2:-2], quote=False) + "</strong>")
        else:
            out.append(html.escape(part, quote=False))
    return "".join(out)


def figures():
    """(절 번호, 그림 번호, 원본 경로, 첨부 이름, 설명) 목록."""
    res = []
    n = 0
    for si, sec in enumerate(SECTIONS, 1):
        for fi, (src, slug, cap) in enumerate(sec.get("figs", []), 1):
            if ":" in slug:  # "37:이름" = 번호를 정해 줌 (중간에 그림을 넣어도 이미 첨부한 다른 그림 이름이 안 바뀌게)
                num, slug = slug.split(":")
            else:
                n += 1
                num = n
            path = os.path.join(HERE, src) if src.startswith("src/") else os.path.join(SHOW, src)
            name = "gosh-%02d-%s.png" % (int(num), slug)
            res.append((si, fi, path, name, cap))
    return res


def figs_of(si):
    return [f for f in figures() if f[0] == si]


def fig_label(si, fi):
    return "그림 %d-%d" % (si, fi)


def cdata(s):
    if "]]>" in s:
        raise SystemExit("CDATA 안에 ]]> 가 있음")
    return "<![CDATA[" + s + "]]>"


def storage(with_images):
    o = []
    o.append('<ac:structured-macro ac:name="info"><ac:rich-text-body><p>gosh v%s 사용 안내. ' % VERSION
             + ("그림은 이 페이지에 첨부한 <code>gosh-NN-*.png</code> 파일입니다." if with_images else
                "화면 그림은 첨부한 <code>%s</code> 에 있습니다. 각 절의 '화면' 줄에 적힌 번호를 그 파일에서 찾아 보십시오." % GUIDE)
             + "</p></ac:rich-text-body></ac:structured-macro>")
    if not with_images:
        o.append('<p>화면 안내 파일: <ac:link><ri:attachment ri:filename="%s" /><ac:plain-text-link-body>%s</ac:plain-text-link-body></ac:link> (내려받아 브라우저로 열기, 그림까지 한 파일)</p>'
                 % (GUIDE, cdata(GUIDE)))
    o.append('<ac:structured-macro ac:name="toc"><ac:parameter ac:name="maxLevel">2</ac:parameter></ac:structured-macro>')
    for si, sec in enumerate(SECTIONS, 1):
        o.append("<h2>%d. %s</h2>" % (si, html.escape(sec["title"], quote=False)))
        for p in sec.get("lead", []):
            o.append("<p>" + inline(p) + "</p>")
        if sec.get("code"):
            o.append('<ac:structured-macro ac:name="code"><ac:parameter ac:name="language">bash</ac:parameter><ac:plain-text-body>'
                     + cdata(sec["code"]) + "</ac:plain-text-body></ac:structured-macro>")
        if sec.get("items"):
            o.append("<ul>" + "".join("<li>" + inline(i) + "</li>" for i in sec["items"]) + "</ul>")
        fs = figs_of(si)
        if not fs:
            continue
        if with_images:
            for (_, fi, _, name, cap) in fs:
                o.append('<p><ac:image ac:width="760" ac:alt="%s"><ri:attachment ri:filename="%s" /></ac:image></p>'
                         % (html.escape(cap, quote=True), name))
                o.append("<p><em>%s. %s</em></p>" % (fig_label(si, fi), html.escape(cap, quote=False)))
        else:
            first, last = fs[0][1], fs[-1][1]
            rng = fig_label(si, first) + ("" if first == last else "~%d-%d" % (si, last))
            o.append('<ac:structured-macro ac:name="note"><ac:rich-text-body><p>화면: 첨부한 <code>%s</code> 의 「%d. %s」 %s 참고</p><ul>%s</ul></ac:rich-text-body></ac:structured-macro>'
                     % (GUIDE, si, html.escape(sec["title"], quote=False), rng,
                        "".join("<li>%s: %s</li>" % (fig_label(si, fi), html.escape(cap, quote=False)) for (_, fi, _, _, cap) in fs)))
    o.append("<p><em>gosh v%s · 이 본문은 docs/confluence/build.py 로 만들었습니다.</em></p>" % VERSION)
    return "\n".join(o) + "\n"


CSS = """
:root{color-scheme:light dark}
body{margin:0;font:16px/1.65 "Noto Sans KR","Malgun Gothic",system-ui,sans-serif;background:#faf7f5;color:#1d1a18}
@media(prefers-color-scheme:dark){body{background:#1b1715;color:#efe7e2}.sec{background:#26201d!important}code{background:#3a302b!important}}
.wrap{max-width:1000px;margin:0 auto;padding:24px 20px 60px}
h1{font-size:34px;margin:8px 0 6px}
.lede{color:#6b5f58;margin:0 0 18px}
nav ol{columns:2;padding-left:22px;margin:0}
nav{background:#fff;border:1px solid #e6d8cf;border-radius:10px;padding:14px 18px;margin:0 0 26px}
@media(prefers-color-scheme:dark){nav{background:#26201d;border-color:#43362f}}
.sec{background:#fff;border-radius:12px;padding:22px 24px;margin:0 0 22px;box-shadow:0 1px 3px rgba(0,0,0,.06)}
h2{font-size:24px;margin:0 0 10px}
h2 .no{color:#0d7680;margin-right:6px}
code{font-family:ui-monospace,"D2Coding","NanumGothicCoding",monospace;background:#f1e8e2;padding:1px 5px;border-radius:4px;font-size:.92em}
pre{background:#1e1e1e;color:#eee;padding:12px 14px;border-radius:8px;overflow-x:auto}
pre code{background:none;padding:0;color:inherit}
figure{margin:18px 0}
figure img{display:block;max-width:100%;height:auto;border-radius:6px;background:#1e1e1e;padding:4px}
figcaption{font-size:15px;margin-top:6px}
figcaption b{color:#0d7680}
footer{color:#6b5f58;font-size:14px}
"""


def guide_html():
    o = ['<!DOCTYPE html>', '<html lang="ko"><head><meta charset="utf-8">',
         '<meta name="viewport" content="width=device-width, initial-scale=1">',
         "<title>gosh v%s 사용 안내 (화면 포함)</title><style>%s</style></head><body><div class=\"wrap\">" % (VERSION, CSS),
         "<h1>gosh v%s 사용 안내</h1>" % VERSION,
         '<p class="lede">실제 터미널(GNOME Terminal 과 같은 VTE 엔진, tcsh)에서 찍은 화면입니다. 번호와 그림 번호는 Confluence 본문과 같습니다. 이 파일 하나에 그림이 모두 들어 있어 폐쇄망에서도 그대로 열립니다.</p>',
         "<nav><b>목차</b><ol>"]
    for si, sec in enumerate(SECTIONS, 1):
        o.append('<li><a href="#s%d">%s</a></li>' % (si, html.escape(sec["title"], quote=False)))
    o.append("</ol></nav>")
    for si, sec in enumerate(SECTIONS, 1):
        o.append('<section class="sec" id="s%d"><h2><span class="no">%d.</span>%s</h2>' % (si, si, html.escape(sec["title"], quote=False)))
        for p in sec.get("lead", []):
            o.append("<p>" + inline(p) + "</p>")
        if sec.get("code"):
            o.append("<pre><code>" + html.escape(sec["code"], quote=False) + "</code></pre>")
        if sec.get("items"):
            o.append("<ul>" + "".join("<li>" + inline(i) + "</li>" for i in sec["items"]) + "</ul>")
        for (_, fi, path, name, cap) in figs_of(si):
            b64 = base64.b64encode(open(path, "rb").read()).decode()
            o.append('<figure id="f%d-%d"><img alt="%s" src="data:image/png;base64,%s"><figcaption><b>%s.</b> %s</figcaption></figure>'
                     % (si, fi, html.escape(cap, quote=True), b64, fig_label(si, fi), html.escape(cap, quote=False)))
        o.append("</section>")
    o.append("<footer>gosh v%s · myrepo gosh 브랜치 · docs/confluence/build.py 로 만듦</footer></div></body></html>" % VERSION)
    return "\n".join(o) + "\n"


def main():
    figs = figures()
    missing = [f[2] for f in figs if not os.path.isfile(f[2])]
    if missing:
        raise SystemExit("그림 없음: " + ", ".join(missing))
    if os.path.isdir(IMG_OUT):
        for f in os.listdir(IMG_OUT):
            if f.startswith("gosh-") and f.endswith(".png"):
                os.remove(os.path.join(IMG_OUT, f))
    os.makedirs(IMG_OUT, exist_ok=True)
    for (_, _, path, name, _) in figs:
        shutil.copyfile(path, os.path.join(IMG_OUT, name))
    with open(os.path.join(HERE, "gosh-confluence.xhtml"), "w", encoding="utf-8") as f:
        f.write(storage(True))
    with open(os.path.join(HERE, "gosh-confluence-noimage.xhtml"), "w", encoding="utf-8") as f:
        f.write(storage(False))
    with open(os.path.join(HERE, GUIDE), "w", encoding="utf-8") as f:
        f.write(guide_html())
    print("그림 %d장, 절 %d개, 버전 %s" % (len(figs), len(SECTIONS), VERSION))


if __name__ == "__main__":
    sys.exit(main())
