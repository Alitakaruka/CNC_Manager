package Connectors

import (
	"context"
	"io"
	"sync"
)

type CNCConnector interface {
	Connect() error
	Reconnect() error
	ReadWithContext(ctx context.Context) []byte
	io.ReadWriteCloser
	WaitClosed() chan struct{}
}

// trackCloser оборачивает io.ReadWriteCloser и сигнализирует через канал о закрытии
type trackCloser struct {
	io.ReadWriteCloser
	closed chan struct{} // сигнал закрытия
	once   sync.Once     // чтобы закрытие сработало только один раз
	// isClosed bool
	Rmu sync.RWMutex
	Wmu sync.RWMutex
}

func (t *trackCloser) InitTracker(rwc io.ReadWriteCloser) {
	t.closed = make(chan struct{})
	t.ReadWriteCloser = rwc
}

// Read проксирует Read
func (t *trackCloser) Read(p []byte) (int, error) {
	t.Rmu.Lock()
	n, err := t.ReadWriteCloser.Read(p)
	// fmt.Printf("p: %v\n", string(p))
	t.Rmu.Unlock()
	return n, err
}

// Write проксирует Write
func (t *trackCloser) Write(p []byte) (int, error) {
	t.Wmu.Lock()
	n, err := t.ReadWriteCloser.Write(p)
	t.Wmu.Unlock()
	return n, err
}

func (t *trackCloser) Close() error {
	var err error
	if t.ReadWriteCloser != nil {
		err = t.ReadWriteCloser.Close()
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
