package main

import (
	"bufio"
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"gosh/internal/dhcp"
	"gosh/internal/hl"
	"gosh/internal/home"
	"gosh/internal/hosts"
	"gosh/internal/shell"
	"gosh/internal/unzi"
)

func isTTY(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil
}

func color(on bool, code, s string) string {
	if !on || os.Getenv("NO_COLOR") != "" {
		return s
	}
	return code + s + "\x1b[0m"
}

// ---------------- ipinfo ----------------

func ipinfoMain(args []string) int {
	fs := flag.NewFlagSet("ipinfo", flag.ContinueOnError)
	file := fs.String("w", "", "호스트 파일 (gossh 형식: 빈 줄·# 주석 제외, node[01-05] 범위 확장, \"-\" 는 표준입력)")
	mac := fs.Bool("mac", false, "DHCP 대역 파일에서 MAC 도 찾아 'hostname ip mac' 으로 출력")
	root := fs.String("dhcp-root", dhcp.DefaultRoot, "DHCP 대역 파일 폴더 (파일명 = IPv4 앞 3옥텟)")
	all := fs.Bool("all", false, "조회된 모든 주소 출력 (기본: 첫 IPv4)")
	conc := fs.Int("c", 32, "동시 조회 수")
	timeout := fs.Duration("t", 3*time.Second, "호스트당 DNS 조회 제한 시간")
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, `ipinfo — DNS 로 'hostname ip' 를 조회한다 (gossh hosts 형식 호환)

사용법:
  ipinfo host1 host2 ...            호스트 이름 또는 IP (IP 는 역방향 조회)
  ipinfo -w hosts.txt               파일의 호스트 전부 (입력 순서 유지)
  ipinfo -mac -w hosts.txt          /user/caedhcp/{3옥텟} 에서 MAC 까지 → 'hostname ip mac'
  ipinfo node[01-05]                범위 확장 (따옴표로 감싸면 csh 글로브와 안 겹침)

결과: 실패는 'host - [DNS_FAIL]', MAC 없음은 '[NO_DHCP]', 대역 파일 없음은 '[NO_DHCP_FILE]'.
하나라도 실패하면 종료 코드 1.

옵션:
`)
		fs.PrintDefaults()
	}
	args = reorderFlags(args, map[string]bool{"w": true, "dhcp-root": true, "c": true, "t": true})
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	var list []string
	for _, a := range fs.Args() {
		for _, t := range hosts.Tokens(a) {
			list = append(list, hosts.Expand(t)...)
		}
	}
	if *file != "" {
		h, err := hosts.ParseFile(*file)
		if err != nil {
			fmt.Fprintln(os.Stderr, "ipinfo:", err)
			return 2
		}
		list = append(list, h...)
	}
	list = hosts.Dedupe(list)
	if len(list) == 0 {
		fs.Usage()
		return 2
	}
	if *conc < 1 {
		*conc = 1
	}
	tty := isTTY(os.Stdout)
	cache := dhcp.NewCache(*root)
	lines := make([]string, len(list))
	failed := make([]bool, len(list))
	sem := make(chan struct{}, *conc)
	var wg sync.WaitGroup
	for i, h := range list {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, h string) {
			defer wg.Done()
			defer func() { <-sem }()
			lines[i], failed[i] = lookupOne(h, *mac, *all, *timeout, cache, tty)
		}(i, h)
	}
	wg.Wait()
	w := bufio.NewWriter(os.Stdout)
	rc := 0
	for i, l := range lines {
		fmt.Fprintln(w, l)
		if failed[i] {
			rc = 1
		}
	}
	w.Flush()
	return rc
}

