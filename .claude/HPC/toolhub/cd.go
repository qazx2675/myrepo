package main

import (
	"errors"
	"io"
	"os"
	"strings"
)

// ErrUnsafePath is returned by WriteCd for a path that the shell hook must not source.
var ErrUnsafePath = errors.New("path has an unsafe character")

// WriteCd writes the one line `cd "<path>"` to cdFile (mode 0600, same as umask 077).
// Like the old mn it refuses a path with " ` $ \ or a newline, and it does not
// check that the folder exists.
func WriteCd(cdFile, path string) error {
	if strings.ContainsAny(path, "\"`$\\\n") {
		return ErrUnsafePath
	}
	if cdFile == "" {
		return errors.New("no cd file")
	}
	f, err := os.OpenFile(cdFile, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(f, "cd \""+path+"\"\n"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// MoveMessage is the text that the old mn prints after a move (without color and newline).
func MoveMessage(path string) string { return "이동: " + path }
