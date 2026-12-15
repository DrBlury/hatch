package ui

import (
	"testing"
	"time"
)

func TestNewSpinner(t *testing.T) {
	spinner := NewSpinner("Testing...")
	if spinner == nil {
		t.Fatal("NewSpinner() returned nil")
	}
	if spinner.text != "Testing..." {
		t.Errorf("Expected text 'Testing...', got '%s'", spinner.text)
	}
}

func TestSpinner_StartStop(t *testing.T) {
	spinner := NewSpinner("Test spinner")

	// Start spinner
	spinner.Start()

	// Give it a moment to start
	time.Sleep(50 * time.Millisecond)

	// Stop spinner
	spinner.Stop()
	spinner.Stop() // explicit stop followed by a deferred stop

	// Verify it's stopped
	if spinner.stop != nil {
		t.Error("Spinner should be done after Stop()")
	}
}

func TestSpinner_MultipleStartStop(t *testing.T) {
	spinner := NewSpinner("Test spinner")

	// Start and stop multiple times
	for i := 0; i < 3; i++ {
		spinner.Start()
		time.Sleep(10 * time.Millisecond)
		spinner.Stop()
	}

	// Should still work
	if spinner.stop != nil {
		t.Error("Spinner should be done after Stop()")
	}
}
