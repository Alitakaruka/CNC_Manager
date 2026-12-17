package CNCService

import (
	"context"
	"time"
)

type WatchDog struct {
	ttl       int64
	stop      context.CancelFunc
	timer     *time.Timer
	isStopped chan struct{}
}

func NewWatchDog(seconds int64, killFunc func()) *WatchDog {
	wd := &WatchDog{
		ttl:       seconds,
		isStopped: make(chan struct{}),
	}

	ctx, cancel := context.WithCancel(context.Background())
	wd.stop = cancel
	wd.timer = time.NewTimer(time.Second * time.Duration(seconds))

	go func() {
		for {
			select {
			case <-wd.timer.C:
				close(wd.isStopped)
				if killFunc != nil {
					killFunc()
				}
				return
			case <-ctx.Done():
				close(wd.isStopped)
				if !wd.timer.Stop() {
					select {
					case <-wd.timer.C:
					default:
					}
					wd.timer.Stop()
				}
				return
			}
		}
	}()

	return wd
}

func (wd *WatchDog) Wait() chan struct{} {
	return wd.isStopped
}

func (wd *WatchDog) Alive() {
	if wd == nil {
		return
	}
	wd.timer.Reset(time.Second * time.Duration(wd.ttl))
}

func (wd *WatchDog) Close() {
	if wd == nil {
		return
	}
	wd.Alive()
	if wd.stop != nil {
		wd.stop()
	}
}
