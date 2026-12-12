// Package hoststat reads the machine's load average or CPU utilization, memory
// and swap so the UI can show how busy each host is. Platforms without a
// reader omit unavailable metrics.
package hoststat

import "runtime"

// Load is the 1, 5 and 15 minute load averages and the logical CPU count
// they are measured against.
type Load struct {
	One, Five, Fifteen float64
	CPUs               int
}

// CPU is the sampled host CPU utilization percentage (0-100) and the logical
// CPU count it is measured across. Platforms with UNIX load averages omit it.
type CPU struct {
	Percent float64
	CPUs    int
}

// Memory is physical memory in bytes. Available is what new work can use
// without swapping: free memory plus reclaimable cache.
type Memory struct{ Total, Available uint64 }

// Swap is swap space in bytes; a nil result means the platform cannot report
// it or the host has none configured.
type Swap struct{ Total, Used uint64 }

// Snapshot is one point-in-time reading of the host's resource metrics.
type Snapshot struct {
	Load   *Load
	CPU    *CPU
	Memory *Memory
	Swap   *Swap
}

// Read returns what the platform reports; unavailable metrics remain nil.
func Read() Snapshot {
	cpus := runtime.NumCPU()
	load := readLoad()
	if load != nil {
		load.CPUs = cpus
	}
	cpu := readCPU()
	if cpu != nil {
		cpu.CPUs = cpus
	}
	mem, swap := readMemoryAndSwap()
	return Snapshot{
		Load:   load,
		CPU:    cpu,
		Memory: mem,
		Swap:   swap,
	}
}
