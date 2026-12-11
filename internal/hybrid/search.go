package hybrid

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const chatSearchLimit = 30

type MessageMatch struct {
	SessionID string
	MessageID string
	Role      string
	Excerpt   string
	At        time.Time
}

// SearchMessages scans bounded, already-cached live chat logs. It never
// starts an agent or reads provider transcripts.
func (s *Service) SearchMessages(ctx context.Context, query string) ([]MessageMatch, error) {
	s.mu.Lock()
	actors := make([]*actor, 0, len(s.actors))
	for _, a := range s.actors {
		actors = append(actors, a)
	}
	s.mu.Unlock()

	query = strings.ToLower(query)
	results := make([]MessageMatch, 0, chatSearchLimit)
	for _, a := range actors {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		matches, err := a.log.searchMessages(ctx, a.id, query)
		if err != nil {
			return nil, err
		}
		results = append(results, matches...)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].At.Equal(results[j].At) {
			if results[i].SessionID == results[j].SessionID {
				return results[i].MessageID < results[j].MessageID
			}
			return results[i].SessionID < results[j].SessionID
		}
		return results[i].At.After(results[j].At)
	})
	results = results[:min(len(results), chatSearchLimit)]
	return results, nil
}

type searchChunk struct {
	id   string
	role string
	text string
	at   time.Time
}

func (l *chatLog) snapshotMessageChunks() []searchChunk {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.state.Side != SideACP || l.state.Recovery != nil || l.ended || len(l.events) == 0 {
		return nil
	}
	chunks := make([]searchChunk, 0, len(l.events))
	for _, event := range l.events {
		m := event.Message
		if m == nil || (m.Role != "user" && m.Role != "agent") {
			continue
		}
		chunks = append(chunks, searchChunk{
			id:   m.MessageID,
			role: m.Role,
			text: m.Text,
			at:   event.At,
		})
	}
	return chunks
}

func (l *chatLog) searchMessages(ctx context.Context, sessionID, query string) ([]MessageMatch, error) {
	chunks := l.snapshotMessageChunks()
	if len(chunks) == 0 {
		return nil, nil
	}
	type messageKey struct{ id, role string }
	type messageText struct {
		first  string
		chunks *strings.Builder
	}
	text := make(map[messageKey]messageText)
	for _, m := range chunks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key := messageKey{m.id, m.role}
		value, exists := text[key]
		if !exists {
			text[key] = messageText{first: m.text}
			continue
		}
		if value.chunks == nil {
			value.chunks = new(strings.Builder)
			value.chunks.WriteString(value.first)
			text[key] = value
		}
		value.chunks.WriteString(m.text)
	}
	var results []MessageMatch
	for i := len(chunks) - 1; i >= 0 && len(results) < chatSearchLimit; i-- {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m := chunks[i]
		key := messageKey{m.id, m.role}
		value, exists := text[key]
		if !exists {
			continue
		}
		delete(text, key)
		message := value.first
		if value.chunks != nil {
			message = value.chunks.String()
		}
		if excerpt, ok := matchExcerpt(message, query); ok {
			results = append(results, MessageMatch{sessionID, m.id, m.role, excerpt, m.at})
		}
	}
	return results, nil
}

func matchExcerpt(text, query string) (string, bool) {
	if isASCII(query) && isASCII(text) {
		i := indexASCIICaseInsensitive(text, query)
		if i < 0 {
			return "", false
		}
		start := max(0, i-45)
		end := min(len(text), i+len(query)+90)
		return formatExcerpt(text[start:end], start > 0, end < len(text)), true
	}
	// Rune offsets stay valid even when lowercasing changes the byte length.
	lower := strings.ToLower(text)
	i := strings.Index(lower, query)
	if i < 0 {
		return "", false
	}
	left := utf8.RuneCountInString(lower[:i])
	startRune := max(0, left-45)
	endRune := left + utf8.RuneCountInString(query) + 90
	byteStart, byteEnd, hasMore := sliceRuneWindow(text, startRune, endRune)
	return formatExcerpt(text[byteStart:byteEnd], startRune > 0, hasMore), true
}

func formatExcerpt(window string, hasPrefix, hasSuffix bool) string {
	prefix, suffix := "", ""
	if hasPrefix {
		prefix = "…"
	}
	if hasSuffix {
		suffix = "…"
	}
	return prefix + strings.Join(strings.Fields(window), " ") + suffix
}

func sliceRuneWindow(s string, startRune, endRune int) (byteStart, byteEnd int, hasMore bool) {
	byteStart = len(s)
	runeIdx := 0
	for i := range s {
		if runeIdx == startRune {
			byteStart = i
		}
		if runeIdx == endRune {
			return byteStart, i, true
		}
		runeIdx++
	}
	if startRune >= runeIdx {
		return len(s), len(s), false
	}
	return byteStart, len(s), false
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func indexASCIICaseInsensitive(s, lowerNeedle string) int {
	n := len(lowerNeedle)
	if n == 0 {
		return 0
	}
	if n > len(s) {
		return -1
	}
	first := lowerNeedle[0]
	limit := len(s) - n
	for i := 0; i <= limit; i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != first {
			continue
		}
		match := true
		for j := 1; j < n; j++ {
			sc := s[i+j]
			if sc >= 'A' && sc <= 'Z' {
				sc += 'a' - 'A'
			}
			if sc != lowerNeedle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
