package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	memCacheLimitBytes = 64 << 20 // 64MB 이하 파일은 메모리에 1회 로드하여 모든 호스트에 재사용
	pmCheckTimeout     = 10 * time.Second
)

// sourceEntry는 전송할 개별 파일 또는 디렉토리 메타데이터다.
type sourceEntry struct {
	localPath string // 로컬 파일 절대/상대 경로
	relPath   string // 원격 대상 루트 기준 상대 경로 (슬래시 구분, 예: "app.conf" 또는 "sub/a.sh")
	isDir     bool
	size      int64
	mode      fs.FileMode
	modTime   time.Time // 원본 수정 시각 (tar 로 보낼 때 그대로 넘김)
	sha256Hex string
	data      []byte // totalBytes <= memCacheLimitBytes 일 때만 메모리 캐시
}

// sourceManifest는 시작 시 1회 스캔 및 해시 계산된 전송 원본 목록이다.
type sourceManifest struct {
	entries      []sourceEntry
	files        []*sourceEntry // 일반 파일만 모은 슬라이스
	totalBytes   int64
	isSingleFile bool // 인자가 1개이고 일반 파일인 경우
	singleName   string
	hasDir       bool // -r 디렉토리 복사가 포함되었는지
	topCount     int  // 사용자가 지정한 최상위 소스 개수
	inMemory     bool
}

// prepareSources는 로컬 경로들을 검증·스캔하고, 크기·권한·SHA-256 해시를 1회 계산한다.
func prepareSources(paths []string, recursive bool, allowEmpty bool) (*sourceManifest, error) {
	return prepareSourcesWithin(paths, recursive, allowEmpty, memCacheLimitBytes)
}

// prepareSourcesWithin은 합계가 memLimit 이하일 때만 내용을 메모리에 올린다.
func prepareSourcesWithin(paths []string, recursive bool, allowEmpty bool, memLimit int64) (*sourceManifest, error) {
	if len(paths) == 0 {
		return nil, errors.New("전송할 로컬 파일이 지정되지 않았습니다")
	}

	m := &sourceManifest{
		topCount: len(paths),
	}

	var emptyFiles []string
	seenTopName := map[string]bool{}

	for _, raw := range paths {
		clean := filepath.Clean(raw)
		info, err := os.Stat(clean)
		if err != nil {
			return nil, fmt.Errorf("로컬 원본을 열 수 없습니다 (%s): %w", raw, err)
		}

		base := filepath.Base(clean)
		if base == "." || base == ".." || base == string(filepath.Separator) || base == "" {
			return nil, fmt.Errorf("유효하지 않은 원본 경로입니다: %s (디렉토리 이름이 드러나는 경로로 지정하세요)", raw)
		}

		if info.IsDir() {
			if !recursive {
				return nil, fmt.Errorf("%s: 디렉토리입니다 (-r 옵션을 사용하세요)", raw)
			}
			m.hasDir = true
			rootPrefix := base
			if len(paths) == 1 {
				// 단일 디렉토리 복사 시 relPath는 디렉토리 내부 상대경로 (예: "sub/a.txt", 루트 자체는 "")
				rootPrefix = ""
			} else if seenTopName[base] {
				return nil, fmt.Errorf("중복된 디렉토리 이름입니다: %s", base)
			}
			seenTopName[base] = true

			err := walkFollow(clean, nil, func(p string, fi fs.FileInfo) error {
				relOS, err := filepath.Rel(clean, p)
				if err != nil {
					return err
				}
				rel := filepath.ToSlash(relOS)
				if rel == "." {
					rel = ""
				}
				if rootPrefix != "" {
					if rel == "" {
						rel = rootPrefix
					} else {
						rel = rootPrefix + "/" + rel
					}
				}

				mode := fi.Mode() & 0777
				if fi.IsDir() {
					if mode == 0 {
						mode = 0755
					}
					if rel != "" {
						m.entries = append(m.entries, sourceEntry{
							localPath: p,
							relPath:   rel,
							isDir:     true,
							mode:      mode,
							modTime:   fi.ModTime(),
						})
					}
					return nil
				}
				if !fi.Mode().IsRegular() {
					return fmt.Errorf("지원하지 않는 파일 형식입니다 (일반 파일/디렉토리만 지원): %s", p)
				}
				if fi.Size() == 0 {
					emptyFiles = append(emptyFiles, p)
				}
				if mode == 0 {
					mode = 0644
				}
				sum, err := hashFileSHA256(p)
				if err != nil {
					return fmt.Errorf("해시 계산 실패 (%s): %w", p, err)
				}
				m.entries = append(m.entries, sourceEntry{
					localPath: p,
					relPath:   rel,
					isDir:     false,
					size:      fi.Size(),
					mode:      mode,
					modTime:   fi.ModTime(),
					sha256Hex: sum,
				})
				m.totalBytes += fi.Size()
				return nil
			})
			if err != nil {
				return nil, err
			}
			continue
		}

		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("지원하지 않는 파일 형식입니다 (일반 파일만 지원): %s", raw)
		}
		if seenTopName[base] {
			return nil, fmt.Errorf("동일한 이름의 원본 파일이 중복 지정되었습니다: %s", base)
		}
		seenTopName[base] = true

		if info.Size() == 0 {
			emptyFiles = append(emptyFiles, clean)
		}
		mode := info.Mode() & 0777
		if mode == 0 {
			mode = 0644
		}
		sum, err := hashFileSHA256(clean)
		if err != nil {
			return nil, fmt.Errorf("해시 계산 실패 (%s): %w", clean, err)
		}
		m.entries = append(m.entries, sourceEntry{
			localPath: clean,
			relPath:   base,
			isDir:     false,
			size:      info.Size(),
			mode:      mode,
			modTime:   info.ModTime(),
			sha256Hex: sum,
		})
		m.totalBytes += info.Size()
	}

	for i := range m.entries {
		if !m.entries[i].isDir {
			m.files = append(m.files, &m.entries[i])
		}
	}
	if len(m.files) == 0 && !m.hasDir {
		return nil, errors.New("전송할 파일이 없습니다")
	}
	if !allowEmpty && len(emptyFiles) > 0 {
		return nil, fmt.Errorf("[안전장치] 원본 파일이 비어 있습니다 (0 바이트): %s (-allow-empty 옵션으로 허용 가능)", emptyFiles[0])
	}

	m.isSingleFile = m.topCount == 1 && !m.hasDir && len(m.files) == 1
	if m.isSingleFile {
		m.singleName = m.files[0].relPath
	}

	if m.totalBytes <= memLimit {
		m.inMemory = true
		for i := range m.entries {
			if m.entries[i].isDir {
				continue
			}
			b, err := os.ReadFile(m.entries[i].localPath)
			if err != nil {
				return nil, fmt.Errorf("메모리 캐시 읽기 실패 (%s): %w", m.entries[i].localPath, err)
			}
			m.entries[i].data = b
		}
	}

	return m, nil
}

