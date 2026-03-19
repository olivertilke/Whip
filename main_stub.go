//go:build !(darwin && arm64)

// Stub for non-Apple-Silicon platforms.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "whip only runs on Apple Silicon Macs (darwin/arm64).")
	os.Exit(1)
}
