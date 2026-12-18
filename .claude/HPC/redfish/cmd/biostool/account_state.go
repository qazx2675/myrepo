package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const acctStateHeader = "# biostool account state v1"
const acctDateLayout = "2006-01-02"

// acctState 는 호스트별 account 점검 상태입니다 (상태 파일 한 행).
type acctState struct {
	Host     string // 정규화 키: strings.ToLower(strings.TrimSpace(Target.Input))
	Checked  string // "2026-12-18" (빈 값 = 확인 안 됨)
	Result   string // OK / 통신불가 / user1없음 / user2없음 / 권한다름 / 로그인실패 / 확인불가
	FixFails int
	Muted    bool // 제안 중지 (D8)
	// IP·Detail 은 todo 작성용 마지막 확인 정보입니다 (6·7번째 열, 옛 5열 파일도 읽음).
	IP     string
	Detail string
}

// normalizeAcctKey 는 상태 키(호스트 입력 정규화)를 돌려줍니다.
func normalizeAcctKey(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func acctClean(s string) string {
	return strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(s)
}

// acctDash 는 빈 값을 "-" 로 씁니다 (탭 칸이 비어 줄이 어긋나 보이지 않게). acctUnDash 는 그 반대.
func acctDash(s string) string {
	s = strings.TrimSpace(acctClean(s))
	if s == "" {
		return "-"
	}
	return s
}

func acctUnDash(s string) string {
	s = strings.TrimSpace(s)
	if s == "-" {
		return ""
	}
	return s
}

// loadAcctState 는 상태 파일을 읽습니다. 파일이 없으면 빈 맵. 깨진 줄은 건너뜁니다.
func loadAcctState(path string) (map[string]*acctState, error) {
	m := map[string]*acctState{}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return m, nil
		}
		return m, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		c := strings.Split(line, "\t")
		if len(c) < 5 {
			continue
		}
		key := normalizeAcctKey(c[0])
		if key == "" {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(c[3]))
		if err != nil || n < 0 {
			continue
		}
		muted, err := strconv.ParseBool(strings.TrimSpace(c[4]))
		if err != nil {
			continue
		}
		checked := strings.TrimSpace(c[1])
		if checked != "" {
			if _, err := time.Parse(acctDateLayout, checked); err != nil {
				continue
			}
		}
		st := &acctState{Host: key, Checked: checked, Result: strings.TrimSpace(c[2]), FixFails: n, Muted: muted}
		if len(c) >= 7 {
			st.IP, st.Detail = acctUnDash(c[5]), acctUnDash(c[6])
		}
		m[key] = st
	}
	return m, sc.Err()
}

// saveAcctState 는 같은 디렉터리에 임시파일을 쓰고 rename 으로 바꿔치기합니다 (중간에 죽어도 원본 유지).
func saveAcctState(path string, m map[string]*acctState) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(acctStateHeader + "\n")
	for _, k := range keys {
		s := m[k]
		if s == nil {
			continue
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%d\t%t\t%s\t%s\n", acctClean(k), acctClean(s.Checked), acctClean(s.Result), s.FixFails, s.Muted,
			acctDash(s.IP), acctDash(s.Detail))
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(name)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil && os.PathSeparator == '/' {
		return err
	}
	if _, err := tmp.WriteString(b.String()); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	ok = true
	return nil
}

// acctDay 는 로컬 달력 날짜만 남긴 UTC 자정 시각입니다 (일수 차이 계산용).
func acctDay(t time.Time) time.Time {
	t = t.In(time.Local)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// dueTargets 는 오늘 점검할 대상만 돌려줍니다 (D1): 상태 없음/미확인/달력 날짜 기준 cycleDays 이상 경과.
// 순서: 확인 안 된 것(입력 순) → Checked 오래된 순.
func dueTargets(ts []Target, m map[string]*acctState, today time.Time, cycleDays int) []Target {
	if cycleDays <= 0 {
		cycleDays = 30
	}
	td := acctDay(today)
	type item struct {
		t       Target
		checked string
	}
	var never, aged []item
	seen := map[string]bool{}
	for _, t := range ts {
		k := normalizeAcctKey(t.Input)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		st := m[k]
		if st == nil || st.Checked == "" {
			never = append(never, item{t, ""})
			continue
		}
		d, err := time.ParseInLocation(acctDateLayout, st.Checked, time.Local)
		if err != nil {
			never = append(never, item{t, ""})
			continue
		}
		if int(td.Sub(acctDay(d)).Hours()/24) >= cycleDays {
			aged = append(aged, item{t, st.Checked})
		}
	}
	sort.SliceStable(aged, func(i, j int) bool { return aged[i].checked < aged[j].checked })
	out := make([]Target, 0, len(never)+len(aged))
	for _, it := range never {
		out = append(out, it.t)
	}
	for _, it := range aged {
		out = append(out, it.t)
	}
	return out
}

// recordAcctResult 는 점검 결과를 기록합니다 (D10).
// 통신불가: Checked 는 그대로(다음 날 재시도), Result 만 갱신. 그 밖: Checked=오늘.
// OK: FixFails=0, Muted=false.
func recordAcctResult(m map[string]*acctState, key, result string, today time.Time) {
	key = normalizeAcctKey(key)
	if key == "" {
		return
	}
	st := m[key]
	if st == nil {
		st = &acctState{Host: key}
		m[key] = st
	}
	st.Result = result
	if result != "통신불가" {
		st.Checked = today.In(time.Local).Format(acctDateLayout)
	}
	if result == "OK" {
		st.FixFails = 0
		st.Muted = false
	}
}

// setAcctInfo 는 todo 작성용 IP·사유를 기록합니다 (recordAcctResult 뒤에 부름). 사유는 sanitizeDetail 로 정리합니다.
func setAcctInfo(m map[string]*acctState, key, ip, detail string) {
	st := m[normalizeAcctKey(key)]
	if st == nil {
		return
	}
	st.IP = strings.TrimSpace(ip)
	st.Detail = sanitizeDetail(detail)
}
