package main

import (
	"bytes"
	"encoding/json"
)

// testSurface exercises the real PTY and session store. Only a negotiated
// hello opens the document; a plain terminal continues to use the grid.
type testSurface struct {
	pending []byte
	open    bool
	seq     int
}

func (s *testSurface) input(t *tui, chunk []byte) []byte {
	if len(s.pending) != 0 {
		chunk = append(s.pending, chunk...)
		s.pending = nil
	}
	var keys []byte
	for len(chunk) > 0 {
		before, rest, found := bytes.Cut(chunk, []byte("\x1b_"))
		if !found {
			return append(keys, chunk...)
		}
		keys = append(keys, before...)
		body, tail, done := bytes.Cut(rest, []byte("\x1b\\"))
		if !done {
			s.pending = chunk[len(before):]
			break
		}
		chunk = tail
		if bytes.HasPrefix(body, []byte("tsp;r;")) && !s.open {
			s.open = true
			s.seq = 1
			t.printf("\x1b_tsp;o;" + `{"id":"demo","role":"omp.session"}` + "\x1b\\")
			t.printf("\x1b_tsp;f;" + `{"sf":"demo","s":1,"ops":[["add","main","demo",null,{"id":"main","k":"col","c":[{"id":"reply","k":"md"},{"id":"run","k":"button","p":{"text":"Run sample","actions":{"click":"run"}}}]}]]}` + "\x1b\\")
			for _, m := range t.cur.Messages {
				if m.Role == "agent" {
					s.answer(t, m.Text)
				}
			}
		}
		if data, ok := bytes.CutPrefix(body, []byte("tsp;e;")); ok && s.open {
			var event struct{ Ev, Act, ID string }
			if json.Unmarshal(data, &event) == nil && event.Ev == "action" && event.Act == "run" && event.ID == "run" {
				t.submit("webmux-tern")
			}
		}
	}
	return keys
}

func (s *testSurface) answer(t *tui, reply string) {
	s.seq++
	text, _ := json.Marshal(reply)
	t.printf("\x1b_tsp;f;"+`{"sf":"demo","s":%d,"ops":[["text","reply","replace",%s]]}`+"\x1b\\", s.seq, text)
}