// walkFollow는 디렉토리를 가리키는 심볼릭 링크도 따라가며 이름순으로 순회한다(scp -r 과 같음).
// parents는 지금까지 내려온 상위 디렉토리들로, 같은 디렉토리를 다시 만나면 순환으로 보고 중단한다.
func walkFollow(p string, parents []fs.FileInfo, fn func(string, fs.FileInfo) error) error {
	fi, err := os.Stat(p)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		for _, parent := range parents {
			if os.SameFile(parent, fi) {
				return fmt.Errorf("심볼릭 링크가 상위 디렉토리를 가리켜 순환합니다: %s", p)
			}
		}
	}
	if err := fn(p, fi); err != nil {
		return err
	}
	if !fi.IsDir() {
		return nil
	}
	children, err := os.ReadDir(p)
	if err != nil {
		return err
	}
	parents = append(parents, fi)
	for _, c := range children {
		if err := walkFollow(filepath.Join(p, c.Name()), parents, fn); err != nil {
			return err
		}
	}
	return nil
}

func hashFileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (e *sourceEntry) openReader() (io.ReadCloser, error) {
	if e.data != nil {
		return io.NopCloser(bytes.NewReader(e.data)), nil
	}
	return os.Open(e.localPath)
}

func (m *sourceManifest) displayLabel(topSingleDirName string) string {
	if m.isSingleFile {
		return m.singleName
	}
	if m.topCount == 1 && m.hasDir && topSingleDirName != "" {
		return topSingleDirName + "/"
	}
	return fmt.Sprintf("%d개 파일", len(m.files))
}

type countingReader struct {
	r       io.ReadCloser
	onBytes func(int64)
}

func wrapCountingReader(r io.ReadCloser, onBytes func(int64)) io.ReadCloser {
	if onBytes == nil {
		return r
	}
	return &countingReader{r: r, onBytes: onBytes}
}

func (cr *countingReader) Read(p []byte) (int, error) {
	n, err := cr.r.Read(p)
	if n > 0 && cr.onBytes != nil {
		cr.onBytes(int64(n))
	}
	return n, err
}

func (cr *countingReader) Close() error {
	return cr.r.Close()
}

// shellQuote는 임의 문자열을 POSIX sh 단일 인용 문자열로 안전하게 감싼다.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// buildRemotePathExpr는 ~, ., "" 등을 원격 $HOME 기반으로 안전하게 전개하는 sh 표현식을 만든다.
func buildRemotePathExpr(raw string) string {
	raw = strings.ReplaceAll(raw, "\\", "/")
	if raw == "" || raw == "." || raw == "~" {
		return `"$HOME"`
	}
	if strings.HasPrefix(raw, "~/") {
		return `"$HOME/"` + shellQuote(raw[2:])
	}
	return shellQuote(raw)
}

// runPmCheck는 gossh와 동일한 -pm 사전 점검을 10초 제한으로 수행한다.
func runPmCheck(ctx context.Context, client *ssh.Client) (osInstall, svrautoOK bool) {
	sess, err := client.NewSession()
	if err != nil {
		return false, false
	}
	defer sess.Close()
	out, err := sess.StdoutPipe()
	if err != nil {
		return false, false
	}
	checkCmd := `sh -c 'if grep -q anaconda ~/.profile 2>/dev/null; then echo GOSSH_PM_OS=1; else echo GOSSH_PM_OS=0; fi; if [ -d /user/svrauto ]; then echo GOSSH_PM_SVR=1; else echo GOSSH_PM_SVR=0; fi'`
	if err := sess.Start(checkCmd); err != nil {
		return false, false
	}

	lines := make(chan string)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(lines)
		for _, l := range strings.Split(readAllText(out), "\n") {
			select {
			case lines <- strings.TrimSpace(l):
			case <-done:
				return
			}
		}
	}()

	timer := time.NewTimer(pmCheckTimeout)
	defer timer.Stop()
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				return
			}
			switch l {
			case "GOSSH_PM_OS=1":
				osInstall = true
			case "GOSSH_PM_SVR=1":
				svrautoOK = true
			}
		case <-timer.C:
			return
		case <-ctx.Done():
			return
		}
	}
}

func readAllText(r io.Reader) string {
	b, _ := io.ReadAll(r)
	return string(b)
}

type transferOutcome int

