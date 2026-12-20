package hl

import (
	"os"
	"path/filepath"
	"strings"
)

// Kind 는 강조 대상의 종류이다. 종류마다 색이 하나로 정해져 있다.
type Kind int

const (
	KOther   Kind = iota // 그 밖의 파일
	KDir                 // 디렉토리
	KScript              // 실행 스크립트 (.sh 등)
	KText                // 텍스트 (.txt .log .conf 등)
	KBinary              // 실행 바이너리
	KCommand             // PATH 에 있는 명령
	KMissing             // 아직 없는 경로
)

var kindInfo = map[Kind]struct{ name, badge, fg string }{
	KDir:     {"디렉토리", "\x1b[1;97;44m", "\x1b[1;34m"},
	KScript:  {"스크립트", "\x1b[1;30;102m", "\x1b[1;32m"},
	KText:    {"텍스트", "\x1b[1;30;103m", "\x1b[33m"},
	KBinary:  {"바이너리", "\x1b[1;30;106m", "\x1b[1;36m"},
	KCommand: {"명령", "\x1b[1;30;106m", "\x1b[1;36m"},
	KOther:   {"파일", "\x1b[1;30;47m", "\x1b[0m"},
	KMissing: {"없음", "\x1b[1;37;100m", "\x1b[2m"},
}

// Name 은 종류 이름이다.
func (k Kind) Name() string { return kindInfo[k].name }

// Badge 는 출력 강조(hl)에 쓰는 배경색이다.
func (k Kind) Badge() string { return kindInfo[k].badge }

// FG 는 목록(F2 경로·도움말 등)에 쓰는 글자색이다.
func (k Kind) FG() string { return kindInfo[k].fg }

var scriptExt = map[string]bool{".sh": true, ".bash": true, ".csh": true, ".tcsh": true, ".ksh": true, ".zsh": true,
	".py": true, ".pl": true, ".rb": true, ".awk": true, ".exp": true}
var textExt = map[string]bool{".txt": true, ".log": true, ".conf": true, ".cfg": true, ".cnf": true, ".ini": true,
	".md": true, ".csv": true, ".tsv": true, ".json": true, ".yaml": true, ".yml": true, ".xml": true, ".list": true,
	".lst": true, ".out": true, ".repo": true, ".properties": true, ".env": true, ".sample": true}

// Classify 는 경로의 종류를 본다 (stat 과 앞 몇 바이트만 읽는다).
func Classify(path string) Kind {
	fi, err := os.Stat(path)
	if err != nil {
		return KMissing
	}
	if fi.IsDir() {
		return KDir
	}
	ext := strings.ToLower(filepath.Ext(path))
	if scriptExt[ext] {
		return KScript
	}
	if textExt[ext] {
		return KText
	}
	if !fi.Mode().IsRegular() {
		return KOther
	}
	head := make([]byte, 512)
	n := 0
	if f, err := os.Open(path); err == nil {
		n, _ = f.Read(head)
		f.Close()
	}
	head = head[:n]
	exec := fi.Mode()&0111 != 0
	switch {
	case len(head) >= 2 && head[0] == '#' && head[1] == '!':
		return KScript
	case len(head) >= 4 && string(head[:4]) == "\x7fELF":
		if exec {
			return KBinary
		}
		return KOther
	case exec:
		return KBinary
	}
	for _, c := range head {
		if c == 0 {
			return KOther
		}
	}
	return KText
}
