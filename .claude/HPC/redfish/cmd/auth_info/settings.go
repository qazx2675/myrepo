package main

// settings.go — m 키 설정 메뉴: rf.conf·bios.conf 의 계정 이름을 고치고, 비밀번호 저장·로그인 확인·조치 스크립트를 실행한다.
// auth_info 는 비밀번호를 읽거나 저장하거나 넘기지 않는다 (encrypt.sh 에 사용자가 직접 입력).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// rfVendors 는 encrypt.sh·biostool(fallbackVendors) 의 벤더 목록입니다.
var rfVendors = []string{"dell", "hpe", "lenovo", "supermicro", "cisco", "cray"}

// reHost 는 encrypt.sh rf-host 가 받는 호스트 이름 모양입니다.
var reHost = regexp.MustCompile(`^[A-Za-z0-9._:%][A-Za-z0-9._:%-]*$|^\[[0-9A-Fa-f:.%]+\](:[0-9]+)?$`)

var userRoles = []string{"Administrator", "Operator", "ReadOnly"}

// guessVendor 는 결과 파일의 벤더 값을 rf.conf 벤더 이름으로 바꿉니다 (모르면 "").
// biostool 의 fallbackVendorKey·normalizeVendor 와 같은 순서로 봅니다.
func guessVendor(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, m := range [][2]string{{"dell", "dell"}, {"hpe", "hpe"}, {"hewlett", "hpe"}, {"lenovo", "lenovo"},
		{"cisco", "cisco"}, {"supermicro", "supermicro"}, {"super micro", "supermicro"}, {"cray", "cray"}} {
		if strings.Contains(v, m[0]) {
			return m[1]
		}
	}
	if v == "hp" {
		return "hpe"
	}
	return ""
}

// validID 는 설정 파일에 한 줄로 쓸 수 있는 계정 이름인지 봅니다.
func validID(v string) error {
	if v == "" || v != strings.TrimSpace(v) || strings.ContainsAny(v, "=#") ||
		strings.IndexFunc(v, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return errors.New("쓸 수 없는 ID 입니다 (빈 값, '=', '#', 앞뒤 공백, 제어문자 불가)")
	}
	return nil
}

// setKey 는 text 에서 key 줄만 key=val 로 바꿉니다 (같은 키가 여럿이면 효력이 있는 마지막 줄).
// 다른 줄과 줄 끝 모양은 그대로 두고, 없으면 끝에 더합니다. old 는 바꾸기 전 줄(없으면 "")입니다.
func setKey(text, key, val string) (out, old, line string) {
	lines := strings.SplitAfter(text, "\n")
	at := -1
	for i, l := range lines {
		l = strings.TrimSpace(strings.TrimPrefix(l, "\ufeff"))
		if eq := strings.Index(l, "="); eq >= 0 && !strings.HasPrefix(l, "#") && strings.EqualFold(strings.TrimSpace(l[:eq]), key) {
			at = i
		}
	}
	line = key + "=" + val
	if at < 0 {
		nl := "\n"
		if strings.Contains(text, "\r\n") {
			nl = "\r\n"
		}
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += nl
		}
		return text + line + nl, "", line
	}
	body := strings.TrimRight(lines[at], "\r\n")
	bom := ""
	if strings.HasPrefix(body, "\ufeff") {
		bom = "\ufeff"
	}
	lines[at] = bom + line + lines[at][len(body):]
	return strings.Join(lines, ""), strings.TrimPrefix(body, "\ufeff"), line
}

// writeConf 는 path+".bak" 에 원본을 남기고 data 를 씁니다. 원본의 권한은 그대로이고,
// 새 파일은 mode 로 만듭니다. 쓸 수 없으면 아무것도 바꾸지 않습니다.
func writeConf(path, data string, mode os.FileMode) error {
	old, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		_, err = f.WriteString(data)
		if e := f.Close(); err == nil {
			err = e
		}
		return err
	}
	if err != nil {
		return err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	bak := path + ".bak"
	if err := os.Remove(bak); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	b, err := os.OpenFile(bak, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = b.Write(old)
	if err == nil {
		err = b.Chmod(fi.Mode().Perm())
	}
	if e := b.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err = f.WriteString(data)
	return err
}

// change 는 설정 파일에서 바꿀 key=val 하나입니다.
type change struct{ key, val string }

// editKeys 는 바꿀 줄을 모두 보여 주고 y 를 한 번 받으면 한 번에 씁니다 (.bak 은 바꾸기 전 원본).
// 그대로 진행해도 되면 true.
func editKeys(c *console, path string, mode os.FileMode, changes ...change) bool {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Println("오류:", err)
		return false
	}
	out := string(b)
	fmt.Printf("\n%s 에서 바꿀 내용\n", path)
	for _, ch := range changes {
		next, old, line := setKey(out, ch.key, ch.val)
		if next == out {
			fmt.Println("  " + line + " (이미 같은 값)")
			continue
		}
		if old == "" {
			old = "(없음)"
		}
		fmt.Printf("  이전: %s\n  이후: %s\n", clean(old), line)
		out = next
	}
	if out == string(b) {
		return true
	}
	if !c.ask("바꿀까요?") {
		fmt.Println("바꾸지 않았습니다")
		return false
	}
	if err := writeConf(path, out, mode); err != nil {
		fmt.Println("오류:", err)
		return false
	}
	fmt.Println("저장했습니다")
	return true
}

