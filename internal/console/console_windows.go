//go:build windows

package console

import "golang.org/x/sys/windows"

func readMode(handleNumber uint32) (uint32, bool) {
	handle, err := windows.GetStdHandle(handleNumber)
	if err != nil || handle == 0 || handle == windows.InvalidHandle {
		return 0, false
	}
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return 0, false
	}
	return mode, true
}

func writeMode(handleNumber uint32, mode uint32) bool {
	handle, err := windows.GetStdHandle(handleNumber)
	if err != nil || handle == 0 || handle == windows.InvalidHandle {
		return false
	}
	return windows.SetConsoleMode(handle, mode) == nil
}

func getInputMode() (uint32, bool) {
	return readMode(windows.STD_INPUT_HANDLE)
}

func getOutputMode() (uint32, bool) {
	return readMode(windows.STD_OUTPUT_HANDLE)
}

func SetInputMode(mode uint32) bool {
	return writeMode(windows.STD_INPUT_HANDLE, mode)
}

func SetOutputMode(mode uint32) bool {
	return writeMode(windows.STD_OUTPUT_HANDLE, mode)
}
