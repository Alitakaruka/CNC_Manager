package CNCService

import (
	"context"
	"sync"
)

type TaskState struct {
	Paused   bool
	Stopped  bool
	Progress float32
}

type Task struct {
	ctx      context.Context
	cancel   context.CancelFunc
	stopped  bool
	finished bool
	endOnce  sync.Once
	pause    *Pause
	Progress float32
	File     []byte
	changes  chan TaskState
}

func NewTask(file []byte) *Task {
	ctx, cancel := context.WithCancel(context.Background())
	return &Task{
		ctx:     ctx,
		cancel:  cancel,
		File:    file,
		pause:   NewPause(),
		changes: make(chan TaskState, 1),
	}
}

func (t *Task) Context() context.Context {
	return t.ctx
}

func (t *Task) Finish() {
	t.endOnce.Do(func() {
		t.finished = true
		t.cancel()
		close(t.changes)
	})
}

func (t *Task) IsFinished() bool {
	return t.finished || t.IsCancel()
}

func (t *Task) Pause() {
	t.pause.Pause()
	t.notifyChange()
}

func (t *Task) Resume() {
	t.pause.Resume()
	t.notifyChange()
}

func (t *Task) IsPaused() bool {
	return t.pause.IsPaused()
}

func (t *Task) IsCancel() bool {
	select {
	case <-t.ctx.Done():
		return true
	default:
		return false
	}
}

func (t *Task) Stop() {
	t.Resume()
	t.cancel()
	t.stopped = true
	t.notifyChange()
}

func (t *Task) Wait() {
	t.pause.Wait()
}

func (t *Task) GetChange() (TaskState, bool) {
	change, ok := <-t.changes
	return change, ok
}

func (t *Task) notifyChange() {
	if t.finished {
		return
	}
	select {
	case t.changes <- TaskState{
		Paused:   t.pause.IsPaused(),
		Progress: t.Progress,
		Stopped:  t.stopped,
	}:
	default:
	}
}

func (t *Task) SetProgress(progress float32) {
	if progress > 100.0 {
		return
	}
	t.Progress = progress
	t.notifyChange()
}

type Pause struct {
	mu     sync.Mutex
	cond   *sync.Cond
	paused bool
}

func NewPause() *Pause {
	p := &Pause{}
	p.cond = sync.NewCond(&p.mu)
	return p
}

func (p *Pause) Pause() {
	p.mu.Lock()
	p.paused = true
	p.mu.Unlock()
}

func (p *Pause) Resume() {
	p.mu.Lock()
	p.paused = false
	p.cond.Broadcast()
	p.mu.Unlock()
}

func (p *Pause) IsPaused() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.paused
}

func (p *Pause) Wait() {
	p.mu.Lock()
	defer p.mu.Unlock()

	for p.paused {
		p.cond.Wait()
	}
}
