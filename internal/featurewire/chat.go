package featurewire

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/hybrid"
	"github.com/rainchan/webmux/internal/hybridresume"
)

func ChatMessageMatches(matches []hybrid.MessageMatch) []contract.ChatMessageMatch {
	return each(matches, func(match hybrid.MessageMatch) contract.ChatMessageMatch {
		return contract.ChatMessageMatch(match)
	})
}

// ChatSnapshot is the first frame of a chat connection.
func ChatSnapshot(s hybrid.Snapshot) contract.ChatFrame {
	state := ChatState(s.State)
	return contract.ChatFrame{
		Type: contract.ChatFrameSnapshot, Generation: s.Generation, From: s.From, Next: s.Next,
		Reset: s.Reset, Truncated: s.Truncated, State: &state,
	}
}

// ChatEvents is an events frame; From is the first item's sequence.
func ChatEvents(generation string, events []hybrid.Event) contract.ChatFrame {
	f := contract.ChatFrame{Type: contract.ChatFrameEvents, Generation: generation, Items: each(events, ChatEvent)}
	if len(events) > 0 {
		f.From = events[0].Seq
	}
	return f
}

// ChatTailEvents is an initial tail events frame; More is true when earlier
// cached events will follow in backfill frames.
func ChatTailEvents(generation string, events []hybrid.Event, more bool) contract.ChatFrame {
	f := ChatEvents(generation, events)
	f.More = more
	return f
}

// ChatBackfill is a backfill frame carrying an earlier slice of the cached log
// to prepend before already-delivered events; More is true while older slices
// remain.
func ChatBackfill(generation string, events []hybrid.Event, more bool) contract.ChatFrame {
	f := contract.ChatFrame{Type: contract.ChatFrameBackfill, Generation: generation, Items: each(events, ChatEvent), More: more}
	if len(events) > 0 {
		f.From = events[0].Seq
	}
	return f
}

// ChatFrame converts one live frame: events, or the whole state.
func ChatFrame(f hybrid.Frame) contract.ChatFrame {
	if f.State != nil {
		state := ChatState(*f.State)
		return contract.ChatFrame{Type: contract.ChatFrameState, State: &state}
	}
	return ChatEvents(f.Generation, f.Events)
}

func ChatState(s hybrid.ChatState) contract.ChatState {
	out := contract.ChatState{
		Eligibility: contract.ChatEligibility{
			Available: s.Eligibility.Available, Reason: s.Eligibility.Reason,
			Connector: AgentConnector(s.Eligibility.Connector),
		},
		Turn:               contract.ChatTurn(s.Turn),
		Requests:           each(s.Requests, chatRequest),
		Config:             each(s.Config, chatConfig),
		Commands:           each(s.Commands, chatCommand),
		Plan:               chatPlan(s.Plan),
		Usage:              chatUsage(s.Usage),
		Queue:              chatQueue(s.Queue),
		PromptCapabilities: contract.PromptCapabilities(s.PromptCapabilities),
		Steering:           s.Steering, AuthRequired: s.AuthRequired, PermissionMode: contract.ChatPermissionAuto,
		SwitchError: s.SwitchError, ForceSwitchNote: s.ForceSwitchNote,
		Unsupported: required(s.Unsupported), QueueLost: s.QueueLost,
		Outdated:         each(s.Outdated, func(o hybrid.Outdated) contract.ChatOutdated { return contract.ChatOutdated(o) }),
		ConnectorMissing: AgentConnector(s.ConnectorMissing),
		PromptCache:      promptCache(s.PromptCache),
	}
	// The contract always names a mode; the zero value means auto.
	if s.PermissionMode == hybrid.PermissionAsk {
		out.PermissionMode = contract.ChatPermissionAsk
	}
	if s.IDChange != nil {
		change := contract.ChatIDChange(*s.IDChange)
		out.IDChange = &change
	}
	if s.Recovery != nil {
		out.Recovery = &contract.ChatRecoveryTip{State: contract.SessionState(s.Recovery.State)}
	}
	return out
}