const (
	outcomeOK transferOutcome = iota
	outcomeNetFail
	outcomeRefused
	outcomeAuthFail
	outcomeMissingDir
	outcomeCopyFail
	outcomeCanceled
	outcomeOSInstall
)

type hostResult struct {
	host       string
	outcome    transferOutcome
	message    string // 출력할 성공/오류 메시지
	missingDir string // outcomeMissingDir 일 때 누락된 디렉토리 경로
	svrautoBad bool
	notRun     bool // 전체 중단으로 시도하지 않음(outcomeCanceled)
}

type transferOpts struct {
	user          string
	port          string
	timeout       time.Duration
	authMethods   []ssh.AuthMethod
	pmMode        bool
	allowMkdir    bool
	bakStamp      string // 백업 이름에 넣을 날짜·시간(예: 261225_0920). 비어 있으면 백업하지 않음(-no-bak)
	multiHost     bool
	dangerConfirm bool
	bunchMode     bool
	jump          *jumpConfig // -J 점프 서버(없으면 nil)
}

type preflightInfo struct {
	targetDir string
	finalPath string
	hasTar    bool
}

type remoteOpError struct {
	code   string
	detail string
	raw    string
}

func (e *remoteOpError) Error() string {
	switch e.code {
	case "MISSING_DIR":
		return fmt.Sprintf("원격 디렉토리가 존재하지 않습니다: %s", e.detail)
	case "NOT_DIR":
		return fmt.Sprintf("원격 대상이 디렉토리가 아닙니다: %s", e.detail)
	case "SHARED_FS":
		return fmt.Sprintf("[안전장치] 원격 대상이 공유 스토리지(%s)여서 다중 동시 쓰기가 차단되었습니다 (승인 시 -dnlgjawkrdjqghkrdls)", e.detail)
	case "DISK_FULL":
		return fmt.Sprintf("[안전장치] 원격 디스크 여유 공간 부족 (%s)", e.detail)
	case "HASH_MISMATCH":
		return fmt.Sprintf("무결성 검증 실패 (SHA-256 불일치): %s", e.detail)
	case "SIZE_MISMATCH":
		return fmt.Sprintf("무결성 검증 실패 (파일 크기 불일치): %s", e.detail)
	case "VERIFY_FAIL":
		return fmt.Sprintf("도착 경로 최종 확인 실패: %s", e.detail)
	default:
		if e.detail != "" {
			return e.detail
		}
		return e.raw
	}
}

func parseRemoteMarker(output, prefix string) (string, bool) {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, prefix) {
			return strings.TrimPrefix(line, prefix), true
		}
	}
	return "", false
}

func parseRemoteError(stdout, stderr string, runErr error) error {
	combined := stdout + "\n" + stderr
	if val, ok := parseRemoteMarker(combined, "GOSCP_ERR:"); ok {
		parts := strings.SplitN(val, ":", 2)
		code := parts[0]
		detail := ""
		if len(parts) > 1 {
			detail = parts[1]
		}
		return &remoteOpError{code: code, detail: detail, raw: val}
	}
	msg := strings.TrimSpace(stderr)
	if msg == "" {
		msg = strings.TrimSpace(stdout)
	}
	if msg != "" && runErr != nil {
		return fmt.Errorf("%s (%v)", msg, runErr)
	}
	if msg != "" {
		return errors.New(msg)
	}
	return runErr
}

