package ptyproto

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const (
	Version1 byte = 1

	HeaderSize             = 8
	MaxFramePayload        = 16 << 20
	MaxControlFramePayload = 256 << 10
	MaxHelloFramePayload   = 4 << 10
)

// Frame types for the v1 serve <-> ptyd Unix socket protocol.
const (
	FrameHello        byte = 1
	FrameWelcome      byte = 2
	FrameError        byte = 3
	FrameAttachStream byte = 4
	FrameAttachAck    byte = 5
	FrameOutput       byte = 6
	FrameInput        byte = 7
	FrameInputAck     byte = 8
	FrameResize       byte = 9
	FrameRepaint      byte = 10
	FrameSnapshotReq  byte = 11
	FrameSnapshotResp byte = 12
	FrameSubmitReq    byte = 13
	FrameSubmitResp   byte = 14
	FrameUpdateMeta   byte = 15
	FrameDetach       byte = 16
	FrameDetachAck    byte = 17
	FrameClose        byte = 18
	FrameForceKill    byte = 19
	FrameRemove       byte = 20
	FrameAck          byte = 21
	FrameExited       byte = 22
)

const (
	SnapshotFlagOK uint16 = 1 << 0
)

var (
	ErrBadVersion  = errors.New("unsupported ptyproto version")
	ErrFrameTooBig = errors.New("ptyproto frame exceeds max payload")
)

type Frame struct {
	Version byte
	Type    byte
	Flags   uint16
	Payload []byte
}

func WriteFrame(w io.Writer, typ byte, flags uint16, payload []byte) error {
	if len(payload) > MaxFramePayload {
		return ErrFrameTooBig
	}
	var hdr [HeaderSize]byte
	hdr[0] = Version1
	hdr[1] = typ
	binary.BigEndian.PutUint16(hdr[2:4], flags)
	binary.BigEndian.PutUint32(hdr[4:8], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) > 0 {
		if _, err := w.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

func ReadFrame(r io.Reader) (Frame, error) {
	return ReadFrameLimit(r, MaxFramePayload)
}

// ReadFrameLimit reads one frame while capping its payload length to maxBytes
// (and never exceeding MaxFramePayload). Large declared lengths (> 64 KiB) are
// read in incremental chunks so a malformed 8-byte header cannot trigger an
// upfront multi-megabyte allocation before the peer transmits actual data.
func ReadFrameLimit(r io.Reader, maxBytes uint32) (Frame, error) {
	var hdr [HeaderSize]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Frame{}, err
	}
	ver := hdr[0]
	if ver != Version1 {
		return Frame{}, fmt.Errorf("%w: %d", ErrBadVersion, ver)
	}
	typ := hdr[1]
	flags := binary.BigEndian.Uint16(hdr[2:4])
	length := binary.BigEndian.Uint32(hdr[4:8])
	limit := min(maxBytes, uint32(MaxFramePayload))
	if length > limit {
		return Frame{}, fmt.Errorf("%w: %d bytes (limit %d)", ErrFrameTooBig, length, limit)
	}
	var payload []byte
	if length > 0 {
		const initialChunk = 64 << 10
		if length <= initialChunk {
			payload = make([]byte, length)
			if _, err := io.ReadFull(r, payload); err != nil {
				return Frame{}, err
			}
		} else {
			payload = make([]byte, 0, initialChunk)
			var scratch [initialChunk]byte
			remaining := int(length)
			for remaining > 0 {
				want := min(remaining, len(scratch))
				n, err := io.ReadFull(r, scratch[:want])
				if err != nil {
					return Frame{}, err
				}
				payload = append(payload, scratch[:n]...)
				remaining -= n
			}
		}
	}
	return Frame{Version: ver, Type: typ, Flags: flags, Payload: payload}, nil
}

func WriteJSON(w io.Writer, typ byte, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return WriteFrame(w, typ, 0, data)
}

// DecodeJSON unmarshals a control payload while ignoring unknown optional
// fields so newer serve builds remain compatible with older ptyd instances.
func DecodeJSON(payload []byte, v any) error {
	if len(payload) == 0 {
		return nil
	}
	return json.Unmarshal(payload, v)
}

const maxLaunchSpecBytes = 4 << 20

// WriteLaunchSpec encodes spec as JSON onto w (typically the private stdin
// pipe passed to webmux ptyd --spec-stdin).
func WriteLaunchSpec(w io.Writer, spec LaunchSpec) error {
	data, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	if len(data) > maxLaunchSpecBytes {
		return ErrFrameTooBig
	}
	_, err = w.Write(data)
	return err
}

// ReadLaunchSpec reads and decodes the bounded LaunchSpec JSON from r.
func ReadLaunchSpec(r io.Reader) (LaunchSpec, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxLaunchSpecBytes+1))
	if err != nil {
		return LaunchSpec{}, err
	}
	if len(data) > maxLaunchSpecBytes {
		return LaunchSpec{}, ErrFrameTooBig
	}
	var spec LaunchSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return LaunchSpec{}, err
	}
	return spec, nil
}

