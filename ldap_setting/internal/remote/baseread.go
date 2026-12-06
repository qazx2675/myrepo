package remote

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// BaseReadMarker 는 표준본 읽기 명령이 결과 줄 앞에 붙이는 표시입니다.
// 로그인 때 나오는 다른 출력과 섞여도 이 표시가 붙은 줄만 읽습니다.
const BaseReadMarker = "BASEREAD|"

// baseReadScript 는 노드에서 OS 버전과 파일을 읽어 한 줄씩 알려 줍니다(파일 쓰기, 서비스 조작 없음).
//
//	BASEREAD|OS|<os-release 의 VERSION_ID>|<redhat-release 첫 줄>
//	BASEREAD|FILE|<경로>|<내용 base64>   BASEREAD|NONE|<경로>   BASEREAD|ERR|<경로>
//	BASEREAD|END
//
// 파일 내용(bindpw 포함)은 base64 로만 나가며, 엔진은 이 줄을 화면이나 로그에 찍지 않습니다.
const baseReadScript = `r="${ROOT:-}"
vid=""
[ -r "$r/etc/os-release" ] && vid="$(sed -n 's/^VERSION_ID=//p' "$r/etc/os-release" | head -n 1 | tr -d "\"' |")"
rel=""
[ -r "$r/etc/redhat-release" ] && rel="$(head -n 1 "$r/etc/redhat-release" | tr -d '|')"
echo "BASEREAD|OS|$vid|$rel"
for f in %s; do
    p="$r$f"
    if [ ! -e "$p" ] && [ ! -L "$p" ]; then
        echo "BASEREAD|NONE|$f"
    elif [ ! -f "$p" ] || [ ! -r "$p" ]; then
        echo "BASEREAD|ERR|$f"
    elif d="$(base64 -w 0 < "$p")"; then
        echo "BASEREAD|FILE|$f|$d"
    else
        echo "BASEREAD|ERR|$f"
    fi
done
echo "BASEREAD|END"
`

// BuildBaseReadCommand 는 노드의 OS 버전과 paths 파일을 읽는 명령을 만듭니다(읽기만 합니다).
// BuildCommand 와 같은 방식으로 감싸므로 로그인 셸이 csh 여도 동작합니다.
// root 가 있으면(테스트용 -root) 그 아래에서 읽습니다.
func BuildBaseReadCommand(paths []string, root string) string {
	quoted := make([]string, 0, len(paths))
	for _, p := range paths {
		quoted = append(quoted, "'"+strings.ReplaceAll(p, "'", "")+"'")
	}
	script := fmt.Sprintf(baseReadScript, strings.Join(quoted, " "))
	env := ""
	if root != "" {
		env = "ROOT=" + shellQuote(root) + " "
	}
	b64 := base64.StdEncoding.EncodeToString([]byte(script))
	return wrapCommand(fmt.Sprintf("{ echo %s | base64 -d | %sbash; }\n", b64, env))
}

// shellQuote 는 s 를 작은따옴표로 감싸 셸이 한 단어로 읽게 합니다(안의 작은따옴표는 닫고, 이스케이프하고, 다시 여는 방식으로 바꿉니다).
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// BaseRead 는 노드 한 대에서 읽은 결과입니다.
type BaseRead struct {
	VersionID     string            // /etc/os-release 의 VERSION_ID (없으면 빈 문자열)
	RedhatRelease string            // /etc/redhat-release 첫 줄 (없으면 빈 문자열)
	Files         map[string]string // 경로 -> 내용
	Missing       map[string]bool   // 노드에 없는 파일
	Unreadable    map[string]bool   // 일반 파일이 아니거나 읽지 못한 파일
}

// ParseBaseRead 는 표준본 읽기 명령의 결과 줄을 읽습니다. 끝 표시(BASEREAD|END)가 없으면 오류입니다.
func ParseBaseRead(lines []string) (BaseRead, error) {
	r := BaseRead{Files: map[string]string{}, Missing: map[string]bool{}, Unreadable: map[string]bool{}}
	osSeen, end := false, false
	for _, l := range lines {
		rest, ok := strings.CutPrefix(strings.TrimRight(l, "\r"), BaseReadMarker)
		if !ok {
			continue
		}
		kind, rest, _ := strings.Cut(rest, "|")
		switch kind {
		case "OS":
			r.VersionID, r.RedhatRelease, _ = strings.Cut(rest, "|")
			osSeen = true
		case "NONE":
			r.Missing[rest] = true
		case "ERR":
			r.Unreadable[rest] = true
		case "FILE":
			p, enc, _ := strings.Cut(rest, "|")
			data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(enc))
			if err != nil {
				r.Unreadable[p] = true
				continue
			}
			r.Files[p] = string(data)
		case "END":
			end = true
		}
	}
	if !osSeen || !end {
		return BaseRead{}, fmt.Errorf("읽기 결과가 끝까지 오지 않았습니다 (%sEND 없음)", BaseReadMarker)
	}
	return r, nil
}
