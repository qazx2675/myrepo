package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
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

type CriterionEntry struct {
	Key  string
	Desc string
}

type OrderedCriteria []CriterionEntry

func renderCriterionValue(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return s
	}
	// Match laya.common.render_criterion: compact JSON with ", " and ": " separators
	var v interface{}
	if err := json.Unmarshal(trimmed, &v); err == nil {
		switch tv := v.(type) {
		case bool:
			if tv {
				return "true"
			}
			return "false"
		case float64:
			return strings.TrimSpace(string(trimmed))
		default:
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetEscapeHTML(false)
			if err := enc.Encode(v); err == nil {
				return strings.TrimSpace(buf.String())
			}
		}
	}
	return string(trimmed)
}

func (oc *OrderedCriteria) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*oc = nil
		return nil
	}
	if trimmed[0] == '[' {
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return err
		}
		entries := make([]CriterionEntry, 0, len(arr))
		for _, item := range arr {
			entries = append(entries, CriterionEntry{Key: renderCriterionValue(item), Desc: ""})
		}
		*oc = entries
		return nil
	}
	if trimmed[0] != '{' {
		return fmt.Errorf("criteria must be a JSON object or array")
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return fmt.Errorf("expected '{' in criteria")
	}
	entries := make([]CriterionEntry, 0)
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return err
		}
		key, ok := keyTok.(string)
		if !ok {
			return fmt.Errorf("expected string key in criteria")
		}
		var valRaw json.RawMessage
		if err := dec.Decode(&valRaw); err != nil {
			return err
		}
		entries = append(entries, CriterionEntry{
			Key:  key,
			Desc: renderCriterionValue(valRaw),
		})
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	*oc = entries
	return nil
}

type OrderedQuestionEntry struct {
	Name         string
	Type         string
	Instructions string
	Criteria     OrderedCriteria
}

type OrderedQuestions []OrderedQuestionEntry

func (oq *OrderedQuestions) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*oq = nil
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return fmt.Errorf("questions must be a JSON object")
	}
	entries := make([]OrderedQuestionEntry, 0)
	for dec.More() {
		nameTok, err := dec.Token()
		if err != nil {
			return err
		}
		name, ok := nameTok.(string)
		if !ok {
			return fmt.Errorf("expected string key in questions")
		}
		var q struct {
			Type         string          `json:"type"`
			Instructions json.RawMessage `json:"instructions"`
			Criteria     OrderedCriteria `json:"criteria"`
		}
		if err := dec.Decode(&q); err != nil {
			return err
		}
		entries = append(entries, OrderedQuestionEntry{
			Name:         name,
			Type:         q.Type,
			Instructions: renderCriterionValue(q.Instructions),
			Criteria:     q.Criteria,
		})
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	*oq = entries
	return nil
}

