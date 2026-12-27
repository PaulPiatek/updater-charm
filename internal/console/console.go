package console

import (
	"fmt"

	"updater-charm/internal/log"
)

func hexMode(mode uint32, ok bool) any {
	if !ok {
		return nil
	}
	return fmt.Sprintf("0x%x", mode)
}

func sameMode(mode uint32, ok bool, other uint32, otherOK bool) bool {
	return ok == otherOK && (!ok || mode == other)
}

func WithRestored[T any](fn func() (T, error)) (T, error) {
	savedInput, hasInput := getInputMode()
	savedOutput, hasOutput := getOutputMode()

	value, err := fn()

	disturbedInput, disturbedInputOK := getInputMode()
	disturbedOutput, disturbedOutputOK := getOutputMode()
	if hasInput {
		SetInputMode(savedInput)
	}
	if hasOutput {
		SetOutputMode(savedOutput)
	}

	if hasInput || hasOutput {
		restoredInput, restoredInputOK := getInputMode()
		restoredOutput, restoredOutputOK := getOutputMode()
		disturbed := !sameMode(savedInput, hasInput, disturbedInput, disturbedInputOK) ||
			!sameMode(savedOutput, hasOutput, disturbedOutput, disturbedOutputOK)
		level := log.Debug
		if disturbed {
			level = log.Warn
		}
		log.Log("console.mode", log.Fields{
			"before":    log.Fields{"input": hexMode(savedInput, hasInput), "output": hexMode(savedOutput, hasOutput)},
			"disturbed": log.Fields{"input": hexMode(disturbedInput, disturbedInputOK), "output": hexMode(disturbedOutput, disturbedOutputOK)},
			"restored":  log.Fields{"input": hexMode(restoredInput, restoredInputOK), "output": hexMode(restoredOutput, restoredOutputOK)},
		}, level)
	}
	return value, err
}
