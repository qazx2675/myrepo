# 작업 흐름도 — gosh

csh 에서 `gosh` 를 실행하고 명령 한 줄을 입력했을 때의 흐름입니다. 옵션 전체는 [README.md](README.md)를 참고하세요.

![workflow](workflow.svg)

`gosh -split` 은 바깥 프로그램이 아래 흐름을 칸마다 하나씩 띄웁니다 ([ARCHITECTURE.md](ARCHITECTURE.md) 의 "화면 나누기").

```mermaid
flowchart TD
    A["csh 에서 gosh 실행"] --> B["GOSH_HOME 자동 탐지<br/>기록 읽기 · 창 크기 확인"]
    B --> C["PTY 열고 csh/tcsh 실행<br/>(높이 H-1, 하단 상태바 DECSTBM)"]
    C --> D0["바로가기가 있으면 상태줄 아래 lk 줄(1~3줄)만큼 하위 셸 높이를 더 줄임"]
    D0 --> D["source $GOSH_INIT<br/>프롬프트 표지 · edit 끄기 · PATH · VIMINIT"]
    D --> E{"프롬프트 표지 받음?"}
    E -- "예" --> F["라인 에디터<br/>고스트 · Ctrl+R · Tab · 한영"]
    E -- "5초 안에 없음" --> P["패스스루 모드"]
    F --> G["Enter"]
    F -- "빈 줄에서 Esc+번호" --> LK["lk 바로가기로 cd"]
    LK --> E
    G --> H{"gosh 내장?<br/>lk · hl · help(F2) · ghist · save · resume"}
    H -- "예" --> F
    H -- "아니오" --> I{"root 위험 명령?"}
    I -- "예" --> J["[GUARD] yes &lt;명령&gt; 그대로 입력"]
    J -- "다르게 입력" --> J
    J -- "취소" --> F
    J -- "일치" --> K
    I -- "아니오" --> K["bash 브리지<br/>export→setenv · bash 위임"]
    K --> L["하위 셸로 전송<br/>(커널 에코 거르기)"]
    L --> M["실행 중: 키 입력 그대로 전달<br/>vim 등 Alt-Screen 패스스루"]
    M --> N["출력: hl 경로 기준 강조 · 상태바 유지<br/>(리다이렉션 파일은 원본 그대로)"]
    N --> E
    F -- "exit" --> Z["터미널 복구 → 원래 csh"]
