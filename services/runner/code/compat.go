package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// runnerGeneration is the newest shared runtime state this binary can recover.
const runnerGeneration = 0

// checkRunnerGeneration runs under runner.lock before opening any recoverable state.
func checkRunnerGeneration(state string) error {
	path := filepath.Join(state, "compat.json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil // State created before the first generation fence.
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("invalid Runner compatibility marker %s: expected a regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var marker struct {
		Minimum *uint64 `json:"minRunnerGeneration"`
	}
	if err := json.Unmarshal(data, &marker); err != nil {
		return fmt.Errorf("invalid Runner compatibility marker %s: %w", path, err)
	}
	if marker.Minimum == nil {
		return fmt.Errorf("invalid Runner compatibility marker %s: missing minRunnerGeneration", path)
	}
	if *marker.Minimum > runnerGeneration {
		return fmt.Errorf("%s requires Runner generation %d; this binary supports generation %d. Start a compatible Runner to recover this environment", path, *marker.Minimum, runnerGeneration)
	}
	return nil
}
