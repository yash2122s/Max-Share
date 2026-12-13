//go:build !android || !arm64

package main

import (
	"os"
)

func reserve(f *os.File, n int64) {}