// buildPreflightScript는 원격 경로 결정, 디렉토리 확인, 공유FS 차단, 디스크 용량 점검을 수행하는 sh 스크립트를 생성한다.
func buildPreflightScript(m *sourceManifest, topSingleDirName string, remoteDest string, opts transferOpts) string {
	pathExpr := buildRemotePathExpr(remoteDest)
	cleanDest := strings.ReplaceAll(remoteDest, "\\", "/")
	trailingSlash := "0"
	if len(cleanDest) > 1 && strings.HasSuffix(cleanDest, "/") {
		trailingSlash = "1"
	}
	allowMkdir := "0"
	if opts.allowMkdir {
		allowMkdir = "1"
	}
	checkSharedFS := "0"
	if opts.multiHost && !opts.dangerConfirm {
		checkSharedFS = "1"
	}

	var modeKind string
	var singleName string
	if m.isSingleFile {
		modeKind = "single_file"
		singleName = m.singleName
	} else if m.topCount == 1 && m.hasDir {
		modeKind = "single_dir"
		singleName = topSingleDirName
	} else {
		modeKind = "multi"
	}

	needKB := (m.totalBytes + 1023) / 1024
	marginKB := int64(50 * 1024) // 최소 50MB 여유
	tenPctKB := needKB / 10
	if tenPctKB > marginKB {
		marginKB = tenPctKB
	}
	reqKB := needKB + marginKB

	var b strings.Builder
	b.WriteString("set -e\n")
	b.WriteString("RAW=" + pathExpr + "\n")
	b.WriteString("TRAIL=" + trailingSlash + "\n")
	b.WriteString("ALLOW_MK=" + allowMkdir + "\n")
	b.WriteString("CHK_SHARED=" + checkSharedFS + "\n")
	b.WriteString("REQ_KB=" + strconv.FormatInt(reqKB, 10) + "\n")
	b.WriteString("MODE=" + shellQuote(modeKind) + "\n")
	b.WriteString("NAME=" + shellQuote(singleName) + "\n")

	b.WriteString(`
if [ "$TRAIL" = "1" ] && [ "$RAW" != "/" ]; then
  RAW="${RAW%/}"
fi
`)

	switch modeKind {
	case "single_file":
		b.WriteString(`
if [ "$TRAIL" = "1" ]; then
  if [ -e "$RAW" ] && [ ! -d "$RAW" ]; then
    echo "GOSCP_ERR:NOT_DIR:$RAW"
    exit 2
  fi
  TARGET_DIR="$RAW"
  if [ "$TARGET_DIR" = "/" ]; then FINAL_DST="/$NAME"; else FINAL_DST="$TARGET_DIR/$NAME"; fi
elif [ -d "$RAW" ]; then
  TARGET_DIR="$RAW"
  if [ "$TARGET_DIR" = "/" ]; then FINAL_DST="/$NAME"; else FINAL_DST="$TARGET_DIR/$NAME"; fi
else
  TARGET_DIR=$(dirname -- "$RAW")
  FINAL_DST="$RAW"
fi
`)
	case "single_dir":
		b.WriteString(`
if [ "$TRAIL" = "1" ]; then
  if [ -e "$RAW" ] && [ ! -d "$RAW" ]; then
    echo "GOSCP_ERR:NOT_DIR:$RAW"
    exit 2
  fi
  TARGET_DIR="$RAW"
  if [ "$TARGET_DIR" = "/" ]; then FINAL_DST="/$NAME"; else FINAL_DST="$TARGET_DIR/$NAME"; fi
elif [ -d "$RAW" ]; then
  TARGET_DIR="$RAW"
  if [ "$TARGET_DIR" = "/" ]; then FINAL_DST="/$NAME"; else FINAL_DST="$TARGET_DIR/$NAME"; fi
elif [ -e "$RAW" ]; then
  echo "GOSCP_ERR:NOT_DIR:$RAW"
  exit 2
else
  TARGET_DIR=$(dirname -- "$RAW")
  FINAL_DST="$RAW"
fi
`)
	default: // multi
		b.WriteString(`
if [ -e "$RAW" ] && [ ! -d "$RAW" ]; then
  echo "GOSCP_ERR:NOT_DIR:$RAW"
  exit 2
fi
TARGET_DIR="$RAW"
FINAL_DST="$RAW"
`)
	}

	b.WriteString(`
if [ ! -d "$TARGET_DIR" ]; then
  if [ "$ALLOW_MK" = "0" ]; then
    echo "GOSCP_ERR:MISSING_DIR:$TARGET_DIR"
    exit 2
  fi
fi

# 실제 존재하는 가장 가까운 상위 디렉토리로 공유FS·디스크 여유 점검
CHK_DIR="$TARGET_DIR"
while [ ! -d "$CHK_DIR" ] && [ "$CHK_DIR" != "/" ] && [ "$CHK_DIR" != "." ]; do
  CHK_DIR=$(dirname -- "$CHK_DIR")
done
[ -d "$CHK_DIR" ] || CHK_DIR="."

if [ "$CHK_SHARED" = "1" ]; then
  case "$FINAL_DST" in
    /user|/user/*)
      echo "GOSCP_ERR:SHARED_FS:/user/(autofs)"
      exit 2
      ;;
  esac
  FSTYPE=$(df -PT "$CHK_DIR" 2>/dev/null | awk 'NR==2{print $2}')
  case "$FSTYPE" in
    nfs|nfs4|autofs|lustre|gpfs|cifs|smb3)
      echo "GOSCP_ERR:SHARED_FS:$FSTYPE"
      exit 2
      ;;
  esac
fi

AVAIL_KB=$(df -Pk "$CHK_DIR" 2>/dev/null | awk 'NR==2{print $4}')
case "$AVAIL_KB" in
  ''|*[!0-9]*) ;;
  *)
    if [ "$AVAIL_KB" -lt "$REQ_KB" ]; then
      AVAIL_MB=$((AVAIL_KB / 1024))
      REQ_MB=$((REQ_KB / 1024))
      echo "GOSCP_ERR:DISK_FULL:${AVAIL_MB}MB/${REQ_MB}MB"
      exit 2
    fi
    ;;
esac

if [ ! -d "$TARGET_DIR" ]; then
  mkdir -p -- "$TARGET_DIR"
fi

if [ "$MODE" = "single_dir" ] && [ ! -d "$FINAL_DST" ]; then
  mkdir -p -- "$FINAL_DST"
fi

CANON_DIR=$(cd "$TARGET_DIR" && pwd -P)
if [ "$MODE" = "single_file" ] || [ "$MODE" = "single_dir" ]; then
  BASE_FINAL=$(basename -- "$FINAL_DST")
  if [ "$FINAL_DST" = "$TARGET_DIR" ]; then
    CANON_FINAL="$CANON_DIR"
  elif [ "$CANON_DIR" = "/" ]; then
    CANON_FINAL="/$BASE_FINAL"
  else
    CANON_FINAL="$CANON_DIR/$BASE_FINAL"
  fi
else
  CANON_FINAL="$CANON_DIR"
fi

# ESXi 의 sh 에는 command 가 없어 0 이 되고, 여러 파일은 하나씩 보낸다
HAS_TAR=0
if command -v tar >/dev/null 2>&1; then
  HAS_TAR=1
fi
echo "GOSCP_PRE:$CANON_DIR|$CANON_FINAL|$HAS_TAR"
`)
	return b.String()
}

// wrapRemoteSh는 원격 로그인 셸이 csh/tcsh/bash 무엇이든 따옴표·개행 깨짐 없이
// 원래 SSH 표준입력(FD 0 -> FD 3 복제)을 보존한 채 POSIX sh 스크립트를 실행하는 명령 문자열을 만든다.
// ESXi 에는 base64 명령이 없으므로, 없을 때만 openssl 로 대신 푼다.
func wrapRemoteSh(script string) string {
	b64 := base64.StdEncoding.EncodeToString([]byte(script))
	return "sh -c 'exec 3<&0; command -v base64 >/dev/null 2>&1 || base64() { openssl base64 -d -A; }; printf %s " + b64 + " | base64 -d | sh'"
}

