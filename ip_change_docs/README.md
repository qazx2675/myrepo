# ip_change 문서 안내

- **도구 이름**: ip_change (대화형 스크립트 ip_change.sh, 엔진 ip-change-engine_os8)
- **하는 일**: RHEL 6~10 노드의 IP 와 게이트웨이를 **설정 파일에서만** 일괄 변경합니다(DHCP → 고정 전환, 설정 파일이 없으면 새 프로필 생성). 네트워크 재시작·재부팅은 하지 않으며, 새 IP 는 다음 재부팅 때 적용됩니다. 바꾸기 전에 노드의 `/var/lib/ip_change/backup/<STAMP>/` 에 백업하고 `-rollback` 으로 되돌립니다.
- **실행**: `./ip_change.sh` (권장, 계정 선택 → 점검 → y/N → 적용 → 이력) 또는 `./ip-change-engine_os8 [옵션] list`
- **RHEL 10**: keyfile 양식은 잠정안입니다.
- **기준**: 2026-11-30 코드 (ip-change-standalone 브랜치)
- **작성 방식**: ASD-STE100 규칙(짧은 문장, 한 단계에 한 동작, 도구 이름 반복)의 질문-답변 형식. Confluence Intelligence(질문형 AI)가 각 절만 읽어도 답할 수 있도록 작성했고, 1절에 범용 질문 예시와 2절에 용어표가 있습니다.

## 포함 파일

- `ip_change.xhtml` : Confluence Storage Format 본문(사용법, 상황별 출력 예시, 옵션, 되돌리기, 문제 해결, FAQ). 이미지 첨부 없음.
- `ip_change_guide.xhtml` : 흐름도 안내 본문(별도 페이지용). 결론, 두 흐름도, 방식·결과 상태 표, 되돌리기, 실행 전 확인.
- `guide_ipchange_flow.png` : ip_change.sh 전체 흐름(user 선택 → {user}.txt → -check → y/N → 적용 → 결과/이력 → 원복 안내)
- `guide_node_flow.png` : 노드에서 일어나는 일(장치 선택 → 설정 파일 찾기 → 백업 → 변경 → 검증 → OK/WARN/FAIL)과 롤백 경로

원본 설명 페이지와 흐름도 소스는 ip-change-standalone 브랜치의 `docs/guide/ip-change-guide.html`, `docs/guide/ip-change-guide.archify.md` 입니다.

## Confluence 에 붙여 넣는 방법

1. `ip_change.xhtml` 전체 내용을 복사합니다. `<root>` 래퍼가 없는 Storage Format 본문 조각입니다.
2. Confluence 페이지를 편집 모드로 열고 **Source Editor (`<>`)** 를 엽니다.
3. 복사한 내용을 붙여 넣고 **Apply** 를 누릅니다.
4. `info`·`warning`·`note`·`code`·`toc` 매크로와 표가 정상인지 확인하고 저장합니다.
5. 흐름도 안내는 다른 페이지를 만들어 **먼저** `guide_ipchange_flow.png`, `guide_node_flow.png` 2장을 그 페이지의 첨부파일로 올립니다. 그다음 같은 방법으로 `ip_change_guide.xhtml` 을 붙여 넣습니다. 이미지는 첨부파일 이름(`ri:attachment`)으로 연결되므로 파일 이름을 바꾸지 마십시오.

## Confluence Intelligence 사용

- 두 페이지 모두 Confluence Intelligence 에게 질문하도록 작성했습니다.
- `ip_change.xhtml` 1절의 질문 예시(처음 사용, IP 바꾸기, 미리보기, DHCP 서버, 비밀번호 서버, 여러 대, 결과 읽기, WARN/FAIL 의미, 되돌리기, 로그 확인, 재부팅 후 확인, 오류 메시지 뜻)처럼 `ip_change` 를 넣어 질문하면 해당 절을 찾아 답합니다.
- 각 절은 도구 이름과 핵심 사실을 반복하므로 한 절만 읽어도 답이 완결됩니다. 용어는 2절 표에 정리했습니다.

## 본문 구성

`ip_change.xhtml`:

- 0. 도구 요약 (핵심 사실)
- 1. Confluence Intelligence 에 이렇게 질문하세요
- 2. 용어는 무슨 뜻인가요?
- 3. 어떤 일을 하려면 어떤 명령을 실행하나요? (명령 찾기)
- 4. 처음 사용하기 전에 무엇을 준비하나요?
- 5. ip_change.sh 로 IP 를 바꾸려면? (권장 흐름)
- 6. 엔진 ip-change-engine_os8 을 직접 실행하려면?
- 7. 상황별로 ip_change 를 어떻게 실행하나요? (7.1~7.8, 실제 출력 예시)
- 8. ip_change 는 무엇을 바꾸고 무엇을 바꾸지 않나요?
- 9. 결과 표와 OK·WARN·FAIL 은 어떻게 읽나요?
- 10. 바꾼 IP 를 되돌리려면? (백업과 롤백)
- 11. ip_change 의 로그와 이력은 어디에 있나요?
- 12. 옵션·설정 참고표
- 13. auto_setup 의 m 메뉴로 IP 를 바꾸려면? (os8_mgmt 전용, 개편 전 내용)
- 14. 문제가 생기면?
- 15. 안전 규칙은 무엇인가요?
- 16. 자주 묻는 질문 (FAQ)

`ip_change_guide.xhtml`:

- 1. ip_change.sh 는 어떤 순서로 실행되나요?
- 2. 노드에서는 어떤 일이 일어나나요?
- 3. 방식 칸의 값은 무엇을 뜻하나요?
- 4. 결과 상태는 무엇을 뜻하나요?
- 5. 되돌리려면 어떻게 하나요?
- 6. 실행하기 전에 무엇을 확인하나요?
