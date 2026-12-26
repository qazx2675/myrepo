package guard

import "testing"

func TestDanger(t *testing.T) {
	bad := []string{
		"rm -rf /", "rm -fr /*", "rm -r -f /", "sudo rm -rf /etc", "rm -Rf /usr/", "rm --recursive --force /",
		"rm --no-preserve-root -rf /", "ls; rm -rf /", "dd if=/dev/zero of=/dev/sda bs=1M", "dd of=/dev/nvme0n1 if=x",
		"mkfs.xfs /dev/sdb1", "mkfs -t ext4 /dev/vdb", "echo x > /dev/sda", "cat a >/dev/sdb", "shutdown -h now", "reboot",
		"init 0", "systemctl reboot", "chmod -R 777 /", "chown -R nobody /etc", ":(){ :|:& };:", "wipefs -a /dev/sdc",
		"fdisk /dev/sda", "parted /dev/sdb mklabel gpt", "crontab -r", "kill -9 -1", "rm -rf ~", "env X=1 rm -rf /",
		"sudo -u root rm -rf /", "mv /etc /tmp/x",
	}
	for _, l := range bad {
		if Check(l) == "" {
			t.Errorf("should be dangerous: %q", l)
		}
	}
	good := []string{
		"rm -rf /tmp/x", "rm -f /etc/foo.conf", "ls -l /", "dd if=/dev/sda of=disk.img", "fdisk -l", "parted -l",
		"parted /dev/sda print", "chmod 755 /opt/gosh", "chmod -R 755 /opt/gosh", "echo rm -rf / is bad", "grep 'rm -rf /' log",
		"kill -1 1234", "wipefs /dev/sdb", "cat /dev/sda | head", "rm -rf ./build", "sfdisk -d /dev/sda", "cd /", "mv a b",
	}
	for _, l := range good {
		if r := Check(l); r != "" {
			t.Errorf("should be safe: %q (%s)", l, r)
		}
	}
}

func TestConfirmMatch(t *testing.T) {
	type c struct {
		line, ans  string
		ok, cancel bool
	}
	cases := []c{
		{"rm -rf /", "yes rm -rf /", true, false},
		{"rm -rf /", "yes   rm   -rf   /  ", true, false},
		{"rm -rf /", "yes rm -fr /", true, false},
		{"rm -rf /", "yes rm -r -f /", true, false},
		{"rm -rf /", "YES rm -f -r /", true, false},
		{"rm -rf /", "yes rm -rf /tmp", false, false},
		{"rm -rf /", "yes", false, false},
		{"rm -rf /", "yes rm", false, false},
		{"rm -rf /", "", false, true},
		{"rm -rf /", "no", false, true},
		{"rm -rf /", "rm -rf /", false, false},
		{"mkfs.xfs -f -L data /dev/sdb1", "yes mkfs.xfs -L data -f /dev/sdb1", true, false},
		{"mkfs.xfs /dev/sdb1", "yes mkfs.xfs /dev/sdc1", false, false},
		{"dd if=/dev/zero of=/dev/sda bs=1M", "yes dd of=/dev/sda bs=1M if=/dev/zero", true, false},
		{"dd if=/dev/zero of=/dev/sda bs=1M", "yes dd if=/dev/zero of=/dev/sdb bs=1M", false, false},
		{"sudo rm -rf /etc", "yes sudo rm -fr /etc", true, false},
		{"sudo rm -rf /etc", "yes rm -rf /etc", false, false},
		{"ls; rm -rf /", "yes rm -rf /", true, false},
		{"ls; rm -rf /", "yes ls ; rm -fr /", true, false},
		{"rm -rf '/'", "yes rm -rf /", true, false},
		{"kill -9 -1", "yes kill -9 -1", true, false},
		{"kill -9 -1", "yes kill -1 -9", false, false},
		{":(){ :|:& };:", "yes :(){ :|:& };:", true, false},
		{"shutdown -h now", "yes shutdown -h now", true, false},
		{"shutdown -h now", "yes shutdown now -h", true, false},
		{"echo x > /dev/sda", "yes echo x >/dev/sda", true, false},
	}
	for _, x := range cases {
		ok, cancel, _ := ConfirmAnswer(x.line, x.ans)
		if ok != x.ok || cancel != x.cancel {
			t.Errorf("ConfirmAnswer(%q, %q) = ok %v cancel %v, want %v %v", x.line, x.ans, ok, cancel, x.ok, x.cancel)
		}
	}
	// 이상한 입력에도 패닉하지 않아야 한다
	weird := []string{"yes '", "yes \"", "yes \\", "yes ;;;", "yes |", "yes -", "yes --", "yes >", "yes `", "yes $(", "yes \t\t", "yes 한글 명령", "yes rm -", "yes ()"}
	for _, w := range weird {
		ConfirmAnswer("rm -rf /", w)
		ConfirmAnswer("dd of=/dev/sda", w)
	}
}

// 접두 명령의 옵션 값을 명령 이름으로 보지 않는다.
func TestCheckPrefixOptionValues(t *testing.T) {
	for _, l := range []string{"nice -n 10 rm -rf /", "sudo --user root rm -rf /", "sudo -Eu root rm -rf /", "sudo -uroot rm -rf /", "sudo -n rm -rf /"} {
		if Check(l) == "" {
			t.Errorf("놓침: %s", l)
		}
	}
}

func TestCheckAfterShellKeywords(t *testing.T) {
	for _, l := range []string{":b rm -rf /", ":c rm -rf /", "for x in a; do rm -rf /; done", "if true; then rm -rf /; fi", "{ rm -rf /; }"} {
		if Check(l) == "" {
			t.Errorf("놓침: %s", l)
		}
	}
	for _, l := range []string{"echo do rm -rf /", "for x in a; do echo $x; done"} {
		if r := Check(l); r != "" {
			t.Errorf("오탐: %s: %s", l, r)
		}
	}
	if !Match("for x in a; do rm -rf /; done", "rm -rf /") {
		t.Error("확인 입력이 맞지 않음")
	}
}
