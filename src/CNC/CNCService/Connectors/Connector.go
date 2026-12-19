package Connectors

import (
	"context"
	"io"
	"sync"
)

type CNCConnector interface {
	Connect() error
	Reconnect() error
	ReadWithContext(ctx context.Context, onData func([]byte) bool) error
	io.ReadWriteCloser
	WaitClosed() chan struct{}
}

type trackCloser struct {
	io.ReadWriteCloser
	closed chan struct{}
	once   sync.Once
	Rmu    sync.RWMutex
	Wmu    sync.RWMutex
}

func (t *trackCloser) InitTracker(rwc io.ReadWriteCloser) {
	t.once = sync.Once{}
	t.closed = make(chan struct{})
	t.ReadWriteCloser = rwc
}

func (t *trackCloser) Read(p []byte) (int, error) {
	t.Rmu.Lock()
	n, err := t.ReadWriteCloser.Read(p)
	t.Rmu.Unlock()
	return n, err
}

func (t *trackCloser) Write(p []byte) (int, error) {
	t.Wmu.Lock()
	n, err := t.ReadWriteCloser.Write(p)
	t.Wmu.Unlock()
	return n, err
}

func (t *trackCloser) Close() error {
	if t.ReadWriteCloser != nil {
		err := t.ReadWriteCloser.Close()
		t.once.Do(func() {
			close(t.closed)
		})
		return err
	}
	return nil
}

func (t *trackCloser) WaitClosed() chan struct{} {
	return t.closed
}
