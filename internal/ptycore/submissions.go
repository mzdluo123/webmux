package ptycore

import "time"

type SubmissionState string

const (
	SubmissionReceived SubmissionState = "received"
	SubmissionWritten  SubmissionState = "written"
	SubmissionPartial  SubmissionState = "partial"
	SubmissionFailed   SubmissionState = "failed"
	SubmissionMissing  SubmissionState = "missing"
)

const (
	SubmissionRetention = 30 * time.Minute
	SubmissionLimit     = 256
)

type SubmissionStatus struct {
	ID    string          `json:"id"`
	State SubmissionState `json:"state"`
	Error string          `json:"error,omitempty"`
}

type SubmissionEntry struct {
	Status SubmissionStatus `json:"status"`
	Client string           `json:"client,omitempty"`
	AtUnix int64            `json:"atUnix"`
}

type SubmissionRecord struct {
	Status   SubmissionStatus
	Client   string
	Watchers map[string]struct{}
	At       time.Time
}

// SubmissionLog is a bounded record of recent submissions so repeated IDs are
// never written twice and clients can query outcomes across reconnects/restarts.
type SubmissionLog struct {
	records map[string]*SubmissionRecord
	order   []string
}

func (l *SubmissionLog) Get(id string, now time.Time) *SubmissionRecord {
	l.expire(now)
	return l.records[id]
}

func (l *SubmissionLog) Add(id, client string, now time.Time) *SubmissionRecord {
	l.expire(now)
	if l.records == nil {
		l.records = make(map[string]*SubmissionRecord)
	}
	for len(l.order) >= SubmissionLimit {
		delete(l.records, l.order[0])
		l.order = l.order[1:]
	}
	record := &SubmissionRecord{
		Status: SubmissionStatus{ID: id, State: SubmissionReceived},
		Client: client,
		At:     now,
	}
	l.records[id] = record
	l.order = append(l.order, id)
	return record
}

func (l *SubmissionLog) expire(now time.Time) {
	for len(l.order) > 0 {
		record := l.records[l.order[0]]
		if record != nil && now.Sub(record.At) < SubmissionRetention {
			return
		}
		delete(l.records, l.order[0])
		l.order = l.order[1:]
	}
}

func (l *SubmissionLog) ForgetWatcher(client string) {
	for _, record := range l.records {
		delete(record.Watchers, client)
	}
}

func (l *SubmissionLog) Snapshot(now time.Time) []SubmissionEntry {
	l.expire(now)
	if len(l.order) == 0 {
		return nil
	}
	out := make([]SubmissionEntry, 0, len(l.order))
	for _, id := range l.order {
		if r := l.records[id]; r != nil {
			out = append(out, SubmissionEntry{
				Status: r.Status,
				Client: r.Client,
				AtUnix: r.At.UnixMilli(),
			})
		}
	}
	return out
}

func (l *SubmissionLog) LoadSnapshot(entries []SubmissionEntry, now time.Time) {
	l.records = make(map[string]*SubmissionRecord, len(entries))
	l.order = make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Status.ID == "" {
			continue
		}
		at := time.UnixMilli(e.AtUnix)
		if now.Sub(at) >= SubmissionRetention {
			continue
		}
		if _, dup := l.records[e.Status.ID]; dup {
			continue
		}
		if len(l.order) >= SubmissionLimit {
			delete(l.records, l.order[0])
			l.order = l.order[1:]
		}
		l.records[e.Status.ID] = &SubmissionRecord{
			Status: e.Status,
			Client: e.Client,
			At:     at,
		}
		l.order = append(l.order, e.Status.ID)
	}
}
