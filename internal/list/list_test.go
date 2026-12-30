package list

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseValidAndMerge(t *testing.T) {
	input := strings.Join([]string{
		"# comment line",
		"",
		"   # indented comment",
		"svr01 svr01ev01 svr01ev02",
		"svr02\tsvr02ev01",
		"svr01 svr01ev02 svr01ev03",
	}, "\r\n") + "\r\n"

	got, err := Parse(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Parse() unexpected error: %v", err)
	}

	want := []HostTarget{
		{Host: "svr01", VMs: []string{"svr01ev01", "svr01ev02", "svr01ev03"}},
		{Host: "svr02", VMs: []string{"svr02ev01"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse() mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{"empty", "\n# only comment\n   \n"},
		{"missing vm", "svr01\n"},
		{"wildcard star", "svr01 svr01ev*\n"},
		{"wildcard question", "svr01 svr01ev0?\n"},
		{"wildcard bracket", "svr01 svr01ev0[12]\n"},
		{"path traversal vm", "svr01 ../svr01ev01\n"},
		{"dotdot inside vm", "svr01 a..b\n"},
		{"slash in vm", "svr01 foo/bar\n"},
		{"backslash in vm", "svr01 foo\\bar\n"},
		{"semicolon injection", "svr01 vm1;reboot\n"},
		{"pipe injection", "svr01 vm1|id\n"},
		{"dollar injection", "svr01 $HOME\n"},
		{"backtick injection", "svr01 `id`\n"},
		{"leading dash vm", "svr01 -rf\n"},
		{"leading dot vm", "svr01 .hidden\n"},
		{"quote vm", "svr01 'vm1'\n"},
		{"leading dash host", "-svr01 vm1\n"},
		{"dotdot host", "svr..01 vm1\n"},
		{"semicolon host", "svr01;id vm1\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(tc.input)); err == nil {
				t.Fatalf("Parse(%q) expected error, got nil", tc.input)
			}
		})
	}
}
