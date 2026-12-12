package CNCService

import "sync"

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

func (p *Pause) Wait() {
	p.mu.Lock()
	defer p.mu.Unlock()

	for p.paused {
		p.cond.Wait()
	}
}
