//go:build !windows

package console

func getInputMode() (uint32, bool)  { return 0, false }
func getOutputMode() (uint32, bool) { return 0, false }
func SetInputMode(uint32) bool      { return false }
func SetOutputMode(uint32) bool     { return false }
