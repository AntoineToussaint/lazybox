package proctable

import (
	"encoding/binary"
	"errors"

	"golang.org/x/sys/unix"
)

func group(pgid int) ([]int, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", pgid)
	if err != nil {
		return nil, err
	}
	pids := make([]int, 0, len(procs))
	for _, p := range procs {
		pids = append(pids, int(p.Proc.P_pid))
	}
	return pids, nil
}

// procargs reads kern.procargs2: argc, the executable's path, then argv and
// the environment, each NUL-terminated (with padding NULs between).
func procargs(pid int) (path string, argv, env []string, err error) {
	data, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return "", nil, nil, err
	}
	if len(data) < 4 {
		return "", nil, nil, errors.New("short process arguments")
	}
	argc := int(binary.LittleEndian.Uint32(data[:4]))
	rest := data[4:]
	end := 0
	for end < len(rest) && rest[end] != 0 {
		end++
	}
	path = string(rest[:end])
	fields := splitNull(rest[end:])
	if argc > len(fields) {
		argc = len(fields)
	}
	return path, fields[:argc], fields[argc:], nil
}

func parent(pid int) (int, error) {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return 0, err
	}
	return int(info.Eproc.Ppid), nil
}

func executable(pid int) (string, error) {
	path, _, _, err := procargs(pid)
	return path, err
}

func environ(pid int) ([]string, error) {
	_, _, env, err := procargs(pid)
	return env, err
}
