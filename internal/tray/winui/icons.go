package winui

import (
	_ "embed"
	"encoding/binary"
)

var (
	//go:embed icons/stopped.ico
	iconStopped []byte
	//go:embed icons/starting.ico
	iconStarting []byte
	//go:embed icons/running.ico
	iconRunning []byte
	//go:embed icons/error.ico
	iconError []byte
)

// selectIconResource extracts the best-matching image payload (DIB or PNG) from
// a raw .ico file for CreateIconFromResourceEx at target square dimension
// wantSize (in pixels).
func selectIconResource(ico []byte, wantSize int) ([]byte, bool) {
	// ICONDIR header is 6 bytes: reserved (2), type=1 (2), count (2).
	if len(ico) < 6 {
		return nil, false
	}
	if binary.LittleEndian.Uint16(ico[0:2]) != 0 || binary.LittleEndian.Uint16(ico[2:4]) != 1 {
		return nil, false
	}
	count := int(binary.LittleEndian.Uint16(ico[4:6]))
	if count == 0 || len(ico) < 6+count*16 {
		return nil, false
	}
	if wantSize <= 0 {
		wantSize = 16
	}

	bestIdx := -1
	bestScore := 0
	var bestOffset, bestSize uint32
	for i := range count {
		entry := ico[6+i*16 : 6+(i+1)*16]
		w := int(entry[0])
		if w == 0 {
			w = 256
		}
		bpp := int(binary.LittleEndian.Uint16(entry[6:8]))
		size := binary.LittleEndian.Uint32(entry[8:12])
		offset := binary.LittleEndian.Uint32(entry[12:16])
		if size == 0 || uint64(offset)+uint64(size) > uint64(len(ico)) {
			continue
		}
		// Prefer exact match, then smallest size >= wantSize (clean downscale),
		// then largest size < wantSize; break ties by higher bit depth.
		var score int
		switch {
		case w == wantSize:
			score = 1_000_000 + bpp
		case w > wantSize:
			score = 500_000 - (w-wantSize)*100 + bpp
		default:
			score = w*100 + bpp
		}
		if bestIdx < 0 || score > bestScore {
			bestIdx = i
			bestScore = score
			bestOffset = offset
			bestSize = size
		}
	}
	if bestIdx < 0 {
		return nil, false
	}
	return ico[bestOffset : bestOffset+bestSize], true
}
