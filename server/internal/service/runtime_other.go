//go:build !linux

package service

import "os/exec"

// CommandContext terminates the managed executor process on cancellation.
func prepareRuntimeProcess(*exec.Cmd) {}
