package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// options are the leading toolhub flags that the bash wrapper passes.
type options struct {
	conf, rec, cdFile, mode string
	hangulKey               string // --hangul-key; empty means $MN_HANGUL_KEY, then f2
	noMouse                 bool
}

// parseFlags reads the leading toolhub flags by hand. It stops at the first
// argument that is not a toolhub flag, or after "--". The rest are user args.
func parseFlags(args []string) (options, []string, error) {
	o := options{mode: "tui"}
	i := 0
loop:
	for i < len(args) {
		switch args[i] {
		case "--conf", "--rec", "--cd-file", "--mode", "--hangul-key":
			if i+1 >= len(args) {
				return o, nil, fmt.Errorf("%s 에 값이 없습니다", args[i])
			}
			v := args[i+1]
			switch args[i] {
			case "--conf":
				o.conf = v
			case "--rec":
				o.rec = v
			case "--cd-file":
				o.cdFile = v
			case "--hangul-key":
				o.hangulKey = v
			case "--mode":
				if v != "tui" && v != "list" {
					return o, nil, fmt.Errorf("--mode 는 tui 또는 list 여야 합니다: %s", v)
				}
				o.mode = v
			}
			i += 2
		case "--no-mouse":
			o.noMouse = true
			i++
		case "--":
			i++
			break loop
		default:
			break loop
		}
	}
	return o, args[i:], nil
}

// isTerminal reports whether f is a terminal (a character device other than /dev/null).
func isTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	st, err := f.Stat()
	if err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	if null, err := os.Stat(os.DevNull); err == nil && os.SameFile(st, null) {
		return false
	}
	return true
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin *os.File, stdout io.Writer, stderr io.Writer) int {
	o, user, err := parseFlags(args)
	if err != nil {
		fmt.Fprintf(stderr, "오류: %v\n", err)
		return 1
	}
	dir := exeDir()
	var tried []string
	o.conf, tried = resolveConf(o.conf, os.Getenv("MN_CONF"), dir)
	found := fileExists(o.conf)
	o.rec = resolveRec(o.rec, o.conf, found, dir)
	direct := o.cdFile == "" // mn.sh always passes --cd-file
	if o.cdFile == "" {
		if h := os.Getenv("HOME"); h != "" {
			o.cdFile = filepath.Join(h, ".mn_cd")
		}
	}
	a := &App{CdFile: o.cdFile, Direct: direct, NoMouse: o.noMouse, Out: stdout, ExeDir: dir}
	a.HotKey, a.KeyWarn = resolveHotKey(o.hangulKey, os.Getenv("MN_HANGUL_KEY"))
	a.StatsPath = resolveStatsPath(os.Getenv("MN_STATS"), o.conf)

	if len(user) > 0 {
		switch user[0] {
		case "-h", "--help", "help": // help needs no configuration file
			PrintHelp(stdout, confLabel(o.conf, found, tried), o.rec)
			return 0
		}
	}
	conf, err := LoadConf(o.conf)
	if err != nil { // no dir.conf: an empty list with guidance, not an error (the tasks are built in)
		conf = missingConf(o.conf, tried, err)
	}
	a.Conf = conf
	a.Rec = LoadRec(o.rec, conf)
	a.Stats = LoadStats(a.StatsPath)

	if o.mode == "tui" && len(user) == 0 {
		if so, ok := stdout.(*os.File); ok && isTerminal(stdin) && isTerminal(so) {
			return runTUI(a)
		}
	}
	if conf.Missing && usesList(user) {
		fmt.Fprintln(stderr, conf.MissingNote())
	}
	return Dispatch(a, stderr, user)
}

// usesList reports whether a list-mode command line shows or searches dir.conf
// (not -r / -q, which answer from the built-in tasks, and not help).
func usesList(user []string) bool {
	if len(user) == 0 {
		return true
	}
	switch user[0] {
	case "-r", "-q", "-h", "--help", "help":
		return false
	}
	return true
}

// confLabel is the dir.conf line of the help: the path, or the places looked at when
// none was found.
func confLabel(path string, found bool, tried []string) string {
	if found {
		return path
	}
	return "(없음) 찾아본 곳: " + strings.Join(tried, ", ")
}

// resolveHotKey picks the toggle key: the --hangul-key value (from mn.sh), then
// $MN_HANGUL_KEY, then F2. A value that cannot be used gives F2 and a Korean warning.
func resolveHotKey(flag, env string) (hotKey, string) {
	v := flag
	if trimSpace(v) == "" {
		v = env
	}
	if trimSpace(v) == "" {
		return defaultHotKey, ""
	}
	k, err := parseHotKey(v)
	if err != nil {
		return defaultHotKey, hotKeyWarning(v)
	}
	return k, ""
}

// resolveStatsPath picks the shared stats file: $MN_STATS (mn.sh exports it from
// STATS_FILE), else mn_stats.log in the folder of dir.conf.
func resolveStatsPath(env, conf string) string {
	if env != "" {
		return env
	}
	return filepath.Join(filepath.Dir(conf), "mn_stats.log")
}
