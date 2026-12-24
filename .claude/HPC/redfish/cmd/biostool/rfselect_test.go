package main

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// rfTree 는 bios.conf 와 rf.conf 들이 있는 폴더입니다. 이름 → 내용 (이름이 "x!" 로 끝나면 0644).
func rfTree(t *testing.T, files map[string]string) (dir, conf string, c *Config) {
	t.Helper()
	t.Setenv(envRFConf, "")
	dir = t.TempDir()
	old := rfDefault
	rfDefault = filepath.Join(dir, "no-etc", "rf.conf")
	t.Cleanup(func() { rfDefault = old })
	conf = filepath.Join(dir, "bios.conf")
	must(t, os.WriteFile(conf, []byte("# 주석\nuser=op\nconcurrency=7\n"), 0o640))
	for n, v := range files {
		mode := os.FileMode(0o600)
		if strings.HasSuffix(n, "!") {
			n, mode = strings.TrimSuffix(n, "!"), 0o644
		}
		p := filepath.Join(dir, n)
		must(t, os.MkdirAll(filepath.Dir(p), 0o755))
		must(t, os.WriteFile(p, []byte(v), 0o600))
		must(t, os.Chmod(p, mode))
	}
	c, err := loadConf(conf)
	must(t, err)
	return dir, conf, c
}

func askWith(in string) (*rfAsk, *bytes.Buffer) {
	var b bytes.Buffer
	return &rfAsk{in: bufio.NewReader(strings.NewReader(in)), out: &b}, &b
}

func TestPickRFConfOrder(t *testing.T) {
	dir, conf, c := rfTree(t, map[string]string{"sub/rf.conf": "dell_user=adminA\n"})
	p := func(n string) string { return filepath.Join(dir, n) }
	pick := func(flag string) (rfChoice, error) { return pickRFConf(flag, c, conf, nil, &bytes.Buffer{}) }
	check := func(what, path, why string) {
		t.Helper()
		if got, err := pick(""); err != nil || got.Path != path || got.Why != why {
			t.Errorf("%s: %+v %v", what, got, err)
		}
	}
	check("한 개만 있으면 그대로", p("sub/rf.conf"), rfWhyFound)
	must(t, os.MkdirAll(p("no-etc"), 0o755))
	must(t, os.WriteFile(rfDefault, []byte("hpe_user=x\n"), 0o644)) // /etc 쪽은 권한이 열려 있어도 씀 (경고는 읽을 때)
	check("기본 위치가 폴더보다 먼저", rfDefault, rfWhyDefault)
	c.RFConf = p("sub/rf.conf")
	check("저장한 선택이 기본 위치보다 먼저", p("sub/rf.conf"), rfWhySaved)
	t.Setenv(envRFConf, p("env.conf"))
	if _, err := pick(""); err == nil || !strings.Contains(err.Error(), "다른 곳은 찾지 않습니다") {
		t.Errorf("환경변수 파일이 없으면 멈춰야 함: %v", err)
	}
	must(t, os.WriteFile(p("env.conf"), nil, 0o600))
	check("환경변수가 저장한 선택보다 먼저", p("env.conf"), rfWhyEnv)
	if got, err := pick(p("flag.conf")); err == nil {
		t.Errorf("-rf-conf 파일이 없으면 멈춰야 함: %+v", got)
	}
	if got, err := pick(p("sub/rf.conf")); err != nil || got.Why != rfWhyFlag {
		t.Errorf("-rf-conf 가 가장 먼저: %+v %v", got, err)
	}
	if b, _ := os.ReadFile(conf); strings.Contains(string(b), "rf_conf") {
		t.Error("저장한 선택이 바뀜")
	}
}

func TestPickRFConfSearch(t *testing.T) {
	dir, conf, c := rfTree(t, map[string]string{"results/rf.conf": "dell_user=a\n", "dumps/rf.conf": "dell_user=a\n", "a/b/rf.conf": "dell_user=a\n", "real/other": "x"})
	must(t, os.Symlink(filepath.Join(dir, "a", "b"), filepath.Join(dir, "link")))
	must(t, os.Symlink(filepath.Join(dir, "a", "b", "rf.conf"), filepath.Join(dir, "rf.conf")))
	if got, err := pickRFConf("", c, conf, nil, &bytes.Buffer{}); err != nil || got.Path != "" {
		t.Errorf("결과·덤프·링크·2단계 아래는 찾지 않아야 함: %+v %v", got, err)
	}
	must(t, os.WriteFile(filepath.Join(dir, "a", "rf.conf"), []byte("dell_user=a\n"), 0o644))
	var note bytes.Buffer
	if got, err := pickRFConf("", c, conf, nil, &note); err != nil || got.Path != "" || !strings.Contains(note.String(), "다른 사용자가 읽을 수 있는 권한") {
		t.Errorf("권한이 열린 파일은 쓰지 않고 알려야 함: %+v %v %q", got, err, note.String())
	}
}