func runPreflight(ctx context.Context, client *ssh.Client, m *sourceManifest, topSingleDirName, remoteDest string, opts transferOpts) (*preflightInfo, error) {
	sess, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("세션 생성 실패: %w", err)
	}
	defer sess.Close()

	var stdoutBuf, stderrBuf bytes.Buffer
	sess.Stdout = &stdoutBuf
	sess.Stderr = &stderrBuf

	done := make(chan error, 1)
	script := buildPreflightScript(m, topSingleDirName, remoteDest, opts)
	go func() {
		done <- sess.Run(wrapRemoteSh(script))
	}()

	var runErr error
	select {
	case runErr = <-done:
	case <-ctx.Done():
		_ = sess.Close()
		return nil, ctx.Err()
	}

	val, ok := parseRemoteMarker(stdoutBuf.String(), "GOSCP_PRE:")
	if !ok {
		return nil, parseRemoteError(stdoutBuf.String(), stderrBuf.String(), runErr)
	}
	parts := strings.SplitN(val, "|", 3)
	if len(parts) != 3 {
		return nil, fmt.Errorf("원격 preflight 응답 파싱 실패: %s", val)
	}
	return &preflightInfo{
		targetDir: parts[0],
		finalPath: parts[1],
		hasTar:    parts[2] == "1",
	}, nil
}

// ESXi 의 sh 에는 command 내장 명령이 없어 `command -v` 로 찾으면 있는 도구도 못 찾는다.
// 그래서 찾지 않고 바로 실행해 64자리 해시가 나온 것을 쓴다.
const sha256ShHelper = `
goscp_sha256() {
  H=$(sha256sum "$1" 2>/dev/null) || H=""
  H=${H%% *}
  if [ "${#H}" != "64" ]; then
    H=$(sha256 -q "$1" 2>/dev/null) || H=""
  fi
  if [ "${#H}" != "64" ]; then
    H=$(openssl dgst -sha256 "$1" 2>/dev/null) || H=""
    H=${H##* }
  fi
  if [ "${#H}" != "64" ]; then
    H="NO_SHA256"
  fi
  echo "$H"
}
`

// bakStampFormat은 백업 이름에 넣는 날짜·시간 모양이다: app.conf.261225_0920.bak
// 끝을 .bak 으로 두는 이유: RHEL 의 network 스크립트·NetworkManager 는 .bak 으로 끝나는 ifcfg-* 만 무시한다.
const bakStampFormat = "060102_1504"

// bakShHelper는 $1 을 "$1.<날짜_시간>.bak" 으로 복사하고 그 이름을 BAK_FILE 에 남긴다.
// 같은 분에 또 보내 이름이 이미 있으면 _2, _3 을 붙여 예전 백업을 덮지 않는다.
const bakShHelper = `
goscp_bak() {
  BAK_FILE="$1.$BAK_STAMP.bak"
  BAK_N=2
  while [ -e "$BAK_FILE" ] || [ -L "$BAK_FILE" ]; do
    BAK_FILE="$1.${BAK_STAMP}_$BAK_N.bak"
    BAK_N=$((BAK_N + 1))
  done
  cp -pf -- "$1" "$BAK_FILE"
}
`

// transferSingleFile은 단일 파일을 임시파일로 스트리밍 수신 → 검증 → .날짜_시간.bak 백업 → 원자적 교체 → 최종 3중 검증한다.
func transferSingleFile(ctx context.Context, client *ssh.Client, entry *sourceEntry, finalPath string, bakStamp string, onBytes func(int64)) (string, error) {
	sess, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("전송 세션 생성 실패: %w", err)
	}
	defer sess.Close()

	modeOct := fmt.Sprintf("%04o", entry.mode&0777)

	script := fmt.Sprintf(`set -e
DST=%s
DIR=$(dirname -- "$DST")
BASE=$(basename -- "$DST")
TMP="$DIR/.goscp.$BASE.$$.tmp"
trap 'rm -f "$TMP"' EXIT INT TERM
cat <&3 > "$TMP"
%s
SZ=$(( $(wc -c < "$TMP") ))
if [ "$SZ" != "%d" ]; then
  echo "GOSCP_ERR:SIZE_MISMATCH:got=$SZ want=%d"
  exit 3
fi
SHA=$(goscp_sha256 "$TMP")
if [ "$SHA" != "%s" ]; then
  echo "GOSCP_ERR:HASH_MISMATCH:got=$SHA want=%s"
  exit 3
fi
BAK_STAMP=%s
BAK_FILE=""
if [ -n "$BAK_STAMP" ] && { [ -f "$DST" ] || [ -L "$DST" ]; }; then
  goscp_bak "$DST"
fi
chmod %s "$TMP"
mv -f -- "$TMP" "$DST"
if [ ! -f "$DST" ]; then
  echo "GOSCP_ERR:VERIFY_FAIL:missing $DST"
  exit 4
fi
FSZ=$(( $(wc -c < "$DST") ))
if [ "$FSZ" != "%d" ]; then
  echo "GOSCP_ERR:SIZE_MISMATCH:final=$FSZ want=%d"
  exit 4
fi
FSHA=$(goscp_sha256 "$DST")
if [ "$FSHA" != "%s" ]; then
  echo "GOSCP_ERR:HASH_MISMATCH:final=$FSHA want=%s"
  exit 4
fi
echo "GOSCP_OK:$DST|$FSZ|$FSHA|${BAK_FILE##*/}"
`, shellQuote(finalPath), sha256ShHelper+bakShHelper, entry.size, entry.size, entry.sha256Hex, entry.sha256Hex, shellQuote(bakStamp), modeOct, entry.size, entry.size, entry.sha256Hex, entry.sha256Hex)

	reader, err := entry.openReader()
	if err != nil {
		return "", err
	}
	defer reader.Close()
	sess.Stdin = wrapCountingReader(reader, onBytes)

	var stdoutBuf, stderrBuf bytes.Buffer
	sess.Stdout = &stdoutBuf
	sess.Stderr = &stderrBuf

	done := make(chan error, 1)
	go func() {
		done <- sess.Run(wrapRemoteSh(script))
	}()

	var runErr error
	select {
	case runErr = <-done:
	case <-ctx.Done():
		_ = sess.Close()
		return "", ctx.Err()
	}

	val, ok := parseRemoteMarker(stdoutBuf.String(), "GOSCP_OK:")
	if !ok {
		return "", parseRemoteError(stdoutBuf.String(), stderrBuf.String(), runErr)
	}
	parts := strings.SplitN(val, "|", 4)
	if len(parts) != 4 {
		return "", fmt.Errorf("원격 완료 응답 파싱 실패: %s", val)
	}
	bakInfo := ""
	if parts[3] != "" {
		bakInfo = fmt.Sprintf(" (백업 %s)", parts[3])
	}
	return fmt.Sprintf("완료 -> %s (%s, sha256:%s)%s", parts[0], formatBytes(entry.size), shortHex(parts[2]), bakInfo), nil
}

