// Package streamproto defines transport-neutral message streams and RPC
// envelopes. Implementations may use WebSocket, WebRTC or a local connection.
package streamproto

import "context"

type MessageType int

const (
	MessageText MessageType = iota + 1
	MessageBinary
)

// StatusCode is an RFC 6455 or WebMux 44xx application close code.
type StatusCode uint16

type StreamConn interface {
	Read(context.Context) (MessageType, []byte, error)
	Write(context.Context, MessageType, []byte) error
	Close(code StatusCode, reason string) error
	CloseNow() error
	SetReadLimit(int64)
	CloseRead(context.Context) context.Context
}

type StreamHandler func(context.Context, string, StreamConn)

type RPCRequest struct {
	Method  string
	Path    string
	Headers map[string]string
	Body    []byte
}

type RPCResponse struct {
	Status     int
	StatusText string
	Headers    map[string]string
	Body       []byte
}

type RPCHandler func(context.Context, RPCRequest) RPCResponse
