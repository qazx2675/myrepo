package hosts

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	in := "# 주석\n\nnode[01-03]\nweb1,web2 db[8-10]\nnode02\nesx[1,3-4]x  # 끝 주석\n"
	got, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := "node01 node02 node03 web1 web2 db8 db9 db10 esx1x esx3x esx4x"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %v", got)
	}
}