func lookupOne(h string, mac, all bool, to time.Duration, cache *dhcp.Cache, tty bool) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), to)
	defer cancel()
	var r net.Resolver
	name := h
	var ips []string
	if ip := net.ParseIP(h); ip != nil {
		ips = []string{h}
		// 역방향 조회가 안 되면 이름 칸에 IP 를 그대로 둔다
		if names, err := r.LookupAddr(ctx, h); err == nil && len(names) > 0 {
			name = strings.TrimSuffix(names[0], ".")
		}
	} else {
		addrs, err := r.LookupHost(ctx, h)
		if err != nil || len(addrs) == 0 {
			return h + " - " + color(tty, "\x1b[31m", "[DNS_FAIL]"), true
		}
		var v4 []string
		for _, a := range addrs {
			if p := net.ParseIP(a); p != nil && p.To4() != nil {
				v4 = append(v4, a)
			}
		}
		if len(v4) == 0 {
			v4 = addrs
		}
		ips = v4
		if !all {
			ips = v4[:1]
		}
	}
	if !mac {
		return name + " " + strings.Join(ips, " "), false
	}
	ip := ips[0]
	rec, ok, err := cache.Lookup(h, ip)
	if err != nil {
		return name + " " + ip + " " + color(tty, "\x1b[33m", "[NO_DHCP_FILE]"), true
	}
	if !ok {
		return name + " " + ip + " " + color(tty, "\x1b[33m", "[NO_DHCP]"), true
	}
	return name + " " + ip + " " + rec.MAC, false
}

// reorderFlags 는 "ipinfo host -mac" 처럼 옵션이 뒤에 와도 받도록 옵션을 앞으로 모은다.
func reorderFlags(args []string, withValue map[string]bool) []string {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 && a != "-" {
			flags = append(flags, a)
			n := strings.TrimLeft(a, "-")
			if withValue[n] && !strings.Contains(n, "=") && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		rest = append(rest, a)
	}
	return append(flags, rest...)
}

// ---------------- unzi ----------------

func unziMain(args []string) int {
	usage := func() {
		fmt.Fprint(os.Stderr, `unzi — 압축 형식을 자동 판별해 푼다 (외부 프로그램 불필요)

사용법: unzi [옵션] 파일...
  -C 폴더   이 폴더에 푼다 (없으면 만든다, 기본: 현재 폴더)
  -l        목록만 보기
  -o        이미 있는 파일 덮어쓰기 (기본: 건너뜀)
  -v        푸는 파일 이름 출력
  -q        요약도 출력하지 않음

지원: .tar.gz .tgz .tar.bz2 .tbz2 .tar.xz .txz .tar.zst .tar .zip .gz .bz2 .xz .zst .7z .rar
      (확장자가 틀려도 파일 내용으로 판별, 대상 폴더 밖으로 나가는 경로는 막음)
`)
	}
	var o unzi.Options
	var files []string
	quiet := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			usage()
			return 0
		case a == "-C":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "unzi: -C 다음에 폴더를 적으세요")
				return 2
			}
			i++
			o.Dest = args[i]
		case strings.HasPrefix(a, "-C") && len(a) > 2:
			o.Dest = a[2:]
		case a == "-l":
			o.List = true
		case a == "-o":
			o.Overwrite = true
		case a == "-v":
			o.Verbose = true
		case a == "-q":
			quiet = true
		case strings.HasPrefix(a, "-") && len(a) > 1:
			// 묶어 쓴 옵션 (-lv)
			ok := true
			for _, c := range a[1:] {
				switch c {
				case 'l':
					o.List = true
				case 'o':
					o.Overwrite = true
				case 'v':
					o.Verbose = true
				case 'q':
					quiet = true
				default:
					ok = false
				}
			}
			if !ok {
				fmt.Fprintf(os.Stderr, "unzi: 알 수 없는 옵션 %s\n", a)
				usage()
				return 2
			}
		default:
			files = append(files, a)
		}
	}
	if len(files) == 0 {
		usage()
		return 2
	}
	o.Log = os.Stdout
	tty := isTTY(os.Stdout)
	rc := 0
	for _, f := range files {
		if o.List {
			fmt.Printf("== %s\n", f)
		}
		st, err := unzi.Extract(f, o)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s %s: %v\n", color(isTTY(os.Stderr), "\x1b[31m", "실패"), f, err)
			rc = 1
			continue
		}
		if o.List || quiet {
			continue
		}
		dest := o.Dest
		if dest == "" {
			dest = "."
		}
		msg := fmt.Sprintf("%s → %s (파일 %d, 폴더 %d, 링크 %d, %s)", f, dest, st.Files, st.Dirs, st.Links, humanBytes(st.Bytes))
		if st.Skipped > 0 {
			msg += color(tty, "\x1b[33m", fmt.Sprintf(" · 이미 있어 건너뜀 %d개 (-o 로 덮어쓰기)", st.Skipped))
		}
		fmt.Println(color(tty, "\x1b[32m", "완료") + " " + msg)
	}
	return rc
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1fGB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1fMB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1fKB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%dB", n)
}

