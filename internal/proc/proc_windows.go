//go:build windows

package proc

import (
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

func setSysProcAttr(cmd *exec.Cmd, noWindow bool, cmdLine string) {
	attr := &syscall.SysProcAttr{}
	if noWindow {
		attr.CreationFlags = windows.CREATE_NO_WINDOW
	}
	if cmdLine != "" {
		attr.CmdLine = cmdLine
	}
	cmd.SysProcAttr = attr
}

func isShim(command string) bool {
	lower := strings.ToLower(filepath.Ext(command))
	return lower == ".cmd" || lower == ".bat"
}
