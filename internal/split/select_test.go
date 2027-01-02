package split

import "testing"

func TestVimCmd(t *testing.T) {
	for c, want := range map[string]bool{
		"vim a": true, "cd /tmp; vim a": true, "sudo /usr/bin/vi a": true, "cd x&&vim a": true, "crontab -e": true,
		"./srv_handover": false, "cd x; ./srv_handover_os8": false, "top": false, "less vim.txt": false, "": false,
	} {
		if vimCmd(c) != want {
			t.Errorf("%q: %v", c, !want)
		}
	}
}