func TestPickRFConfMenu(t *testing.T) {
	files := map[string]string{"rf.conf": "dell_user=adminA\ndell_pass=PLAINPW\nhpe_user=adminB\nhost:svr001_user=z\n", "conf/rf.conf": "dell_user=adminC\n", "old/rf.conf!": "dell_user=adminD\n"}
	dir, conf, c := rfTree(t, files)
	if _, err := pickRFConf("", c, conf, nil, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "3개") ||
		!strings.Contains(err.Error(), rfConfCmd) || !strings.Contains(err.Error(), filepath.Join(dir, "conf/rf.conf")) {
		t.Errorf("물을 수 없으면 목록과 함께 멈춰야 함: %v", err)
	}
	for _, in := range []string{"3\n", "", "x\n9\n0\n", "1\n", "1\n3\n3\n3\n"} { // 취소·입력 끝·잘못된 번호
		a, _ := askWith(in)
		if got, err := pickRFConf("", c, conf, a, &bytes.Buffer{}); err != errRFCanceled || got.Path != "" {
			t.Errorf("%q: %+v %v", in, got, err)
		}
	}
	a, out := askWith("2\n2\n")
	got, err := pickRFConf("", c, conf, a, &bytes.Buffer{})
	if err != nil || got.Path != filepath.Join(dir, "conf/rf.conf") || got.Why != rfWhyOnce {
		t.Errorf("이번만: %+v %v", got, err)
	}
	for _, w := range []string{"Dell, HPE, 서버별 1대", "고를 수 없음: 다른 사용자가 읽을 수 있는 권한", "3) 취소"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("메뉴에 %q 없음:\n%s", w, out)
		}
	}
	for _, bad := range []string{"adminA", "adminB", "PLAINPW"} {
		if strings.Contains(out.String(), bad) {
			t.Errorf("메뉴에 계정 이름·비밀번호가 보임: %s", bad)
		}
	}
	if b, _ := os.ReadFile(conf); strings.Contains(string(b), "rf_conf") {
		t.Error("이번만인데 저장됨")
	}
	a, _ = askWith("1\n1\n")
	if got, err = pickRFConf("", c, conf, a, &bytes.Buffer{}); err != nil || got.Why != rfWhySaved {
		t.Fatalf("저장: %+v %v", got, err)
	}
	b, _ := os.ReadFile(conf)
	if string(b) != "# 주석\nuser=op\nconcurrency=7\nrf_conf="+filepath.Join(dir, "rf.conf")+"\n" {
		t.Errorf("bios.conf:\n%s", b)
	}
	if st, _ := os.Stat(conf); st.Mode().Perm() != 0o640 {
		t.Errorf("bios.conf 권한 %o", st.Mode().Perm())
	}
	// 다시 읽어도 그 파일만, /etc 쪽이 생겨도 그대로
	c, err = loadConf(conf)
	must(t, err)
	must(t, os.MkdirAll(filepath.Dir(rfDefault), 0o755))
	must(t, os.WriteFile(rfDefault, []byte("dell_user=x\n"), 0o600))
	if got, err = pickRFConf("", c, conf, nil, &bytes.Buffer{}); err != nil || got.Path != filepath.Join(dir, "rf.conf") {
		t.Errorf("저장한 선택: %+v %v", got, err)
	}
	// 저장한 파일이 없어지면 하나만 남아도 알아서 바꾸지 않는다
	must(t, os.Remove(rfDefault))
	must(t, os.Remove(filepath.Join(dir, "rf.conf")))
	if _, err = pickRFConf("", c, conf, nil, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "저장한 파일이 없습니다") {
		t.Errorf("저장한 파일 없음: %v", err)
	}
	a, _ = askWith("1\n2\n")
	if got, err = pickRFConf("", c, conf, a, &bytes.Buffer{}); err != nil || got.Path != filepath.Join(dir, "conf/rf.conf") {
		t.Errorf("다시 고르기: %+v %v", got, err)
	}
}

func TestChangeRFConf(t *testing.T) {
	dir, conf, c := rfTree(t, map[string]string{"rf.conf": "dell_user=adminA\nhpe_user=b\n", "conf/rf.conf": "dell_user=adminA\nhpe_user=c\n"})
	run := func(in string) string {
		t.Helper()
		a, out := askWith(in)
		must(t, changeRFConf(c, conf, a))
		var err error
		c, err = loadConf(conf)
		must(t, err)
		return out.String()
	}
	run("1\n")
	if c.RFConf != filepath.Join(dir, "rf.conf") {
		t.Fatalf("저장: %q", c.RFConf)
	}
	if out := run("2\nn\n"); c.RFConf != filepath.Join(dir, "rf.conf") || !strings.Contains(out, "HPE 관리자 계정 이름이 지금 파일과 다릅니다") || strings.Contains(out, "Dell 관리자") {
		t.Errorf("이름이 다르면 다시 물어야 함: %q\n%s", c.RFConf, out)
	}
	if run("2\ny\n"); c.RFConf != filepath.Join(dir, "conf/rf.conf") {
		t.Errorf("바꾸기: %q", c.RFConf)
	}
	run("3\n")
	if b, _ := os.ReadFile(conf); c.RFConf != "" || string(b) != "# 주석\nuser=op\nconcurrency=7\n" {
		t.Errorf("선택 지우기: %q\n%s", c.RFConf, b)
	}
	if _, err := os.Stat(filepath.Join(dir, "conf/rf.conf")); err != nil {
		t.Error("rf.conf 가 지워짐")
	}
}

