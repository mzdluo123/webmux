package hybrid

import (
	"encoding/json"
	"strings"

	"github.com/rainchan/webmux/internal/acp"
)

type replayUserBuffer struct {
	text, body strings.Builder
	overflow   bool
	messageID  string
	buffered   bool
	epoch      int
	images     replayImages
}

// Collect one replayed user message before the UI translator caps its text.
func (a *actor) onUpdate(epoch int, n acp.SessionNotification) {
	if epoch != a.epoch || a.stopped {
		return
	}
	if a.control.replay {
		switch u := n.Update.(type) {
		case *acp.UserMessageChunk:
			b := &a.replayUser
			if b.buffered && b.messageID != u.MessageID {
				a.flushReplayUser()
			}
			b.messageID, b.epoch, b.buffered = u.MessageID, epoch, true
			c := u.Content
			switch {
			case c.Type == acp.ContentText:
				b.appendText(c.Text)
			case c.Type == acp.ContentResourceLink && strings.HasPrefix(c.URI, "data:image/"):
				b.drainText(a)
				b.images.addURI(a, strings.TrimPrefix(c.URI, "data:"))
			case c.Type == acp.ContentImage:
				b.drainText(a)
				var image PromptImage
				if err := json.Unmarshal(c.Raw, &image); err != nil {
					image = PromptImage{}
				}
				b.images.add(a, image)
			default:
				b.appendText(blocksText([]acp.ContentBlock{c}))
			}
			return
		// Session metadata can be interleaved between chunks of one message.
		case *acp.UsageUpdate, *acp.ConfigOptionUpdate, *acp.CurrentModeUpdate,
			*acp.AvailableCommandsUpdate, *acp.SessionInfoUpdate:
			a.onUpdateDirect(epoch, n)
			return
		}
	}
	a.flushReplayUser()
	a.onUpdateDirect(epoch, n)
}

func (b *replayUserBuffer) appendText(text string) {
	if b.overflow {
		return
	}
	if len(text) > MaxPromptWireBytes-b.text.Len() {
		b.overflow = true
		b.text.WriteString(text[:MaxPromptWireBytes-b.text.Len()])
		return
	}
	b.text.WriteString(text)
}

func (a *actor) flushReplayUser() {
	b := &a.replayUser
	if !b.buffered {
		return
	}
	b.drainText(a)
	text := b.body.String()
	if b.overflow || b.images.failed {
		text += "［图片无法恢复］"
	}
	b.emitText(a, text, b.images.attachments)
	*b = replayUserBuffer{}
}

func (b *replayUserBuffer) emitText(a *actor, text string, attachments []Attachment) {
	n := acp.SessionNotification{SessionID: a.agentSessionID, Update: &acp.UserMessageChunk{Content: acp.TextBlock(text), MessageID: b.messageID}}
	a.onUpdateDirect(b.epoch, n, attachments...)
}
