package main

// logclean.go — 로그 100MB 정리와 간단한 실행 로그(run_history.txt).
//
// 서버에 접속하는 명령을 시작할 때 한 번, 자기 툴 폴더의 결과 폴더(result_dir 아래 툴이 만든 날짜 이름의 폴더)와 .log 파일 크기를 더해
// 100MB 를 넘으면 오래된 것부터 지우고 100MB 아래로 내려오면 멈춥니다. 안내는 모두 표준에러로 냅니다 (-auto 결과를 바꾸지 않음).
// 지우지 않는 것: run_history.txt, BIOS 변경 기록 파일, 다른 실행이 쓰는 폴더, 이번 달 cron 로그, 설정·상태·조치 목록.

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"biostool/internal/dirlock"
)

const (
	logLimit    = int64(100) << 20
	historyName = "run_history.txt"
	cronLogName = "mgmt_account.log"
	cleanFresh  = 10 * time.Minute // 이보다 새 폴더는 지우지 않음 (막 만들어 아직 표시하지 않은 폴더)
)

// applyRecords 는 BIOS 를 바꾼 기록입니다. 결과 폴더를 지울 때도 남깁니다.
var applyRecords = map[string]bool{"apply_result.tsv": true, "applied.txt": true, "apply_failed.txt": true, "apply_requests.txt": true}

// reRunDir 는 툴이 만든 결과 폴더 이름입니다 (newRunDir, newAllRunDir, trs 의 뒷말).
var reRunDir = regexp.MustCompile(`^(20\d{6}_\d{6})(?:_[a-z][a-z-]*)?(?:_\d{1,3})?(?:_[a-z][a-z-]*)?$`)

type logItem struct {
	path, name string
	when       time.Time
	size       int64 // 지우면 줄어드는 크기 (변경 기록은 뺌)
	dir        bool
	keeps      bool // 변경 기록이 있어 그 파일은 남김
}

// logItems 는 정리 대상을 오래된 순으로 돌려줍니다. fixed 는 세기만 하고 지우지 않는 크기(이번 달 cron 로그)입니다.
func logItems(tool, results string) (items []logItem, fixed int64) {
	es, _ := os.ReadDir(results)
	for _, e := range es {
		m := reRunDir.FindStringSubmatch(e.Name())
		if m == nil || !e.IsDir() { // 링크는 IsDir 가 아님
			continue
		}
		when, err := time.ParseInLocation("20060102_150405", m[1], time.Local)
		if err != nil {
			continue
		}
		it := logItem{path: filepath.Join(results, e.Name()), name: e.Name(), when: when, dir: true}
		filepath.Walk(it.path, func(p string, fi os.FileInfo, err error) error {
			if err != nil || !fi.Mode().IsRegular() {
				return nil
			}
			if applyRecords[fi.Name()] && filepath.Dir(p) == it.path {
				it.keeps = true
				return nil
			}
			it.size += fi.Size()
			return nil
		})
		if it.size > 0 || !it.keeps {
			items = append(items, it)
		}
	}
	es, _ = os.ReadDir(tool)
	for _, e := range es {
		if !strings.HasSuffix(e.Name(), ".log") || !e.Type().IsRegular() {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if e.Name() == cronLogName {
			fixed += fi.Size()
			continue
		}
		items = append(items, logItem{path: filepath.Join(tool, e.Name()), name: e.Name(), when: fi.ModTime(), size: fi.Size()})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].when.Before(items[j].when) })
	return items, fixed
}

