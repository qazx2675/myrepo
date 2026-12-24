package main

// recheck.go — 계정을 만들거나 바꾼 서버를 다시 점검해 원래 결과에 합칩니다.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// recheckChanged 는 계정을 만들거나 바꾼 호스트 전부(changed — user2 만 만든 호스트 포함)를 다시 점검하고(1순위 계정, 안 되면 rf.conf 2순위),
// 원래 결과에서 그 호스트를 재점검 결과로 바꿔 합친 결과를 보여 줍니다. 바뀌지 않은 호스트는 다시 접속하지 않습니다
// (1순위 인증 실패 기록을 늘리지 않기 위함). 재점검 결과는 결과 폴더/recheck/<일시>/ 에 check 와 같은 파일 +
// 합친 결과 CSV(profile_merged_*) 로 남기고, 원래 결과 폴더의 result.tsv·ok.txt·fail.tsv·profile CSV 도 합친 결과로 다시 씁니다
// (이전 파일은 <이름>_before.<확장자> 로 보관, replaceRunResults). 쓰기(PATCH/POST)는 없습니다 (check 와 같은 읽기 전용).
func recheckChanged(rc *runContext, run *checkRun, changed []Target, w io.Writer, color bool) error {
	var ts []Target
	for _, t := range changed {
		for _, h := range run.Hosts {
			if h != nil && h.Target.Input == t.Input {
				ts = append(ts, t)
				break
			}
		}
	}
	if len(ts) == 0 || run.prof == nil {
		return nil
	}
	fmt.Fprintf(w, "\n계정을 만들거나 바꾼 호스트 %d대를 다시 점검합니다 ...\n", len(ts))
	sub := *rc
	sub.Targets = ts
	re, err := doCheck(&sub, checkOpts{Profile: run.prof, ResultDir: filepath.Join(run.Dir, "recheck")})
	if re == nil {
		return err
	}
	byInput := map[string]*hostCheck{}
	for _, h := range re.Hosts {
		if h != nil {
			byInput[h.Target.Input] = h
		}
	}
	merged := make([]*hostCheck, len(run.Hosts))
	cnt := map[string]int{}
	for i, h := range run.Hosts {
		merged[i] = h
		if h == nil {
			continue
		}
		if r := byInput[h.Target.Input]; r != nil {
			merged[i] = r
		}
		cnt[hostProgTag(merged[i])]++
	}
	fmt.Fprintf(w, "\n== 재점검 (%d대) ==\n", len(ts))
	writeResultLines(w, profileLines(re.Hosts), color)
	fmt.Fprintf(w, "\n합친 결과 (전체 %d대, 재점검 %d대 반영): %s %d대 / %s %d대 / %s %d대 / %s %d대\n",
		len(merged), len(ts), TagOK, cnt[TagOK], TagDiff, cnt[TagDiff], TagNA, cnt[TagNA], progTagErr, cnt[progTagErr])
	paths, cerr := writeResultCSVs(re.Dir, "profile_merged_", profileLines(merged))
	fmt.Fprintf(w, "재점검 결과 폴더: %s/ (result.tsv, 합친 결과 CSV %d개)\n", filepath.ToSlash(re.Dir), len(paths))
	if err == nil {
		err = cerr
	}
	saved, rerr := replaceRunResults(run.Dir, merged)
	csvN := 0
	for _, p := range saved {
		if strings.HasSuffix(p, ".csv") {
			csvN++
			continue
		}
		fmt.Fprintf(w, "결과 저장: %s\n", filepath.ToSlash(p))
	}
	if csvN > 0 {
		fmt.Fprintf(w, "결과 저장: 프로파일 CSV %d개 (%s/profile_*.csv)\n", csvN, filepath.ToSlash(run.Dir))
	}
	if len(saved) > 0 {
		fmt.Fprintln(w, "원래 결과를 합친 결과로 바꿨습니다 (이전 파일은 *_before.* 로 보관)")
	}
	if err == nil {
		err = rerr
	}
	return err
}

