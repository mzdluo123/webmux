package hybrid

import (
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/rainchan/webmux/internal/pathutil"
)

const replayMarker = "[@image](data:image/"

type replayImages struct {
	attachments []Attachment
	size        int64
	failed      bool
}

// Some connectors flatten resource links into Markdown. Parse after joining
// consecutive text chunks so a split marker or payload stays intact.
func (b *replayUserBuffer) drainText(a *actor) {
	text := b.text.String()
	b.text.Reset()
	for {
		prefix, _, found := strings.Cut(text, replayMarker)
		b.body.WriteString(prefix)
		// Keep long text spanning multiple ACP chunks intact. Only the final
		// event carries the complete list of attachments.
		if b.body.Len() > maxFieldBytes {
			body := b.body.String()
			b.body.Reset()
			for len(body) > maxFieldBytes {
				part, _ := capText(body)
				b.emitText(a, part, nil)
				body = body[len(part):]
			}
			b.body.WriteString(body)
		}
		if !found {
			return
		}
		uri := text[len(prefix)+len("[@image](data:"):]
		payload, tail, closed := strings.Cut(uri, ")")
		if !closed {
			b.images.failed = true
			return
		}
		b.images.addURI(a, payload)
		text = tail
	}
}

func (r *replayImages) addURI(a *actor, uri string) {
	mime, data, ok := strings.Cut(uri, ";base64,")
	if !ok {
		r.failed = true
		return
	}
	r.add(a, PromptImage{MimeType: mime, Data: data})
}

func (r *replayImages) add(a *actor, image PromptImage) {
	if !r.restore(a, image) {
		r.failed = true
	}
}

func (r *replayImages) restore(a *actor, image PromptImage) bool {
	ordinal := len(r.attachments)
	if ordinal >= MaxAttachments || a.svc.storeReplayImage == nil || !imageMimes[image.MimeType] {
		return false
	}
	limit := min(MaxAttachmentBytes, MaxPromptAttachmentBytes-r.size)
	if len(image.Data) > base64.StdEncoding.EncodedLen(int(limit)) || strings.ContainsAny(image.Data, "\r\n") {
		return false
	}
	data, err := base64.StdEncoding.Strict().DecodeString(image.Data)
	size := int64(len(data))
	if err != nil || size > limit || pathutil.SniffContentType(data) != image.MimeType {
		return false
	}
	path, err := a.svc.storeReplayImage(a.id, data, ordinal)
	if err != nil {
		return false
	}
	name := fmt.Sprintf("image-%d.%s", ordinal+1, strings.TrimPrefix(image.MimeType, "image/"))
	r.attachments = append(r.attachments, Attachment{Path: path, Name: name, Kind: AttachmentImage, MimeType: image.MimeType, Size: size})
	r.size += size
	return true
}
