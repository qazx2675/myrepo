# gpu_install Confluence 가이드

NVIDIA 드라이버(`.run`) + CUDA 버전별 DCGM 4 일괄 설치 도구(`gpu_install`)의 Confluence Storage Format 문서와 번호 표시 화면 이미지입니다.

## 포함 파일

- `gpu_install_confluence.xhtml` : Confluence Storage Format 본문
- `fig1_setup_and_list.png` : `gpu_install.sh` 변수 설정 · `{user}.txt` 작성 · user 선택 (①~⑤)
- `fig2_version_and_warning.png` : 드라이버 버전 선택 및 시작 확인 경고 (①~④)
- `fig3_survey_and_reinstall.png` : 현황 수집 · 방식 판정 · 컴퓨트 모드 비교 · 재설치 확인 (①~⑤)
- `fig4_install_progress.png` : 드라이버 · DCGM 4 · `/etc/rc.local` 병렬 실행 · 취소 안내 (①~⑤)
- `fig5_result_and_faillist.png` : 최종 결과 표 · `fail_list` / `fail_list.retry` · 작업 이력 `LOG/history.log` (①~③)
- `fig6_help_and_retry.png` : 도움말(`-h`) · 상세 로그(`lsof`) · 실패 호스트 재시도 (①~③)
- `fig7_job_and_skip_dcgm.png` : GPU job 강제 종료 확인 · `--skip-dcgm` (①~④)
- `fig8_security_rpm_fm.png` : 드라이버 보안 경고 · rpm 드라이버 삭제 · Fabric Manager 설치 (①~⑥, 본문 4절)
- `gpu_install_guide.xhtml` : 전체 설치 흐름, user 선택과 작업 이력, 실패 시 시도하는 조치, 보안 경고, rpm 드라이버 삭제, Fabric Manager 안내(별도 페이지용 본문)
- `guide_install_flow.png`, `guide_recovery_flow.png` : 위 안내에 들어가는 흐름도

## Confluence 적용 방법

1. Confluence 페이지 편집 모드에서 `fig1`~`fig8` PNG 8장을 페이지 첨부파일로 업로드합니다.
2. Source Editor(`<>`)를 열고 `gpu_install_confluence.xhtml` 전체 내용을 붙여넣은 뒤 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.
3. `gpu_install_guide.xhtml` 은 다른 페이지에 같은 방법으로 붙여넣고 `guide_*.png` 2장을 그 페이지에 첨부합니다.
