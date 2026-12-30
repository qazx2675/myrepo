# srv_handover 문서 안내

- **도구 이름**: srv_handover
- **하는 일**: 서비스일자가 정해진 서버의 접속·HT 점검, 이관 기록, 요청 문구, 주간 메일
- **기준**: v1.5.0 (2026-12-30). 화면은 가짜 서버(`demo-` 이름)와 가짜 gossh 로 실행한 것입니다. 회사 hostname·IP 는 없습니다.
- **권하는 페이지 제목**: srv_handover 사용 안내 (서비스 이관 점검·기록)

## Confluence 에 올리는 순서

1. 페이지를 만들고 한 번 저장합니다. 이미 있는 페이지면 그대로 씁니다.
2. 이 폴더의 PNG 9장을 모두 선택해 **먼저 첨부**합니다. **파일 이름을 바꾸지 마십시오.** 본문이 이름으로 그림을 찾습니다.
3. 편집 화면에서 소스 편집기(`<>`)를 열고 `srv_handover.xhtml` 내용을 모두 붙여 넣습니다.
4. **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

## 그림 번호

| 번호 | 파일 | 있는 절 |
|---|---|---|
| 그림 1 | `term_srvh_status.png` | 3. srv_handover 화면은 어떻게 보나? |
| 그림 2 | `term_srvh_list.png` | 3. srv_handover 화면은 어떻게 보나? |
| 그림 3 | `term_srvh_summary.png` | 3. srv_handover 화면은 어떻게 보나? |
| 그림 4 | `term_srvh_check.png` | 4. srv_handover 점검은 어떻게 하나? |
| 그림 5 | `term_srvh_confirm.png` | 5. srv_handover 로 HW장애 서버를 어떤 순서로 처리하나? |
| 그림 6 | `term_srvh_record.png` | 6. srv_handover 이관 기록은 어떻게 하나? |
| 그림 7 | `term_srvh_weekly.png` | 6. srv_handover 이관 기록은 어떻게 하나? |
| 그림 8 | `term_gosh_srvh_hint.png` | 8. gosh 안에서 srv_handover 는 어떻게 안내되나? |
| 그림 9 | `term_gosh_srvh_tab.png` | 8. gosh 안에서 srv_handover 는 어떻게 안내되나? |
