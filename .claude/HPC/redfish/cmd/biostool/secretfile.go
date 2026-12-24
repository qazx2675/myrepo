package main

// secretfile.go — 비밀번호 파일(pass.enc·pass2.enc·rf.enc·key.bin)과 설정 파일을 안전하게 쓰는 공통 함수.
//
// bios.sh 와 auth_info 가 같은 파일을 함께 쓰므로, 저장은 "잠금 → 임시 파일에 다 쓰기 → 이름 바꾸기" 로만 합니다.
// 읽는 쪽은 늘 예전 것이나 새것 가운데 온전한 한쪽을 봅니다.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// secretLockName 은 저장하는 동안 잠그는 파일 이름입니다 (열쇠 파일이 있는 폴더, 내용 없음).
const secretLockName = ".secret.lock"

// withSecretLock 은 열쇠 파일이 있는 폴더를 잠그고 fn 을 부릅니다. 다른 저장이 끝날 때까지 기다립니다.
func withSecretLock(keyPath string, fn func() error) error {
	unlock, err := lockFile(filepath.Join(filepath.Dir(keyPath), secretLockName))
	if err != nil {
		return fmt.Errorf("비밀번호 파일 잠금: %w", err)
	}
	defer unlock()
	return fn()
}

// replaceFile 은 data 를 옆의 임시 파일에 다 쓴 뒤 path 로 이름을 바꿉니다. 링크면 링크가 가리키는 파일을 바꿉니다.
// 이미 있던 파일의 소유자는 그대로 두고 권한은 perm 으로 맞춥니다.
func replaceFile(path string, data []byte, perm os.FileMode) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // 이름을 바꾼 뒤에는 없는 파일
	if st, serr := os.Stat(path); serr == nil {
		keepOwner(f.Name(), st) // chown 이 권한 비트를 지울 수 있어 먼저
	}
	_, err = f.Write(data)
	if cerr := f.Chmod(perm); err == nil && runtime.GOOS != "windows" {
		err = cerr
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// otherSecrets 는 열쇠 파일 폴더에 이미 있는 암호화 파일입니다 (지금 새로 쓸 out 은 뺌).
func otherSecrets(keyPath, out string) []string {
	all, _ := filepath.Glob(filepath.Join(filepath.Dir(keyPath), "*.enc"))
	var found []string
	for _, p := range all {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Size() > 0 && !sameFile(p, out) {
			found = append(found, filepath.Base(p))
		}
	}
	return found
}

func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// keyForSave 는 out 을 암호화할 열쇠입니다. 열쇠가 없는데 다른 암호화 파일이 남아 있으면 새로 만들지 않고 멈춥니다
// (새 열쇠로는 남은 파일이 풀리지 않음). withSecretLock 안에서 부릅니다.
func keyForSave(keyPath, out string) ([]byte, error) {
	if _, err := os.Stat(keyPath); os.IsNotExist(err) {
		if left := otherSecrets(keyPath, out); len(left) > 0 {
			return nil, fmt.Errorf("%s 이(가) 없는데 그 열쇠로 만든 파일이 남아 있습니다 (%s). 새 열쇠로는 풀리지 않아 멈췄습니다. "+
				"원래 열쇠 파일을 되돌려 놓으십시오. 찾을 수 없으면 남은 파일의 이름을 바꿔 치운 뒤 비밀번호를 모두 다시 저장하십시오", keyPath, strings.Join(left, ", "))
		}
	}
	return loadOrCreateKey(keyPath)
}

// secretPath 는 설정 파일에 적힌 비밀번호 파일 경로입니다. 상대 경로는 그 설정 파일이 있는 폴더 기준입니다
// (auth_info 가 bios.sh 폴더의 설정을 읽을 때 자기 폴더의 비밀번호를 쓰지 않게).
func secretPath(confPath, p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	if d := filepath.Dir(confPath); d != "." {
		return filepath.Join(d, p)
	}
	return p
}

// setConfLine 은 key=value 설정 파일에서 key 줄만 바꿉니다 (같은 키가 여럿이면 모두 지우고 마지막 자리에 하나, 없으면 끝에 더함).
// val 이 "" 이면 그 줄을 지웁니다. 다른 줄과 줄 끝 모양은 그대로입니다.
func setConfLine(text, key, val string) string {
	nl := "\n"
	if strings.Contains(text, "\r\n") {
		nl = "\r\n"
	}
	var out []string
	at := -1
	for _, l := range strings.SplitAfter(text, "\n") {
		t := strings.TrimSpace(strings.TrimPrefix(l, "\ufeff"))
		if eq := strings.Index(t, "="); eq >= 0 && !strings.HasPrefix(t, "#") && strings.EqualFold(strings.TrimSpace(t[:eq]), key) {
			at = len(out)
			continue
		}
		out = append(out, l)
	}
	if val == "" {
		return strings.Join(out, "")
	}
	line := key + "=" + val + nl
	if at >= 0 {
		out = append(out[:at], append([]string{line}, out[at:]...)...)
		return strings.Join(out, "")
	}
	s := strings.Join(out, "")
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += nl
	}
	return s + line
}

// saveConfKey 는 설정 파일의 key 줄을 바꿔 저장합니다 (setConfLine, 권한·소유자 그대로).
func saveConfKey(path, key, val string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out := setConfLine(string(b), key, val)
	if out == string(b) {
		return nil
	}
	return replaceFile(path, []byte(out), st.Mode().Perm())
}
