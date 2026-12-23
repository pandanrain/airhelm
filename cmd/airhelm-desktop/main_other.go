//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "cmd/airhelm-desktop is the Windows tray launcher; on macOS build via scripts/build-macos-app.sh.")
	os.Exit(1)
}
