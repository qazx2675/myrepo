package main

// 세 칸 목록(서버  파일  목적지)으로 서버마다 다른 파일을 보내는 기능과,
// 가로로 적힌 서버 목록을 세로로 정렬하는 기능.

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
)

// sendJob은 서버 한 대에 원본 하나(또는 한 묶음)를 보내는 작업 한 건이다.
// 기존 "-w 목록 파일 경로" 방식은 모든 서버가 같은 manifest·dest 를 갖는 작업들로 표현한다.
type sendJob struct {
	host     string
	manifest *sourceManifest
	topDir   string // 디렉토리 하나를 보낼 때 그 이름
	dest     string // 실제로 쓰는 원격 경로

	listed   bool   // 세 칸 목록에서 온 작업인지
	line     int    // 목록의 줄 번호
	src      string // 목록에 적힌 그대로의 원본
	origDest string // 목록에 적힌 그대로의 목적지
}

type lineProblem struct {
	line   int
	text   string
	reason string
}

type jobOptions struct {
	recursive  bool
	allowEmpty bool
}

// columnFields는 목록 한 줄을 칸으로 나눈다. 칸은 공백·탭으로 나누며 "서버, 파일, /경로" 처럼 쉼표를 섞어도 된다.
// 붙여 쓴 "서버,파일,/경로"는 마지막 칸이 경로 모양일 때만 세 칸으로 본다(그 밖의 쉼표 나열은 서버 목록이다).
func columnFields(text string) []string {
	var fields []string
	for _, tok := range splitHostTokens(text, "") {
		if tok = strings.Trim(tok, ","); tok != "" {
			fields = append(fields, tok)
		}
	}
	if len(fields) != 3 {
		if all := splitHostTokens(text, ","); len(all) == 3 && looksLikeRemotePath(all[2]) {
			return all
		}
	}
	return fields
}

func looksLikeRemotePath(s string) bool {
	return strings.Contains(s, "/") || strings.HasPrefix(s, "~") || s == "." || s == ".."
}

// hasJobLine은 "서버 파일 /경로" 세 칸으로 된 줄이 하나라도 있는지 본다.
func hasJobLine(lines []listLine) bool {
	for _, l := range lines {
		if f := columnFields(l.text); len(f) == 3 && looksLikeRemotePath(f[2]) {
			return true
		}
	}
	return false
}

// hasJobHint는 세 칸을 적으려다 틀린 줄(칸 빠짐, 목적지의 / 빠짐)이 있는지 본다.
// 파일·경로 인자 없이 실행했을 때만 쓰며, 서버 목록으로 오해하지 않고 어디가 틀렸는지 알려 주기 위한 것이다.
func hasJobHint(lines []listLine) bool {
	for _, l := range lines {
		f := columnFields(l.text)
		if len(f) < 2 {
			continue
		}
		for _, tok := range f[1:] {
			if looksLikeRemotePath(tok) {
				return true
			}
		}
		if _, err := os.Stat(expandLocalHome(f[1])); err == nil {
			return true
		}
	}
	return false
}

func expandLocalHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

