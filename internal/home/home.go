// Package home 은 실행 파일 위치로 <GOSH_HOME> 을 찾는다 (고정 경로 없음).
package home

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Detect 는 os.Executable() 과 심볼릭 링크 해석으로 GOSH_HOME 을 돌려준다.
// 실행 파일이 <HOME>/bin/gosh 이면 <HOME>, 아니면 실행 파일이 있는 폴더.
func Detect() string {
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	exe, _ = filepath.Abs(exe)
	dir := filepath.Dir(exe)
	if filepath.Base(dir) == "bin" {
		return filepath.Dir(dir)
	}
	return dir
}

// HistoryPath 는 쓸 수 있는 히스토리 파일 경로를 고른다.
// <HOME>/var/history 를 먼저 쓰고, 쓸 수 없으면 ~/.gosh/history 로 폴백한다.
func HistoryPath(home string) string {
	if p := os.Getenv("GOSH_HISTORY"); p != "" && !(otherOwner(p) && isFile(p)) { // /dev/null 같은 장치는 그대로 // su 로 넘어온 남의 기록 파일은 쓰지 않는다
		return p
	}
	p := filepath.Join(home, "var", "history")
	// NFS 처럼 여러 서버가 같은 폴더를 쓰면 서버마다 다른 파일에 적는다.
	// (NFS 의 O_APPEND 는 서버 사이에서 원자적이지 않아 한 파일에 동시에 쓰면 줄이 섞일 수 있음)
	if OnNetworkFS(filepath.Dir(p)) {
		if h, err := os.Hostname(); err == nil && h != "" {
			if i := strings.IndexByte(h, '.'); i > 0 {
				h = h[:i]
			}
			p += "." + h
		}
	}
	// 남의 설치본을 쓰는 계정(root 등)은 그 계정의 기록과 섞지 않는다
	if otherOwner(filepath.Dir(p)) {
		p += ".u" + strconv.Itoa(os.Geteuid())
	}
	if !otherOwner(p) && writable(p) {
		return p
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		d := filepath.Join(h, ".gosh")
		os.MkdirAll(d, 0700)
		q := filepath.Join(d, "history")
		if writable(q) {
			return q
		}
	}
	return ""
}

// OnNetworkFS 는 폴더가 NFS·CIFS 같은 네트워크 파일시스템 위에 있는지 본다.
func OnNetworkFS(dir string) bool {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return false
	}
	switch uint32(st.Type) {
	case 0x6969, // NFS
		0xFF534D42, // CIFS
		0xFE534D42, // SMB2
		0x517B,     // SMB
		0x01021997, // 9P
		0x65735546: // FUSE (sshfs 등)
		return true
	}
	return false
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// otherOwner 는 경로가 있고 다른 계정 소유인지 본다.
func otherOwner(p string) bool {
	var st unix.Stat_t
	return unix.Stat(p, &st) == nil && int(st.Uid) != os.Geteuid()
}

func writable(p string) bool {
	os.MkdirAll(filepath.Dir(p), 0755)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	if err != nil {
		return false
	}
	f.Close()
	return true
}