// confValues 는 설정 파일의 key=value 입니다 (키는 소문자, 같은 키는 마지막 값).
func confValues(path string) (map[string]string, error) {
	m := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	for _, l := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		l = strings.TrimSpace(l)
		eq := strings.Index(l, "=")
		if eq < 0 || strings.HasPrefix(l, "#") {
			continue
		}
		if k := strings.ToLower(strings.TrimSpace(l[:eq])); !strings.HasSuffix(k, "_pass") { // 평문 비밀번호 줄은 읽지 않는다
			m[k] = clean(strings.TrimSpace(l[eq+1:]))
		}
	}
	return m, nil
}

func orNone(v string) string {
	if v == "" {
		return "(없음)"
	}
	return v
}

// rfConfFile 은 스크립트와 같은 규칙의 rf.conf 위치입니다 (상대 경로는 스크립트가 cd 하는 툴 폴더 기준).
func rfConfFile(tool string) string {
	p := os.Getenv("RF_TOOL_CONF")
	if p == "" {
		return "/etc/rf_tool/rf.conf"
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(tool, p)
	}
	return p
}

// menuText 는 지금 값을 함께 보이는 설정 메뉴입니다. 비밀번호 줄(_pass)은 보이지 않습니다.
func menuText(tool string, hosts int) string {
	rfPath := rfConfFile(tool)
	rf, rfErr := confValues(rfPath)
	bios, _ := confValues(filepath.Join(tool, "bios.conf"))
	var vendors []string
	perHost := 0
	for _, v := range rfVendors {
		if u := rf[v+"_user"]; u != "" {
			vendors = append(vendors, v+"="+u)
		}
	}
	for k, v := range rf {
		if strings.HasPrefix(k, "host:") && strings.HasSuffix(k, "_user") && v != "" {
			perHost++
		}
	}
	admins, own := orNone(strings.Join(vendors, ", ")), fmt.Sprintf("%d대", perHost)
	if rfErr != nil {
		admins, own = "rf.conf 를 읽을 수 없음", "-"
		if errors.Is(rfErr, os.ErrNotExist) {
			admins, own = "rf.conf 없음", "0대"
		}
	}
	todo := "없음"
	for _, name := range []string{"mgmt_account_todo.txt", "mgmt_account_hold.txt"} {
		if _, err := os.Stat(filepath.Join(tool, name)); err == nil {
			todo = "있음"
		}
	}
	item := func(n, title, now, what string) string {
		now = strings.Join(wrap(now, 39), "\n"+strings.Repeat(" ", 40)) // 80칸을 넘지 않게
		return fmt.Sprintf(" \x1b[1;33m%s)\x1b[0m %s지금: %s\n      %s\n", n, tuiPadR(title, 30), now, what)
	}
	return "\n\x1b[1;36m=== 설정 ===\x1b[0m\n비밀번호는 encrypt.sh 에 직접 입력합니다 (auth_info 는 읽지 않음)\n" +
		item("1", "벤더 관리자 계정", admins, "rf.conf 의 <벤더>_user 를 고치고 그 비밀번호를 저장합니다") +
		item("2", "서버별 관리자 계정", own, "한 서버만 쓰는 host:<호스트>_user 를 고치고 비밀번호를 저장합니다") +
		item("3", "user1 / user2 계정", "user1="+orNone(bios["user"])+" user2="+orNone(bios["user2"])+" 권한="+orNone(bios["user2_role"]),
			"bios.conf 를 고치고 pass.enc / pass2.enc 를 만듭니다") +
		item("4", "로그인 확인", fmt.Sprintf("목록 %d대", hosts), "account_verify.sh 로 지금 목록의 서버에 로그인해 봅니다") +
		item("5", "문제 서버 조치", "cron 조치 목록 "+todo, "bios.sh fix 로 cron 점검에서 남은 서버를 조치합니다") +
		" \x1b[1;33m0)\x1b[0m 돌아가기 (Enter, Esc+Enter 도 같음)\n"
}

// menu 는 m 키 설정 메뉴입니다. sel 은 고른 행, hosts 는 지금 목록의 서버들입니다.
func (s *state) menu(c *console, sel row, hosts []string) {
	script, err := findScript("encrypt.sh")
	if err != nil {
		s.msg = err.Error()
		return
	}
	fmt.Print(menuText(filepath.Dir(script), len(hosts)))
	n, ok := c.line("번호 선택: ")
	n = strings.TrimSpace(n)
	if !ok || n == "" || n == "0" || strings.Contains(n, "\x1b") {
		return
	}
	if err := s.menuItem(c, n, sel, hosts); err != nil {
		fmt.Println("오류:", err)
	}
	c.pause()
}

