//go:build !linux

package main

import "os"

func ownedByMe(os.FileInfo) bool { return false }
