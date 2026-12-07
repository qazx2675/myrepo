package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"

	"ldap-automation/internal/config"
	"ldap-automation/internal/tui"
)

// -manual-input 의 종료 코드입니다(README 3.1-c). 옵션 형식이 틀리면 flag 패키지가 2 로 끝냅니다.
const (
	exitSaved     = 0
	exitError     = 1
	exitOnce      = 10
	exitCancelled = 11
)

// onceConfName 은 '이번만 사용' 을 골랐을 때 -manual-out 과 같은 폴더에 만드는 전체 설정입니다.
const onceConfName = "ldap_config.once.conf"

// manualStore 는 화면에서 고른 저장과 '이번만 사용' 을 실행합니다.
type manualStore struct {
	conf, once string
	warn       string
}

func (s *manualStore) Save(d config.Draft) error {
	_, warn, err := d.Save(s.conf)
	s.warn = warn
	return err
}

func (s *manualStore) Once(d config.Draft) error { return d.WriteOnce(s.conf, s.once) }

func (s *manualStore) Reload() (*config.Config, error) { return config.ReadForInput(s.conf) }

// checkManualFlags 는 -manual-input 과 함께 쓸 수 없는 옵션을 찾습니다.
func checkManualFlags(manual bool, out, kind string) error {
	kindSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "manual-kind" {
			kindSet = true
		}
	})
	if !manual {
		if out != "" {
			return fmt.Errorf("-manual-out 은 -manual-input 과 함께만 쓸 수 있습니다")
		}
		if kindSet {
			return fmt.Errorf("-manual-kind 는 -manual-input 과 함께만 쓸 수 있습니다")
		}
		return nil
	}
	var err error
	flag.Visit(func(f *flag.Flag) {
		if f.Name != "manual-input" && f.Name != "manual-out" && f.Name != "manual-kind" && f.Name != "config" && f.Name != "mask-secret" &&
			!(importFlags[f.Name] && f.Name != "import-base" && f.Name != "base-el8" && f.Name != "base-el7") {
			err = fmt.Errorf("-manual-input 에는 -config, -manual-out, -manual-kind, -mask-secret, -root 와 접속 옵션(-gossh -u -p -i -P -c -t)만 함께 쓸 수 있습니다: -%s", f.Name)
		}
	})
	if err == nil && out == "" {
		err = fmt.Errorf("-manual-input 에는 -manual-out <결과 파일> 이 필요합니다")
	}
	if err == nil {
		switch tui.Kind(kind) {
		case "", tui.KindFull, tui.KindOnce, tui.KindCCC:
		default:
			err = fmt.Errorf("-manual-kind 는 full, once, ccc 중 하나여야 합니다: %q", kind)
		}
	}
	return err
}