func (s *state) menuItem(c *console, n string, sel row, hosts []string) error {
	script, err := findScript("encrypt.sh")
	if err != nil {
		return err
	}
	tool := filepath.Dir(script)
	// input 은 한 줄을 받고, 빈 값이면 def 를 돌려준다.
	input := func(q, def string) (string, error) {
		if def != "" && def != "-" {
			q += " [" + def + "]"
		} else {
			def = ""
		}
		v, ok := c.line(q + ": ")
		if !ok {
			return "", errors.New("중단했습니다")
		}
		if strings.Contains(v, "\x1b") {
			return "", errors.New("Esc: 아무것도 더 하지 않고 돌아갑니다")
		}
		if v == "" {
			v = def
		}
		return v, nil
	}
	encrypt := func(args ...string) error {
		return c.sh(append([]string{script}, args...)...)
	}

	switch n {
	case "1", "2":
		var key, arg, kind string
		if n == "1" {
			v, err := input("벤더 ("+strings.Join(rfVendors, " ")+")", guessVendor(sel.vendor))
			if err != nil {
				return err
			}
			if v = strings.ToLower(v); !contains(rfVendors, v) {
				return errors.New("알 수 없는 벤더입니다")
			}
			key, arg, kind = v+"_user", v, "rf"
		} else {
			h, err := input("호스트 (user.txt 에 적은 그대로, 또는 hostname·IP)", sel.host)
			if err != nil {
				return err
			}
			if !reHost.MatchString(h) {
				return errors.New("호스트 이름에 쓸 수 없는 글자가 있습니다")
			}
			key, arg, kind = "host:"+h+"_user", h, "rf-host"
		}
		now, _ := confValues(rfConfFile(tool))
		id, err := input("관리자 ID (지금: "+orNone(now[strings.ToLower(key)])+", Enter=그대로 두고 비밀번호만)", "")
		if err != nil {
			return err
		}
		if id != "" {
			if err := validID(id); err != nil {
				return err
			}
			if !editKeys(c, rfConfFile(tool), 0o600, change{key, id}) {
				return nil
			}
		}
		return encrypt(kind, arg)
	case "3":
		conf := filepath.Join(tool, "bios.conf")
		now, _ := confValues(conf)
		var changes []change
		for _, key := range []string{"user", "user2", "user2_role"} {
			q := key + " (지금: " + orNone(now[key]) + ", Enter=그대로)"
			if key == "user2_role" {
				q = key + " (" + strings.Join(userRoles, "/") + ")\n  지금: " + orNone(now[key]) + ", Enter=그대로"
			}
			v, err := input(q, "")
			if err != nil {
				return err
			}
			if v == "" {
				continue
			}
			if key == "user2_role" {
				i := 0
				for i < len(userRoles) && !strings.EqualFold(userRoles[i], v) {
					i++
				}
				if i == len(userRoles) {
					return errors.New("user2_role 은 " + strings.Join(userRoles, ", ") + " 중 하나입니다")
				}
				v = userRoles[i]
			} else if err := validID(v); err != nil {
				return err
			}
			changes = append(changes, change{key, v})
		}
		if len(changes) > 0 {
			editKeys(c, conf, 0o644, changes...)
		}
		for _, p := range []struct {
			q    string
			args []string
		}{{"user1 비밀번호를 저장할까요 (encrypt.sh)?", nil}, {"user2 비밀번호를 저장할까요 (encrypt.sh 2)?", []string{"2"}}} {
			if c.ask(p.q) {
				if err := encrypt(p.args...); err != nil {
					return err
				}
			}
		}
		return nil
	case "4":
		verify, err := findScript("account_verify.sh")
		if err != nil {
			return err
		}
		if len(hosts) == 0 {
			return errors.New("목록에 서버가 없습니다")
		}
		args := []string{verify}
		if c.ask("user2 도 확인할까요 (-user2)?") {
			args = append(args, "-user2")
		}
		if !c.ask(fmt.Sprintf("%d대의 로그인을 확인할까요?", len(hosts))) {
			return nil
		}
		file, err := writeTargets(s.dir, hosts)
		if err != nil {
			return err
		}
		return c.sh(append(args, "-user", file)...)
	case "5":
		bios, err := findScript("bios.sh")
		if err != nil {
			return err
		}
		dir := filepath.Dir(bios)
		found := false
		for _, name := range []string{"mgmt_account_todo.txt", "mgmt_account_hold.txt"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				found = true
			}
		}
		if !found {
			return errors.New("조치할 목록이 없습니다.\n  " + dir + " 에\n  mgmt_account_todo.txt·mgmt_account_hold.txt 가 없습니다.\n  (cron 점검 account_verify.sh -cron 이 만듭니다)")
		}
		args := []string{bios, "fix"}
		if c.ask("user2 도 조치할까요 (-user2)?") {
			args = append(args, "-user2")
		}
		if c.stopped {
			return nil
		}
		return c.sh(args...)
	}
	return errors.New("없는 번호입니다")
}
