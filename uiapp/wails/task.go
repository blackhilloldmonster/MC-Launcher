package wails

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// TaskProgress is emitted as task:progress.
type TaskProgress struct {
	TaskID     string `json:"taskId"`
	Kind       string `json:"kind"`
	InstanceID string `json:"instanceId"`
	Stage      string `json:"stage"`
	Done       int    `json:"done"`
	Total      int    `json:"total"`
	BytesDone  int64  `json:"bytesDone"`
	BytesTotal int64  `json:"bytesTotal"`
	Speed      string `json:"speed"`
	ETA        string `json:"eta"`
	Message    string `json:"message"`
}

// TaskResult is emitted as task:done/task:failed.
type TaskResult struct {
	TaskID     string `json:"taskId"`
	Kind       string `json:"kind"`
	InstanceID string `json:"instanceId"`
	OK         bool   `json:"ok"`
	Canceled   bool   `json:"canceled"`
	Message    string `json:"message"`
}

type taskState struct {
	id         string
	kind       string
	instanceID string
	cancel     context.CancelFunc
	lastEmit   time.Time
	progress   TaskProgress
}

// TaskManager runs async tasks, throttles progress to ~10Hz, and emits events.
type TaskManager struct {
	mu    sync.Mutex
	tasks map[string]*taskState
	seq   int
	emit  func(name string, data any)
}

// NewTaskManager creates a manager emitting through the Wails app when present.
func NewTaskManager() *TaskManager {
	return &TaskManager{
		tasks: map[string]*taskState{},
		emit: func(name string, data any) {
			if app := application.Get(); app != nil && app.Event != nil {
				app.Event.Emit(name, data)
			}
		},
	}
}

// Start runs fn in a goroutine and returns a task ID.
func (m *TaskManager) Start(kind, instanceID string, fn func(ctx context.Context, report func(TaskProgress)) error) string {
	m.mu.Lock()
	m.seq++
	id := fmt.Sprintf("task-%d-%d", time.Now().UnixNano(), m.seq)
	ctx, cancel := context.WithCancel(context.Background())
	state := &taskState{id: id, kind: kind, instanceID: instanceID, cancel: cancel}
	m.tasks[id] = state
	m.mu.Unlock()

	report := func(p TaskProgress) {
		p.TaskID = id
		p.Kind = kind
		p.InstanceID = instanceID
		m.mu.Lock()
		state.progress = p
		shouldEmit := time.Since(state.lastEmit) >= 100*time.Millisecond || (p.Total > 0 && p.Done >= p.Total)
		if shouldEmit {
			state.lastEmit = time.Now()
		}
		m.mu.Unlock()
		if shouldEmit {
			m.emit("task:progress", p)
		}
	}

	go func() {
		err := fn(ctx, report)
		result := TaskResult{TaskID: id, Kind: kind, InstanceID: instanceID, OK: err == nil, Message: ""}
		if err != nil {
			result.Canceled = ctx.Err() != nil
			if result.Canceled {
				result.Message = "已取消"
			} else {
				result.Message = err.Error()
			}
			m.emit("task:failed", result)
		} else {
			m.emit("task:done", result)
		}
		m.mu.Lock()
		delete(m.tasks, id)
		m.mu.Unlock()
	}()
	return id
}

// HasActive reports whether the instance has a running task.
func (m *TaskManager) HasActive(instanceID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, state := range m.tasks {
		if state.instanceID == instanceID {
			return true
		}
	}
	return false
}

// Cancel cancels a running task.
func (m *TaskManager) Cancel(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.tasks[id]
	if !ok {
		return fmt.Errorf("task %q not found", id)
	}
	state.cancel()
	return nil
}
