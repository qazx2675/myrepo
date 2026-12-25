package guard

import "testing"

func TestCheckVimBlock(t *testing.T) {
	for _, line := range []string{
		"vim file | grep x",
		"vi file | grep x",
		"view file | grep x",
		"vimdiff a b | less",
		"vim file|grep x",
		"vim file |& grep x",
		"vim file > out",
		"vim file >> out",
		"vim file >! out",
		"vim file >& out",
		"vim file >>& out",
		"vim file &> out",
		"vim file 1> out",
		"> out vim file",
		"vim file 2>&1 | grep x",
		"sudo vim f | grep x",
		"sudo -u root vim f > o",
		"env X=1 vim f | grep x",
		"X=1 vim f | grep x",
		"/usr/bin/vim f | grep x",
		"'vim' f | grep x",
		"(vim f) | grep x",
		"(vim f; ls) > out",
		"(echo a; (vim f)) | grep x",
		"(vim f > out)",
		"(grep x f | vim -) | less",
		"echo `vim f`",
		"echo \"`vim f`\"",
		"set x = `vim f`",
		"set x = (`vim f`)",
		"echo $(vim f)",
		"ls; vim f | grep x",
		"ls && vim f > out",
		"echo a | vim - | grep x",
		"vim -s cmds f | grep x",
		"if (-e f) vim f | grep x",
		"time (vim f) | grep x",
	} {
		if why, _ := CheckVim(line); why == "" {
			t.Errorf("막아야 함: %q", line)
		}
	}
}

func TestCheckVimAllow(t *testing.T) {
	for _, line := range []string{
		"",
		"vim file",
		"grep x file | vim -",
		"vim --version | grep x",
		"vim -h | less",
		"vim --help",
		"vim --help | less",
		"vim -es '+%p' f > out",
		"vim -Es f | grep x",
		"vim -e -s f > out",
		`\vim file | grep x`,
		`sudo \vim file | grep x`,
		`echo "vim a | b"`,
		`csh -c 'vim f | grep x'`,
		`csh -c "vim f > out"`,
		`echo 'vim a > b'`,
		"echo '`vim f` | x'",
		`echo vim \| grep x`,
		"vim f || echo x",
		"vim f && ls | grep x",
		"vim f; ls > out",
		"vim f &",
		"vim f & ls | grep x",
		"vim f 2>/dev/null",
		"vim f 2>&1",
		"vim f < in",
		"ls | grep x; vim f",
		"(vim f)",
		"(ls) | grep x; vim f",
		"(vim f) && ls > out",
		"vim `ls | head -1`",
		"vim $(grep -l x * | head -1)",
		"ls > vim",
		"cat vim | grep x",
		"man vim | col -b > vim.txt",
		"set e = (vim view); ls | grep x",
	} {
		if why, _ := CheckVim(line); why != "" {
			t.Errorf("막으면 안 됨: %q (%s)", line, why)
		}
	}
}

func TestCheckVimSuggest(t *testing.T) {
	for line, want := range map[string]string{
		"vim file | grep x":               "grep x file",
		"vi  my.log|grep -i 'a b'":        "grep -i 'a b' my.log",
		`view "my file" | grep -e "a|b" `: `grep -e "a|b" "my file"`,
		"vim 파일 | grep 오류":                "grep 오류 파일",
		"vim f |& grep x":                 "",
		"vim f | grep x | wc -l":          "",
		"vim f | grep x > out":            "",
		"vim f | grep x; ls":              "",
		"ls; vim f | grep x":              "",
		"vim f > out":                     "",
		"vim f | less":                    "",
		"vim a b | grep x":                "",
		"vim +10 | grep x":                "",
		"vim - | grep x":                  "",
		"vim f | grep":                    "",
		"vim f | grep -i":                 "",
		"sudo vim f | grep x":             "",
		"vimdiff f | grep x":              "",
		"(vim f) | grep x":                "",
		"vim `ls` | grep x":               "",
		"vim f 2>/dev/null | grep x":      "",
	} {
		why, got := CheckVim(line)
		if why == "" {
			t.Errorf("막아야 함: %q", line)
		}
		if got != want {
			t.Errorf("%q 제안 = %q, 기대 %q", line, got, want)
		}
	}
}
