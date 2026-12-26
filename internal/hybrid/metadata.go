package hybrid

import "github.com/rainchan/webmux/internal/contract"

// Metadata is the chat feature's immutable session-list projection. The feature
// owns provider identity and view transitions; the process host sees neither.
type Metadata struct {
	Mode, To                     contract.RuntimeMode
	Phase, State                 string
	TernChat                     bool
	Agent, AgentTitle, AgentIcon string
	AgentSessionID               *string
	Work                         string
	PromptCache                  *PromptCache
}

func (m *Metadata) clone() *Metadata {
	if m == nil {
		return nil
	}
	out := *m
	if m.AgentSessionID != nil {
		id := *m.AgentSessionID
		out.AgentSessionID = &id
	}
	if m.PromptCache != nil {
		out.PromptCache = m.PromptCache.clone()
	}
	return &out
}

// Metadata returns a caller-owned snapshot, without waiting on an actor or I/O.
func (s *Service) Metadata(id string) *Metadata {
	s.metadataMu.RLock()
	defer s.metadataMu.RUnlock()
	return s.metadata[id].clone()
}

func (a *actor) publishMetadata() {
	mode, to := a.modes()
	state := a.state
	if a.isClosing() {
		state = StateClosed
	}
	m := &Metadata{
		TernChat: a.chatMode.UsesSurface(), Mode: mode, To: to,
		Phase: string(a.chat.Phase), State: string(state),
		Agent: a.cmd.Profile.Name, AgentTitle: a.cmd.Profile.Title, AgentIcon: a.cmd.Profile.Icon,
	}
	if a.agentSessionID != "" {
		id := a.agentSessionID
		m.AgentSessionID = &id
	}
	if a.mode.UsesACP() && state == StateActive && a.turn != nil {
		m.Work = a.workLine
	}
	if state == StateActive && a.chat.PromptCache != nil {
		m.PromptCache = a.chat.PromptCache.clone()
	}
	a.svc.metadataMu.Lock()
	a.svc.metadata[a.id] = m
	a.svc.metadataMu.Unlock()
}

// SetWorkspaceSource installs the optional cross-feature association port before
// requests are accepted. Nil retains record associations without workspace I/O.
func (s *Service) SetWorkspaceSource(source func(string) *WorkspaceRef) {
	s.metadataMu.Lock()
	s.workspace = source
	s.metadataMu.Unlock()
}

func (s *Service) workspaceReference(id string) (*WorkspaceRef, bool) {
	s.metadataMu.RLock()
	source := s.workspace
	s.metadataMu.RUnlock()
	if source == nil {
		return nil, false
	}
	return source(id), true
}

func (s *Service) clearMetadata(id string) {
	s.metadataMu.Lock()
	delete(s.metadata, id)
	s.metadataMu.Unlock()
}