func defaultBaseDir() string {
	exe, err := os.Executable()
	if err == nil {
		if resolved, err2 := filepath.EvalSymlinks(exe); err2 == nil {
			return filepath.Dir(resolved)
		}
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
	direct := []string{
		filepath.Join(base, "lib", "libonnxruntime.so"),
	}
	for _, p := range direct {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	if matches, err := filepath.Glob(filepath.Join(base, "lib", "libonnxruntime.so.*")); err == nil && len(matches) > 0 {
		sort.Strings(matches)
		return matches[len(matches)-1], nil
	}
	for _, p := range []string{"/usr/local/lib/libonnxruntime.so", "/usr/lib64/libonnxruntime.so"} {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("libonnxruntime.so not found next to binary (%s/lib/) or system paths", base)
}

func NewLayaEngine(modelDir, ortLib string, workers, intraOp, interOp int, quiet bool) (*LayaEngine, error) {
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

	if !quiet {
		fmt.Fprintf(os.Stderr, "[INFO] Laya ORT %s 로드 완료 (tokenizer %.1fms, %d세션×%d스레드 %.1fms, max_len=%d, head=%d)\n",
			env.Version(), tokMs, workers, intraOp, sessMs, cfg.MaxLen, cfg.HeadMaxLen)
	}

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
	seq := BuildChoiceSequence(le.tok, state, instructions, keys, descriptions, le.cfg.MaxLen, le.cfg.HeadMaxLen)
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

func envIntDefault(name string, def int) int {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return def
	}
	return n
}

func envFloatDefault(name string, def float64) float64 {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 || f > 1 {
		return def
	}
	return f
}

func cmdBench(args []string) int {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	base := defaultBaseDir()
	modelDir := fs.String("model-dir", filepath.Join(base, "models", "multilingual"), "ONNX 모델 폴더 경로")
	ortLib := fs.String("ort-lib", "", "libonnxruntime.so 경로")
	workers := fs.Int("workers", envIntDefault("WORKERS", 4), "병렬 워커(세션) 수 (Dual Xeon E5-2637 v2 권장: 4)")
	threads := fs.Int("threads", envIntDefault("INTRA_OP_THREADS", 2), "워커당 intra_op 스레드 수 (권장: 2)")
	interOp := fs.Int("inter-op", envIntDefault("INTER_OP_THREADS", 1), "워커당 inter_op 스레드 수 (기본: 1)")
	count := fs.Int("count", 10, "벤치마크 추론 건수 (기본: 10)")
	sureThresh := fs.Float64("sure-threshold", envFloatDefault("SURE_THRESHOLD", 0.60), "sure 판정 top 확률 임계값")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	eng, err := NewLayaEngine(*modelDir, *ortLib, *workers, *threads, *interOp, false)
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
	workers := fs.Int("workers", envIntDefault("WORKERS", 4), "병렬 워커(세션) 수")
	threads := fs.Int("threads", envIntDefault("INTRA_OP_THREADS", 2), "워커당 intra_op 스레드 수")
	interOp := fs.Int("inter-op", envIntDefault("INTER_OP_THREADS", 1), "워커당 inter_op 스레드 수")
	sureThresh := fs.Float64("sure-threshold", envFloatDefault("SURE_THRESHOLD", 0.60), "sure 판정 top 확률 임계값")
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

	eng, err := NewLayaEngine(*modelDir, *ortLib, *workers, *threads, *interOp, false)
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
	Model     string           `json:"model"`
	State     json.RawMessage  `json:"state"`
	Questions OrderedQuestions `json:"questions"`
}

func stateToString(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}

func newSystemOneMux(getEngine func() (*LayaEngine, error, string), workers, intraOp int, sureThresh float64) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		eng, loadErr, status := getEngine()
		rss, hwm := readProcMemMB()
		resp := map[string]interface{}{
			"status":   status,
			"workers":  workers,
			"intra_op": intraOp,
			"rss_mb":   Round4(rss),
			"hwm_mb":   Round4(hwm),
		}
		if eng != nil {
			resp["ort_version"] = eng.env.Version()
		}
		if loadErr != nil {
			resp["error"] = loadErr.Error()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})

	// TypeSafe Jev / Ollama compatible POST /v1/systemone (preserves exact criteria insertion order)
	mux.HandleFunc("/v1/systemone", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		eng, loadErr, _ := waitEngineReady(getEngine)
		if loadErr != nil {
			http.Error(w, "laya engine load failed: "+loadErr.Error(), http.StatusInternalServerError)
			return
		}
		var req SystemOneRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
			return
		}
		stateStr := stateToString(req.State)
		answers := make(map[string]interface{}, len(req.Questions))
		for _, q := range req.Questions {
			if len(q.Criteria) == 0 {
				http.Error(w, "choice criteria required for "+q.Name, http.StatusBadRequest)
				return
			}
			keys := make([]string, len(q.Criteria))
			descs := make([]string, len(q.Criteria))
			for i, c := range q.Criteria {
				keys[i] = c.Key
				descs[i] = c.Desc
			}
			dec, err := eng.DecideChoice(stateStr, q.Instructions, keys, descs, sureThresh)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			answers[q.Name] = map[string]interface{}{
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
	return mux
}

func waitEngineReady(getEngine func() (*LayaEngine, error, string)) (*LayaEngine, error, string) {
	for {
		eng, err, status := getEngine()
		if status != "loading" {
			return eng, err, status
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func cmdServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	base := defaultBaseDir()
	modelDir := fs.String("model-dir", filepath.Join(base, "models", "multilingual"), "ONNX 모델 폴더 경로")
	ortLib := fs.String("ort-lib", "", "libonnxruntime.so 경로")
	listen := fs.String("listen", "127.0.0.1:11435", "바인딩 주소 (기본: 127.0.0.1:11435)")
	workers := fs.Int("workers", envIntDefault("WORKERS", 4), "병렬 워커(세션) 수")
	threads := fs.Int("threads", envIntDefault("INTRA_OP_THREADS", 2), "워커당 intra_op 스레드 수")
	interOp := fs.Int("inter-op", envIntDefault("INTER_OP_THREADS", 1), "워커당 inter_op 스레드 수")
	sureThresh := fs.Float64("sure-threshold", envFloatDefault("SURE_THRESHOLD", 0.60), "sure 판정 top 확률 임계값")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	eng, err := NewLayaEngine(*modelDir, *ortLib, *workers, *threads, *interOp, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[ERROR] %v\n", err)
		return 1
	}
	defer eng.Close()

	mux := newSystemOneMux(func() (*LayaEngine, error, string) {
		return eng, nil, "ok"
	}, *workers, *threads, *sureThresh)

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

// cmdRun is the default entrypoint (./laya-runner [script.sh args...]).
// It preloads Laya silently in the background while launching script.sh immediately
// with identical interactive/CLI UX and automatic lifecycle cleanup.
func cmdRun(args []string) int {
	base := defaultBaseDir()
	modelDir := filepath.Join(base, "models", "multilingual")
	if envDir := strings.TrimSpace(os.Getenv("MODEL_DIR")); envDir != "" {
		modelDir = envDir
	}
	ortLib := strings.TrimSpace(os.Getenv("ORT_LIB"))
	scriptPath := filepath.Join(base, "script.sh")
	if envScript := strings.TrimSpace(os.Getenv("WORKLOG_SCRIPT")); envScript != "" {
		scriptPath = envScript
	}
	workers := envIntDefault("WORKERS", 4)
	threads := envIntDefault("INTRA_OP_THREADS", 2)
	interOp := envIntDefault("INTER_OP_THREADS", 1)
	sureThresh := envFloatDefault("SURE_THRESHOLD", 0.60)

	forwarded := make([]string, 0, len(args))
	skipEngine := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		needVal := func(name string) (string, bool) {
			if i+1 >= len(args) {
				fmt.Fprintf(os.Stderr, "[ERROR] 옵션 %s 에 값이 필요합니다.\n", name)
				return "", false
			}
			i++
			return args[i], true
		}
		switch a {
		case "--laya-workers":
			v, ok := needVal(a)
			if !ok {
				return 2
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				fmt.Fprintf(os.Stderr, "[ERROR] --laya-workers 값은 1 이상의 정수여야 합니다: %s\n", v)
				return 2
			}
			workers = n
		case "--laya-threads":
			v, ok := needVal(a)
			if !ok {
				return 2
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				fmt.Fprintf(os.Stderr, "[ERROR] --laya-threads 값은 1 이상의 정수여야 합니다: %s\n", v)
				return 2
			}
			threads = n
		case "--laya-inter-op":
			v, ok := needVal(a)
			if !ok {
				return 2
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				fmt.Fprintf(os.Stderr, "[ERROR] --laya-inter-op 값은 1 이상의 정수여야 합니다: %s\n", v)
				return 2
			}
			interOp = n
		case "--laya-sure-threshold":
			v, ok := needVal(a)
			if !ok {
				return 2
			}
			f, err := strconv.ParseFloat(v, 64)
			if err != nil || f < 0 || f > 1 {
				fmt.Fprintf(os.Stderr, "[ERROR] --laya-sure-threshold 값은 0.0~1.0 범위여야 합니다: %s\n", v)
				return 2
			}
			sureThresh = f
		case "--model-dir":
			v, ok := needVal(a)
			if !ok {
				return 2
			}
			modelDir = v
		case "--ort-lib":
			v, ok := needVal(a)
			if !ok {
				return 2
			}
			ortLib = v
		case "--worklog-script":
			v, ok := needVal(a)
			if !ok {
				return 2
			}
			scriptPath = v
		case "--dry-run":
			skipEngine = true
			forwarded = append(forwarded, a)
		case "--mode":
			if i+1 < len(args) && args[i+1] == "rule-only" {
				skipEngine = true
			}
			forwarded = append(forwarded, a)
		default:
			forwarded = append(forwarded, a)
		}
	}

	if _, err := os.Stat(scriptPath); err != nil {
		fmt.Fprintf(os.Stderr, "[ERROR] script.sh 를 찾을 수 없습니다: %s (--worklog-script 로 지정 가능)\n", scriptPath)
		return 1
	}

	var srv *http.Server
	var mu sync.Mutex
	var loadedEng *LayaEngine
	var loadErr error
	loadStatus := "loading"
	layaURL := ""

	if !skipEngine {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			fmt.Fprintf(os.Stderr, "[ERROR] 로컬 포트 바인딩 실패: %v\n", err)
			return 1
		}
		layaURL = "http://" + ln.Addr().String() + "/v1/systemone"

		getEngine := func() (*LayaEngine, error, string) {
			mu.Lock()
			defer mu.Unlock()
			return loadedEng, loadErr, loadStatus
		}
		mux := newSystemOneMux(getEngine, workers, threads, sureThresh)
		srv = &http.Server{Handler: mux}
		go func() {
			_ = srv.Serve(ln)
		}()

		go func() {
			eng, err := NewLayaEngine(modelDir, ortLib, workers, threads, interOp, true)
			mu.Lock()
			loadedEng = eng
			loadErr = err
			if err != nil {
				loadStatus = "error"
				fmt.Fprintf(os.Stderr, "\n[ERROR] Laya 엔진 백그라운드 로드 실패: %v\n", err)
			} else {
				loadStatus = "ok"
			}
			mu.Unlock()
		}()
	}

	cmdArgs := []string{scriptPath}
	if layaURL != "" {
		cmdArgs = append(cmdArgs,
			"--laya-url", layaURL,
			"--laya-workers", strconv.Itoa(workers),
			"--laya-sure-threshold", strconv.FormatFloat(sureThresh, 'f', -1, 64),
		)
	} else {
		cmdArgs = append(cmdArgs,
			"--laya-workers", strconv.Itoa(workers),
			"--laya-sure-threshold", strconv.FormatFloat(sureThresh, 'f', -1, 64),
		)
	}
	cmdArgs = append(cmdArgs, forwarded...)

	child := exec.Command("bash", cmdArgs...)
	child.Stdin = os.Stdin
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	if err := child.Start(); err != nil {
		signal.Stop(sigCh)
		if srv != nil {
			_ = srv.Close()
		}
		mu.Lock()
		if loadedEng != nil {
			loadedEng.Close()
		}
		mu.Unlock()
		fmt.Fprintf(os.Stderr, "[ERROR] script.sh 실행 실패: %v\n", err)
		return 1
	}

	go func() {
		for sig := range sigCh {
			if child.Process != nil {
				_ = child.Process.Signal(sig)
			}
		}
	}()

	waitErr := child.Wait()
	signal.Stop(sigCh)
	close(sigCh)

	if srv != nil {
		_ = srv.Close()
	}
	mu.Lock()
	if loadedEng != nil {
		loadedEng.Close()
	}
	mu.Unlock()

	if waitErr != nil {
		if exitErr, ok := waitErr.(*exec.ExitError); ok {
			return exitErr.ExitCode()
		}
		return 1
	}
	return 0
}

func usage() {
	fmt.Fprintf(os.Stderr, `사용법:
  ./laya-runner [기존 script.sh 옵션...]     # 기본: 기존 script.sh 와 동일한 대화형/CLI 실행 (내부 Laya 병렬 자동 기동)
  ./laya-runner run [옵션...]                # 위와 동일
  ./laya-runner bench [옵션...]              # 단독 추론 속도·메모리 벤치마크 (기본 workers=4, threads=2)
  ./laya-runner batch [옵션...]              # JSONL 입력 병렬 처리 (원본 순서 및 중복 행 유지)
  ./laya-runner serve [옵션...]              # 로컬 TypeSafe Jev / Ollama 호환 POST /v1/systemone HTTP 서버

기본 실행 추가 옵션 (script.sh 옵션과 함께 사용 가능):
  --laya-workers N         병렬 ORT 세션 수 (기본: 4, 환경변수 WORKERS)
  --laya-threads N         세션당 intra_op 스레드 수 (기본: 2, 환경변수 INTRA_OP_THREADS)
  --laya-sure-threshold F  sure 판정 top 확률 임계값 (기본: 0.60, 환경변수 SURE_THRESHOLD)
  --model-dir PATH         ONNX 모델 폴더 경로 (기본: ./models/multilingual)
  --ort-lib PATH           libonnxruntime.so 경로 (기본: ./lib/libonnxruntime.so*)
  --worklog-script PATH    script.sh 경로 (기본: ./script.sh)

예시:
  ./laya-runner
  ./laya-runner --ref 기준표.xlsx --incident 인시던트1.xlsx 인시던트2.xlsx --targets targets.txt
  ./laya-runner bench --workers 4 --threads 2 --count 10
`)
}

func main() {
	if len(os.Args) < 2 {
		os.Exit(cmdRun(nil))
	}
	sub := os.Args[1]
	rest := os.Args[2:]
	var rc int
	switch sub {
	case "run":
		rc = cmdRun(rest)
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
		if strings.HasPrefix(sub, "-") {
			rc = cmdRun(os.Args[1:])
		} else {
			fmt.Fprintf(os.Stderr, "[ERROR] 알 수 없는 명령: %s\n", sub)
			usage()
			rc = 2
		}
	}
	os.Exit(rc)
}
