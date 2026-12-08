package program

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

// Positions in /proc/<pid>/stat, counted from the state field that follows the
// command name.
const (
	procStatParentField  = 4 - 3
	procStatUserField    = 14 - 3
	procStatSystemField  = 15 - 3
	procStatThreadsField = 20 - 3
	procStatStartField   = 22 - 3
	procStatRSSField     = 24 - 3
)

// procClockTick is the unit of CPU times in /proc. Linux reports them at 100 Hz
// to user space on every architecture Go supports.
const procClockTick = time.Second / 100

// sample reads the usage of every live process in the group from /proc. Linux
// cannot list a group's members, so every process is checked, but stat is only
// read for members.
func (g *platformGroup) sample() ([]processSample, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}

	var samples []processSample
	for _, entry := range entries {
		pid, convErr := strconv.Atoi(entry.Name())
		if convErr != nil {
			continue
		}

		// A process can exit during the scan, so errors are expected.
		if group, groupErr := unix.Getpgid(pid); groupErr != nil || group != g.process.Pid {
			continue
		}
		stat, readErr := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat"))
		if readErr != nil || !statIsLiveMember(stat, g.process.Pid) {
			continue
		}
		sample, parseErr := parseProcStat(pid, stat)
		if parseErr != nil {
			continue
		}
		samples = append(samples, sample)
	}
	return samples, nil
}

// parseProcStat reads the resource fields of /proc/<pid>/stat. The command name
// can contain spaces and parentheses, so fields are read after its last closing
// parenthesis.
func parseProcStat(pid int, stat []byte) (processSample, error) {
	nameStart, nameEnd := bytes.IndexByte(stat, '('), bytes.LastIndexByte(stat, ')')
	if nameStart < 0 || nameEnd < nameStart {
		return processSample{}, errors.New("malformed /proc stat")
	}
	fields := bytes.Fields(stat[nameEnd+1:])
	if len(fields) <= procStatRSSField {
		return processSample{}, errors.New("malformed /proc stat")
	}

	parent, parentErr := strconv.Atoi(string(fields[procStatParentField]))
	user, userErr := strconv.ParseInt(string(fields[procStatUserField]), 10, 64)
	system, systemErr := strconv.ParseInt(string(fields[procStatSystemField]), 10, 64)
	threads, threadsErr := strconv.Atoi(string(fields[procStatThreadsField]))
	start, startErr := strconv.ParseUint(string(fields[procStatStartField]), 10, 64)
	pages, pagesErr := strconv.ParseUint(string(fields[procStatRSSField]), 10, 64)
	if err := errors.Join(
		parentErr,
		userErr,
		systemErr,
		threadsErr,
		startErr,
		pagesErr,
	); err != nil {
		return processSample{}, err
	}

	return processSample{
		pid:       pid,
		ppid:      parent,
		name:      string(stat[nameStart+1 : nameEnd]),
		startTime: start,
		cpuTime:   time.Duration(user+system) * procClockTick,
		memory:    pages * uint64(os.Getpagesize()), //nolint:gosec // The page size is positive
		threads:   threads,
	}, nil
}