// parseJobLines는 세 칸 목록을 작업들로 바꾼다. 틀린 줄은 처음 하나에서 멈추지 않고 모두 모아 돌려준다.
func parseJobLines(lines []listLine, opt jobOptions) ([]sendJob, []lineProblem) {
	type source struct {
		m   *sourceManifest
		err error
	}
	sources := map[string]source{}
	memBudget := int64(memCacheLimitBytes) // 서로 다른 파일이 많아도 메모리에 올리는 합계는 64MB 까지

	var jobs []sendJob
	var problems []lineProblem
	seen := map[string]bool{}

	for _, l := range lines {
		bad := func(format string, a ...interface{}) {
			problems = append(problems, lineProblem{l.no, l.text, fmt.Sprintf(format, a...)})
		}
		f := columnFields(l.text)
		if len(f) != 3 {
			bad("%d칸입니다. 서버, 파일, 목적지 3칸으로 적어 주세요 (이름에 공백이 든 파일은 쓸 수 없습니다)", len(f))
			continue
		}
		if !looksLikeRemotePath(f[2]) {
			bad("목적지가 경로 모양이 아닙니다: %s (예: /%s)", f[2], f[2])
			continue
		}

		local := filepath.Clean(expandLocalHome(f[1]))
		s, ok := sources[local]
		if !ok {
			s.m, s.err = prepareSourcesWithin([]string{local}, opt.recursive, opt.allowEmpty, memBudget)
			if s.err == nil && s.m.inMemory {
				memBudget -= s.m.totalBytes
			}
			sources[local] = s
		}
		if s.err != nil {
			if errors.Is(s.err, os.ErrNotExist) {
				bad("보낼 파일이 없습니다: %s", f[1])
			} else {
				bad("%v", s.err)
			}
			continue
		}

		for _, tok := range splitHostTokens(f[0], ",") {
			for _, h := range expandHostLine(tok) {
				key := h + "\x00" + local + "\x00" + path.Clean(f[2])
				if seen[key] {
					continue
				}
				seen[key] = true
				j := sendJob{host: h, manifest: s.m, dest: f[2], listed: true, line: l.no, src: f[1], origDest: f[2]}
				if s.m.hasDir {
					j.topDir = filepath.Base(local)
				}
				jobs = append(jobs, j)
			}
		}
	}

	problems = append(problems, findCollisions(jobs, lines)...)
	markSharedDests(jobs)
	return jobs, problems
}

// findCollisions는 한 서버의 같은 자리에 서로 다른 파일이 가는 줄을 찾는다. 그대로 보내면 뒤의 파일만 남는다.
func findCollisions(jobs []sendJob, lines []listLine) []lineProblem {
	textOf := map[int]string{}
	for _, l := range lines {
		textOf[l.no] = l.text
	}
	// 줄마다 최종 위치 후보는 "목적지/파일이름"과, 파일이고 끝에 / 가 없으면 "목적지" 그대로 두 가지다.
	inDir := map[string]int{}     // 목적지/이름 -> 줄 번호
	inDirFile := map[string]int{} // 위와 같되 폴더가 아닌 파일만
	exact := map[string]int{}     // 목적지 그대로 -> 줄 번호
	reported := map[int]bool{}
	var problems []lineProblem
	for _, j := range jobs {
		dest := path.Clean(j.dest)
		joined := path.Join(dest, filepath.Base(filepath.Clean(expandLocalHome(j.src))))
		joinedKey, destKey := j.host+"\x00"+joined, j.host+"\x00"+dest
		isFile := !j.manifest.hasDir
		canBeExact := isFile && !strings.HasSuffix(j.dest, "/")

		where := joined
		other, hit := inDir[joinedKey]
		if !hit && isFile {
			other, hit = exact[joinedKey]
		}
		if !hit && canBeExact {
			where = dest
			other, hit = inDirFile[destKey]
		}
		if hit && !reported[j.line] {
			reported[j.line] = true
			problems = append(problems, lineProblem{j.line, textOf[j.line],
				fmt.Sprintf("%d번째 줄과 같은 자리(%s 의 %s)에 가서 한쪽이 덮어써집니다", other, j.host, where)})
		}
		inDir[joinedKey] = j.line
		if isFile {
			inDirFile[joinedKey] = j.line
		}
		if canBeExact {
			exact[destKey] = j.line
		}
	}
	return problems
}

// markSharedDests는 한 서버의 같은 경로로 여러 개가 가면 그 경로를 폴더로 못박는다(끝에 / 를 붙임).
// 그 폴더가 원격에 없을 때 파일 이름으로 오해해 서로 덮어쓰는 일을 막는다.
func markSharedDests(jobs []sendJob) {
	count := map[string]int{}
	key := func(j sendJob) string { return j.host + "\x00" + path.Clean(j.dest) }
	for _, j := range jobs {
		count[key(j)]++
	}
	for i := range jobs {
		c := path.Clean(jobs[i].dest)
		if count[key(jobs[i])] > 1 && c != "/" && c != "~" && c != "." {
			jobs[i].dest = c + "/"
		}
	}
}

