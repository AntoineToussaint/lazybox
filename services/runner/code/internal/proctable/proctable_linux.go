package proctable

import (
	"os"
	"strconv"
	"strings"
)

func group(pgid int) ([]int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var pids []int
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile("/proc/" + entry.Name() + "/stat")
		if err != nil {
			continue
		}
		// pid (comm) state ppid pgrp …: comm may hold spaces and parentheses.
		after := string(stat)
		if i := strings.LastIndexByte(after, ')'); i >= 0 {
			after = after[i+1:]
		}
		fields := strings.Fields(after)
		if len(fields) > 2 {
			if group, err := strconv.Atoi(fields[2]); err == nil && group == pgid {
				pids = append(pids, pid)
			}
		}
	}
	return pids, nil
}

func load() ([3]float64, error) {
	var out [3]float64
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return out, err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return out, os.ErrInvalid
	}
	for i := range out {
		if out[i], err = strconv.ParseFloat(fields[i], 64); err != nil {
			return out, err
		}
	}
	return out, nil
}

func parent(pid int) (int, error) {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, err
	}
	after := string(stat)
	if i := strings.LastIndexByte(after, ')'); i >= 0 {
		after = after[i+1:]
	}
	fields := strings.Fields(after)
	if len(fields) < 2 {
		return 0, os.ErrInvalid
	}
	return strconv.Atoi(fields[1])
}

func executable(pid int) (string, error) {
	return os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
}

func environ(pid int) ([]string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return nil, err
	}
	return splitNull(data), nil
}

func all() ([]Process, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var out []Process
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile("/proc/" + entry.Name() + "/stat")
		if err != nil {
			continue
		}
		// pid (comm) state ppid pgrp …: comm may hold spaces and parentheses.
		after := string(stat)
		if i := strings.LastIndexByte(after, ')'); i >= 0 {
			after = after[i+1:]
		}
		fields := strings.Fields(after)
		if len(fields) < 3 {
			continue
		}
		ppid, err1 := strconv.Atoi(fields[1])
		pgid, err2 := strconv.Atoi(fields[2])
		if err1 == nil && err2 == nil {
			out = append(out, Process{PID: pid, PPID: ppid, PGID: pgid})
		}
	}
	return out, nil
}

func args(pid int) ([]string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return nil, err
	}
	return splitNull(data), nil
}
