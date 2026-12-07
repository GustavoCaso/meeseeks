package program

import (
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// filetimeTick is the unit of a FILETIME.
const filetimeTick = 100 * time.Nanosecond

// jobListInitialSize is how many process IDs a job query has room for at first.
const jobListInitialSize = 64

// getProcessMemoryInfo is K32GetProcessMemoryInfo, which
// golang.org/x/sys/windows does not wrap.
var getProcessMemoryInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

// processMemoryCounters mirrors PROCESS_MEMORY_COUNTERS, which
// golang.org/x/sys/windows does not define.
type processMemoryCounters struct {
	Size                       uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

// sample reads the usage of every process in the job, or of the leader alone if
// it could not be assigned to one.
func (g *platformGroup) sample() ([]processSample, error) {
	pids := []uint32{uint32(g.process.Pid)} //nolint:gosec // Windows process IDs are DWORD values
	if g.job != 0 {
		var err error
		if pids, err = jobProcessIDs(g.job); err != nil {
			return nil, err
		}
	}

	entries, err := processEntries()
	if err != nil {
		return nil, err
	}

	var samples []processSample
	for _, pid := range pids {
		// A process can exit during the scan, so errors are expected.
		sample, sampleErr := sampleProcess(pid)
		if sampleErr != nil {
			continue
		}
		entry := entries[pid]
		sample.ppid = int(entry.ParentProcessID)
		sample.name = windows.UTF16ToString(entry.ExeFile[:])
		sample.threads = int(entry.Threads)
		samples = append(samples, sample)
	}
	return samples, nil
}

// jobProcessIDs lists a job's processes. The result is a pair of DWORD counts,
// assigned and listed, followed by the listed IDs as ULONG_PTR values.
func jobProcessIDs(job windows.Handle) ([]uint32, error) {
	const headerSize = 2 * unsafe.Sizeof(uint32(0))
	const idSize = unsafe.Sizeof(uintptr(0))
	const headerWords = headerSize / idSize

	for size := uintptr(jobListInitialSize); ; size *= 2 {
		// Allocated as uintptr values, so the IDs are aligned.
		buffer := make([]uintptr, headerWords+size)
		err := windows.QueryInformationJobObject(
			job,
			windows.JobObjectBasicProcessIdList,
			uintptr(unsafe.Pointer(&buffer[0])),
			uint32(uintptr(len(buffer))*idSize), //nolint:gosec // The buffer is small
			nil,
		)
		if errors.Is(err, windows.ERROR_MORE_DATA) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("list job processes: %w", err)
		}

		counts := (*[2]uint32)(unsafe.Pointer(&buffer[0]))
		pids := make([]uint32, counts[1])
		for i := range pids {
			//nolint:gosec // Windows process IDs are DWORD values
			pids[i] = uint32(buffer[headerWords+uintptr(i)])
		}
		return pids, nil
	}
}

// processEntries returns the system snapshot of every process by PID.
func processEntries() (map[uint32]windows.ProcessEntry32, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("snapshot processes: %w", err)
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()

	entries := make(map[uint32]windows.ProcessEntry32)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}

	err = windows.Process32First(snapshot, &entry)
	for ; err == nil; err = windows.Process32Next(snapshot, &entry) {
		entries[entry.ProcessID] = entry
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, fmt.Errorf("enumerate processes: %w", err)
	}
	return entries, nil
}

func sampleProcess(pid uint32) (processSample, error) {
	handle, err := windows.OpenProcess(
		windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ,
		false,
		pid,
	)
	if err != nil {
		return processSample{}, err
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	var creation, exit, kernel, user windows.Filetime
	if err = windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err != nil {
		return processSample{}, err
	}

	counters := processMemoryCounters{Size: uint32(unsafe.Sizeof(processMemoryCounters{}))}
	if err = getProcessMemoryInfo.Find(); err != nil {
		return processSample{}, err
	}
	ok, _, err := getProcessMemoryInfo.Call(
		uintptr(handle),
		uintptr(unsafe.Pointer(&counters)),
		uintptr(counters.Size),
	)
	if ok == 0 {
		return processSample{}, fmt.Errorf("read process memory: %w", err)
	}

	return processSample{
		pid:       int(pid),
		startTime: uint64(creation.HighDateTime)<<32 | uint64(creation.LowDateTime),
		cpuTime:   filetimeDuration(kernel) + filetimeDuration(user),
		memory:    uint64(counters.WorkingSetSize),
	}, nil
}

// filetimeDuration converts a FILETIME that holds an amount of time.
func filetimeDuration(t windows.Filetime) time.Duration {
	ticks := int64(t.HighDateTime)<<32 | int64(t.LowDateTime)
	return time.Duration(ticks) * filetimeTick
}