// runManual 은 수동 입력 화면을 띄우고 종료 코드를 돌려줍니다.
// 화면과 키는 /dev/tty 만 씁니다. 비밀번호는 표준출력, 표준오류, 결과 파일에 쓰지 않습니다.
// imp 는 최종 확인 미리보기의 i/I(표준본 불러오기)가 노드에 접속할 때 쓰는 옵션입니다(-mask-secret 이면 쓰지 않음).
func runManual(confPath, outPath, kind string, mask bool, imp importOpts) (code int) {
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "오류:", err)
		return exitError
	}
	k := tui.Kind(kind)
	if k == "" {
		k = tui.KindFull
	}
	tty, err := tui.Open()
	if err != nil {
		return fail(fmt.Errorf("수동 입력에는 터미널이 필요합니다 (ssh 로 실행하면 ssh -t 를 쓰십시오): %v", err))
	}
	defer tty.Close()

	conf, err := filepath.Abs(confPath)
	if err != nil {
		return fail(err)
	}
	if msg := config.CheckText(conf); msg != "" {
		return fail(fmt.Errorf("설정 파일 경로: %s", msg))
	}
	out, err := newManualOut(outPath)
	if err != nil {
		return fail(err)
	}
	defer out.f.Close()

	store := &manualStore{conf: conf, once: out.once}
	status, infra, path := "error", "", ""
	defer func() {
		if r := recover(); r != nil { // 화면은 tui.Run 이 이미 되돌렸습니다. r 에는 입력값이 들어 있을 수 있어 쓰지 않습니다.
			fmt.Fprintf(os.Stderr, "오류: 내부 오류로 수동 입력을 끝냈습니다. 설정 파일에 저장됐는지 확인하십시오.\n%s", debug.Stack())
			status, infra, path, code = "error", "", "", exitError
		}
		if err := out.write(status, infra, path, string(k)); err != nil {
			fmt.Fprintf(os.Stderr, "오류: 결과 파일을 쓰지 못했습니다 (결과: %s, 인프라: %s): %v\n", status, infra, err)
			code = exitError
		}
	}()

	cfg, err := config.ReadForInput(conf)
	if err != nil {
		return fail(fmt.Errorf("지금 설정 파일에 문제가 있어 수동 입력을 시작하지 않습니다: %w", err))
	}
	problem := ""
	if k != tui.KindOnce {
		if err := config.CheckWritable(conf); err != nil {
			problem = config.ErrorText(err)
		}
	}
	m := tui.NewKind(cfg, problem, k)
	m.SetPreview(filepath.Dir(conf), mask) // 설정 파일 미리보기(표준본은 설정 파일 폴더의 base/)
	m.SetTemplateEdit(tui.TemplateEdit{ConfigPath: conf, Reload: store.Reload})
	if !mask {
		m.SetImport(tuiImport(filepath.Dir(conf), imp))
	}
	act, err := tui.Run(tty, m, store, os.Getenv("NO_COLOR") == "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
	}
	if store.warn != "" {
		fmt.Fprintln(os.Stderr, "주의:", store.warn)
	}
	switch {
	case act == tui.ActSave:
		status, infra, path = "saved", m.Saved(), conf
		return exitSaved
	case act == tui.ActOnce:
		status, infra, path = "once", m.Saved(), out.once
		return exitOnce
	case err != nil:
		return exitError
	}
	status = "cancelled"
	return exitCancelled
}

// manualOut 은 결과 파일입니다. 시작할 때 새로 만들어 두고 끝날 때 씁니다.
type manualOut struct {
	f    *os.File
	once string
}

// newManualOut 은 결과를 쓸 폴더를 확인하고 결과 파일을 새로 만듭니다.
// 다른 사용자가 파일이나 링크를 미리 만들어 둘 수 없도록 실행한 사용자만 쓰는 폴더(700)만 받습니다.
func newManualOut(path string) (*manualOut, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if msg := config.CheckText(path); msg != "" {
		return nil, fmt.Errorf("-manual-out 경로: %s", msg)
	}
	dir := filepath.Dir(path)
	st, err := os.Lstat(dir)
	if err != nil {
		return nil, fmt.Errorf("-manual-out 폴더: %w", err)
	}
	if !st.IsDir() || st.Mode().Perm()&0o077 != 0 || !ownedByMe(st) {
		return nil, fmt.Errorf("-manual-out 은 실행한 사용자만 쓸 수 있는 폴더(권한 700, 링크 아님) 안에 지정하십시오: %s", dir)
	}
	once := filepath.Join(dir, onceConfName)
	if path == once {
		return nil, fmt.Errorf("-manual-out 이름으로 %s 는 쓸 수 없습니다", onceConfName)
	}
	if _, err := os.Lstat(once); err == nil {
		return nil, fmt.Errorf("이미 있는 파일입니다: %s", once)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // O_EXCL 은 링크도 따라가지 않습니다
	if err != nil {
		return nil, fmt.Errorf("-manual-out: %w", err)
	}
	return &manualOut{f, once}, nil
}

func (o *manualOut) write(status, infra, conf, kind string) error {
	if _, err := fmt.Fprintf(o.f, "status=%s\ninfra=%s\nconfig=%s\nkind=%s\n", status, infra, conf, kind); err != nil {
		return err
	}
	return o.f.Sync()
}
