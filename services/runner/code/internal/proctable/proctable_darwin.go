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

// load reads vm.loadavg: struct loadavg { fixpt_t ldavg[3]; long fscale; }.
func load() ([3]float64, error) {
	data, err := unix.SysctlRaw("vm.loadavg")
	if err != nil {
		return [3]float64{}, err
	}
	if len(data) < 24 {
		return [3]float64{}, errors.New("short load average")
	}
	scale := float64(binary.LittleEndian.Uint64(data[16:24]))
	if scale == 0 {
		return [3]float64{}, errors.New("no load average scale")
	}
	var out [3]float64
	for i := range out {
		out[i] = float64(binary.LittleEndian.Uint32(data[i*4:])) / scale
	}
	return out, nil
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

func all() ([]Process, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	out := make([]Process, 0, len(procs))
	for _, p := range procs {
		out = append(out, Process{PID: int(p.Proc.P_pid), PPID: int(p.Eproc.Ppid), PGID: int(p.Eproc.Pgid)})
	}
	return out, nil
}

func args(pid int) ([]string, error) {
	_, argv, _, err := procargs(pid)
	return argv, err
}