// 상대 경로 비밀번호 파일은 설정 파일이 있는 폴더 기준이다.
func TestSecretPathsFollowConf(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "bios.conf")
	must(t, os.WriteFile(p, []byte("user=a\npass2_file=/abs/p2.enc\nrf_conf=rf/rf.conf\n"), 0o600))
	c, err := loadConf(p)
	must(t, err)
	if c.PassFile != filepath.Join(d, "pass.enc") || c.KeyFile != filepath.Join(d, "key.bin") || c.RFEncFile != filepath.Join(d, "rf.enc") ||
		c.Pass2File != "/abs/p2.enc" || c.RFConf != filepath.Join(d, "rf/rf.conf") || c.ResultDir != "results" {
		t.Errorf("%+v", c)
	}
	wd, _ := os.Getwd()
	must(t, os.Chdir(d))
	defer os.Chdir(wd)
	if c, err = loadConf("bios.conf"); err != nil || c.PassFile != "pass.enc" {
		t.Errorf("%v %+v", err, c)
	}
}

// 두 툴이 동시에 저장해도 벤더 항목이 사라지거나 반쪽 파일이 읽히지 않는다.
func TestSecretSaveConcurrent(t *testing.T) {
	d := t.TempDir()
	key, rf, pw := filepath.Join(d, "key.bin"), filepath.Join(d, "rf.enc"), filepath.Join(d, "pass.enc")
	must(t, encryptFromReader(strings.NewReader("first"), pw, key))
	var wg sync.WaitGroup
	stop := make(chan bool)
	bad := make(chan string, 1000)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if s, err := readPassword(pw, key); err != nil || (s != "first" && s != "second") {
				bad <- "읽기: " + s
			}
			if _, _, err := loadRFEnc(rf, key); err != nil {
				bad <- err.Error()
			}
		}
	}()
	var ww sync.WaitGroup
	for _, v := range fallbackVendors {
		for i := 0; i < 10; i++ {
			ww.Add(1)
			go func(v string) {
				defer ww.Done()
				if err := saveRFEncVendor(rf, key, v, "pw-"+v); err != nil {
					bad <- err.Error()
				}
				if err := encryptFromReader(strings.NewReader("second"), pw, key); err != nil {
					bad <- err.Error()
				}
			}(v)
		}
	}
	ww.Wait()
	close(stop)
	wg.Wait()
	close(bad)
	for m := range bad {
		t.Error(m)
	}
	m, _, err := loadRFEnc(rf, key)
	if err != nil || len(m) != len(fallbackVendors) {
		t.Errorf("벤더 %d개, 기대 %d (%v)", len(m), len(fallbackVendors), err)
	}
	if l, _ := filepath.Glob(filepath.Join(d, ".*tmp*")); len(l) != 0 {
		t.Errorf("임시 파일이 남음: %v", l)
	}
}

// 열쇠가 없는데 다른 암호화 파일이 남아 있으면 새 열쇠를 만들지 않는다.
func TestNoNewKeyWhenSecretsLeft(t *testing.T) {
	d := t.TempDir()
	key, pw, pw2 := filepath.Join(d, "key.bin"), filepath.Join(d, "pass.enc"), filepath.Join(d, "pass2.enc")
	must(t, encryptFromReader(strings.NewReader("a"), pw, key))
	must(t, encryptFromReader(strings.NewReader("b"), pw2, key))
	must(t, os.Remove(key))
	before, _ := os.ReadFile(pw)
	if err := encryptFromReader(strings.NewReader("c"), pw, key); err == nil || !strings.Contains(err.Error(), "pass2.enc") {
		t.Errorf("멈춰야 함: %v", err)
	}
	if err := saveRFEncVendor(filepath.Join(d, "rf.enc"), key, "dell", "x"); err == nil {
		t.Error("rf.enc 저장도 멈춰야 함")
	}
	if after, _ := os.ReadFile(pw); !bytes.Equal(before, after) {
		t.Error("pass.enc 가 바뀜")
	}
	if _, err := os.Stat(key); !os.IsNotExist(err) {
		t.Error("새 열쇠가 만들어짐")
	}
	must(t, os.Remove(pw2)) // 자기 파일 하나뿐이면 새로 시작할 수 있다
	must(t, encryptFromReader(strings.NewReader("c"), pw, key))
}
