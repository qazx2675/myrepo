package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type EngineConfig struct {
	MaxLen      int       `json:"max_len"`
	HeadMaxLen  int       `json:"head_max_len"`
	Temperature []float64 `json:"temperature"`
}

type LayaEngine struct {
	env     *OrtEnv
	pool    *SessionPool
	tok     *BPETokenizer
	cfg     EngineConfig
	workers int
	intraOp int
	interOp int
}

type ChoiceDecision struct {
	Choice           string             `json:"choice"`
	Index            int                `json:"index"`
	Probabilities    map[string]float64 `json:"probabilities"`
	Confidence       float64            `json:"confidence"`
	AnswerConfidence float64            `json:"answer_confidence"`
	Verdict          string             `json:"verdict"` // "sure" | "unsure"
	Tokens           int                `json:"tokens"`
	ElapsedMs        float64            `json:"elapsed_ms"`
}

func defaultBaseDir() string {
	exe, err := os.Executable()
	if err == nil {
		return filepath.Dir(exe)
	}
	return "."
}

func loadEngineConfig(modelDir string) EngineConfig {
	cfg := EngineConfig{MaxLen: 1024, HeadMaxLen: 256, Temperature: []float64{1.0, 1.0, 1.0}}
	data, err := os.ReadFile(filepath.Join(modelDir, "rl_agent_config.json"))
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	if cfg.MaxLen <= 0 {
		cfg.MaxLen = 1024
	}
	if cfg.HeadMaxLen <= 0 {
		cfg.HeadMaxLen = 256
	}
	if len(cfg.Temperature) == 0 || cfg.Temperature[0] <= 0 {
		cfg.Temperature = []float64{1.0, 1.0, 1.0}
	}
	return cfg
}

func resolveModelFile(modelDir string) (string, error) {
	candidates := []string{
		"laya_multilingual_fp32.onnx",
		"model.onnx",
	}
	for _, name := range candidates {
		p := filepath.Join(modelDir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("ONNX model file not found in %s (expected laya_multilingual_fp32.onnx or model.onnx)", modelDir)
}

func resolveTokenizerFile(modelDir string) (string, error) {
	candidates := []string{
		filepath.Join(modelDir, "tokenizer", "tokenizer.json"),
		filepath.Join(modelDir, "tokenizer.json"),
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("tokenizer.json not found under %s", modelDir)
}

func resolveOrtLib(libPath string) (string, error) {
	if libPath != "" {
		if _, err := os.Stat(libPath); err == nil {
			return libPath, nil
		}
		return "", fmt.Errorf("libonnxruntime.so not found at %s", libPath)
	}
	base := defaultBaseDir()
	candidates := []string{
		filepath.Join(base, "lib", "libonnxruntime.so"),
		filepath.Join(base, "lib", "libonnxruntime.so.1.32.0"),
		"/usr/local/lib/libonnxruntime.so",
		"/usr/lib64/libonnxruntime.so",
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("libonnxruntime.so not found next to binary (%s/lib/) or system paths", base)
}

func NewLayaEngine(modelDir, ortLib string, workers, intraOp, interOp int) (*LayaEngine, error) {
	if workers < 1 {
		workers = 1
	}
	if intraOp < 1 {
		intraOp = 1
	}
	if interOp < 1 {
		interOp = 1
	}
	soPath, err := resolveOrtLib(ortLib)
	if err != nil {
		return nil, err
	}
	modelFile, err := resolveModelFile(modelDir)
	if err != nil {
		return nil, err
	}
	tokFile, err := resolveTokenizerFile(modelDir)
	if err != nil {
		return nil, err
	}

	t0 := time.Now()
	tok, err := LoadBPETokenizer(tokFile)
	if err != nil {
		return nil, err
	}
	tokMs := float64(time.Since(t0).Microseconds()) / 1000.0

	cfg := loadEngineConfig(modelDir)
	env, err := NewOrtEnv(soPath, 3 /* ORT_LOGGING_LEVEL_ERROR */)
	if err != nil {
		return nil, err
	}

	t1 := time.Now()
	pool, err := NewSessionPool(env, modelFile, workers, intraOp, interOp)
	if err != nil {
		env.Close()
		return nil, err
	}
	sessMs := float64(time.Since(t1).Microseconds()) / 1000.0

	fmt.Fprintf(os.Stderr, "[INFO] Laya ORT %s 로드 완료 (tokenizer %.1fms, %d세션×%d스레드 %.1fms, max_len=%d, head=%d)\n",
		env.Version(), tokMs, workers, intraOp, sessMs, cfg.MaxLen, cfg.HeadMaxLen)

	return &LayaEngine{
		env:     env,
		pool:    pool,
		tok:     tok,
		cfg:     cfg,
		workers: workers,
		intraOp: intraOp,
		interOp: interOp,
	}, nil
}

func (le *LayaEngine) Close() {
	if le.pool != nil {
		le.pool.Close()
	}
	if le.env != nil {
		le.env.Close()
	}
}

func (le *LayaEngine) DecideChoice(state, instructions string, keys, descriptions []string, sureThreshold float64) (ChoiceDecision, error) {
	t0 := time.Now()
	seq := BuildChoiceSequence(le.tok, state, instructions, descriptions, le.cfg.MaxLen, le.cfg.HeadMaxLen)
	if seq.NumOptions == 0 {
		return ChoiceDecision{}, fmt.Errorf("no valid options after sequence encoding")
	}

	sess := le.pool.Acquire()
	logits, _, err := sess.Run(seq)
	le.pool.Release(sess)
	if err != nil {
		return ChoiceDecision{}, err
	}

	temp := le.cfg.Temperature[0]
	probs := Softmax(logits, seq.NumOptions, temp)
	bestIdx, topP := TopProb(probs)
	conf := EntropyConfidence(probs)
	probMap := make(map[string]float64, seq.NumOptions)
	for i := 0; i < seq.NumOptions && i < len(keys); i++ {
		probMap[keys[i]] = Round4(probs[i])
	}
	verdict := "unsure"
	if topP >= sureThreshold {
		verdict = "sure"
	}
	return ChoiceDecision{
		Choice:           keys[bestIdx],
		Index:            bestIdx,
		Probabilities:    probMap,
		Confidence:       Round4(conf),
		AnswerConfidence: Round4(topP),
		Verdict:          verdict,
		Tokens:           len(seq.InputIDs),
		ElapsedMs:        float64(time.Since(t0).Microseconds()) / 1000.0,
	}, nil
}

func readProcMemMB() (rssMB, hwmMB float64) {
	f, err := os.Open("/proc/self/status")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseFloat(fields[1], 64); err == nil {
					rssMB = kb / 1024.0
				}
			}
		} else if strings.HasPrefix(line, "VmHWM:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseFloat(fields[1], 64); err == nil {
					hwmMB = kb / 1024.0
				}
			}
		}
	}
	return rssMB, hwmMB
}

