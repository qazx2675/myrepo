================================================================================
Laya Multilingual (322M) FP32 ONNX — 올인원 Go 단일 실행 파일 폐쇄망 반입 패키지
대상 환경: RHEL 8.10 x86_64 (glibc 2.28) / Dual Xeon E5-2637 v2 (8코어/16스레드)
           RAM 200GB / GPU 없음 / 폐쇄망 (외부 Python 패키지·PyTorch·pip 불필요)
================================================================================

[특징]
1. 이 압축 파일 하나만 반입하면 끝 (올인원)
   - Laya FP32 ONNX 모델(1.2GB), ONNX Runtime(34MB), Go 단일 실행 파일(laya-runner),
     그리고 이미 Laya 병렬 연동이 완료된 script.sh / worklog_ai_tsv.py 가 모두 들어 있습니다.
   - 별도 패치 적용이나 pip install 없이, 기본 python3 (RHEL 8.10 표준)만 있으면 즉시 동작합니다.
2. 기존 script.sh 와 100% 동일한 사용법 + 진짜 병렬 실행
   - ./laya-runner 만 실행하면 내부적으로 로컬 포트(127.0.0.1:자동)에 Laya 4워커 × 2스레드
     병렬 서버를 백그라운드로 띄우면서 기존 script.sh 와 똑같은 대화형/CLI 흐름을 바로 실행합니다.
   - worklog_ai_tsv.py 가 ThreadPoolExecutor(workers=4)로 병렬 HTTP 요청을 보내 4개 세션을 모두 활용합니다.
   - 종료 또는 Ctrl+C 시 백그라운드 Laya 서버를 자동 정리하며, 완료분 TSV·요약이 보존됩니다.
   - 중복 targets 행은 제거·캐싱 없이 모두 유지되며, 원본 순서대로 출력됩니다.
3. 비양자화 FP32 ONNX 전용 (INT8 제외)
   - laya_multilingual_fp32.onnx (2.7MB) + laya_multilingual_fp32.onnx.data (1.2GB)
   - Python 공식 ONNXAgent 대비 7종 한국어·특수문자·멀티라인 검증에서 max_prob_diff=0.000000 일치.
   - Go 빌드는 Rocky Linux 8.10 (glibc 2.28) 컨테이너에서 GOAMD64=v1 -march=x86-64 로 수행했습니다.
4. 구형 Xeon (AVX1+F16C, AVX2/FMA3 미지원) 검증
   - qemu-x86_64 -cpu IvyBridge 환경에서 로드·세션 초기화·추론 호환성 점검을 통과했으며,
     반입 후 bash install.sh 의 1건 스모크 테스트로 대상 서버에서도 SIGILL(exit 132) 여부를 확인합니다.

[패키지 구성]
- laya-runner                : Go 병렬 실행 파일 (기본 run / bench / batch / serve)
- script.sh                  : Laya 병렬 연동 완료된 3단계 파이프라인 래퍼 (Ollama 호환 유지)
- worklog_ai_tsv.py          : Laya 병렬 호출(--laya-url/--laya-workers) 통합 완료 (stdlib 전용)
- lib/libonnxruntime.so*     : ONNX Runtime 1.32.0 CPU 공유 라이브러리 (34MB, GLIBC_2.28)
- models/multilingual/       : FP32 ONNX 그래프·가중치 + tokenizer.json + 설정
- install.sh                 : 오프라인 점검·문법 검사·1건 스모크 테스트
- run_laya_parallel.sh       : ./laya-runner run 호환 래퍼
- worklog_laya_adapter.patch : 기존 Ollama 전용 버전에 수동 반영할 때 쓰는 통합 패치
- src/                       : Go/C/H 소스 코드 (재빌드용)

[용량 및 무결성]
- 압축 파일(.tar.gz): 약 791MB / 압축 해제 후: 약 1.3GB (FP32 ONNX 가중치 1.2GB 포함)
- 반입 후 무결성 확인 (선택): sha256sum -c SHA256SUMS.txt

[서버 반입 후 실행 순서 (딱 2단계)]
1) 압축 해제 & 점검
   tar -xzf laya-multilingual-go-rhel8-fp32.tar.gz
   cd laya-multilingual-go-rhel8-fp32
   bash install.sh

2) 바로 실행 (기존 script.sh 와 동일한 대화형 화면)
   ./laya-runner

   # CLI 인자 직접 실행 예시
   ./laya-runner \
     --ref /data/기준표.xlsx \
     --incident /data/인시던트_1.xlsx /data/인시던트_2.xlsx \
     --targets /data/targets.txt \
     --output /data/result.tsv

   # 워커/스레드 또는 임계값 변경 (기본 4워커 × 2스레드, sure >= 0.60)
   ./laya-runner --laya-workers 4 --laya-threads 2 --laya-sure-threshold 0.60

   # 단독 10건 속도·메모리 벤치마크
   ./laya-runner bench --workers 4 --threads 2 --count 10

※ 참고: Laya 제로샷 체크포인트는 미세조정 전 한국어 세밀한 분류 정확도가
  Glimmer 1.5 보다 낮을 수 있으니, 기존 98건 결과와 비교 후 --laya-sure-threshold 를 조정하세요.
