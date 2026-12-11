package ptyproto

import (
	"github.com/rainchan/webmux/internal/ptycore"
	"github.com/rainchan/webmux/internal/runtime"
)

const (
	KindOrdinary = "ordinary"

	RoleController = "controller"
	RoleCleanup    = "cleanup"

	ErrCodeBusy       = "busy"
	ErrCodeBadVersion = "bad_version"
	ErrCodeInvalid    = "invalid"
	ErrCodeClosed     = "closed"
	ErrCodeTimeout    = "timeout"
)

type AttentionPolicy struct {
	Mode          string `json:"mode,omitempty"`
	ProgramStatus bool   `json:"programStatus"`
	AgentProtocol bool   `json:"agentProtocol"`
	Notify        bool   `json:"notify"`
	Bell          bool   `json:"bell"`
	DoneDelayMs   int64  `json:"doneDelayMs,omitempty"`
	MinTurnMs     int64  `json:"minTurnMs,omitempty"`
}

// LaunchSpec is sent once over a private stdin pipe from webmux serve to
// webmux ptyd --spec-stdin so session environment secrets never enter argv or
// disk files.
type LaunchSpec struct {
	ID              string            `json:"id"`
	Generation      string            `json:"generation"`
	Kind            string            `json:"kind"`
	Cwd             string            `json:"cwd"`
	Argv            []string          `json:"argv"`
	Env             []string          `json:"env"`
	ConfigID        string            `json:"configId,omitempty"`
	Name            string            `json:"name,omitempty"`
	Cols            uint16            `json:"cols"`
	Rows            uint16            `json:"rows"`
	ScrollbackBytes int               `json:"scrollbackBytes"`
	SocketPath      string            `json:"socketPath"`
	PIDPath         string            `json:"pidPath"`
	ProgramStatus   bool              `json:"programStatus"`
	AttentionPolicy AttentionPolicy   `json:"attentionPolicy"`
	SubmitDelayMs   int64             `json:"submitDelayMs,omitempty"`
	CreatedAtUnix   int64             `json:"createdAtUnix"`
	ParentID        string            `json:"parentId,omitempty"`
	Labels          map[string]string `json:"labels,omitempty"`
}

// LaunchReceipt is written as a single JSON line to stdout once ptyd is
// listening on SocketPath and the child process has started.
type LaunchReceipt struct {
	OK            bool             `json:"ok"`
	Error         string           `json:"error,omitempty"`
	PtydPID       int              `json:"ptydPid,omitempty"`
	ChildPID      int              `json:"childPid,omitempty"`
	ChildIdentity runtime.Identity `json:"childIdentity,omitempty"`
	SocketPath    string           `json:"socketPath,omitempty"`
	PIDPath       string           `json:"pidPath,omitempty"`
}

type ControllerInfo struct {
	ClientID  string `json:"clientId"`
	Label     string `json:"label,omitempty"`
	SinceUnix int64  `json:"sinceUnix"`
}

type AttentionSnapshot struct {
	Kind      string `json:"kind"`
	Layer     string `json:"layer,omitempty"`
	Source    string `json:"source"`
	SinceUnix int64  `json:"sinceUnix"`
	Message   string `json:"message,omitempty"`
}

type ProgramSnapshot struct {
	State string `json:"state"`
	Kind  string `json:"kind,omitempty"`
}

type IdentitySnapshot struct {
	Title          string `json:"title,omitempty"`
	TitleSeq       uint64 `json:"titleSeq,omitempty"`
	WarpSessionID  string `json:"warpSessionId,omitempty"`
	WarpApp        string `json:"warpApp,omitempty"`
	WarpCwd        string `json:"warpCwd,omitempty"`
	ProgramApp     string `json:"programApp,omitempty"`
	ProgramChildID string `json:"programChildId,omitempty"`
}

type ReportedCwdSnapshot struct {
	Path      string `json:"path"`
	Host      string `json:"host,omitempty"`
	Remote    bool   `json:"remote,omitempty"`
	SinceUnix int64  `json:"sinceUnix"`
}