func cmdBench(args []string) int {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	base := defaultBaseDir()
	modelDir := fs.String("model-dir", filepath.Join(base, "models", "multilingual"), "ONNX 모델 폴더 경로")
	ortLib := fs.String("ort-lib", "", "libonnxruntime.so 경로")
	workers := fs.Int("workers", 4, "병렬 워커(세션) 수 (Dual Xeon E5-2637 v2 권장: 4)")
	threads := fs.Int("threads", 2, "워커당 intra_op 스레드 수 (권장: 2)")
	interOp := fs.Int("inter-op", 1, "워커당 inter_op 스레드 수 (기본: 1)")
	count := fs.Int("count", 10, "벤치마크 추론 건수 (기본: 10)")
	sureThresh := fs.Float64("sure-threshold", 0.60, "sure 판정 top 확률 임계값")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	eng, err := NewLayaEngine(*modelDir, *ortLib, *workers, *threads, *interOp)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[ERROR] %v\n", err)
		return 1
	}
	defer eng.Close()

	keys := []string{"0", "1", "2", "3", "4", "5", "-1"}
	opts := []string{
		"서버운영 / OS 재설치 / OO 등 N대 OS 재설치",
		"서버운영 / OS 패치 / OO 서버 OS 보안 패치",
		"계정관리 / 권한 변경 / OO 계정 권한 변경",
		"네트워크 / 방화벽 오픈 / OO 방화벽 정책 추가",
		"스토리지 / 볼륨 증설 / OO 볼륨 용량 증설",
		"백업복구 / 파일 복구 / OO 백업 데이터 복구",
		"해당 없음 (후보에 맞는 항목 없음)",
	}
	ins := "인시던트 상세 내용을 읽고 가장 알맞은 기준표 후보 번호 하나를 선택하세요."
	samples := []string{
		"가상 서버 web01 등 12대 Rocky 8.10 OS 재설치 요청드립니다.",
		"was02, was03 서버 리눅스 커널 보안 패치 적용 부탁드립니다.",
		"홍길동 대리 LDAP 계정 비밀번호 초기화 및 sudo 권한 변경 요청.",
		"방화벽 10.1.2.3 -> 10.2.3.4 443/tcp 정책 오픈 부탁드립니다.",
		"DB 서버 /data 파티션 사용률 92%로 500GB 증설 요청합니다.",
		"어제 삭제된 /app/conf/app.xml 파일 백업본에서 복구 부탁드립니다.",
		"신규 개발 서버 rocky9-dev01 OS 설치 및 기본 계정 생성 요청.",
		"취약점 점검 조치로 OpenSSH 보안 패치 일괄 업데이트 진행 요청.",
		"외주 개발자 임시 계정 접근 권한 부여 요청 (기간 1개월).",
		"신규 모니터링 서버 수집 포트 9100 방화벽 허용 신청합니다.",
	}

	// Warm-up 1 call
	if _, err := eng.DecideChoice(samples[0], ins, keys, opts, *sureThresh); err != nil {
		fmt.Fprintf(os.Stderr, "[ERROR] warmup failed: %v\n", err)
		return 1
	}

	n := *count
	if n < 1 {
		n = 1
	}
	type itemRes struct {
		idx int
		dec ChoiceDecision
		err error
	}
	results := make([]itemRes, n)
	jobs := make(chan int, n)
	for i := 0; i < n; i++ {
		jobs <- i
	}
	close(jobs)

	tStart := time.Now()
	var wg sync.WaitGroup
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				s := samples[i%len(samples)]
				dec, err := eng.DecideChoice(s, ins, keys, opts, *sureThresh)
				results[i] = itemRes{idx: i, dec: dec, err: err}
			}
		}()
	}
	wg.Wait()
	totalMs := float64(time.Since(tStart).Microseconds()) / 1000.0

	latencies := make([]float64, 0, n)
	errs := 0
	for _, r := range results {
		if r.err != nil {
			errs++
			fmt.Fprintf(os.Stderr, "[FAIL] #%d: %v\n", r.idx+1, r.err)
			continue
		}
		latencies = append(latencies, r.dec.ElapsedMs)
		fmt.Printf("[%2d/%d] choice=%-2s verdict=%-6s top=%.4f conf=%.4f tok=%d %.1fms\n",
			r.idx+1, n, r.dec.Choice, r.dec.Verdict, r.dec.AnswerConfidence, r.dec.Confidence, r.dec.Tokens, r.dec.ElapsedMs)
	}
	sort.Float64s(latencies)
	p50, p95 := 0.0, 0.0
	if len(latencies) > 0 {
		p50 = latencies[len(latencies)/2]
		idx95 := int(float64(len(latencies)-1) * 0.95)
		p95 = latencies[idx95]
	}
	rss, hwm := readProcMemMB()
	tput := 0.0
	if totalMs > 0 {
		tput = float64(len(latencies)) / (totalMs / 1000.0)
	}
	fmt.Printf("\n=== Laya FP32 ONNX 벤치마크 요약 ===\n")
	fmt.Printf("설정      : workers=%d, intra_op=%d, inter_op=%d (총 %d스레드)\n", *workers, *threads, *interOp, (*workers)*(*threads))
	fmt.Printf("건수/오류 : %d건 / 오류 %d건\n", n, errs)
	fmt.Printf("총 소요   : %.1f ms (처리량 %.2f건/초)\n", totalMs, tput)
	fmt.Printf("지연 시간 : p50=%.1f ms / p95=%.1f ms\n", p50, p95)
	fmt.Printf("메모리    : VmRSS=%.1f MB / VmHWM=%.1f MB\n", rss, hwm)
	if errs > 0 {
		return 1
	}
	return 0
}

