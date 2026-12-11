//go:build darwin

package procpeek

// macOS does not expose other processes' environments.
func SessionMarker(int) string { return "" }

func CheckPeerSessionMarker(Table, int, func(string) bool) (string, bool) { return "", false }
