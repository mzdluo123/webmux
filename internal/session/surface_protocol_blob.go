package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/rainchan/webmux/internal/contract"
)

const (
	surfaceBlobLimit        = 16 << 20
	surfaceBlobEncodedLimit = (surfaceBlobLimit + 2) / 3 * 4
	surfaceBlobCache        = 32 << 20
)

// Cache the immutable projection, not a second copy of the decoded binary.
// The cache lives on the run: files from other sessions are never discoverable.
type surfaceBlobs struct {
	cache map[string]surfaceMessage
	lru   []string
	bytes int
}

func (b *surfaceBlobs) touch(id string) bool {
	if _, ok := b.cache[id]; !ok {
		return false
	}
	if i := slices.Index(b.lru, id); i != len(b.lru)-1 {
		copy(b.lru[i:], b.lru[i+1:])
		b.lru[len(b.lru)-1] = id
	}
	return true
}

func (b *surfaceBlobs) queryBlobs(ids []string, reply func([]byte)) {
	have := []string{}
	for _, id := range ids {
		if b.touch(id) {
			have = append(have, id)
		}
	}
	reply(surfaceAPC('r', map[string]any{"r": "blobs", "have": have}))
}

func (b *surfaceBlobs) blobSnapshot() []surfaceMessage {
	if len(b.lru) == 0 {
		return nil
	}
	out := make([]surfaceMessage, 0, len(b.lru))
	for _, id := range b.lru {
		out = append(out, b.cache[id])
	}
	return out
}

func blobType(head []byte, mime string) string {
	switch strings.ToLower(mime) {
	case "image/png", "image/gif", "image/jpeg", "image/webp", "image/svg+xml", "image/bmp", "image/avif", "image/apng":
		return strings.ToLower(mime)
	}
	switch {
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(head, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	case bytes.HasPrefix(head, []byte("GIF8")):
		return "image/gif"
	case len(head) >= 12 && string(head[8:12]) == "WEBP":
		return "image/webp"
	case len(head) >= 12 && string(head[4:12]) == "ftypavif":
		return "image/avif"
	case bytes.HasPrefix(head, []byte("BM")):
		return "image/bmp"
	case bytes.HasPrefix(bytes.TrimSpace(head), []byte("<svg")):
		return "image/svg+xml"
	}
	return "application/octet-stream"
}

func surfaceBlobID(data []byte, mime string) (string, string) {
	if len(data) == 0 || len(data)%4 != 0 || len(data) > surfaceBlobEncodedLimit || bytes.ContainsAny(data, "\r\n") || bytes.IndexByte(data[:len(data)-2], '=') >= 0 {
		return "", ""
	}
	hash := sha256.New()
	decoder := base64.StdEncoding.Strict()
	var buf [3 * 4096]byte
	length := 0
	for part := range slices.Chunk(data, 4*4096) {
		n, err := decoder.Decode(buf[:], part)
		if err != nil || length+n > surfaceBlobLimit {
			return "", ""
		}
		if length == 0 {
			mime = blobType(buf[:n], mime)
		}
		_, _ = hash.Write(buf[:n])
		length += n
	}
	return hex.EncodeToString(hash.Sum(nil)), mime
}

func (h *surfaceHost) addBlob(data []byte, mime string, reply func([]byte), publish func([]surfaceMessage)) {
	id, mime := surfaceBlobID(data, mime)
	if id == "" {
		h.failure(reply, "invalid blob")
		return
	}
	if h.touch(id) {
		return
	}
	if h.cache == nil {
		h.cache = make(map[string]surfaceMessage)
	}
	// id, MIME and data are restricted to hex, known media types and base64.
	// Write the data directly to the cached JSON without a second large string.
	body := make([]byte, 0, len(data)+144)
	body = append(body, `{"id":"`...)
	body = append(body, id...)
	body = append(body, `","data":"data:`...)
	body = append(body, mime...)
	body = append(body, `;base64,`...)
	body = append(body, data...)
	body = append(body, `"}`...)
	var messages []surfaceMessage
	for h.bytes+len(body) > surfaceBlobCache || len(h.cache) >= 512 {
		old := h.lru[0]
		h.lru = h.lru[1:]
		h.bytes -= len(h.cache[old].Body)
		delete(h.cache, old)
		messages = append(messages, surfaceMessage{Verb: "b", Body: contract.SurfaceBody(map[string]any{"id": old, "data": nil})})
	}
	msg := surfaceMessage{Verb: "b", Body: body}
	h.cache[id] = msg
	h.bytes += len(body)
	h.lru = append(h.lru, id)
	h.emit(append(messages, msg), publish)
}
