package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	if o.conf == "" {
		o.conf = os.Getenv("MN_CONF")
	}
	if o.conf == "" {
		o.conf = "/etc/dir/dir.conf"
	}
	if o.rec == "" {
		o.rec = filepath.Join(filepath.Dir(o.conf), "recommend.conf")
	}
	direct := o.cdFile == "" // mn.sh always passes --cd-file
	if o.cdFile == "" {
		if h := os.Getenv("HOME"); h != "" {
			o.cdFile = filepath.Join(h, ".mn_cd")
		}
	}
	a := &App{CdFile: o.cdFile, Direct: direct, NoMouse: o.noMouse, Out: stdout}
	a.HotKey, a.KeyWarn = resolveHotKey(o.hangulKey, os.Getenv("MN_HANGUL_KEY"))
	a.StatsPath = resolveStatsPath(os.Getenv("MN_STATS"), o.conf)

	if len(user) > 0 {
		switch user[0] {
		case "-h", "--help", "help": // help needs no configuration file
			PrintHelp(stdout, o.conf, o.rec)
			return 0
		}
	}
	conf, err := LoadConf(o.conf)
	if err != nil {
		fmt.Fprintf(stderr, "오류: 설정 파일을 읽을 수 없습니다: %s\n", o.conf)
		return 2
	}
	a.Conf = conf
	a.Rec = LoadRec(o.rec, conf)
	a.Stats = LoadStats(a.StatsPath)

	if o.mode == "tui" && len(user) == 0 {
		if so, ok := stdout.(*os.File); ok && isTerminal(stdin) && isTerminal(so) {
			return runTUI(a)
		}
	}
	return Dispatch(a, stderr, user)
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
