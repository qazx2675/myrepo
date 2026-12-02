package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var progressInterval = 5 * time.Second

// lineWriter 는 io.Writer 를 구현해 스트리밍 출력을 줄 단위로 onLine 콜백에 전달하고
// 총 바이트 수 및 진단용 앞부분 스니펫(최대 1024바이트)을 함께 기록한다.
type lineWriter struct {
	mu      sync.Mutex
	buf     []byte
	total   int
	snippet bytes.Buffer
	onLine  func(string)
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.total += len(p)
	if w.snippet.Len() < 1024 {
		rem := 1024 - w.snippet.Len()
		if len(p) < rem {
			rem = len(p)
		}
		w.snippet.Write(p[:rem])
	}
	w.buf = append(w.buf, p...)
	for {
		idx := bytes.IndexByte(w.buf, '\n')
		if idx < 0 {
			break
		}
		line := strings.TrimRight(string(w.buf[:idx]), "\r")
		w.buf = w.buf[idx+1:]
		if w.onLine != nil {
			w.onLine(line)
		}
	}
	return len(p), nil
}

func (w *lineWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) > 0 {
		line := strings.TrimRight(string(w.buf), "\r")
		w.buf = nil
		if w.onLine != nil {
			w.onLine(line)
		}
	}
}

func (w *lineWriter) Total() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.total
}

func (w *lineWriter) Snippet() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.snippet.String()
}

func hasSSHKey(home string) bool {
	if home == "" {
		return false
	}
	for _, name := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
		st, err := os.Stat(filepath.Join(home, ".ssh", name))
		if err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// resolveGosshHome 은 현재 HOME/.ssh 에 키가 없을 때 /etc/passwd 홈(또는 "/")에서
// SSH 키를 찾아 gossh 에 넘길 HOME 보정값을 돌려준다. 보정이 불필요하면 "".
func resolveGosshHome(envHome, passwdHome string) string {
	if hasSSHKey(envHome) {
		return ""
	}
	if passwdHome != "" && passwdHome != envHome && hasSSHKey(passwdHome) {
		return passwdHome
	}
	if envHome != "/" && passwdHome != "/" && hasSSHKey("/") {
		return "/"
	}
	return ""
}

func withHomeEnv(env []string, home string) []string {
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "HOME=") {
			out = append(out, "HOME="+home)
			replaced = true
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, "HOME="+home)
	}
	return out
}

// defaultBatchTimeout 은 gossh 1회 배치 전체 실행에 대한 상한 시간을 계산한다.
// 원격 명령이 autofs/LDAP hang 등으로 영구 대기할 때 survey 전체가 멈추는 것을 방지한다.
func defaultBatchTimeout(hostCount, timeoutSec int) time.Duration {
	if timeoutSec <= 0 {
		timeoutSec = 15
	}
	sec := timeoutSec*3 + hostCount/2
	if sec < 120 {
		sec = 120
	}
	if sec > 600 {
		sec = 600
	}
	return time.Duration(sec) * time.Second
}

var batchTimeoutFn = defaultBatchTimeout

// CollectResult 는 설정값(appl) gossh 수집 결과다.
type CollectResult struct {
	ConfigValue string // 예: nas-a:/appl2/appl2
	Reached     bool   // 접속 실패가 아닌 상태. true 이고 ConfigValue 가 "" 이면 "설정값 없음"(출력 없음)
	Note        string // 특이사항 사유 ("" 이면 정상)
}

// InfraResult 는 인프라망 gossh 조사 결과다.
type InfraResult struct {
	Value string
	Note  string
}