func printLineProblems(listPath string, problems []lineProblem) {
	fmt.Fprintln(os.Stderr, colorize(colorRed, fmt.Sprintf("[목록 오류] %s 에 고칠 줄이 %d개 있어 아무것도 보내지 않았습니다.", listPath, len(problems))))
	for _, p := range problems {
		fmt.Fprintf(os.Stderr, "\n  %d번째 줄: %s\n", p.line, p.text)
		fmt.Fprintln(os.Stderr, colorize(colorYellow, "    -> "+p.reason))
	}
}

const (
	planHostMax = 36
	planSrcMax  = 60
)

// jobPlanText는 보내기 전에 어느 서버에 어떤 파일이 어느 경로로 가는지 표로 만든다.
// 받는 파일이 똑같은 서버들은 svr[01-10] 처럼 한 번만 묶어 보여 준다.
func jobPlanText(listPath string, jobs []sendJob) string {
	perHost := map[string][]int{}
	hosts := jobHosts(jobs)
	for i, j := range jobs {
		perHost[j.host] = append(perHost[j.host], i)
	}
	type block struct {
		hosts []string
		rows  []int
	}
	blocks := map[string]*block{}
	var order []*block
	multi := false
	for _, h := range hosts {
		key := ""
		for _, i := range perHost[h] {
			key += jobs[i].src + "\x00" + jobs[i].dest + "\x00"
		}
		b := blocks[key]
		if b == nil {
			b = &block{rows: perHost[h]}
			blocks[key] = b
			order = append(order, b)
			multi = multi || len(b.rows) > 1
		}
		b.hosts = append(b.hosts, h)
	}

	size := func(j sendJob) string {
		s := formatBytes(j.manifest.totalBytes)
		if j.manifest.hasDir {
			s = fmt.Sprintf("폴더, %d개, %s", len(j.manifest.files), s)
		}
		return s
	}
	hostCell := func(b *block) string {
		s := strings.Join(compressHosts(b.hosts), ",")
		if len(b.hosts) > 1 {
			s += fmt.Sprintf(" (%d대)", len(b.hosts))
		}
		return s
	}

	hostW, srcW, sizeW := displayWidth("서버"), displayWidth("보낼 파일"), displayWidth("크기")
	widen := func(w *int, s string, max int) {
		if d := displayWidth(s); d > *w && d <= max {
			*w = d
		}
	}
	for _, b := range order {
		widen(&hostW, hostCell(b), planHostMax)
		for _, i := range b.rows {
			widen(&srcW, jobs[i].src, planSrcMax)
			widen(&sizeW, size(jobs[i]), planSrcMax)
		}
	}

	const title = "================ 보내기 전 확인 ================"
	var out strings.Builder
	line := func(host, src, size, arrow, dest string) {
		s := "  " + colorize(colorCyanB, padRight(host, hostW)) + "  " + padRight(src, srcW) + "  " + padRight(size, sizeW) + "  " + arrow + "  " + dest
		out.WriteString(strings.TrimRight(s, " ") + "\n")
	}
	out.WriteString(colorize(colorCyanB, title) + "\n")
	fmt.Fprintf(&out, " 목록 %s : 서버 %d대에 파일 %d건을 보냅니다.\n\n", listPath, len(hosts), len(jobs))
	line("서버", "보낼 파일", "크기", "  ", "도착 경로")
	out.WriteString("  " + strings.Repeat("-", hostW) + "  " + strings.Repeat("-", srcW) + "  " + strings.Repeat("-", sizeW) + "      " + strings.Repeat("-", 20) + "\n")
	for n, b := range order {
		if multi && n > 0 {
			out.WriteString("\n")
		}
		cell := hostCell(b)
		if displayWidth(cell) > planHostMax { // 서버 이름이 너무 길면 따로 한 줄에 쓰고 파일은 그 아래에
			out.WriteString("  " + colorize(colorCyanB, cell) + "\n")
			cell = ""
		}
		for _, i := range b.rows {
			line(cell, jobs[i].src, size(jobs[i]), "->", colorize(colorGreen, jobs[i].dest))
			cell = ""
		}
	}
	out.WriteString(colorize(colorCyanB, strings.Repeat("=", displayWidth(title))) + "\n")
	return out.String()
}