// transferMultiTar는 다중 파일 또는 -r 디렉토리를 tar 스트림으로 스테이징 후 개별 .bak/원자적 이동/전체 3중 검증한다.
func transferMultiTar(ctx context.Context, client *ssh.Client, m *sourceManifest, destRoot string, bakStamp string, onBytes func(int64)) (string, error) {
	sess, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("전송 세션 생성 실패: %w", err)
	}
	defer sess.Close()

	var verifyLines strings.Builder
	for _, f := range m.files {
		verifyLines.WriteString(fmt.Sprintf("%d|%s|%04o|%s\n", f.size, f.sha256Hex, f.mode&0777, f.relPath))
	}

	script := fmt.Sprintf(`set -e
DEST_ROOT=%s
STAGE="$DEST_ROOT/.goscp.stage.$$"
trap 'rm -rf "$STAGE"' EXIT INT TERM
mkdir -p -- "$STAGE"
tar -xf - -C "$STAGE" <&3
%s
BAK_STAMP=%s
BAK_CNT=0
FILE_CNT=0
while IFS='|' read -r WANT_SZ WANT_SHA WANT_MODE REL; do
  [ -n "$REL" ] || continue
  SRC_F="$STAGE/$REL"
  if [ ! -f "$SRC_F" ]; then
    echo "GOSCP_ERR:VERIFY_FAIL:staged missing $REL"
    exit 3
  fi
  SZ=$(( $(wc -c < "$SRC_F") ))
  if [ "$SZ" != "$WANT_SZ" ]; then
    echo "GOSCP_ERR:SIZE_MISMATCH:$REL got=$SZ want=$WANT_SZ"
    exit 3
  fi
  SHA=$(goscp_sha256 "$SRC_F")
  if [ "$SHA" != "$WANT_SHA" ]; then
    echo "GOSCP_ERR:HASH_MISMATCH:$REL got=$SHA want=$WANT_SHA"
    exit 3
  fi
done << 'GOSCP_MANIFEST_EOF'
%sGOSCP_MANIFEST_EOF

while IFS='|' read -r WANT_SZ WANT_SHA WANT_MODE REL; do
  [ -n "$REL" ] || continue
  SRC_F="$STAGE/$REL"
  DST_F="$DEST_ROOT/$REL"
  DST_DIR=$(dirname -- "$DST_F")
  mkdir -p -- "$DST_DIR"
  if [ -n "$BAK_STAMP" ] && { [ -f "$DST_F" ] || [ -L "$DST_F" ]; }; then
    goscp_bak "$DST_F"
    BAK_CNT=$((BAK_CNT + 1))
  fi
  chmod "$WANT_MODE" "$SRC_F"
  mv -f -- "$SRC_F" "$DST_F"
  if [ ! -f "$DST_F" ]; then
    echo "GOSCP_ERR:VERIFY_FAIL:final missing $DST_F"
    exit 4
  fi
  FSZ=$(( $(wc -c < "$DST_F") ))
  if [ "$FSZ" != "$WANT_SZ" ]; then
    echo "GOSCP_ERR:SIZE_MISMATCH:$DST_F final=$FSZ want=$WANT_SZ"
    exit 4
  fi
  FSHA=$(goscp_sha256 "$DST_F")
  if [ "$FSHA" != "$WANT_SHA" ]; then
    echo "GOSCP_ERR:HASH_MISMATCH:$DST_F final=$FSHA want=$WANT_SHA"
    exit 4
  fi
  FILE_CNT=$((FILE_CNT + 1))
done << 'GOSCP_MANIFEST_EOF'
%sGOSCP_MANIFEST_EOF

echo "GOSCP_OK:$DEST_ROOT|$FILE_CNT|$BAK_CNT"
`, shellQuote(destRoot), sha256ShHelper+bakShHelper, shellQuote(bakStamp), verifyLines.String(), verifyLines.String())

	pr, pw := io.Pipe()
	go func() {
		if err := writeManifestTar(pw, m, onBytes); err != nil {
			pw.CloseWithError(err)
			return
		}
		pw.Close()
	}()

	sess.Stdin = pr
	var stdoutBuf, stderrBuf bytes.Buffer
	sess.Stdout = &stdoutBuf
	sess.Stderr = &stderrBuf

	done := make(chan error, 1)
	go func() {
		done <- sess.Run(wrapRemoteSh(script))
	}()

	var runErr error
	select {
	case runErr = <-done:
	case <-ctx.Done():
		_ = pr.Close()
		_ = sess.Close()
		return "", ctx.Err()
	}

	val, ok := parseRemoteMarker(stdoutBuf.String(), "GOSCP_OK:")
	if !ok {
		return "", parseRemoteError(stdoutBuf.String(), stderrBuf.String(), runErr)
	}
	parts := strings.SplitN(val, "|", 3)
	if len(parts) != 3 {
		return "", fmt.Errorf("원격 완료 응답 파싱 실패: %s", val)
	}
	bakMsg := ""
	if parts[2] != "0" {
		bakMsg = fmt.Sprintf(", 백업 %s개 *.%s.bak", parts[2], bakStamp)
	}
	return fmt.Sprintf("완료 -> %s (파일 %s개, %s%s)", parts[0], parts[1], formatBytes(m.totalBytes), bakMsg), nil
}

