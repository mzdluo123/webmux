package ptyproto

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

func TestFrameRoundTripAndValidation(t *testing.T) {
	var buf bytes.Buffer
	in := WelcomeResp{
		Version: Version1, ID: "abc12345", Generation: "0123456789abcdef",
		Kind: KindOrdinary, Cwd: "/tmp", Argv: []string{"/bin/sh"},
		Cols: 80, Rows: 24, PtydPID: 100, ChildPID: 101,
		SideChannel: SideChannelState{UserTitle: "build", Unread: true},
	}
	if err := WriteJSON(&buf, FrameWelcome, in); err != nil {
		t.Fatal(err)
	}
	f, err := ReadFrame(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if f.Version != Version1 || f.Type != FrameWelcome {
		t.Fatalf("header = %+v", f)
	}
	var got WelcomeResp
	if err := DecodeJSON(f.Payload, &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != in.ID || got.SideChannel.UserTitle != "build" || !got.SideChannel.Unread {
		t.Fatalf("got = %+v", got)
	}

	// Unknown future fields must be ignored for forward compatibility.
	var compat WelcomeResp
	if err := DecodeJSON([]byte(`{"version":1,"id":"abc12345","futureField":{"nested":true}}`), &compat); err != nil {
		t.Fatalf("unknown field rejected: %v", err)
	}
	if compat.ID != "abc12345" {
		t.Fatalf("compat.ID = %q", compat.ID)
	}

	// Oversized payload and bad version must fail cleanly.
	if err := WriteFrame(&buf, FrameOutput, 0, make([]byte, MaxFramePayload+1)); !errors.Is(err, ErrFrameTooBig) {
		t.Fatalf("oversized write err = %v", err)
	}
	bad := []byte{99, FrameHello, 0, 0, 0, 0, 0, 0}
	if _, err := ReadFrame(bytes.NewReader(bad)); !errors.Is(err, ErrBadVersion) {
		t.Fatalf("bad version err = %v", err)
	}
}

func TestReadFrameLimitRejectsOversizedAndIncrementalEOF(t *testing.T) {
	var hdr [HeaderSize]byte
	hdr[0] = Version1
	hdr[1] = FrameHello
	binary.BigEndian.PutUint32(hdr[4:8], MaxFramePayload)

	if _, err := ReadFrameLimit(bytes.NewReader(hdr[:]), MaxHelloFramePayload); !errors.Is(err, ErrFrameTooBig) {
		t.Fatalf("expected ErrFrameTooBig for 16 MiB hello header, got %v", err)
	}
	// Truncated 16 MiB header must fail on EOF without allocating 16 MiB.
	if _, err := ReadFrameLimit(bytes.NewReader(hdr[:]), MaxFramePayload); !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected EOF on truncated 16 MiB frame, got %v", err)
	}
}

func TestBinaryEncoders(t *testing.T) {
	out := EncodeOutput(42, []byte("hello"))
	off, data, err := DecodeOutput(out)
	if err != nil || off != 42 || string(data) != "hello" {
		t.Fatalf("output = (%d, %q, %v)", off, data, err)
	}
	in := EncodeInput(7, []byte("ls\n"))
	seq, data, err := DecodeInput(in)
	if err != nil || seq != 7 || string(data) != "ls\n" {
		t.Fatalf("input = (%d, %q, %v)", seq, data, err)
	}
	snap := EncodeSnapshotResp(9, 10, 20, []byte("0123456789"))
	reqID, start, end, data, err := DecodeSnapshotResp(snap)
	if err != nil || reqID != 9 || start != 10 || end != 20 || string(data) != "0123456789" {
		t.Fatalf("snapshot = (%d, %d..%d, %q, %v)", reqID, start, end, data, err)
	}
}

func FuzzReadFrame(f *testing.F) {
	f.Add([]byte{1, FrameAck, 0, 0, 0, 0, 0, 2, '{', '}'})
	f.Add([]byte{2, FrameHello, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{1, FrameOutput, 0, 0, 0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, data []byte) {
		frame, err := ReadFrame(bytes.NewReader(data))
		if err != nil {
			return
		}
		if len(frame.Payload) > MaxFramePayload {
			t.Fatalf("exceeded payload bound: %d", len(frame.Payload))
		}
	})
}