// runGossh 는 hostnames 로 임시 hostfile 을 만들고 gossh 를 1회 실행한 뒤
// pdsh 형식(`hostname: 결과`) 출력을 스트리밍으로 파싱해 돌려준다.
// 실행 중 progressInterval 마다 stderr 진행률과 onTick 스냅샷을 갱신한다.
func runGossh(cfg *Config, hostnames []string, script string, withConc bool, stage string, onTick func(partial map[string][]string)) (lines map[string][]string, globalErr bool, timedOut bool) {
	lines = map[string][]string{}

	hostfile, err := os.CreateTemp("", "survey-hosts-*.txt")
	if err != nil {
		return lines, true, false
	}
	defer os.Remove(hostfile.Name())
	for _, h := range hostnames {
		fmt.Fprintln(hostfile, h)
	}
	hostfile.Close()

	var args []string
	if withConc && cfg.GosshConc > 0 {
		args = append(args, "-c", strconv.Itoa(cfg.GosshConc))
	}
	if cfg.GosshTimeout > 0 {
		args = append(args, "-t", strconv.Itoa(cfg.GosshTimeout))
	}
	if strings.TrimSpace(cfg.GosshArgs) != "" {
		args = append(args, strings.Fields(cfg.GosshArgs)...)
	}
	// 일부 gossh 빌드는 -script 인자가 따옴표 문자로 끝나면 자체 인자 파싱이 깨지는
	// 구버전 회피를 위해 끝에 공백 한 칸을 붙인다 (sh -c "cmd " == sh -c "cmd").
	args = append(args, "-w", hostfile.Name(), "-script", script+" ")

	// 실제 실행한 명령줄을 남긴다 (gossh 버전/플래그 차이 진단용)
	fmt.Fprintf(os.Stderr, "[gossh] %s %s  (대상 %d대)\n", cfg.GosshBin, strings.Join(args, " "), len(hostnames))

	limit := batchTimeoutFn(len(hostnames), cfg.GosshTimeout)
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()

	cmd := exec.CommandContext(ctx, cfg.GosshBin, args...)
	cmd.WaitDelay = 500 * time.Millisecond
	envHome := os.Getenv("HOME")
	passwdHome := ""
	if u, uerr := user.Current(); uerr == nil {
		passwdHome = u.HomeDir
	}
	if altHome := resolveGosshHome(envHome, passwdHome); altHome != "" {
		fmt.Fprintf(os.Stderr, "[gossh] HOME=%q/.ssh 키 없음 -> HOME=%q 으로 보정\n", envHome, altHome)
		cmd.Env = withHomeEnv(os.Environ(), altHome)
	}

	targetSet := make(map[string]bool, len(hostnames))
	for _, h := range hostnames {
		targetSet[h] = true
	}

	var mu sync.Mutex
	seen := make(map[string]bool, len(hostnames))
	onLine := func(raw string) {
		host, rest, ok := parsePdshLine(raw)
		if !ok {
			return
		}
		mu.Lock()
		lines[host] = append(lines[host], rest)
		if targetSet[host] {
			seen[host] = true
		}
		mu.Unlock()
	}

	stdoutW := &lineWriter{onLine: onLine}
	stderrW := &lineWriter{onLine: onLine}
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW

	start := time.Now()
	done := make(chan struct{})
	var tickerWG sync.WaitGroup
	if len(hostnames) > 0 && progressInterval > 0 {
		tickerWG.Add(1)
		go func() {
			defer tickerWG.Done()
			tk := time.NewTicker(progressInterval)
			defer tk.Stop()
			for {
				select {
				case <-done:
					return
				case <-tk.C:
					mu.Lock()
					doneCnt := len(seen)
					var snap map[string][]string
					if onTick != nil {
						snap = make(map[string][]string, len(lines))
						for k, v := range lines {
							cp := make([]string, len(v))
							copy(cp, v)
							snap[k] = cp
						}
					}
					mu.Unlock()
					pct := doneCnt * 100 / len(hostnames)
					elapsed := int(time.Since(start).Seconds())
					fmt.Fprintf(os.Stderr, "[진행] %s: %d/%d대 응답 (%d%%, %ds)\n", stage, doneCnt, len(hostnames), pct, elapsed)
					if onTick != nil {
						onTick(snap)
					}
				}
			}
		}()
	}

	runErr := cmd.Run()
	close(done)
	tickerWG.Wait()
	stdoutW.Flush()
	stderrW.Flush()

	if len(hostnames) > 0 {
		fmt.Fprintf(os.Stderr, "[완료] %s: %d/%d대 응답 (%ds)\n", stage, len(seen), len(hostnames), int(time.Since(start).Seconds()))
	}

	if ctx.Err() == context.DeadlineExceeded {
		fmt.Fprintf(os.Stderr, "[gossh] 배치 상한 시간(%v) 초과로 중단 — 미응답 호스트 타임아웃 처리\n", limit)
		return lines, false, true
	}

	if runErr != nil {
		fmt.Fprintf(os.Stderr, "[gossh] 종료 오류: %v\n", runErr)
	}
	if stdoutW.Total() == 0 {
		// 출력이 아예 없으면 stderr 앞부분을 보여준다 (플래그 미지원 등)
		if e := strings.TrimSpace(stderrW.Snippet()); e != "" {
			if len(e) > 500 {
				e = e[:500] + " ...(생략)"
			}
			fmt.Fprintf(os.Stderr, "[gossh] stdout 없음. stderr: %s\n", e)
		} else {
			fmt.Fprintln(os.Stderr, "[gossh] stdout/stderr 모두 비어 있음")
		}
	}

	return lines, runErr != nil && stdoutW.Total() == 0, false
}

