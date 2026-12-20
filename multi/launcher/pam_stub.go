//go:build linux && (!cgo || !webmux_pam)

package launcher

type pamSession struct{}

func pamAvailable() bool                                      { return false }
func markExternalFDs() bool                                   { return false }
func startPAM(_, _, _ string, _ *string) (*pamSession, error) { return nil, denied }
func (p *pamSession) username() string                        { return "" }
func (p *pamSession) open() error                             { return denied }
func (p *pamSession) close()                                  {}