// removeRun 은 결과 폴더 하나를 지웁니다. 변경 기록이 있으면 그 파일만 남깁니다.
func removeRun(it logItem) error {
	if !it.keeps {
		return os.RemoveAll(it.path)
	}
	es, err := os.ReadDir(it.path)
	if err != nil {
		return err
	}
	for _, e := range es {
		if applyRecords[e.Name()] && e.Type().IsRegular() {
			continue
		}
		if err := os.RemoveAll(filepath.Join(it.path, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func mb(n int64) string { return fmt.Sprintf("%dMB", (n+(1<<19))>>20) }

// cleanLogs 는 limit 아래로 내려올 때까지 오래된 것부터 지우고 한 일을 out 에 알립니다.
func cleanLogs(out io.Writer, tool, results string, limit int64, now time.Time) {
	items, total := logItems(tool, results)
	for _, it := range items {
		total += it.size
	}
	if total <= limit {
		return
	}
	done, ok := dirlock.Take(results) // 정리가 이미 돌고 있으면 하지 않는다
	if !ok {
		return
	}
	defer done()
	before := total
	var lines []string
	n := 0
	for _, it := range items {
		if total < limit {
			break
		}
		if it.size == 0 && it.dir {
			continue
		}
		if now.Sub(it.when) < cleanFresh {
			continue
		}
		release := func() {}
		if it.dir {
			if release, ok = dirlock.Take(it.path); !ok {
				continue // 다른 실행이 쓰거나 화면에 열려 있음
			}
		}
		var err error
		if it.dir {
			err = removeRun(it)
		} else {
			err = os.Remove(it.path)
		}
		release()
		if err != nil {
			lines = append(lines, "  못 지움  "+it.name+"  "+err.Error())
			continue
		}
		total -= it.size
		n++
		l := fmt.Sprintf("  지움  %-24s %6s", it.name, mb(it.size))
		if it.keeps {
			l += "   BIOS 변경 기록은 남김"
		}
		lines = append(lines, l)
	}
	if n > 0 {
		fmt.Fprintf(out, "로그 정리: %s → %s (기준 %s, 오래된 실행 %d개 삭제)\n", mb(before), mb(total), mb(limit), n)
	}
	const show = 10
	for i, l := range lines {
		if i == show && len(lines) > show+1 {
			fmt.Fprintf(out, "  ... 외 %d개\n", len(lines)-show)
			break
		}
		fmt.Fprintln(out, l)
	}
	if n > 0 {
		fmt.Fprintln(out, "  남김  "+historyName+" (실행 로그), 설정, 상태, 조치 목록")
	}
	if total >= limit {
		fmt.Fprintf(out, "경고: 결과와 로그가 %s 입니다 (기준 %s). 지울 수 있는 것이 더 없습니다: 지금 쓰는 결과이거나 방금 만든 결과입니다\n", mb(total), mb(limit))
	}
}

var cleanOnce sync.Once

// runHome 은 이 툴의 기록이 쌓이는 폴더입니다: bios.sh 는 bios.conf 폴더, auth_info 는 자기 설치 폴더(AUTH_INFO_HOME).
func runHome(conf string) string {
	if d := os.Getenv("AUTH_INFO_HOME"); accountBuild && d != "" {
		return d
	}
	return toolDir(conf)
}

// startLogs 는 접속하는 명령을 시작할 때 로그를 정리합니다 (한 번 실행에 한 번).
func startLogs(confPath string, conf *Config) {
	cleanOnce.Do(func() { cleanLogs(prepareWarnOut, runHome(confPath), conf.ResultDir, logLimit, time.Now()) })
}

var historySeen = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

// addHistory 는 실행 로그에 서버 한 대당 한 줄(년월일시분 이름|IP)을 이어 씁니다. 못 써도 실행은 계속합니다.
func addHistory(dir, hostsPath string, ts []Target, now time.Time) {
	stamp := now.Format("200601021504")
	names := map[string][]string{}
	if b, err := os.ReadFile(hostsPath); err == nil {
		names = parseHostNames(string(b))
	}
	historySeen.Lock()
	defer historySeen.Unlock()
	var sb strings.Builder
	for _, t := range ts {
		if t.Err != "" {
			continue
		}
		key := dir + "|" + stamp + "|" + targetID(t)
		if historySeen.m[key] {
			continue
		}
		historySeen.m[key] = true
		sb.WriteString(stamp + " " + historyHost(t, names) + "\n")
	}
	if sb.Len() == 0 {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, historyName), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err == nil {
		_, err = f.WriteString(sb.String())
		if e := f.Close(); err == nil {
			err = e
		}
	}
	if err != nil {
		fmt.Fprintln(prepareWarnOut, "경고: 실행 로그를 쓰지 못했습니다: "+err.Error())
	}
}

// historyHost 는 이름을 알면 이름, 모르면 IP 입니다.
func historyHost(t Target, names map[string][]string) string {
	h, port := t.Hostname, ""
	if x, p, ok := splitPort(h); ok {
		h, port = x, ":"+p
	}
	ip := net.ParseIP(h)
	if ip == nil && h != "" {
		return strings.Join(strings.Fields(sanitizeDetail(h)), "_") + port
	}
	a := h
	if a == "" {
		a = t.IP
	}
	if ip = net.ParseIP(a); ip != nil && !ip.IsLoopback() {
		if n := mgmtBase(names[ip.String()]); n != "" {
			return n + port
		}
	}
	return a + port
}

// holdRun 은 이전 결과 폴더(-retry-from 등)를 이번 실행이 쓰는 동안 지워지지 않게 합니다.
func holdRun(path string) {
	if path == "" {
		return
	}
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		path = filepath.Dir(path)
	}
	dirlock.Hold(path)
}

// cleanDetail 은 정리 안내의 딸린 줄인지 봅니다 (cron 로그에는 첫 줄만 남김).
func cleanDetail(l string) bool {
	for _, p := range []string{"지움  ", "남김  ", "못 지움  ", "... 외 "} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}
