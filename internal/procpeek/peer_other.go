//go:build !linux && !darwin

package procpeek

func SessionMarker(int) string { return "" }

func CheckPeerSessionMarker(Table, int, func(string) bool) (string, bool) { return "", false }

func TreeOwner(Table, int, int, map[int]string) (string, bool) {
	return "", false
}
