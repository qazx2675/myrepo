//go:build acctonly

package main

import (
	"path/filepath"
	"testing"
)

func TestSplitCronLog(t *testing.T) {
	d := t.TempDir()
	oct := "=== 2026-10-30 00:00:01 ~ 00:00:02  예정 1\n    부하\n2026-10-30 00:00:02  a  1  통신불가  x\n"
	nov := "=== 2026-11-02 00:00:01 ~ 00:00:02  예정 1\n"
	dec := "=== 2026-12-01 00:00:01  이미 실행 중\n"
	for _, s := range []string{oct, nov} { // 예전 판이 한 파일에 이어 쓴 상태
		if err := appendCronLog(d, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := appendCronLog(d, dec); err != nil {
		t.Fatal(err)
	}
	if err := appendCronLog(d, dec); err != nil {
		t.Fatal(err)
	}
	for f, want := range map[string]string{"mgmt_account_202610.log": oct, "mgmt_account_202611.log": nov, "mgmt_account.log": dec + dec} {
		if g := readFileT(t, filepath.Join(d, f)); g != want {
			t.Errorf("%s = %q", f, g)
		}
	}
}