// parseCollectResult 는 호스트별 gossh 출력 라인을 CollectResult 로 해석한다.
// pendingNote 가 비어있지 않으면(실행 중 중간 스냅샷) 아직 출력이 없는 호스트를 해당 사유(예: "조사중")로 표시한다.
func parseCollectResult(hostnames []string, lines map[string][]string, globalErr, timedOut bool, pendingNote string) map[string]CollectResult {
	res := make(map[string]CollectResult, len(hostnames))
	for _, h := range hostnames {
		hl := lines[h]
		// 접속 실패 흔적(ssh 에러 등)이 있으면 접속불가/타임아웃.
		if note := detectError(hl); note != "" {
			res[h] = CollectResult{Note: note}
			continue
		}
		if len(hl) == 0 && pendingNote != "" {
			res[h] = CollectResult{Note: pendingNote}
			continue
		}
		// 배치 상한 시간 초과로 중단된 경우 미응답 호스트는 타임아웃 처리.
		if len(hl) == 0 && timedOut {
			res[h] = CollectResult{Note: "타임아웃"}
			continue
		}
		// gossh 자체가 통째로 실패했으면 실행 실패.
		if len(hl) == 0 && globalErr {
			res[h] = CollectResult{Note: "gossh 실행 실패"}
			continue
		}
		// 그 외 — 출력이 아예 없거나 auto.appl 매칭 행이 없으면 설정값 "없음".
		// (사용자 정의: "설정값 없음" = 해당 호스트 출력이 없는 상태)
		res[h] = CollectResult{ConfigValue: extractConfigValue(hl), Reached: true}
	}
	return res
}

// CollectWithProgress 는 설정값 조사를 실행하며 진행 중 스냅샷을 onProgress 로 전달한다.
func CollectWithProgress(cfg *Config, hostnames []string, stage string, onProgress func(map[string]CollectResult)) map[string]CollectResult {
	var onTick func(map[string][]string)
	if onProgress != nil {
		onTick = func(partial map[string][]string) {
			onProgress(parseCollectResult(hostnames, partial, false, false, "조사중"))
		}
	}
	lines, globalErr, timedOut := runGossh(cfg, hostnames, cfg.ConfigValue, true, stage, onTick)
	return parseCollectResult(hostnames, lines, globalErr, timedOut, "")
}

// Collect 는 `gossh -c <concurrency> -w <hostfile> -script "<config_value>"` 를 1회 실행하고
// 각 호스트의 auto.appl 매칭 행에서 설정값을 뽑는다.
func Collect(cfg *Config, hostnames []string) map[string]CollectResult {
	return CollectWithProgress(cfg, hostnames, "설정값(appl)", nil)
}

// CollectInfraWithStage 는 CollectInfra 와 동일하되 [진행]/[완료] 로그의 스테이지명을 지정한다.
func CollectInfraWithStage(cfg *Config, hostnames []string, stage string) map[string]InfraResult {
	res := make(map[string]InfraResult, len(hostnames))
	if len(hostnames) == 0 || strings.TrimSpace(cfg.InfraNet) == "" {
		return res
	}
	if stage == "" {
		stage = "인프라망"
	}
	lines, _, _ := runGossh(cfg, hostnames, "bash "+cfg.InfraNet, true, stage, nil)

	var fallback []string
	for _, h := range hostnames {
		hl := lines[h]
		if len(hl) == 0 || detectError(hl) != "" {
			continue // 값 없음 / 접속 문제 (사유는 설정값 조사 특이사항)
		}
		joined := strings.ToLower(strings.Join(hl, "\n"))
		scriptMissing := strings.Contains(joined, "no such file") || strings.Contains(joined, "command not found")
		if scriptMissing {
			res[h] = InfraResult{Note: "인프라 스크립트 없음"} // fallback 이 값을 못 채우면 유지
		} else {
			// 여러 줄이면(예: "FAIL ldap_site\nINFO ldap infra") 조건에 맞는 줄만 고른다
			if v := matchInfraLines(cfg.InfraRe, hl); v != "" {
				res[h] = InfraResult{Value: mapInfraValue(v)}
				continue
			}
			// 매칭 실패(예: "FAIL ldap Undefined") → fallback 이 값을 못 채우면 이 사유가 보이게
			raw := firstNonEmptyLine(strings.Join(hl, "\n"))
			res[h] = InfraResult{Note: "인프라 확인필요(" + normalizeField(raw) + ")"}
		}
		fallback = append(fallback, h) // 매칭 실패 또는 스크립트 없음 → binddn 재조사
	}

	if strings.TrimSpace(cfg.InfraFallbackCmd) != "" && len(fallback) > 0 {
		fbStage := stage + " fallback"
		if stage == "인프라망" {
			fbStage = "인프라 fallback"
		}
		fl, _, _ := runGossh(cfg, fallback, cfg.InfraFallbackCmd, true, fbStage, nil)
		for _, h := range fallback {
			hl := fl[h]
			if len(hl) == 0 || detectError(hl) != "" {
				continue // res[h] 유지 (스크립트 없음 / 확인필요 사유)
			}
			raw := firstNonEmptyLine(strings.Join(hl, "\n"))
			if raw == "" {
				continue // binddn 응답이 아예 없음 → 사유 유지
			}
			v := matchInfraLines(cfg.InfraFallbackRe, hl) // 예: binddn 의 uid=/ou= 부분
			if v == "" {
				v = normalizeField(raw) // 정규식이 못 뽑으면 binddn 원본 줄을 기록
			}
			res[h] = InfraResult{Value: mapInfraValue(v)} // 사유 덮어쓰고 값 기록
		}
	}
	return res
}

