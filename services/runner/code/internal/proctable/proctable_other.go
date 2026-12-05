//go:build !darwin && !linux

package proctable

func group(int) ([]int, error)       { return nil, ErrUnsupported }
func parent(int) (int, error)        { return 0, ErrUnsupported }
func executable(int) (string, error) { return "", ErrUnsupported }
func environ(int) ([]string, error)  { return nil, ErrUnsupported }
