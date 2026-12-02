//go:build !linux

package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

func promptPassword(prompt string, reader *bufio.Reader) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