// CollectInfra 는 `gossh -w <hostfile> -script "bash <infra_net>"` 를 1회 실행하고
// 각 호스트 출력(`hostname: 출력값`)의 출력값에 infra_regex 를 적용한다. 설정값(A)·VM(B) 모두 사용.
//   - infra_regex 미매칭(예: "FAIL ldap Undefined") 또는 스크립트 없음(no such file) 호스트는
//     infra_fallback_cmd(기본 binddn) 로 한 번 더 조사해 infra_fallback_regex 를 적용한다.
//   - 폴백 출력이 있으면 infra_fallback_regex 로 값을 뽑고, 못 뽑으면 폴백 원본 줄(binddn) 그대로 기록.
//   - 폴백 응답이 아예 없을 때만:
//       스크립트 없음  -> Note "인프라 스크립트 없음"
//       매칭 실패      -> Note "인프라 확인필요(<원본 출력>)"  (공백으로 두지 않음)
//   - infra_net 이 비어 있으면 조사하지 않는다(인프라망 열 공란).
func CollectInfra(cfg *Config, hostnames []string) map[string]InfraResult {
	return CollectInfraWithStage(cfg, hostnames, "인프라망")
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// parsePdshLine 은 "host: content" 한 줄을 분해한다.
// host 는 첫 ':' 앞부분이며 공백을 포함하지 않는다.
func parsePdshLine(line string) (host, rest string, ok bool) {
	line = strings.TrimRight(line, "\r")
	if line == "" {
		return "", "", false
	}
	i := strings.Index(line, ":")
	if i <= 0 {
		return "", "", false
	}
	host = strings.TrimSpace(line[:i])
	if host == "" || strings.ContainsAny(host, " \t") {
		return "", "", false
	}
	rest = line[i+1:]
	rest = strings.TrimPrefix(rest, " ")
	return host, rest, true
}

// detectError 는 해당 host 의 출력 라인에서 "접속" 실패 흔적만 찾는다.
// (원격 명령이 매칭 없이 종료한 경우는 실패가 아니라 "설정값 없음" 으로 취급하므로 여기서 잡지 않는다)
func detectError(lines []string) string {
	joined := strings.ToLower(strings.Join(lines, "\n"))
	switch {
	case strings.Contains(joined, "could not resolve"),
		strings.Contains(joined, "name or service not known"),
		strings.Contains(joined, "nodename nor servname"),
		strings.Contains(joined, "temporary failure in name resolution"),
		strings.Contains(joined, "no such host"),
		strings.Contains(joined, "dns 조회 실패"),
		strings.Contains(joined, "server misbehaving"):
		return "DNS 미등록"
	case strings.Contains(joined, "timed out"), strings.Contains(joined, "timeout"):
		return "타임아웃"
	case strings.Contains(joined, "connection refused"),
		strings.Contains(joined, "connection closed"),
		strings.Contains(joined, "connection reset"),
		strings.Contains(joined, "no route to host"),
		strings.Contains(joined, "network is unreachable"),
		strings.Contains(joined, "too many open files"),
		strings.Contains(joined, "permission denied"),
		strings.Contains(joined, "could not resolve"),
		strings.Contains(joined, "name or service not known"),
		strings.Contains(joined, "host key verification failed"),
		strings.Contains(joined, "ssh 접속 실패"),
		strings.Contains(joined, "ssh:"):
		return "접속불가"
	}
	return ""
}

// extractConfigValue 는 auto.appl 매칭 행(`/` 로 시작)에서 마운트 대상 토큰(마지막 필드)을 뽑는다.
// `/` 로 시작하지 않는 줄(gossh/grep 에러 등)은 무시한다. 매칭 행이 없으면 "".
func extractConfigValue(lines []string) string {
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || !strings.HasPrefix(l, "/") {
			continue
		}
		fields := strings.Fields(l)
		if len(fields) == 0 {
			continue
		}
		last := fields[len(fields)-1]
		if strings.Contains(last, ":") {
			return last
		}
		for i := len(fields) - 1; i >= 0; i-- {
			if strings.Contains(fields[i], ":") {
				return fields[i]
			}
		}
		return last
	}
	return ""
}