// ---------------- hl ----------------

func hlMain(args []string) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(os.Stderr, `hl — 지정한 파일·폴더·명령을 출력에서 종류별 색으로 강조

gosh 프롬프트에서:  hl 이름...(지정) | hl(목록) | hl -d 이름(해제) | hl -c(전체 해제)
  지정한 경로는 그 경로가 있는 디렉토리에서만 이름으로 강조하고, 절대 경로는 어디서나 강조합니다.
  색: 디렉토리 파랑 · 스크립트(.sh 등) 초록 · 텍스트(.txt 등) 노랑 · 바이너리/명령 하늘색
파이프 필터:        명령 | hl 단어...   (글자 그대로 찾음, 출력이 파일이면 색을 넣지 않음)
`)
		return 0
	}
	// 표준입력이 파이프이면 필터로 동작
	if !isTTY(os.Stdin) {
		if len(args) == 0 {
			_, err := io.Copy(os.Stdout, os.Stdin)
			if err != nil {
				return 1
			}
			return 0
		}
		return hlFilter(args)
	}
	if os.Getenv("GOSH_ACTIVE") != "1" {
		fmt.Fprintln(os.Stderr, "hl: gosh 세션 밖입니다. 파이프로 쓰세요:  명령 | hl 단어")
		return 2
	}
	state, _ := os.ReadFile(shell.ClientRuntimeFile("hlstate"))
	if len(args) == 0 {
		lines := strings.Split(strings.TrimSpace(string(state)), "\n")
		if strings.TrimSpace(string(state)) == "" {
			fmt.Println("hl: 강조 없음")
			return 0
		}
		for _, ln := range lines {
			kind, target, _ := strings.Cut(ln, "\t")
			fmt.Printf("  %s  (%s)\n", target, kind)
		}
		return 0
	}
	cwd, _ := os.Getwd()
	var cmd string
	switch args[0] {
	case "-c":
		cmd = "clear"
	case "-d":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "hl: -d 뒤에 해제할 이름을 적으세요")
			return 1
		}
		cmd = "del " + cwd + "\t" + strings.Join(args[1:], "\t")
	default:
		cmd = "add " + cwd + "\t" + strings.Join(args, "\t")
	}
	f, err := os.OpenFile(shell.ClientRuntimeFile("hl"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	if err != nil {
		fmt.Fprintln(os.Stderr, "hl:", err)
		return 1
	}
	fmt.Fprintln(f, cmd)
	f.Close()
	fmt.Fprintln(os.Stderr, "hl: 다음 프롬프트부터 적용됩니다")
	return 0
}

func hlFilter(words []string) int {
	color := isTTY(os.Stdout) && os.Getenv("NO_COLOR") == ""
	var f hl.Filter
	if color {
		// 지금 디렉토리에 있는 이름이면 종류 색, 아니면 기본 강조색
		var items []hl.Item
		for _, w := range words {
			c := hl.MatchColor
			if k := hl.Classify(w); k != hl.KMissing {
				c = k.Badge()
			}
			items = append(items, hl.Item{Word: w, Color: c})
		}
		f.SetItems(items)
	}
	in := bufio.NewReaderSize(os.Stdin, 32*1024)
	out := bufio.NewWriterSize(os.Stdout, 32*1024)
	defer out.Flush()
	buf := make([]byte, 32*1024)
	var b bytes.Buffer
	for {
		n, err := in.Read(buf)
		if n > 0 {
			b.Reset()
			f.Process(buf[:n], &b)
			out.Write(b.Bytes())
			if in.Buffered() == 0 {
				out.Flush()
			}
		}
		if err != nil {
			break
		}
	}
	b.Reset()
	f.Flush(&b)
	out.Write(b.Bytes())
	return 0
}

// ---------------- doctor ----------------

func doctorMain(h, sh string) int {
	tty := isTTY(os.Stdout)
	ok := func(b bool) string {
		if b {
			return color(tty, "\x1b[32m", "정상")
		}
		return color(tty, "\x1b[33m", "확인")
	}
	fmt.Printf("gosh %s 점검\n", Version)
	fmt.Printf("  GOSH_HOME   : %s\n", h)
	for _, n := range []string{"gosh.csh", "vimrc"} {
		b, err := os.ReadFile(filepath.Join(h, "etc", n))
		st := ok(err == nil)
		switch {
		case err != nil:
			st += " (없음 — 바이너리에 든 기본 설정으로 동작)"
		case bytes.ContainsRune(b, '\r'):
			st = ok(false) + " (Windows 줄바꿈(CR) 포함 — gosh 가 고쳐서 쓰지만, install.sh 를 다시 실행하면 파일도 고쳐집니다)"
		}
		fmt.Printf("  %-12s: %s\n", "etc/"+n, st)
	}
	shv := ""
	if sh != "" {
		if out, err := exec.Command(sh, "-f", "-c", "echo $version").Output(); err == nil {
			if f := strings.Fields(string(out)); len(f) >= 2 {
				shv = f[0] + " " + f[1]
			}
		}
	}
	if sh == "" {
		fmt.Printf("  하위 셸     : %s (csh/tcsh 가 없습니다 — tcsh 를 설치하거나 -shell 로 지정)\n", ok(false))
	} else {
		fmt.Printf("  하위 셸     : %s %s %s\n", sh, shv, ok(true))
	}
	if ls := os.Getenv("SHELL"); ls != "" && !isCsh(ls) {
		fmt.Printf("  로그인 셸   : %s — gosh 는 여기서 실행해도 하위 셸로 %s 를 띄웁니다\n", ls, sh)
	}
	hp := home.HistoryPath(h)
	if hp == "" {
		hp = "쓸 수 있는 곳이 없음 (기록을 남기지 않음)"
	}
	fmt.Printf("  기록 파일   : %s\n", hp)
	if home.OnNetworkFS(h) {
		fmt.Printf("  설치 위치   : 네트워크 파일시스템(NFS 등) — 기록은 서버마다 따로, 실행 파일 교체는 다른 서버 실행 중에도 안전\n")
	}
	for _, t := range []string{"ipinfo", "unzi", "hl", "gossh", "goscp", "mn", "mnc"} {
		p := filepath.Join(h, "bin", t)
		_, e1 := os.Stat(p)
		sys := ""
		for _, d := range strings.Split(os.Getenv("PATH"), ":") {
			if d == filepath.Join(h, "bin") {
				continue
			}
			if fi, err := os.Stat(filepath.Join(d, t)); err == nil && !fi.IsDir() {
				sys = filepath.Join(d, t)
				break
			}
		}
		where := "번들 없음"
		if e1 == nil {
			where = "번들 있음"
		}
		if sys != "" {
			where += ", 시스템 설치본 우선: " + sys
		}
		fmt.Printf("  %-12s: %s\n", t, where)
	}
	ime := []string{}
	for _, k := range []string{"GTK_IM_MODULE", "QT_IM_MODULE", "XMODIFIERS"} {
		if v := os.Getenv(k); v != "" {
			ime = append(ime, k+"="+v)
		}
	}
	if len(ime) == 0 {
		fmt.Println("  입력기      : 환경변수 없음 → gosh 두벌식(Ctrl+Space / F9) 사용")
	} else {
		fmt.Println("  입력기      :", strings.Join(ime, " "), "→ Ctrl+Space 가 시스템 입력기와 겹치면 F9 사용")
	}
	fmt.Printf("  터미널      : TERM=%s, 표준입력 터미널=%v\n", os.Getenv("TERM"), isTTY(os.Stdin))
	if os.Getenv("GOSH_ACTIVE") == "1" {
		fmt.Println("  현재        : gosh 세션 안")
	}
	return 0
}
