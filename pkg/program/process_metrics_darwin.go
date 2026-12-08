package program

import (
	"errors"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	procInfoCallPIDInfo = 2 // PROC_INFO_CALL_PIDINFO
	procPIDTaskInfo     = 4 // PROC_PIDTASKINFO
)

// procTaskInfo mirrors struct proc_taskinfo, which golang.org/x/sys/unix does
// not define. CPU times are in Mach absolute time units.
type procTaskInfo struct {
	VirtualSize      uint64
	ResidentSize     uint64
	TotalUser        uint64
	TotalSystem      uint64
	ThreadsUser      uint64
	ThreadsSystem    uint64
	Policy           int32
	Faults           int32
	Pageins          int32
	CowFaults        int32
	MessagesSent     int32
	MessagesReceived int32
	SyscallsMach     int32
	SyscallsUnix     int32
	ContextSwitches  int32
	ThreadCount      int32
	RunningThreads   int32
	Priority         int32
}

// sample asks the kernel for the group's members and the usage of each.
func (g *platformGroup) sample() ([]processSample, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", g.process.Pid)
	if err != nil {
		return nil, err
	}
	ticksPerSecond, err := unix.SysctlUint64("hw.tbfrequency")
	if err != nil {
		return nil, err
	}
	if ticksPerSecond == 0 {
		return nil, errors.New("unknown Mach timebase frequency")
	}

	var samples []processSample
	for i := range procs {
		if procs[i].Proc.P_stat == darwinZombieState {
			continue
		}

		// A process can exit during the scan, and one running as another user
		// cannot be read, so errors are expected.
		pid := int(procs[i].Proc.P_pid)
		info, infoErr := readTaskInfo(pid)
		if infoErr != nil {
			continue
		}

		seconds := float64(info.TotalUser+info.TotalSystem) / float64(ticksPerSecond)
		started := procs[i].Proc.P_starttime
		samples = append(samples, processSample{
			pid:       pid,
			ppid:      int(procs[i].Eproc.Ppid),
			name:      unix.ByteSliceToString(procs[i].Proc.P_comm[:]),
			startTime: uint64(started.Nano()), //nolint:gosec // Start times are after 1970
			cpuTime:   time.Duration(seconds * float64(time.Second)),
			memory:    info.ResidentSize,
			threads:   int(info.ThreadCount),
		})
	}
	return samples, nil
}

func readTaskInfo(pid int) (procTaskInfo, error) {
	var info procTaskInfo
	size := unsafe.Sizeof(info)

	read, _, errno := unix.Syscall6(
		unix.SYS_PROC_INFO, //nolint:staticcheck // proc_pidinfo has no wrapper, and calling it needs cgo
		procInfoCallPIDInfo,
		uintptr(pid),
		procPIDTaskInfo,
		0,
		uintptr(unsafe.Pointer(&info)),
		size,
	)
	if errno != 0 {
		return procTaskInfo{}, errno
	}
	if read != size {
		return procTaskInfo{}, errors.New("incomplete process information")
	}
	return info, nil
}
