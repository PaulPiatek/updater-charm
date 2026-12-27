package console

import (
	"errors"
	"testing"
)

func TestWithRestoredReturnsValue(t *testing.T) {
	got, err := WithRestored(func() (int, error) { return 42, nil })
	if err != nil || got != 42 {
		t.Fatalf("got %d, err %v", got, err)
	}
}

func TestWithRestoredPropagatesError(t *testing.T) {
	_, err := WithRestored(func() (int, error) { return 0, errors.New("boom") })
	if err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}
}

func TestModesNeverThrowWithoutConsole(t *testing.T) {
	if input, ok := getInputMode(); ok {
		if !SetInputMode(input) {
			t.Fatal("setting the mode just read should succeed")
		}
	}
	if output, ok := getOutputMode(); ok {
		if !SetOutputMode(output) {
			t.Fatal("setting the output mode just read should succeed")
		}
	}
}
