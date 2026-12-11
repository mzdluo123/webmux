package traysys

import "testing"

func TestParseAccentABGR(t *testing.T) {
	// Windows Fluent blue #0078D4 stored as 0xFFD47800 (AABBGGRR).
	if got := ParseAccentABGR(0xffd47800); got != 0x0078d4 {
		t.Fatalf("ParseAccentABGR = %#06x, want 0x0078d4", got)
	}
	if got := ParseAccentABGR(0xff112233); got != 0x332211 {
		t.Fatalf("ParseAccentABGR = %#06x, want 0x332211", got)
	}
}
