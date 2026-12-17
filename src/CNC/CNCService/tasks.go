package CNCService

import (
	"context"
	"sync"
)

type Task struct {
	ctx      context.Context
	cancel   context.CancelFunc
	stoped   bool
	finished bool
	endOnce  sync.Once
	pause    *Pause
	Progress float32
	File     []byte
	charges  chan struct {
		Paused   bool
		Stoped   bool
		Progress float32
	}
}

func NewTask(file []byte) *Task {
	ctx, cancel := context.WithCancel(context.Background())
	t := Task{ctx: ctx, cancel: cancel, File: file, pause: NewPause(), charges: make(chan struct {
		Paused   bool
		Stoped   bool
		Progress float32
	}, 1)}
	return &t
}

func (T *Task) Context() context.Context {
	return T.ctx
}

func (T *Task) Finish() {
	T.endOnce.Do(func() {
		T.finished = true
		T.cancel()
		close(T.charges)
	})
}

func (T *Task) IsFinished() bool {
	return T.finished || T.IsCancel()
}

func (T *Task) ChargeProgress(progress float32) {
	T.Progress = progress
}

func (T *Task) Pause() {
	T.pause.Pause()
	T.charge()
}

func (T *Task) Resume() {
	T.pause.Resume()
	T.charge()
}

func (T *Task) IsPaused() bool {
	return T.pause.IsPaused()
}

func (T *Task) IsCancel() bool {
	select {
	case <-T.ctx.Done():
		return true
	default:
		return false
	}
}

func (T *Task) Stop() {
	T.Resume()
	T.cancel()
	T.stoped = true
	T.charge()
}

func (T *Task) Wait() {
	T.pause.Wait()
}

func (T *Task) GetCharge() (struct {
	Paused   bool
	Stoped   bool
	Progress float32
}, bool) {
	charge, ok := <-T.charges
	return charge, ok
}

func (T *Task) charge() {
	if T.finished {
		return
	}
	select {
	case T.charges <- struct {
		Paused   bool
		Stoped   bool
		Progress float32
	}{Paused: T.pause.paused, Progress: T.Progress, Stoped: T.stoped}:
	default:
	}
}

func (T *Task) SetProgress(progress float32) {
	if progress > 100.0 {
		return
	}
	T.Progress = progress
	T.charge()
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