// ChatEvent converts one timeline event; only Kind's payload is set.
func ChatEvent(e hybrid.Event) contract.ChatEvent {
	out := contract.ChatEvent{Seq: e.Seq, Kind: e.Kind, At: e.At, Plan: chatPlan(e.Plan), Usage: chatUsage(e.Usage)}
	if e.Message != nil {
		m := chatMessage(*e.Message)
		out.Message = &m
	}
	if e.Tool != nil {
		out.Tool = &contract.ChatTool{
			ToolCallID: e.Tool.ToolCallID, Kind: e.Tool.Kind, Title: e.Tool.Title, Status: e.Tool.Status,
			Content: patch(e.Tool.Content, chatContent), Locations: patch(e.Tool.Locations, chatLocation),
		}
	}
	if e.Kind == hybrid.EventCommands {
		out.Commands = each(e.Commands, chatCommand)
	}
	if e.Kind == hybrid.EventConfig {
		out.Config = each(e.Config, chatConfig)
	}
	if e.Info != nil {
		out.Info = &contract.ChatInfo{Title: e.Info.Title}
	}
	if e.Compaction != nil {
		c := contract.ChatCompaction(*e.Compaction)
		out.Compaction = &c
	}
	if e.Notice != nil {
		n := contract.ChatNotice(*e.Notice)
		out.Notice = &n
	}
	if e.TurnStart != nil {
		t := contract.ChatTurnStart(*e.TurnStart)
		out.TurnStart = &t
	}
	if e.TurnEnd != nil {
		t := contract.ChatTurnEnd(*e.TurnEnd)
		out.TurnEnd = &t
	}
	if e.Request != nil {
		r := chatRequest(*e.Request)
		out.Request = &r
	}
	if e.Resolved != nil {
		r := contract.ChatRequestOutcome(*e.Resolved)
		out.Resolved = &r
	}
	if e.Marker != nil {
		out.Marker = &contract.ChatMarker{Kind: e.Marker.Kind}
		if e.Marker.Side != "" {
			out.Marker.View = View(string(e.Marker.Side))
		}
	}
	return out
}

// patch maps a tool field patch: nil (unchanged) stays nil.
func patch[S, D any](in []S, f func(S) D) []D {
	if in == nil {
		return nil
	}
	return each(in, f)
}

func chatContent(c hybrid.Content) contract.ChatContent { return contract.ChatContent(c) }

func chatMessage(m hybrid.MessageChunk) contract.ChatMessageChunk {
	return contract.ChatMessageChunk{
		MessageID: m.MessageID, Role: m.Role, Text: m.Text, Truncated: m.Truncated,
		Attachments: chatAttachments(m.Attachments),
	}
}

func chatQueue(q hybrid.Queue) contract.ChatQueue {
	return contract.ChatQueue{Paused: q.Paused, Items: each(q.Items, func(it hybrid.QueueItem) contract.ChatQueueItem {
		return contract.ChatQueueItem{ID: it.ID, Text: it.Text, CreatedAt: it.CreatedAt, Attachments: chatAttachments(it.Attachments)}
	})}
}

func chatAttachments(list []hybrid.Attachment) []contract.ChatAttachment {
	if list == nil {
		return nil
	}
	return each(list, func(a hybrid.Attachment) contract.ChatAttachment {
		return contract.ChatAttachment{Path: a.Path, Name: a.Name, MimeType: a.MimeType, Size: a.Size, Kind: a.Kind}
	})
}

func chatLocation(l hybrid.Location) contract.ChatLocation { return contract.ChatLocation(l) }

func chatCommand(c hybrid.Command) contract.ChatCommand { return contract.ChatCommand(c) }

// ChatConfigs converts agent options, as a quick start options probe
// reports them.
func ChatConfigs(in []hybrid.ConfigOption) []contract.ChatConfig { return each(in, chatConfig) }

func chatConfig(c hybrid.ConfigOption) contract.ChatConfig {
	return contract.ChatConfig{
		ID: c.ID, Name: c.Name, Category: c.Category, Type: c.Type, Value: c.Value, Enabled: c.Enabled,
		Options: each(c.Options, func(o hybrid.ConfigChoice) contract.ChatConfigChoice { return contract.ChatConfigChoice(o) }),
	}
}

func chatPlan(p *hybrid.Plan) *contract.ChatPlan {
	if p == nil {
		return nil
	}
	return &contract.ChatPlan{Entries: each(p.Entries, func(e hybrid.PlanEntry) contract.ChatPlanEntry { return contract.ChatPlanEntry(e) })}
}

