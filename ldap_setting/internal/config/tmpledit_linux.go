package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SaveCommonTemplate 는 설정 파일 confPath 에서 path 의 공통 양식 블록 본문을 body 로 바꿉니다.
// 블록이 없으면 파일 끝에 추가합니다. 다른 줄, 주석, 다른 블록은 바꾸지 않습니다.
// 설정 저장과 같은 잠금(lockConf)을 잡은 뒤 잠근 상태에서 파일을 다시 읽어 바꾸므로 동시에 저장해도 서로의 변경을 덮어쓰지 않습니다.
// 쓰기 전에 원본을 <파일>.bak.<YYYYmmdd-HHMMSS> 로 백업하고(백업 경로를 돌려줍니다), 같은 폴더의
// 임시 파일에 쓴 뒤 rename 하며 원래 권한과 소유자를 유지합니다. 새 내용이 설정으로 읽히지 않으면 쓰지 않습니다.
func SaveCommonTemplate(confPath, path, body string, now time.Time) (backup string, err error) {
	if probs := CheckTemplateBody(path, body); len(probs) > 0 {
		return "", fmt.Errorf("%d번째 줄: %s", probs[0].Line, probs[0].Msg)
	}
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	lk, err := lockConf(confPath)
	if err != nil {
		return "", err
	}
	defer lk.unlock()
	lk.removeStale()

	oldBytes, st, err := readConf(lk.real)
	if err != nil {
		return "", err
	}
	old := string(oldBytes)
	data, err := replaceCommonBlock(old, path, body)
	if err != nil {
		return "", err
	}
	if _, err := load(lk.real, data); err != nil && !errors.Is(err, errNoInfra) {
		return "", fmt.Errorf("바꾼 내용이 설정으로 읽히지 않아 저장하지 않았습니다: %w", err)
	}

	tmp, err := lk.writeTemp([]byte(data), st)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp) // rename 하면 이미 없으므로 실패해도 무시합니다
	if err := os.Chmod(tmp, st.Mode().Perm()); err != nil {
		return "", err
	}

	// 백업은 없던 이름만 새로 만듭니다(O_EXCL). 같은 초에 다시 저장해도 앞의 백업을 덮어쓰지 않습니다.
	stamp := now.Format("20060102-150405")
	backup = lk.real + ".bak." + stamp
	for n := 2; ; n++ {
		err = writeNew(backup, oldBytes, st)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
		backup = fmt.Sprintf("%s.bak.%s-%d", lk.real, stamp, n)
	}
	if err := os.Chmod(backup, st.Mode().Perm()); err != nil {
		_ = os.Remove(backup)
		return "", err
	}

	// 잠금을 모르는 편집기가 그사이 파일을 바꿨는지 마지막으로 봅니다.
	cur, curSt, err := readConf(lk.real)
	if err != nil {
		_ = os.Remove(backup)
		return "", err
	}
	if !os.SameFile(st, curSt) || string(cur) != old {
		_ = os.Remove(backup)
		return "", errors.New("저장하는 동안 다른 프로그램이 설정 파일을 바꿨습니다. 다시 저장하십시오")
	}
	if err := os.Rename(tmp, lk.real); err != nil {
		_ = os.Remove(backup)
		return "", err
	}
	_ = syncDir(filepath.Dir(lk.real))
	return backup, nil
}
