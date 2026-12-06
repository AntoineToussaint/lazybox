//go:build !darwin && !linux

package proctable

func group(int) ([]int, error)       { return nil, ErrUnsupported }
func load() ([3]float64, error)      { return [3]float64{}, ErrUnsupported }
func parent(int) (int, error)        { return 0, ErrUnsupported }
func all() ([]Process, error)        { return nil, ErrUnsupported }
func args(int) ([]string, error)     { return nil, ErrUnsupported }
func executable(int) (string, error) { return "", ErrUnsupported }
func environ(int) ([]string, error)  { return nil, ErrUnsupported }
