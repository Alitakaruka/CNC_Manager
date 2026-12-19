package CNCService

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type mockWriteCloser struct {
	mu      sync.Mutex
	writes  [][]byte
	err     error
	blockCh chan struct{}
	onWrite func([]byte) (int, error)
}

func (m *mockWriteCloser) Write(p []byte) (int, error) {
	if m.onWrite != nil {
		return m.onWrite(p)
	}
	if m.blockCh != nil {
		<-m.blockCh
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return 0, m.err
	}
	cp := append([]byte(nil), p...)
	m.writes = append(m.writes, cp)
	return len(p), nil
}

func (m *mockWriteCloser) Close() error {
	return nil
}

func TestTransmitterSendAndACK(t *testing.T) {
	w := &mockWriteCloser{}
	tr := NewTransmitter(w, TransmitterSettings{
		LimitPerCommand: 16,
		FreeSpace:       2,
		ByCommands:      true,
	})
	defer tr.DeleteTransmitter()

	if err := tr.Send([]byte("G0 X1\n")); err != nil {
		t.Fatalf("unexpected error on 1st send: %v", err)
	}
	if err := tr.Send([]byte("G0 X2\n")); err != nil {
		t.Fatalf("unexpected error on 2nd send: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- tr.Send([]byte("G0 X3\n"))
	}()

	select {
	case err := <-done:
		t.Fatalf("3rd send should block until ACK, got %v", err)
	case <-time.After(30 * time.Millisecond):
	}

	tr.ACK()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected error on 3rd send after ACK: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("3rd send did not unblock after ACK")
	}
}

func TestTransmitterDeleteUnblocksWaitingSendAndSkipsWrite(t *testing.T) {
	var writeCount atomic.Int32
	w := &mockWriteCloser{
		onWrite: func(p []byte) (int, error) {
			writeCount.Add(1)
			return len(p), nil
		},
	}
	tr := NewTransmitter(w, TransmitterSettings{
		LimitPerCommand: 16,
		FreeSpace:       1,
		ByCommands:      true,
	})

	// Consume the only available token.
	if err := tr.Send([]byte("G1\n")); err != nil {
		t.Fatalf("1st send failed: %v", err)
	}

	// Queue several sends that will block in waitTokens and on queueCommands.
	const waiters = 5
	errs := make(chan error, waiters)
	for i := 0; i < waiters; i++ {
		go func() {
			errs <- tr.Send([]byte("G2\n"))
		}()
	}

	time.Sleep(20 * time.Millisecond)
	tr.DeleteTransmitter()
	tr.DeleteTransmitter() // idempotent

	for i := 0; i < waiters; i++ {
		select {
		case err := <-errs:
			if !errors.Is(err, ErrTransmitterClosed) {
				t.Fatalf("expected ErrTransmitterClosed, got %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("blocked Send did not unblock on DeleteTransmitter")
		}
	}

	if got := writeCount.Load(); got != 1 {
		t.Fatalf("expected only 1 write before close, got %d", got)
	}

	// Send after close should return ErrTransmitterClosed without panicking.
	if err := tr.Send([]byte("G3\n")); !errors.Is(err, ErrTransmitterClosed) {
		t.Fatalf("expected ErrTransmitterClosed after close, got %v", err)
	}
	// ACK after close should be a safe no-op.
	tr.ACK()
}

func TestTransmitterDeleteWhileWriteBlocked(t *testing.T) {
	blockCh := make(chan struct{})
	started := make(chan struct{})
	w := &mockWriteCloser{
		onWrite: func(p []byte) (int, error) {
			close(started)
			<-blockCh
			return 0, errors.New("connection closed")
		},
	}
	tr := NewTransmitter(w, TransmitterSettings{
		LimitPerCommand: 16,
		FreeSpace:       4,
		ByCommands:      true,
	})

	sendErr := make(chan error, 1)
	go func() {
		sendErr <- tr.Send([]byte("G28\n"))
	}()

	<-started
	tr.DeleteTransmitter()

	select {
	case err := <-sendErr:
		if !errors.Is(err, ErrTransmitterClosed) {
			t.Fatalf("expected ErrTransmitterClosed, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Send did not return after DeleteTransmitter while Write was blocked")
	}

	// Release the blocked Write; run() should exit without blocking on request.req.
	close(blockCh)
}

func TestTransmitterNilSafety(t *testing.T) {
	var nilTr *Transmitter
	nilTr.DeleteTransmitter()
	nilTr.ACK()
	if err := nilTr.Send([]byte("G0\n")); !errors.Is(err, ErrTransmitterClosed) {
		t.Fatalf("expected ErrTransmitterClosed on nil Transmitter, got %v", err)
	}

	tr := NewTransmitter(nil, TransmitterSettings{
		LimitPerCommand: 16,
		FreeSpace:       4,
		ByCommands:      true,
	})
	defer tr.DeleteTransmitter()
	if err := tr.Send([]byte("G0\n")); !errors.Is(err, ErrNilWriter) {
		t.Fatalf("expected ErrNilWriter, got %v", err)
	}
}

func TestTransmitterConcurrentCloseStress(t *testing.T) {
	for iter := 0; iter < 50; iter++ {
		w := &mockWriteCloser{}
		tr := NewTransmitter(w, TransmitterSettings{
			LimitPerCommand: 32,
			FreeSpace:       8,
			ByCommands:      iter%2 == 0,
		})

		var wg sync.WaitGroup
		stop := make(chan struct{})

		for i := 0; i < 6; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					select {
					case <-stop:
						return
					default:
						_ = tr.Send([]byte("G1 X1\n"))
					}
				}
			}()
		}

		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					select {
					case <-stop:
						return
					default:
						tr.ACK()
					}
				}
			}()
		}

		time.Sleep(2 * time.Millisecond)

		var closeWG sync.WaitGroup
		for i := 0; i < 4; i++ {
			closeWG.Add(1)
			go func() {
				defer closeWG.Done()
				tr.DeleteTransmitter()
			}()
		}
		closeWG.Wait()
		close(stop)
		wg.Wait()
	}
}
