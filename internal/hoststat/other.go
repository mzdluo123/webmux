//go:build !linux && !darwin && !windows

package hoststat

func readLoad() *Load                     { return nil }
func readCPU() *CPU                       { return nil }
func readMemoryAndSwap() (*Memory, *Swap) { return nil, nil }