// SideChannelState is the lightweight state summary synchronized from serve to
// ptyd memory so reattach preserves state even after the 2 MiB ring wraps.
type SideChannelState struct {
	SyncedOffset       uint64               `json:"syncedOffset"`
	UserTitle          string               `json:"userTitle,omitempty"`
	OSCTitle           string               `json:"oscTitle,omitempty"`
	Labels             map[string]string    `json:"labels,omitempty"`
	ParentID           string               `json:"parentId,omitempty"`
	Controller         *ControllerInfo      `json:"controller,omitempty"`
	ReportedCwd        *ReportedCwdSnapshot `json:"reportedCwd,omitempty"`
	Attention          *AttentionSnapshot   `json:"attention,omitempty"`
	Unread             bool                 `json:"unread,omitempty"`
	Program            *ProgramSnapshot     `json:"program,omitempty"`
	Structured         bool                 `json:"structured,omitempty"`
	Identity           IdentitySnapshot     `json:"identity,omitempty"`
	ColorSchemeReports bool                 `json:"colorSchemeReports,omitempty"`
	BracketedPaste     bool                 `json:"bracketedPaste,omitempty"`
}

type HelloReq struct {
	Version        byte             `json:"version"`
	Role           string           `json:"role"`
	MasterPID      int              `json:"masterPid"`
	MasterIdentity runtime.Identity `json:"masterIdentity"`
}

type WelcomeResp struct {
	Version          byte                      `json:"version"`
	ID               string                    `json:"id"`
	Generation       string                    `json:"generation"`
	Kind             string                    `json:"kind"`
	Cwd              string                    `json:"cwd"`
	Argv             []string                  `json:"argv"`
	ConfigID         string                    `json:"configId,omitempty"`
	CreatedAtUnix    int64                     `json:"createdAtUnix"`
	LastActiveAtUnix int64                     `json:"lastActiveAtUnix"`
	Cols             uint16                    `json:"cols"`
	Rows             uint16                    `json:"rows"`
	PtydPID          int                       `json:"ptydPid"`
	ChildPID         int                       `json:"childPid"`
	ChildIdentity    runtime.Identity          `json:"childIdentity"`
	ProgramStatus    bool                      `json:"programStatus"`
	AttentionPolicy  AttentionPolicy           `json:"attentionPolicy"`
	SubmitDelayMs    int64                     `json:"submitDelayMs,omitempty"`
	EverAttached     bool                      `json:"everAttached"`
	RingStart        uint64                    `json:"ringStart"`
	RingEnd          uint64                    `json:"ringEnd"`
	Exited           bool                      `json:"exited"`
	ExitCode         int                       `json:"exitCode,omitempty"`
	ExitedAtUnix     int64                     `json:"exitedAtUnix,omitempty"`
	SideChannel      SideChannelState          `json:"sideChannel"`
	Submissions      []ptycore.SubmissionEntry `json:"submissions,omitempty"`
}

type AttachReq struct {
	FromOffset uint64 `json:"fromOffset"`
}

type AttachAck struct {
	Start uint64 `json:"start"`
	End   uint64 `json:"end"`
}

type SnapshotReq struct {
	ReqID      uint32 `json:"reqId"`
	FromOffset uint64 `json:"fromOffset"`
	WantAppend bool   `json:"wantAppend"`
	MaxBytes   int    `json:"maxBytes,omitempty"`
}

type ResizeReq struct {
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

type InputAck struct {
	Seq     uint32 `json:"seq"`
	Written int    `json:"written"`
	Error   string `json:"error,omitempty"`
}

type SubmitReq struct {
	ReqID      uint32 `json:"reqId"`
	ID         string `json:"id"`
	Client     string `json:"client"`
	Generation string `json:"generation"`
	DelayMs    int64  `json:"delayMs,omitempty"`
	Body       []byte `json:"body"`
	Submit     []byte `json:"submit,omitempty"`
}

type SubmitResp struct {
	ReqID  uint32                   `json:"reqId"`
	Status ptycore.SubmissionStatus `json:"status"`
	Error  string                   `json:"error,omitempty"`
}

type MetaPatch struct {
	EverAttached *bool             `json:"everAttached,omitempty"`
	SideChannel  *SideChannelState `json:"sideChannel,omitempty"`
}

type ExitedEvent struct {
	ExitCode     int   `json:"exitCode"`
	ExitedAtUnix int64 `json:"exitedAtUnix"`
}

type ErrorResp struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type AckResp struct {
	OK bool `json:"ok"`
}
