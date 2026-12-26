package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Row 는 목록 파일의 한 줄이다.
type Row struct {
	Date   string `json:"date"` // 서비스일자 2006-01-02
	Model  string `json:"model"`
	Vendor string `json:"vendor"`
	Host   string `json:"host"`
	Job    string `json:"job"`
	BU     string `json:"bu"`
	HT     string `json:"ht"` // ON | OFF
	YN     string `json:"yn"` // 투입여부 Y | N
	Note   string `json:"note"`
}

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// ParseList 는 시안의 parse 와 같다. 오류가 한 줄이라도 있으면 errs 를 돌려주고, 부른 쪽은 이전 목록을 그대로 둔다.
func ParseList(text string) (rows []Row, errs []string) {
	if !utf8.ValidString(text) {
		return nil, []string{"파일이 UTF-8 이 아닙니다"}
	}
	seen := map[string]bool{}
	for i, line := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if t := strings.TrimSpace(line); t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		sep := ","
		if strings.Contains(line, "\t") {
			sep = "\t"
		}
		f := strings.Split(line, sep)
		for j := range f {
			f[j] = strings.TrimSpace(f[j])
		}
		for len(f) > 9 && f[len(f)-1] == "" {
			f = f[:len(f)-1]
		}
		if strings.HasPrefix(f[0], "서비스") {
			continue
		}
		bad := func(msg string) { errs = append(errs, fmt.Sprintf("%d번째 줄: %s", i+1, msg)) }
		if len(f) < 8 || len(f) > 9 {
			bad(fmt.Sprintf("열이 8개 또는 9개여야 합니다 (%d개)", len(f)))
			continue
		}
		if len(f) == 8 {
			f = append(f, "")
		}
		r := Row{f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7], f[8]}
		r.Date = strings.NewReplacer(".", "-", "/", "-").Replace(r.Date)
		r.HT, r.YN = strings.ToUpper(r.HT), strings.ToUpper(r.YN)
		empty := 0
		for j, v := range []string{r.Date, r.Model, r.Vendor, r.Host, r.Job, r.BU, r.HT, r.YN} {
			if v == "" {
				empty = j + 1
				break
			}
		}
		_, derr := time.Parse("2006-01-02", r.Date)
		switch {
		case empty > 0:
			bad(fmt.Sprintf("%d번째 열이 비어 있습니다", empty))
		case !dateRe.MatchString(r.Date) || derr != nil:
			bad("서비스일자는 2026-12-12 형식이어야 합니다")
		case r.HT != "ON" && r.HT != "OFF":
			bad("HT 는 ON 또는 OFF 입니다")
		case r.YN != "Y" && r.YN != "N":
			bad("투입여부는 Y 또는 N 입니다")
		case strings.ContainsAny(r.Host, " []:/,") || strings.HasPrefix(r.Host, "-"):
			// gossh 는 공백·쉼표·[] 를 여러 대상으로 풀고, 출력은 "호스트: 내용" 이다
			bad("hostname 에 쓸 수 없는 문자가 있습니다: " + r.Host)
		case seen[r.Host]:
			bad("hostname 이 중복됩니다: " + r.Host)
		default:
			seen[r.Host] = true
			rows = append(rows, r)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		return cmpKeys(a.Date, b.Date, a.Vendor, b.Vendor, a.Model, b.Model, a.Host, b.Host) < 0
	})
	if len(rows) == 0 && len(errs) == 0 {
		errs = append(errs, "읽을 수 있는 서버가 없습니다")
	}
	return rows, errs
}

// cmpText 는 대소문자를 무시하고 비교하고, 같으면 바이트 순서로 비교한다.
func cmpText(a, b string) int {
	if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// cmpKeys 는 (a1,b1, a2,b2, ...) 순서로 비교한다.
func cmpKeys(pairs ...string) int {
	for i := 0; i+1 < len(pairs); i += 2 {
		if c := cmpText(pairs[i], pairs[i+1]); c != 0 {
			return c
		}
	}
	return 0
}
