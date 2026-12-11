package hub

import "github.com/rainchan/webmux/internal/streamproto"

// MessageType classifies a framed stream payload.
type MessageType = streamproto.MessageType

const (
	// MessageText is a UTF-8 JSON message frame.
	MessageText = streamproto.MessageText
	// MessageBinary is an arbitrary byte frame.
	MessageBinary = streamproto.MessageBinary
)

// StatusCode is an RFC 6455 or WebMux 44xx application close code.
type StatusCode = streamproto.StatusCode

const (
	StatusNormalClosure StatusCode = 1000
	StatusInternalError StatusCode = 1011
	StatusTryAgainLater StatusCode = 1013

	StatusNotFound      StatusCode = 4404
	StatusSlowClient    StatusCode = 4408
	StatusSessionExited StatusCode = 4410
)

// MessageConn is the transport-agnostic framed stream contract used by hub
// stream handlers across WebSocket upgrades and alternative stream transports.
type MessageConn = streamproto.StreamConn