// beforeName 은 result.tsv → result_before.tsv 입니다.
func beforeName(name string) string {
	ext := filepath.Ext(name)
	return strings.TrimSuffix(name, ext) + "_before" + ext
}

// replaceRunResults 는 원래 결과 폴더 dir 의 result.tsv·ok.txt·fail.tsv·retry.txt 와 프로파일 CSV(profile_*.csv)를
// <이름>_before.<확장자> 로 옮기고, merged(합친 호스트 결과, 점검 순서)로 같은 파일을 다시 씁니다 (모두 0600).
// 이미 *_before 가 있으면(두 번째 재점검) 처음 것을 지키고 그 파일은 새로 덮어씁니다. 돌려주는 값은 새로 쓴 파일 경로입니다.
// 전체비교 CSV(compare_*)·run_info.txt 는 건드리지 않습니다.
func replaceRunResults(dir string, merged []*hostCheck) ([]string, error) {
	profile := ""
	if b, err := os.ReadFile(filepath.Join(dir, "result.tsv")); err == nil {
		if lines := strings.Split(string(b), "\n"); len(lines) > 1 {
			if f := strings.Split(lines[1], "\t"); len(f) > 2 {
				profile = f[2]
			}
		}
	}
	names := append([]string(nil), runResultTables...)
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			n := e.Name()
			if !e.IsDir() && strings.HasPrefix(n, "profile_") && strings.HasSuffix(n, ".csv") && !strings.HasSuffix(n, "_before.csv") {
				names = append(names, n)
			}
		}
	}
	for _, n := range names {
		src, dst := filepath.Join(dir, n), filepath.Join(dir, beforeName(n))
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if _, err := os.Stat(dst); err == nil {
			continue // 처음 것(_before)을 지킨다. src 는 아래에서 덮어쓴다
		}
		if err := os.Rename(src, dst); err != nil {
			return nil, fmt.Errorf("이전 결과 보관 %s: %w", n, err)
		}
	}
	var hosts []*hostCheck
	for _, h := range merged {
		if h != nil {
			hosts = append(hosts, h)
		}
	}
	r := &checkRun{Dir: dir, Profile: profile, Hosts: hosts}
	if _, err := r.writeResultTables(); err != nil {
		return nil, err
	}
	var saved []string
	for _, n := range runResultTables {
		saved = append(saved, filepath.Join(dir, n))
	}
	paths, err := writeResultCSVs(dir, "profile_", profileLines(hosts))
	saved = append(saved, paths...)
	return saved, err
}

// writeAcctHostList 는 대상 목록 파일을 씁니다 (0600). 한 줄에 "입력값<TAB># 호스트이름 IP" — 첫 열은 user.txt
// 원문이라 그대로 대상 목록(-user)으로 다시 쓸 수 있습니다 (# 뒤는 주석). 비밀번호·계정 정보는 없습니다.
func writeAcctHostList(dir, name string, hs []*hostCheck) (string, error) {
	lines := []string{"# 대상(user.txt 원문)\t# 호스트이름 IP"}
	for _, h := range hs {
		t := h.Target
		lines = append(lines, fmt.Sprintf("%s\t# %s %s", sanitizeDetail(t.ListLine()), orDefault(sanitizeDetail(t.Hostname), "-"), orDefault(sanitizeDetail(t.IP), "-")))
	}
	p := filepath.Join(dir, name)
	return p, writeLines(p, lines)
}

// hostVendor 는 점검 결과 h 의 벤더입니다 (Info 가 없으면 AUTH_FAIL 때 식별한 벤더 키, 모르면 "").
func hostVendor(h *hostCheck) string {
	if h.Info != nil && h.Info.Vendor != "" {
		return h.Info.Vendor
	}
	return h.authVendor
}

// runResultTables 는 replaceRunResults 가 옮기고 다시 쓰는 결과 파일 이름입니다 (profile_*.csv 는 따로 찾는다).
var runResultTables = []string{"result.tsv", "ok.txt", "fail.tsv", "retry.txt"}
