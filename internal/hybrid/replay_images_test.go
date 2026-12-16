package hybrid

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/acp"
	"github.com/rainchan/webmux/internal/agentprofile"
)

func TestReplayImageBlocksAndSplitLinks(t *testing.T) {
	data := append(pngBytes(), make([]byte, maxFieldBytes)...)
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	a := &actor{id: "session", svc: &Service{}, log: newChatLog(1<<20, ChatState{})}
	a.cmd.Profile = &agentprofile.Profile{}
	a.svc.storeReplayImage = func(id string, got []byte, index int) (string, error) {
		if id != a.id || !bytes.Equal(got, data) {
			t.Error("wrong session or image bytes")
		}
		return fmt.Sprintf("/uploads/%d", index), nil
	}
	a.beginControlReplay()
	send := func(id string, block acp.ContentBlock) {
		a.onUpdate(0, acp.SessionNotification{Update: &acp.UserMessageChunk{MessageID: id, Content: block}})
	}
	send("one", acp.TextBlock("绘制"))
	send("one", acp.ContentBlock{Type: acp.ContentResourceLink, Name: "@image", URI: uri})
	send("one", acp.TextBlock("前[@ima"))
	a.onUpdate(0, acp.SessionNotification{Update: &acp.UsageUpdate{Used: 1, Size: 2}})
	send("one", acp.TextBlock("ge]("+uri[:100]))
	send("one", acp.TextBlock(uri[100:]+")后"))
	send("two", acp.ImageBlock(data, "image/png", ""))
	send("three", acp.TextBlock("[@image](https://example.org)"))
	a.finishControlReplay()
	sub, err := a.log.subscribe(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	var messages []*MessageChunk
	for _, event := range sub.Events {
		if event.Message != nil {
			messages = append(messages, event.Message)
		}
	}
	if len(messages) != 3 {
		t.Fatalf("got %d messages", len(messages))
	}
	for i, want := range []string{"绘制前后", "", "[@image](https://example.org)"} {
		m := messages[i]
		if m.Text != want || m.Truncated || len(m.Attachments) != 2-i {
			t.Fatalf("message %d: %d text bytes, %d attachments", i, len(m.Text), len(m.Attachments))
		}
		for j, at := range m.Attachments {
			if at.Path != fmt.Sprintf("/uploads/%d", j) || at.Kind != AttachmentImage || at.Size != int64(len(data)) || at.MimeType != "image/png" {
				t.Fatalf("attachment %+v", at)
			}
		}
	}
}

func TestReplayInvalidImages(t *testing.T) {
	a := &actor{svc: &Service{}}
	calls := 0
	a.svc.storeReplayImage = func(string, []byte, int) (string, error) { calls++; return "", ErrInvalid }
	png := base64.StdEncoding.EncodeToString(pngBytes())
	for _, payload := range []string{"svg+xml;base64," + png, "jpeg;base64," + png, "png;base64,invalid!", "png;base64," + png, "png;base64," + strings.Repeat("A", base64.StdEncoding.EncodedLen(int(MaxAttachmentBytes))+4)} {
		var b replayUserBuffer
		b.appendText("before" + replayMarker + payload + ")after")
		b.drainText(a)
		if b.body.String() != "beforeafter" || !b.images.failed || len(b.images.attachments) != 0 {
			t.Fatal("invalid image survived replay")
		}
	}
	if calls != 1 {
		t.Fatalf("got %d store attempts", calls)
	}
}
