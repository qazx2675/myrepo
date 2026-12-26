package main

import (
	"path/filepath"
	"testing"
)

func TestGoshPickPath(t *testing.T) {
	d := t.TempDir()
	t.Setenv("GOSH_RUN", d)
	if got := filepath.Dir(goshPickPath("12")); got != d {
		t.Fatalf("GOSH_RUN 을 쓰지 않음: %s", got)
	}
	t.Setenv("GOSH_RUN", d+"/none")
	if got := filepath.Dir(goshPickPath("12")); got == d+"/none" {
		t.Fatal("없는 폴더를 씀")
	}
}
