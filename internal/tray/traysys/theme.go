package traysys

// ThemePreference holds the Windows user's light/dark preference and optional
// DWM accent color (0x00RRGGBB).
type ThemePreference struct {
	Dark      bool
	AccentRGB uint32
	HasAccent bool
}

// ParseAccentABGR converts the Windows DWM AccentColor registry DWORD
// (0xAABBGGRR) to 0x00RRGGBB.
func ParseAccentABGR(abgr uint32) uint32 {
	r := abgr & 0xff
	g := (abgr >> 8) & 0xff
	b := (abgr >> 16) & 0xff
	return (r << 16) | (g << 8) | b
}