func chatUsage(u *hybrid.Usage) *contract.ChatUsage {
	if u == nil {
		return nil
	}
	out := contract.ChatUsage(*u)
	return &out
}

func chatRequest(r hybrid.Request) contract.ChatRequest {
	out := contract.ChatRequest{
		RequestID: r.RequestID, Kind: r.Kind, ToolCallID: r.ToolCallID, Title: r.Title,
		Options: patch(r.Options, func(o hybrid.PermissionOption) contract.ChatOption { return contract.ChatOption(o) }),
	}
	if r.Form != nil {
		out.Form = &contract.ChatForm{
			Message: r.Form.Message, Supported: r.Form.Supported,
			Fields: each(r.Form.Fields, func(f hybrid.FormField) contract.ChatFormField {
				return contract.ChatFormField{
					Name: f.Name, Title: f.Title, Description: f.Description, Type: f.Type, Required: f.Required,
					Enum: f.Enum, EnumNames: f.EnumNames, Default: json.RawMessage(f.Default),
				}
			}),
		}
	}
	return out
}

func ChatQueueEdit(r contract.ChatQueueRequest) hybrid.QueueEdit {
	return hybrid.QueueEdit(r)
}

func ChatConfigInput(configID string, r contract.ChatConfigRequest) hybrid.ConfigInput {
	return hybrid.ConfigInput{ClientRequestID: r.ClientRequestID, ConfigID: configID, Value: r.Value, Enabled: r.Enabled}
}

func ChatPermissionModeInput(r contract.ChatPermissionModeRequest) hybrid.PermissionModeInput {
	return hybrid.PermissionModeInput{ClientRequestID: r.ClientRequestID, Mode: hybrid.PermissionMode(r.Mode)}
}

func ChatCacheAlertInput(r contract.ChatCacheAlertRequest) (hybrid.CacheAlertInput, error) {
	if r.Subscribed == nil {
		return hybrid.CacheAlertInput{}, errors.New("subscribed 必填")
	}
	return hybrid.CacheAlertInput{ClientRequestID: r.ClientRequestID, Subscribed: *r.Subscribed}, nil
}

func promptCache(p *hybrid.PromptCache) *contract.PromptCache {
	if p == nil {
		return nil
	}
	out := &contract.PromptCache{
		TTLSeconds:        p.TTLSeconds,
		WarnBeforeSeconds: p.WarnBeforeSeconds,
		AlertSubscribed:   p.AlertSubscribed,
	}
	if p.ExpiresAt != nil {
		t := *p.ExpiresAt
		out.ExpiresAt = &t
	}
	return out
}

func ViewChangeInput(r contract.ViewChangeRequest) hybrid.SwitchInput {
	return hybrid.SwitchInput{ClientRequestID: r.ClientRequestID, To: hybrid.Side(side(r.To)), Choice: r.Choice, AgentSessionID: r.AgentSessionID}
}

func ViewChangeResult(r hybrid.SwitchResult) contract.ViewChangeResult {
	return contract.ViewChangeResult{View: View(string(r.Side)), Draft: r.Draft, Dropped: required(r.Dropped), Unsupported: required(r.Unsupported)}
}

func ResumeInput(r contract.ResumeRequest) hybridresume.Input {
	return hybridresume.Input{
		ClientRequestID: r.ClientRequestID, Side: side(r.View), AgentSessionID: r.AgentSessionID, ConfirmWithoutEnv: r.ConfirmWithoutEnv,
	}
}

func AgentCandidates(list []hybrid.Candidate) []contract.AgentCandidate {
	return each(list, func(c hybrid.Candidate) contract.AgentCandidate { return contract.AgentCandidate(c) })
}

// ChatAnswer converts a request answer; hybrid.FormValue checks each form
// value.
func ChatAnswer(r contract.ChatAnswerRequest) (hybrid.Answer, error) {
	out := hybrid.Answer{Outcome: r.Outcome, OptionID: r.OptionID}
	if r.Content == nil {
		return out, nil
	}
	out.Content = make(map[string]any, len(r.Content))
	for name, raw := range r.Content {
		v, err := hybrid.FormValue(raw)
		if err != nil {
			return hybrid.Answer{}, fmt.Errorf("%w: %s", err, name)
		}
		out.Content[name] = v
	}
	return out, nil
}