// jobHosts는 작업들의 서버를 중복 없이 처음 나온 순서로 돌려준다.
func jobHosts(jobs []sendJob) []string {
	seen := map[string]bool{}
	var out []string
	for _, j := range jobs {
		if !seen[j.host] {
			seen[j.host] = true
			out = append(out, j.host)
		}
	}
	return out
}

// jobNames는 작업마다 서버 이름을 하나씩 돌려준다(같은 서버가 여러 번 나올 수 있음).
func jobNames(jobs []sendJob) []string {
	var out []string
	for _, j := range jobs {
		out = append(out, j.host)
	}
	return out
}

// writeJobsToFile은 작업들을 다시 -w 에 넣을 수 있는 모양으로 저장한다.
// 세 칸 목록이면 세 칸 그대로, 아니면 서버 이름만 한 줄에 하나씩 쓴다.
func writeJobsToFile(filename string, jobs []sendJob) {
	var lines []string
	for _, j := range jobs {
		if j.listed {
			lines = append(lines, j.host+"  "+j.src+"  "+j.origDest)
		} else {
			lines = append(lines, j.host)
		}
	}
	writeHostsToFile(filename, lines)
}

// horizontalLines는 서버 이름을 가로로 띄어 나열한 줄을 찾는다.
// 띄어쓰기 없이 쉼표로만 이은 줄(gossh -b 가 내는 svr[01-10],db1 요약)은 칸으로 오해할 일이 없어 묻지 않는다.
func horizontalLines(lines []listLine) []listLine {
	var out []listLine
	for _, l := range lines {
		if len(columnFields(l.text)) > 1 {
			out = append(out, l)
		}
	}
	return out
}

// offerVertical은 가로로 적힌 서버 목록이면 세로로 정렬해 저장할지 묻는다.
func offerVertical(listPath string, lines []listLine, ask func(string) string) {
	hz := horizontalLines(lines)
	if len(hz) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, colorize(colorYellow, fmt.Sprintf("%s 에 서버 이름이 가로로 나열된 줄이 %d개 있습니다.", listPath, len(hz))))
	fmt.Fprintf(os.Stderr, "  %d번째 줄: %s\n", hz[0].no, truncateDisplay(hz[0].text, 70))
	ans := strings.ToLower(ask("한 줄에 서버 하나씩 세로로 정렬해 저장할까요? (y/N): "))
	if ans != "y" && ans != "yes" {
		fmt.Fprintln(os.Stderr, "목록 파일은 그대로 두고, 적힌 이름을 모두 서버로 읽습니다.")
		return
	}
	bak, err := rewriteVertical(listPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, colorize(colorRed, fmt.Sprintf("정렬해 저장하지 못했습니다: %v (적힌 이름은 모두 서버로 읽습니다)", err)))
		return
	}
	fmt.Fprintf(os.Stderr, "세로로 정렬해 저장했습니다. (원본: %s)\n", bak)
}

// rewriteVertical은 서버를 한 줄에 하나씩 쓰도록 목록 파일을 고친다. 순서·주석·빈 줄과 svr[01-10] 범위식은 그대로 둔다.
func rewriteVertical(listPath string) (backup string, err error) {
	data, err := os.ReadFile(listPath)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(listPath)
	if err != nil {
		return "", err
	}

	var out []string
	for _, raw := range strings.Split(strings.TrimRightFunc(string(data), unicode.IsSpace), "\n") {
		text, ok := listLineText(raw)
		if !ok {
			out = append(out, strings.TrimSpace(raw))
			continue
		}
		out = append(out, splitHostTokens(text, ",")...)
	}

	backup = listPath + ".bak"
	for i := 1; ; i++ {
		f, err := os.OpenFile(backup, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fi.Mode().Perm())
		if errors.Is(err, os.ErrExist) {
			backup = fmt.Sprintf("%s.bak%d", listPath, i)
			continue
		}
		if err != nil {
			return "", err
		}
		_, werr := f.Write(data)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return "", werr
		}
		break
	}
	return backup, os.WriteFile(listPath, []byte(strings.Join(out, "\n")+"\n"), fi.Mode().Perm())
}
