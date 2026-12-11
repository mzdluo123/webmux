//go:build windows

package session

func (s *Session) finalSidePatchLocked() any     { return nil }
func (s *Session) scheduleSideSyncLocked(_ bool) {}
func (s *Session) startControlGraceLocked()      {}
func (s *Session) cancelControlGraceLocked()     {}