// transferMultiFallback는 원격에 tar가 없을 때 단일 파일 세션을 순차로 열어 전송·검증한다.
// writeManifestTar는 전송 원본 목록을 tar 스트림으로 쓴다(원격에서 tar -xf 로 풂).
func writeManifestTar(w io.Writer, m *sourceManifest, onBytes func(int64)) error {
	tw := tar.NewWriter(w)
	for _, e := range m.entries {
		if e.isDir {
			hdr := &tar.Header{
				Name:     e.relPath + "/",
				Mode:     int64(e.mode & 0777),
				ModTime:  e.modTime.Truncate(time.Second),
				Typeflag: tar.TypeDir,
			}
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			continue
		}
		hdr := &tar.Header{
			Name:     e.relPath,
			Mode:     int64(e.mode & 0777),
			Size:     e.size,
			ModTime:  e.modTime.Truncate(time.Second),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		r, err := e.openReader()
		if err != nil {
			return err
		}
		cr := wrapCountingReader(r, onBytes)
		_, copyErr := io.Copy(tw, cr)
		cr.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return tw.Close()
}

func transferMultiFallback(ctx context.Context, client *ssh.Client, m *sourceManifest, destRoot string, bakStamp string, onBytes func(int64)) (string, error) {
	// 먼저 필요한 하위 디렉토리 생성
	var dirs []string
	seen := map[string]bool{}
	for _, e := range m.entries {
		d := e.relPath
		if !e.isDir {
			d = path.Dir(e.relPath)
		}
		if d != "." && d != "" && !seen[d] {
			seen[d] = true
			dirs = append(dirs, path.Join(destRoot, d))
		}
	}
	if len(dirs) > 0 {
		sess, err := client.NewSession()
		if err != nil {
			return "", err
		}
		var cmd strings.Builder
		cmd.WriteString("mkdir -p")
		for _, d := range dirs {
			cmd.WriteString(" " + shellQuote(d))
		}
		err = sess.Run(wrapRemoteSh(cmd.String()))
		sess.Close()
		if err != nil {
			return "", fmt.Errorf("원격 하위 디렉토리 생성 실패: %w", err)
		}
	}

	for _, f := range m.files {
		dst := path.Join(destRoot, f.relPath)
		if _, err := transferSingleFile(ctx, client, f, dst, bakStamp, onBytes); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("완료 -> %s (파일 %d개, %s)", destRoot, len(m.files), formatBytes(m.totalBytes)), nil
}

func shortHex(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

// transferToHost는 단일 호스트에 대해 접속 → (-pm 점검) → preflight → 전송 → 3중 검증을 수행한다.
func transferToHost(host string, m *sourceManifest, topSingleDirName string, remoteDest string, opts transferOpts, dnsSem chan struct{}, onBytes func(int64)) hostResult {
	ctl := registerHost(host)
	defer unregisterHost(host, ctl)

	client, err := dialSSH(ctl, dnsSem, host, opts.port, opts.user, opts.authMethods, opts.timeout, opts.jump)
	if err != nil {
		if ctl.wasCanceled() {
			return hostResult{host: host, outcome: outcomeCanceled, message: "사용자 취소"}
		}
		if isJumpConnErr(err) {
			return hostResult{host: host, outcome: outcomeNetFail, message: err.Error()}
		}
		if isRefusedError(err) {
			return hostResult{host: host, outcome: outcomeRefused, message: fmt.Sprintf("SSH 접속 실패: %v", err)}
		}
		if isAuthError(err) {
			return hostResult{host: host, outcome: outcomeAuthFail, message: fmt.Sprintf("SSH 인증 실패: %v", err)}
		}
		return hostResult{host: host, outcome: outcomeNetFail, message: fmt.Sprintf("SSH 접속 실패: %v", err)}
	}
	defer client.Close()

	svrautoBad := false
	if opts.pmMode {
		osInstall, svrautoOK := runPmCheck(ctl.ctx, client)
		if ctl.wasCanceled() {
			return hostResult{host: host, outcome: outcomeCanceled, message: "사용자 취소"}
		}
		if osInstall {
			return hostResult{host: host, outcome: outcomeOSInstall, message: "OS 설치중 (~/.profile anaconda 감지)"}
		}
		svrautoBad = !svrautoOK
	}

	pre, err := runPreflight(ctl.ctx, client, m, topSingleDirName, remoteDest, opts)
	if err != nil {
		if ctl.wasCanceled() {
			return hostResult{host: host, outcome: outcomeCanceled, message: "사용자 취소"}
		}
		var rop *remoteOpError
		if errors.As(err, &rop) && rop.code == "MISSING_DIR" {
			return hostResult{
				host:       host,
				outcome:    outcomeMissingDir,
				missingDir: rop.detail,
				message:    rop.Error(),
				svrautoBad: svrautoBad,
			}
		}
		return hostResult{
			host:       host,
			outcome:    outcomeCopyFail,
			message:    err.Error(),
			svrautoBad: svrautoBad,
		}
	}

	var okMsg string
	if m.isSingleFile {
		okMsg, err = transferSingleFile(ctl.ctx, client, m.files[0], pre.finalPath, opts.bakStamp, onBytes)
	} else if pre.hasTar {
		okMsg, err = transferMultiTar(ctl.ctx, client, m, pre.finalPath, opts.bakStamp, onBytes)
	} else {
		okMsg, err = transferMultiFallback(ctl.ctx, client, m, pre.finalPath, opts.bakStamp, onBytes)
	}
	if err != nil {
		if ctl.wasCanceled() {
			return hostResult{host: host, outcome: outcomeCanceled, message: "사용자 취소"}
		}
		return hostResult{
			host:       host,
			outcome:    outcomeCopyFail,
			message:    err.Error(),
			svrautoBad: svrautoBad,
		}
	}

	return hostResult{
		host:       host,
		outcome:    outcomeOK,
		message:    okMsg,
		svrautoBad: svrautoBad,
	}
}

// runSingleTransfer는 단일 scp 모드에서 scp 스타일 로딩바를 표시하며 전송을 수행한다.
func runSingleTransfer(host string, m *sourceManifest, topSingleDirName, remoteDest string, opts transferOpts, dnsSem chan struct{}, showProgress bool) hostResult {
	pt := newProgressTracker(1, m.totalBytes, m.displayLabel(topSingleDirName), true)
	stopProgress := startProgressLoop(pt, showProgress, false)

	res := transferToHost(host, m, topSingleDirName, remoteDest, opts, dnsSem, func(n int64) {
		pt.addBytes(0, n)
	})
	pt.markDone(0)

	// 성공일 때만 100% 로딩바를 완성해 남기고, 인증/디렉토리 질문 또는 실패 시에는 깔끔하게 지운다.
	stopProgress(res.outcome != outcomeOK)
	return res
}

// stopsHost는 이 결과가 나온 서버에 남은 파일도 보내 볼 필요가 없는지 판단한다.
func (r hostResult) stopsHost() bool {
	switch r.outcome {
	case outcomeNetFail, outcomeRefused, outcomeAuthFail, outcomeCanceled, outcomeOSInstall:
		return true
	}
	return false
}

// runBatchTransfer는 작업들을 지정된 동시성으로 병렬 전송하고, 작업 순서와 같은 순서로 결과를 돌려준다.
// 서버가 같은 작업들은 목록 순서대로 하나씩 보낸다(한 서버에 접속이 몰려 sshd 가 끊는 것을 막음).
func runBatchTransfer(jobs []sendJob, opts transferOpts, concurrency int, dnsSem chan struct{}, showProgress bool, monitor bool) []hostResult {
	results := make([]hostResult, len(jobs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, concurrency)

	pt := newBatchTracker(jobs)
	stopProgress := startProgressLoop(pt, showProgress, monitor)

	runOne := func(idx int, prev *hostResult) hostResult {
		job := jobs[idx]
		notRun := hostResult{host: job.host, outcome: outcomeCanceled, message: "전체 중단으로 미실행", notRun: true}
		if prev != nil && !prev.notRun {
			return *prev
		}
		select {
		case sem <- struct{}{}:
		case <-abortCh:
			atomic.AddInt64(&notRunCount, 1)
			return notRun
		}
		defer func() { <-sem }()
		if atomic.LoadInt32(&aborted) == 1 {
			atomic.AddInt64(&notRunCount, 1)
			return notRun
		}
		return transferToHost(job.host, job.manifest, job.topDir, job.dest, opts, dnsSem, func(n int64) {
			pt.addBytes(idx, n)
		})
	}

	perHost := map[string][]int{}
	for i, j := range jobs {
		perHost[j.host] = append(perHost[j.host], i)
	}
	for _, h := range jobHosts(jobs) {
		wg.Add(1)
		go func(idxs []int) {
			defer wg.Done()
			var stop *hostResult
			for _, idx := range idxs {
				res := runOne(idx, stop)
				if res.stopsHost() {
					keep := res
					stop = &keep
				}
				if jobs[idx].listed {
					if res.outcome == outcomeOK {
						res.message = jobs[idx].src + " " + res.message
					} else {
						res.message = fmt.Sprintf("%s -> %s : %s", jobs[idx].src, jobs[idx].dest, res.message)
					}
				}
				results[idx] = res
				pt.markDone(idx)
				if showProgress && stderrTTY {
					setProgressText(pt.formatLine())
				}
				if !res.notRun {
					emitResult(res, opts.bunchMode)
				}
			}
		}(perHost[h])
	}

	wg.Wait()
	stopProgress(false)
	return results
}

func emitResult(res hostResult, bunchMode bool) {
	switch res.outcome {
	case outcomeOK:
		if !bunchMode {
			emit(os.Stdout, colorizeOut(colorGreen, fmt.Sprintf("%s: %s", res.host, res.message))+"\n")
		}
	case outcomeOSInstall, outcomeCanceled:
		emit(os.Stderr, colorize(colorYellow, fmt.Sprintf("%s: %s", res.host, res.message))+"\n")
	default:
		emit(os.Stderr, colorize(colorRed, fmt.Sprintf("%s: ERROR: %s", res.host, res.message))+"\n")
	}
}
