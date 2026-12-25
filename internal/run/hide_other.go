//go:build !windows

package run

import "os/exec"

func hide(*exec.Cmd) {}