type BatchJob struct {
	ID           string   `json:"id"`
	State        string   `json:"state"`
	Instructions string   `json:"instructions"`
	Keys         []string `json:"keys"`
	Options      []string `json:"options"`
}

type BatchOut struct {
	ID         string             `json:"id"`
	OK         bool               `json:"ok"`
	Error      string             `json:"error,omitempty"`
	Choice     string             `json:"choice,omitempty"`
	Confidence float64            `json:"confidence,omitempty"`
	AnswerConf float64            `json:"answer_confidence,omitempty"`
	Verdict    string             `json:"verdict,omitempty"`
	Probs      map[string]float64 `json:"probabilities,omitempty"`
	Tokens     int                `json:"tokens,omitempty"`
	ElapsedMs  float64            `json:"elapsed_ms,omitempty"`
}

func cmdBatch(args []string) int {
	fs := flag.NewFlagSet("batch", flag.ContinueOnError)
	base := defaultBaseDir()
	modelDir := fs.String("model-dir", filepath.Join(base, "models", "multilingual"), "ONNX 모델 폴더 경로")
	ortLib := fs.String("ort-lib", "", "libonnxruntime.so 경로")
	inputPath := fs.String("input", "-", "입력 JSONL 경로 (- = stdin)")
	outputPath := fs.String("output", "-", "출력 JSONL 경로 (- = stdout)")
	workers := fs.Int("workers", 4, "병렬 워커(세션) 수")
	threads := fs.Int("threads", 2, "워커당 intra_op 스레드 수")
	interOp := fs.Int("inter-op", 1, "워커당 inter_op 스레드 수")
	sureThresh := fs.Float64("sure-threshold", 0.60, "sure 판정 top 확률 임계값")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	var in io.Reader = os.Stdin
	if *inputPath != "-" {
		f, err := os.Open(*inputPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[ERROR] open input: %v\n", err)
			return 1
		}
		defer f.Close()
		in = f
	}
	jobs := make([]BatchJob, 0)
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var j BatchJob
		if err := json.Unmarshal([]byte(line), &j); err != nil {
			fmt.Fprintf(os.Stderr, "[ERROR] parse JSONL line: %v\n", err)
			return 1
		}
		if len(j.Keys) == 0 {
			j.Keys = make([]string, len(j.Options))
			for i := range j.Options {
				j.Keys[i] = strconv.Itoa(i)
			}
		}
		if j.Instructions == "" {
			j.Instructions = "인시던트 상세 내용을 읽고 가장 알맞은 기준표 후보 번호 하나를 선택하세요."
		}
		jobs = append(jobs, j)
	}
	if err := sc.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "[ERROR] read input: %v\n", err)
		return 1
	}

	eng, err := NewLayaEngine(*modelDir, *ortLib, *workers, *threads, *interOp)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[ERROR] %v\n", err)
		return 1
	}
	defer eng.Close()

	outs := make([]BatchOut, len(jobs))
	idxCh := make(chan int, len(jobs))
	for i := range jobs {
		idxCh <- i
	}
	close(idxCh)

	tStart := time.Now()
	var wg sync.WaitGroup
	var doneMu sync.Mutex
	doneCnt := 0
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range idxCh {
				j := jobs[idx]
				dec, err := eng.DecideChoice(j.State, j.Instructions, j.Keys, j.Options, *sureThresh)
				if err != nil {
					outs[idx] = BatchOut{ID: j.ID, OK: false, Error: err.Error()}
				} else {
					outs[idx] = BatchOut{
						ID:         j.ID,
						OK:         true,
						Choice:     dec.Choice,
						Confidence: dec.Confidence,
						AnswerConf: dec.AnswerConfidence,
						Verdict:    dec.Verdict,
						Probs:      dec.Probabilities,
						Tokens:     dec.Tokens,
						ElapsedMs:  dec.ElapsedMs,
					}
				}
				doneMu.Lock()
				doneCnt++
				fmt.Fprintf(os.Stderr, "[%d/%d] id=%s -> choice=%s (%s, %.1fms)\n",
					doneCnt, len(jobs), j.ID, outs[idx].Choice, outs[idx].Verdict, outs[idx].ElapsedMs)
				doneMu.Unlock()
			}
		}()
	}
	wg.Wait()

	var out io.Writer = os.Stdout
	if *outputPath != "-" {
		f, err := os.Create(*outputPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[ERROR] create output: %v\n", err)
			return 1
		}
		defer f.Close()
		out = f
	}
	bw := bufio.NewWriter(out)
	for _, o := range outs {
		b, _ := json.Marshal(o)
		bw.Write(b)
		bw.WriteByte('\n')
	}
	bw.Flush()
	fmt.Fprintf(os.Stderr, "[INFO] 배치 완료: %d건, 총 %.2fs (workers=%d, threads=%d)\n",
		len(jobs), time.Since(tStart).Seconds(), *workers, *threads)
	return 0
}

