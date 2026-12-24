//go:build acctonly

package main

import (
	"errors"
	"flag"
	"strings"
	"testing"
)

// 계정 전용 배포판에는 account·encrypt 만 있어야 한다.
func TestAcctOnlyDispatch(t *testing.T) {
	for _, c := range []string{"check", "allcheck", "bios", "dump", "ucsm", "profile", "trs", "trs-cisco", ""} {
		if known, err := dispatch(c, []string{"-h"}); known || err != nil {
			t.Errorf("%q: known=%t err=%v", c, known, err)
		}
		if c != "" && strings.Contains(mainUsage, "biostool "+c+" ") {
			t.Errorf("사용법에 %q 가 남아 있음", c)
		}
	}
	if known, err := dispatch("account", []string{"-h"}); !known || err != nil {
		t.Errorf("account: known=%t err=%v", known, err)
	}
	if known, err := dispatch("encrypt", []string{"-h"}); !known || !errors.Is(err, flag.ErrHelp) {
		t.Errorf("encrypt: known=%t err=%v", known, err)
	}
}
