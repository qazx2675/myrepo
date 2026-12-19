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
