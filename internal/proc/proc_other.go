//go:build !windows

package proc

import "os/exec"

func setSysProcAttr(*exec.Cmd, bool, string) {}

func isShim(string) bool { return false }
