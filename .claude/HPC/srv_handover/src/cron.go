package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const cronMark = "# srv_handover"

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func readCrontab() (string, error) {
	var out, errb bytes.Buffer
	cmd := exec.Command("crontab", "-l")
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if strings.Contains(errb.String(), "no crontab") {
			return "", nil
		}
		// 읽지 못했는데 덮어쓰면 기존 내용이 없어진다
		return "", fmt.Errorf("crontab -l 실패: %v %s", err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// replaceCrontab 은 표시한 줄만 빼고 add 를 붙인다. 먼저 현재 내용을 백업하고 백업 경로를 돌려준다.
func replaceCrontab(cfg Config, add []string) (string, error) {
	cur, err := readCrontab()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(cfg.Data, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(cfg.Data, "crontab-"+time.Now().In(kst).Format("20060102-150405")+"-*.bak")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(cur)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	var keep []string
	if cur != "" {
		for _, l := range strings.Split(strings.TrimSuffix(cur, "\n"), "\n") {
			if !strings.HasSuffix(strings.TrimSpace(l), cronMark) {
				keep = append(keep, l)
			}
		}
	}
	text := strings.Join(append(keep, add...), "\n")
	if text != "" {
		text += "\n"
	}
	cmd := exec.Command("crontab", "-")
	cmd.Stdin = strings.NewReader(text)
	if out, err := cmd.CombinedOutput(); err != nil {
		return f.Name(), fmt.Errorf("crontab 저장 실패: %v %s", err, strings.TrimSpace(string(out)))
	}
	return f.Name(), nil
}

// setConf 는 conf 파일의 key 를 바꾸거나 덧붙인다.
func setConf(dir, key, value string) error {
	path := filepath.Join(dir, confName)
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var lines []string
	if len(b) > 0 {
		lines = strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}
	found := false
	for i, l := range lines {
		if k, _, ok := strings.Cut(strings.TrimSpace(l), "="); ok && strings.TrimSpace(k) == key {
			lines[i], found = key+"="+value, true
		}
	}
	if !found {
		lines = append(lines, key+"="+value)
	}
	return writeAtomic(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// CronInstall 은 exe 옆에 srv_handover.sh 가 있으면 그것을, 없으면 exe 를 등록한다.
func CronInstall(cfg Config, exe string, w io.Writer) error {
	cmd := shellQuote(exe)
	if sh := filepath.Join(cfg.Dir, "srv_handover.sh"); fileExists(sh) {
		cmd = "/bin/bash " + shellQuote(sh)
	}
	cmd = strings.ReplaceAll(cmd, "%", `\%`) // cron 에서 % 는 줄바꿈이다
	var lines []string
	now := time.Now().In(kst)
	for _, s := range slots { // 한국 시간을 서버 시간대로 바꾼다
		t := time.Date(now.Year(), now.Month(), now.Day(), s[0], s[1], 0, 0, kst).In(time.Local)
		lines = append(lines, fmt.Sprintf("%d %d * * * %s check >/dev/null 2>&1 %s", t.Minute(), t.Hour(), cmd, cronMark))
	}
	jump, saved, err := cfg.sharedJump() // cron 에는 환경변수가 없다
	if err != nil {
		return err
	}
	if saved {
		fmt.Fprintf(w, "점프 서버를 %s 에 저장했습니다: JUMP=%s\n", confName, jump)
	}
	bak, err := replaceCrontab(cfg, lines)
	if err != nil {
		return err
	}
	fmt.Fprintln(w, "자동 점검을 등록했습니다 (한국 시간 08:00, 14:00, 16:30):")
	for _, l := range lines {
		fmt.Fprintln(w, "  "+l)
	}
	fmt.Fprintf(w, "되돌리기: crontab %s\n해제: srv_handover.sh cron remove\n", shellQuote(bak))
	return nil
}

func CronRemove(cfg Config, w io.Writer) error {
	bak, err := replaceCrontab(cfg, nil)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "자동 점검 줄을 지웠습니다.\n되돌리기: crontab %s\n", shellQuote(bak))
	return nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
