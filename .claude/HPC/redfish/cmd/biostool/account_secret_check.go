//go:build acctonly

package main

// account_secret_check.go — install.sh 가 두 폴더(bios.sh, auth_info)의 계정 이름과 비밀번호가 같은지 묻는 명령입니다.
// 비밀번호는 메모리에서만 풀어 비교하고, 화면에는 같은지 다른지만 냅니다.

import (
	"errors"
	"fmt"
	"os"
	"sort"
)

// secretSet 은 한 폴더의 계정 이름과 비밀번호입니다. bad 는 읽지 못한 항목입니다.
type secretSet struct {
	vals map[string]string
	bad  map[string]bool
}

func readSecretSet(conf *Config) secretSet {
	s := secretSet{map[string]string{}, map[string]bool{}}
	put := func(k, v string) {
		if v != "" {
			s.vals[k] = v
		}
	}
	put("user1 계정 이름", conf.User)
	put("user2 계정 이름", conf.User2)
	for _, p := range [][2]string{{"user1 비밀번호", conf.PassFile}, {"user2 비밀번호", conf.Pass2File}} {
		if _, err := os.Stat(p[1]); errors.Is(err, os.ErrNotExist) {
			continue
		}
		pw, err := readPassword(p[1], conf.KeyFile)
		if err != nil {
			s.bad[p[0]] = true
			continue
		}
		put(p[0], pw)
	}
	m, _, err := loadRFEnc(conf.RFEncFile, conf.KeyFile)
	if err != nil {
		s.bad["관리자 비밀번호"] = true
	}
	for v, pw := range m {
		put("관리자 비밀번호 "+v, pw)
	}
	return s
}

// compareSecrets 는 항목마다 "이름<탭>same|diff|only_a|only_b|unreadable" 한 줄을 돌려줍니다 (값은 넣지 않음).
func compareSecrets(a, b secretSet) []string {
	keys := map[string]bool{}
	for _, s := range []secretSet{a, b} {
		for k := range s.vals {
			keys[k] = true
		}
		for k := range s.bad {
			keys[k] = true
		}
	}
	var names []string
	for k := range keys {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool { return secretOrder(names[i]) < secretOrder(names[j]) })
	var out []string
	for _, k := range names {
		va, ina := a.vals[k]
		vb, inb := b.vals[k]
		st := "diff"
		switch {
		case a.bad[k] || b.bad[k]:
			st = "unreadable"
		case ina && !inb:
			st = "only_a"
		case inb && !ina:
			st = "only_b"
		case va == vb:
			st = "same"
		}
		out = append(out, k+"\t"+st)
	}
	return out
}

func secretOrder(k string) string {
	for i, p := range []string{"user1 계정 이름", "user1 비밀번호", "user2 계정 이름", "user2 비밀번호"} {
		if k == p {
			return fmt.Sprint(i)
		}
	}
	return "9" + k
}

func cmdSecretCompare(args []string) error {
	if len(args) != 2 {
		return errors.New("secret-compare <bios.conf A> <bios.conf B>  (install.sh 가 쓰는 명령)")
	}
	var sets [2]secretSet
	for i, p := range args {
		conf, err := loadConf(p)
		if err != nil {
			return err
		}
		sets[i] = readSecretSet(conf)
	}
	for _, l := range compareSecrets(sets[0], sets[1]) {
		fmt.Println(l)
	}
	return nil
}
