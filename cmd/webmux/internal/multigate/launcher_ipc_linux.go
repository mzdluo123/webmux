//go:build linux

package multigate

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"syscall"
	"time"
)

type User struct {
	UID  uint32
	GID  uint32
	Name string
}
type LaunchRequest struct {
	Version     int    `json:"v"`
	Op          string `json:"op"`
	Mode        string `json:"mode,omitempty"`
	Username    string `json:"username"`
	Password    string `json:"password,omitempty"`
	RemoteAddr  string `json:"remote_addr,omitempty"`
	UID         uint32 `json:"uid,omitempty"`
	Generation  string `json:"generation,omitempty"`
	ExpectedUID uint32 `json:"expected_uid,omitempty"`
	ExpectedGID uint32 `json:"expected_gid,omitempty"`
}
type LaunchReply struct {
	OK           bool   `json:"ok"`
	Error        string `json:"error,omitempty"`
	UID          uint32 `json:"uid,omitempty"`
	GID          uint32 `json:"gid,omitempty"`
	Username     string `json:"username,omitempty"`
	WorkerSocket string `json:"worker_socket,omitempty"`
	Generation   string `json:"generation,omitempty"`
}
type Launcher interface {
	Call(context.Context, LaunchRequest) (LaunchReply, error)
}
type LocalLauncher struct{ Socket string }

var errIPC = errors.New("launcher unavailable")

func unixDial(ctx context.Context, socket string, peerUID uint32) (net.Conn, error) {
	d := net.Dialer{Timeout: 2 * time.Second}
	c, err := d.DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, errIPC
	}
	uc, ok := c.(*net.UnixConn)
	if !ok {
		_ = c.Close()
		return nil, errIPC
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		_ = c.Close()
		return nil, errIPC
	}
	var cred *syscall.Ucred
	var ctlErr error
	err = raw.Control(func(fd uintptr) {
		cred, ctlErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	if err != nil || ctlErr != nil || cred == nil || cred.Uid != peerUID {
		_ = c.Close()
		return nil, errIPC
	}
	return c, nil
}

func (l LocalLauncher) Call(ctx context.Context, q LaunchRequest) (LaunchReply, error) {
	var v LaunchReply
	c, err := unixDial(ctx, l.Socket, 0)
	if err != nil {
		return v, err
	}
	defer func() { _ = c.Close() }()
	duration := 8 * time.Second
	switch q.Op {
	case "login":
		duration = 40 * time.Second
	case "stop":
		duration = 15 * time.Second
	}
	end := time.Now().Add(duration)
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(end) {
		end = deadline
	}
	if c.SetDeadline(end) != nil {
		return v, errIPC
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	q.Version = 1
	if json.NewEncoder(c).Encode(q) != nil {
		return v, errIPC
	}
	line, err := bufio.NewReader(io.LimitReader(c, 8193)).ReadBytes('\n')
	if err != nil || len(line) > 8192 || json.Unmarshal(line, &v) != nil {
		return LaunchReply{}, errIPC
	}
	return v, nil
}