// WriteLaunchReceipt writes receipt as a single newline-terminated JSON line.
func WriteLaunchReceipt(w io.Writer, receipt LaunchReceipt) error {
	data, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = w.Write(data)
	return err
}

// ReadLaunchReceipt reads one bounded LaunchReceipt JSON line from r.
func ReadLaunchReceipt(r io.Reader) (LaunchReceipt, error) {
	data, err := io.ReadAll(io.LimitReader(r, 64<<10))
	if err != nil {
		return LaunchReceipt{}, err
	}
	var receipt LaunchReceipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		return LaunchReceipt{}, err
	}
	return receipt, nil
}

// EncodeOutput builds a raw binary FrameOutput payload: [offset:8][bytes...].
func EncodeOutput(offset uint64, data []byte) []byte {
	buf := make([]byte, 8+len(data))
	binary.BigEndian.PutUint64(buf[:8], offset)
	copy(buf[8:], data)
	return buf
}

// FillOutputHeader writes the 16-byte FrameOutput wire prefix
// ([HeaderSize][offset:8]) into dst (which must have length >= 16) for a
// subsequent data payload of dataLen bytes.
func FillOutputHeader(dst []byte, offset uint64, dataLen int) {
	dst[0] = Version1
	dst[1] = FrameOutput
	binary.BigEndian.PutUint16(dst[2:4], 0)
	binary.BigEndian.PutUint32(dst[4:8], uint32(8+dataLen))
	binary.BigEndian.PutUint64(dst[8:16], offset)
}

func DecodeOutput(payload []byte) (uint64, []byte, error) {
	if len(payload) < 8 {
		return 0, nil, io.ErrUnexpectedEOF
	}
	return binary.BigEndian.Uint64(payload[:8]), payload[8:], nil
}

// EncodeInput builds a raw binary FrameInput payload: [seq:4][bytes...].
func EncodeInput(seq uint32, data []byte) []byte {
	buf := make([]byte, 4+len(data))
	binary.BigEndian.PutUint32(buf[:4], seq)
	copy(buf[4:], data)
	return buf
}

func DecodeInput(payload []byte) (uint32, []byte, error) {
	if len(payload) < 4 {
		return 0, nil, io.ErrUnexpectedEOF
	}
	return binary.BigEndian.Uint32(payload[:4]), payload[4:], nil
}

// EncodeSnapshotResp builds a raw binary FrameSnapshotResp payload:
// [reqId:4][start:8][end:8][bytes...].
func EncodeSnapshotResp(reqID uint32, start, end uint64, data []byte) []byte {
	buf := make([]byte, 20+len(data))
	FillSnapshotRespHeader(buf[:20], reqID, start, end)
	copy(buf[20:], data)
	return buf
}

// FillSnapshotRespHeader fills the 20-byte FrameSnapshotResp header prefix
// ([reqId:4][start:8][end:8]) in dst.
func FillSnapshotRespHeader(dst []byte, reqID uint32, start, end uint64) {
	binary.BigEndian.PutUint32(dst[0:4], reqID)
	binary.BigEndian.PutUint64(dst[4:12], start)
	binary.BigEndian.PutUint64(dst[12:20], end)
}

func DecodeSnapshotResp(payload []byte) (reqID uint32, start, end uint64, data []byte, err error) {
	if len(payload) < 20 {
		return 0, 0, 0, nil, io.ErrUnexpectedEOF
	}
	return binary.BigEndian.Uint32(payload[0:4]),
		binary.BigEndian.Uint64(payload[4:12]),
		binary.BigEndian.Uint64(payload[12:20]),
		payload[20:], nil
}
