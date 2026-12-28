================================================================================
Laya Multilingual (322M) FP32 ONNX — Go 단일 실행 파일 폐쇄망 반입 패키지
대상 환경: RHEL 8.10 x86_64 (glibc 2.28) / Dual Xeon E5-2637 v2 (8코어/16스레드)
           RAM 200GB / GPU 없음 / 폐쇄망 (외부 Python 패키지·PyTorch·pip 불필요)
================================================================================

[특징]
1. 비양자화 FP32 ONNX 모델만 포함 (INT8 양자화 제외)
   - laya_multilingual_fp32.onnx (2.7MB) + laya_multilingual_fp32.onnx.data (1.2GB)
   - 두 파일은 반드시 같은 폴더(models/multilingual/)에 함께 있어야 합니다.
2. 외부 Python 패키지 불필요 (Go 단일 바이너리 laya-runner)
   - 토크나이저(mmBERT BPE) + 시퀀스 빌더 + 병렬 ORT 세션 풀(기본 4워커 × 2스레드)이
     모두 Go 바이너리 안에 내장되어 있습니다.
   - Python은 기존 worklog_ai_tsv.py 의 표준 라이브러리(urllib 등)만 사용합니다.
   - laya-runner 는 Rocky Linux 8 (glibc 2.28) 컨테이너에서 빌드되었습니다.
3. AVX2/FMA3 미지원 구형 Xeon 대응
   - 공식 Linux x86_64 libonnxruntime.so.1.32.0 (GLIBC_2.28 max) 은
     MLAS AVX2/AVX-512 커널이 별도 번역 단위로 분리되어 런타임 CPUID 디스패치로
     SSE2/AVX1 폴백합니다.
   - 반입 후 bash install.sh 의 1건 스모크 테스트로 SIGILL(exit 132) 여부를
     즉시 확인하세요. 만약 SIGILL 이 발생하면 onnxruntime 1.17.3 또는 소스 빌드
     (-march=sandybridge / 기본 x86-64)로 lib/libonnxruntime.so 를 교체해야 합니다.

[패키지 구성]
- laya-runner                : Go 병렬 실행 파일 (bench / batch / serve)
- lib/libonnxruntime.so*     : ONNX Runtime 1.32.0 CPU 공유 라이브러리 (34MB)
- models/multilingual/       : FP32 ONNX 그래프·가중치 + tokenizer.json + 설정
- install.sh                 : 오프라인 점검·1건 스모크 테스트 (pip 불필요)
- run_laya_parallel.sh       : 기존 script.sh 와 동일 사용법 래퍼 (기본 4×2 병렬)
- worklog_laya_adapter.patch : worklog_ai_tsv.py AI 호출부만 Laya /v1/systemone HTTP 로
                               교체하는 최소 패치 (stdlib urllib 만 사용)
- src/                       : Go/C 소스 코드 (재빌드용)

[서버 반입 후 실행 순서]
1) 압축 해제
   tar -xzf laya-multilingual-go-rhel8-fp32.tar.gz
   cd laya-multilingual-go-rhel8-fp32

2) 오프라인 점검 및 1건 스모크 테스트 (SIGILL 여부 즉시 확인)
   bash install.sh

3) 10건 속도·메모리 벤치마크 (권장: 4워커 × 2스레드 = 물리 8코어)
   ./laya-runner bench --workers 4 --threads 2 --count 10
   # 8워커×1스레드 비교:
   ./laya-runner bench --workers 8 --threads 1 --count 10

4) 기존 업무량 파이프라인에 어댑터 패치 적용 (기존 ollama-glimmer-rhel8 폴더에서)
   cd /경로/ollama-glimmer-rhel8
   git apply /경로/laya-multilingual-go-rhel8-fp32/worklog_laya_adapter.patch
   # (git 이 없으면: patch -p1 < .../worklog_laya_adapter.patch)

5) 병렬 실행 (기존 script.sh 와 동일한 대화형/CLI 사용법)
   WORKLOG_SCRIPT=/경로/ollama-glimmer-rhel8/script.sh bash run_laya_parallel.sh
   # 워커/스레드 변경:
   WORKERS=4 INTRA_OP_THREADS=2 WORKLOG_SCRIPT=/경로/script.sh bash run_laya_parallel.sh

   ※ 주의: script.sh 에 --laya-url 옵션이 그대로 전달(extra_args)되어 worklog_ai_tsv.py
     에서 Ollama 대신 로컬 http://127.0.0.1:11435/v1/systemone (Laya)를 호출합니다.
   ※ 참고: Laya 제로샷 체크포인트는 미세조정 전 한국어 세밀한 분류 정확도가
     Glimmer 1.5 보다 낮을 수 있으니, 기존 98건 결과와 비교 후 임계값
     (SURE_THRESHOLD, 기본 0.60)을 조정하세요.

[참고: 빌드 시점 벤치마크 (클라우드 VM 기준, 4워커 × 2스레드)]
- 10건 총 소요: 3.16초 (3.17건/초), p50=1183ms, VmRSS=2.29GB
- Go 토크나이저: Python transformers AutoTokenizer 와 100% 동일 토큰 ID 검증 완료
