//go:build windows

package main

import (
	"os/exec"
	"time"
)

func configureKillableCommand(cmd *exec.Cmd) {
	cmd.WaitDelay = 500 * time.Millisecond
}