type SystemOneRequest struct {
	Model     string                 `json:"model"`
	State     json.RawMessage        `json:"state"`
	Questions map[string]interface{} `json:"questions"`
}

func stateToString(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}

func cmdServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	base := defaultBaseDir()
	modelDir := fs.String("model-dir", filepath.Join(base, "models", "multilingual"), "ONNX 모델 폴더 경로")
	ortLib := fs.String("ort-lib", "", "libonnxruntime.so 경로")
	listen := fs.String("listen", "127.0.0.1:11435", "바인딩 주소 (기본: 127.0.0.1:11435)")
	workers := fs.Int("workers", 4, "병렬 워커(세션) 수")
	threads := fs.Int("threads", 2, "워커당 intra_op 스레드 수")
	interOp := fs.Int("inter-op", 1, "워커당 inter_op 스레드 수")
	sureThresh := fs.Float64("sure-threshold", 0.60, "sure 판정 top 확률 임계값")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	eng, err := NewLayaEngine(*modelDir, *ortLib, *workers, *threads, *interOp)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[ERROR] %v\n", err)
		return 1
	}
	defer eng.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		rss, hwm := readProcMemMB()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":      "ok",
			"ort_version": eng.env.Version(),
			"workers":     eng.workers,
			"intra_op":    eng.intraOp,
			"rss_mb":      Round4(rss),
			"hwm_mb":      Round4(hwm),
		})
	})

	// TypeSafe Jev / Ollama compatible POST /v1/systemone
	mux.HandleFunc("/v1/systemone", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req SystemOneRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
			return
		}
		stateStr := stateToString(req.State)
		answers := make(map[string]interface{}, len(req.Questions))
		for qName, qRaw := range req.Questions {
			qm, ok := qRaw.(map[string]interface{})
			if !ok {
				http.Error(w, "invalid question schema for "+qName, http.StatusBadRequest)
				return
			}
			ins, _ := qm["instructions"].(string)
			crit, ok := qm["criteria"].(map[string]interface{})
			if !ok || len(crit) == 0 {
				http.Error(w, "choice criteria object required for "+qName, http.StatusBadRequest)
				return
			}
			keys := make([]string, 0, len(crit))
			for k := range crit {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			descs := make([]string, len(keys))
			for i, k := range keys {
				v := crit[k]
				if s, ok := v.(string); ok && s != "" {
					descs[i] = s
				} else {
					descs[i] = k
				}
			}
			dec, err := eng.DecideChoice(stateStr, ins, keys, descs, *sureThresh)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			answers[qName] = map[string]interface{}{
				"type":              "choice",
				"choice":            dec.Choice,
				"probabilities":     dec.Probabilities,
				"confidence":        dec.Confidence,
				"answer_confidence": dec.AnswerConfidence,
				"verdict":           dec.Verdict,
				"tokens":            dec.Tokens,
				"elapsed_ms":        dec.ElapsedMs,
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"model":   "laya-multilingual-fp32",
			"answers": answers,
		})
	})

	srv := &http.Server{Addr: *listen, Handler: mux}
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Fprintf(os.Stderr, "\n[INFO] 종료 신호 수신 — Laya HTTP 서버 중지 중...\n")
		_ = srv.Close()
	}()

	fmt.Fprintf(os.Stderr, "[INFO] Laya /v1/systemone 서버 시작: http://%s (workers=%d, threads=%d)\n",
		*listen, *workers, *threads)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "[ERROR] server failed: %v\n", err)
		return 1
	}
	return 0
}

func usage() {
	fmt.Fprintf(os.Stderr, `사용법: laya-runner <bench|batch|serve> [옵션]

서브커맨드:
  bench   10건 단독 추론 속도·메모리 벤치마크 (기본 workers=4, threads=2)
  batch   JSONL 입력 병렬 처리 (원본 순서 및 중복 행 유지)
  serve   로컬 TypeSafe Jev / Ollama 호환 POST /v1/systemone HTTP 서버

예시:
  ./laya-runner bench --workers 4 --threads 2 --count 10
  ./laya-runner batch --input jobs.jsonl --output out.jsonl --workers 4 --threads 2
  ./laya-runner serve --listen 127.0.0.1:11435 --workers 4 --threads 2
`)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	sub := os.Args[1]
	rest := os.Args[2:]
	var rc int
	switch sub {
	case "bench":
		rc = cmdBench(rest)
	case "batch":
		rc = cmdBatch(rest)
	case "serve":
		rc = cmdServe(rest)
	case "-h", "--help", "help":
		usage()
		rc = 0
	default:
		fmt.Fprintf(os.Stderr, "[ERROR] 알 수 없는 명령: %s\n", sub)
		usage()
		rc = 2
	}
	os.Exit(rc)
}
