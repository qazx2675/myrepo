# awx_script 문서 안내

- **도구 이름**: awx_script (AWX OS 설치 등록 스크립트 묶음)
- **하는 일**: HPC 서버를 OS 설치(AWX)에 등록합니다. 노드정보 수집 → 정리 → MAC 보정 → DNS 점검 → 사양별 yml 분할 → AWX 인벤토리 동기화 → DHCP·PXE 등록 → auto_setup 감시 전달까지 합니다.
- **실행**: bash 01.AWX_nodeinfo_V2.sh (대화형). 01 이 02.source_dhcp_pxe.sh 를 자동으로 실행합니다.
- **본문 파일**: [`awx_script.xhtml`](./awx_script.xhtml)
- **작성 방식**: ASD-STE100 규칙(짧은 문장, 한 단계에 한 동작, 도구 이름 반복)의 질문-답변 형식. Confluence Intelligence 가 각 절만 읽어도 답할 수 있도록 작성했습니다.

## Confluence 에 올리는 순서

1. 페이지를 만들고 한 번 저장합니다. 이미 있는 페이지면 그대로 씁니다.
2. 이 폴더의 PNG 5장을 **먼저** 페이지에 첨부합니다. 모두 선택해 한 번에 끌어다 놓습니다. **파일 이름을 바꾸지 마십시오.** 본문이 이름으로 그림을 찾습니다.
3. 편집 화면에서 소스 편집기(`<>`)를 열고 기존 내용을 모두 지웁니다.
4. `awx_script.xhtml` 내용을 전부 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

## 그림 번호

| 번호 | 파일 | 있는 절 |
|---|---|---|
| 그림 1 | `guide_awx_flow.png` | 3. 01.AWX_nodeinfo_V2.sh 는 어떤 순서로 진행하나? |
| 그림 2 | `term_awx_dns.png` | 3. 01.AWX_nodeinfo_V2.sh 는 어떤 순서로 진행하나? |
| 그림 3 | `term_awx_inv.png` | 3. 01.AWX_nodeinfo_V2.sh 는 어떤 순서로 진행하나? |
| 그림 4 | `term_awx_02.png` | 4. 02.source_dhcp_pxe.sh 는 무엇을 하나? |
| 그림 5 | `term_awx_end.png` | 4. 02.source_dhcp_pxe.sh 는 무엇을 하나? |

흐름도는 master 의 `HPC/awx_script/workflow.svg` 를 PNG 로 바꾼 것입니다. 화면은 스크립트를 실제로 실행한 것이고, AWX·DNS·gossh 응답은 도구의 시험용 가짜 명령이 대신했습니다. 회사 hostname·IP 는 없습니다.

## 본문 구성

`awx_script.xhtml`:

- 0. awx_script: 도구 요약 (핵심 사실)
- 1. awx_script: 어떤 일을 하려면 어떤 명령을 실행하나? (명령 찾기)
- 2. awx_script: 처음 사용하기 전에 무엇을 준비하나?
- 3. 01.AWX_nodeinfo_V2.sh 는 어떤 순서로 진행하나?
- 4. 02.source_dhcp_pxe.sh 는 무엇을 하나?
- 5. yml 은 어떻게 나누고 splunk 값은 어떻게 정하나?
- 6. awx_script: 환경변수 참고표
- 7. awx_script: 문제가 생기면?
- 8. awx_script: 자주 묻는 질문 (FAQ)
