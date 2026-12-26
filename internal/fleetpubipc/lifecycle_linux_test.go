//go:build linux

package fleetpubipc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"syscall"
	"testing"
	"time"
)

const epochA = "0123456789abcdef0123456789abcdef"
const epochB = "0123456789abcdef0123456789abcdee"

func TestPublicationFrameCodec(t *testing.T) {
	frames := []Frame{
		{Kind: Hello, Generation: epochA},
		{Kind: Live, Sequence: 1, Terminal: "term_1", Run: "r:1"},
		{Kind: End, Sequence: 2, Terminal: "term_1", Run: "r:1"},
	}
	var stream bytes.Buffer
	for _, want := range frames {
		b, err := EncodeFrame(want)
		if err != nil {
			t.Fatal(err)
		}
		stream.Write(b)
	}
	for _, want := range frames {
		got, err := ReadFrame(&stream)
		if err != nil || got != want {
			t.Fatalf("%v %v", got, err)
		}
	}
	if _, err := ReadFrame(&stream); err != io.EOF {
		t.Fatal(err)
	}
	b, _ := EncodeFrame(frames[1])
	cases := [][]byte{
		{0, 0}, {2, 0}, {0, 1, 1}, {0, 3, 1, 4, 0}, {0, 2, 2, 1},
		b[:len(b)-1], append(append([]byte{}, b[:13]...), append([]byte{255}, b[14:]...)...),
	}
	for i, bad := range cases {
		if _, err := ReadFrame(bytes.NewReader(bad)); err == nil {
			t.Fatalf("accepted malformed %d", i)
		}
	}
	for _, bad := range []Frame{
		{Kind: Hello, Generation: epochA, Sequence: 1},
		{Kind: Live, Sequence: 1, Terminal: "../../x", Run: "r"},
		{Kind: Live, Sequence: 1, Terminal: "t", Run: "r\n"},
		{Kind: Live, Sequence: ^uint64(0), Terminal: "t", Run: "r"},
	} {
		if _, err := EncodeFrame(bad); err != ErrFrame {
			t.Fatal(err)
		}
	}
}

func localPair(t *testing.T) (node, child *os.File) {
	t.Helper()
	fd, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	node, child = os.NewFile(uintptr(fd[0]), "node"), os.NewFile(uintptr(fd[1]), "child")
	t.Cleanup(func() { _ = node.Close(); _ = child.Close() })
	return
}
func put(t *testing.T, file *os.File, frames ...Frame) {
	t.Helper()
	var out bytes.Buffer
	for _, f := range frames {
		data, err := EncodeFrame(f)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(data)
	}
	if _, err := out.WriteTo(file); err != nil {
		t.Fatal(err)
	}
}
func await(t *testing.T, event <-chan struct{}) {
	t.Helper()
	select {
	case <-event:
	case <-time.After(2 * time.Second):
		t.Fatal("missing lifecycle event")
	}
}
func TestPublicationSocketPairLeaseLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	node, child := localPair(t)
	var r Receiver
	l, err := r.Start(ctx, epochA, node)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Start(ctx, epochB, node); !errors.Is(err, ErrUnavailable) {
		t.Fatal("busy slot accepted")
	}
	a := Frame{Kind: Live, Sequence: 1, Terminal: "term", Run: "first"}
	put(t, child, Frame{Kind: Hello, Generation: epochA}, a)
	await(t, l.Changes())
	state := l.Snapshot()
	if len(state) != 1 || state[0].Epoch != 1 || state[0].Generation != epochA {
		t.Fatal(state)
	}
	first := state[0]
	end := a
	end.Kind = End
	end.Sequence = 2
	put(t, child, end)
	await(t, l.Changes())
	await(t, first.Context.Done())
	if len(l.Snapshot()) != 0 || l.life.Err() != nil {
		t.Fatal("END revoked wrong scope")
	}
	a.Sequence = 3
	a.Run = "second"
	put(t, child, a)
	await(t, l.Changes())
	second := l.Snapshot()[0]
	_ = child.Close()
	await(t, l.Done())
	await(t, second.Context.Done())
	await(t, l.Released())
	nextNode, nextChild := localPair(t)
	if _, err := r.Start(ctx, epochA, nextNode); !errors.Is(err, ErrUnavailable) {
		t.Fatal("old generation reused")
	}
	next, err := r.Start(ctx, epochB, nextNode)
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	a.Sequence = 1
	put(t, nextChild, Frame{Kind: Hello, Generation: epochB}, a)
	await(t, next.Changes())
	if v := next.Snapshot(); len(v) != 1 || v[0].Epoch != 2 || v[0].Context.Err() != nil {
		t.Fatal(v)
	}
	cancel()
	await(t, next.Done())
	await(t, next.Released())
}
func TestPublicationSequenceFailClosed(t *testing.T) {
	hello := Frame{Kind: Hello, Generation: epochA}
	live := Frame{Kind: Live, Sequence: 1, Terminal: "term", Run: "run"}
	badgen := hello
	badgen.Generation = epochB
	gap := live
	gap.Sequence = 3
	wrongEnd := live
	wrongEnd.Kind = End
	wrongEnd.Sequence = 2
	wrongEnd.Run = "wrong"
	end := wrongEnd
	end.Run = live.Run
	replay := live
	replay.Sequence = 3
	cases := [][]Frame{{live}, {badgen}, {hello, hello}, {hello, live, live}, {hello, gap}, {hello, live, wrongEnd}, {hello, live, end, replay}}
	for i, frames := range cases {
		t.Run(string(rune('A'+i)), func(t *testing.T) {
			node, child := localPair(t)
			var r Receiver
			l, err := r.Start(context.Background(), epochA, node)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			put(t, child, frames...)
			await(t, l.Done())
			if len(l.Snapshot()) != 0 {
				t.Fatal("evidence retained after malformed sequence")
			}
		})
	}
}

func TestPublicationPartialFrameExpires(t *testing.T) {
	node, child := localPair(t)
	var r Receiver
	l, err := r.Start(context.Background(), epochA, node)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	put(t, child, Frame{Kind: Hello, Generation: epochA}, Frame{Kind: Live, Sequence: 1, Terminal: "term", Run: "run"})
	await(t, l.Changes())
	record := l.Snapshot()[0]
	if _, err := child.Write([]byte{0}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-l.Released():
	case <-time.After(2 * frameDeadline):
		t.Fatal("partial frame failed to expire")
	}
	await(t, record.Context.Done())
	if _, err := child.Write([]byte{1}); err == nil {
		t.Fatal("peer still writing after lease release")
	}
}
