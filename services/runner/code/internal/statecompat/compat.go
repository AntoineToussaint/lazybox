// Package statecompat owns the compatibility marker shared by Runner generations.
package statecompat

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
)

// Generation is the newest shared runtime state this binary can recover.
const Generation = 1

// Check runs under runner.lock before opening any recoverable state.
func Check(state string) error {
	generation, err := minimum(state)
	if err != nil {
		return err
	}
	if generation > Generation {
		return fmt.Errorf("%s requires Runner generation %d; this binary supports generation %d. Start a compatible Runner to recover this environment", filepath.Join(state, "compat.json"), generation, Generation)
	}
	return nil
}

// AtGeneration reads the durable marker for maintenance preflight.
func AtGeneration(state string, generation uint64) (bool, error) {
	actual, err := minimum(state)
	return actual == generation && err == nil, err
}

func minimum(state string) (uint64, error) {
	path := filepath.Join(state, "compat.json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil // State created before the first generation fence.
	}
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, fmt.Errorf("invalid Runner compatibility marker %s: expected a regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	var marker struct {
		Minimum *uint64 `json:"minRunnerGeneration"`
	}
	if err := json.Unmarshal(data, &marker); err != nil {
		return 0, fmt.Errorf("invalid Runner compatibility marker %s: %w", path, err)
	}
	if marker.Minimum == nil {
		return 0, fmt.Errorf("invalid Runner compatibility marker %s: missing minRunnerGeneration", path)
	}
	return *marker.Minimum, nil
}

// RequireCurrent raises the minimum before creating a generation-bound resource.
// Its caller owns the environment lock checked at service startup.
func RequireCurrent(state string) error {
	if err := Check(state); err != nil {
		return err
	}
	return writeGeneration(state, Generation)
}

// Quiesced lowers the fence only after the Runner has confirmed that all generation-bound hosts have stopped.
func Quiesced(state string) error {
	if err := Check(state); err != nil {
		return err
	}
	return writeGeneration(state, 0)
}
func writeGeneration(state string, generation uint64) error {
	body, err := json.Marshal(struct {
		Minimum uint64 `json:"minRunnerGeneration"`
	}{generation})
	if err != nil {
		return err
	}
	return atomicfile.WriteFile(filepath.Join(state, "compat.json"), body)
}
