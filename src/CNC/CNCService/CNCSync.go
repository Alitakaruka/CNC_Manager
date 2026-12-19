package CNCService

import (
	"context"
	"errors"
	"io"
	"log"
	"sync"
)

var (
	ErrTransmitterClosed = errors.New("transmitter is closed")
	ErrCommandTooLarge   = errors.New("command exceeds maximum allowed size")
	ErrNilWriter         = errors.New("transmitter writer is nil")
)

type TransmitterSettings struct {
	LimitPerCommand int
	FreeSpace       int
	ByCommands      bool
}

type transmitRequest struct {
	cmd []byte
	req chan error
}

type Transmitter struct {
	ctx           context.Context
	close         context.CancelFunc
	once          sync.Once
	writer        io.WriteCloser
	queueCommands chan transmitRequest
	tokens        chan struct{}
	writeCommands chan int
	settings      TransmitterSettings
}

func NewTransmitter(writer io.WriteCloser, settings TransmitterSettings) *Transmitter {
	if settings.FreeSpace < 0 {
		settings.FreeSpace = 0
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := &Transmitter{
		ctx:           ctx,
		close:         cancel,
		writer:        writer,
		tokens:        make(chan struct{}, settings.FreeSpace),
		writeCommands: make(chan int, settings.FreeSpace),
		queueCommands: make(chan transmitRequest, settings.FreeSpace),
		settings:      settings,
	}
	t.freeTokens(settings.FreeSpace)
	go t.run()
	return t
}

func (t *Transmitter) DeleteTransmitter() {
	if t == nil {
		return
	}
	t.once.Do(func() {
		t.close()
	})
}

func (t *Transmitter) run() {
	for {
		select {
		case <-t.ctx.Done():
			return
		default:
		}

		select {
		case <-t.ctx.Done():
			return
		case cmd := <-t.queueCommands:
			t.write(cmd)
		}
	}
}

func (t *Transmitter) write(request transmitRequest) {
	if t.writer == nil {
		request.req <- ErrNilWriter
		return
	}

	size := t.getSize(request.cmd)
	if !t.waitTokens(size) {
		request.req <- ErrTransmitterClosed
		return
	}

	select {
	case <-t.ctx.Done():
		request.req <- ErrTransmitterClosed
		return
	default:
	}

	_, err := t.writer.Write(request.cmd)
	if err != nil {
		t.freeTokens(size)
	} else {
		select {
		case t.writeCommands <- size:
		case <-t.ctx.Done():
		}
	}
	request.req <- err
}

func (t *Transmitter) Send(msg []byte) error {
	if t == nil {
		return ErrTransmitterClosed
	}
	if len(msg) == 0 {
		return nil
	}
	if t.writer == nil {
		return ErrNilWriter
	}
	if len(msg) > t.settings.LimitPerCommand {
		return ErrCommandTooLarge
	}

	select {
	case <-t.ctx.Done():
		return ErrTransmitterClosed
	default:
	}

	ch := make(chan error, 1)
	req := transmitRequest{
		cmd: msg,
		req: ch,
	}

	select {
	case <-t.ctx.Done():
		return ErrTransmitterClosed
	case t.queueCommands <- req:
	}

	select {
	case err := <-ch:
		return err
	case <-t.ctx.Done():
		select {
		case err := <-ch:
			return err
		default:
			return ErrTransmitterClosed
		}
	}
}

func (t *Transmitter) waitTokens(count int) bool {
	for i := 0; i < count; i++ {
		select {
		case <-t.ctx.Done():
			return false
		default:
		}
		select {
		case <-t.ctx.Done():
			return false
		case <-t.tokens:
		}
	}
	return true
}

func (t *Transmitter) freeTokens(count int) {
	for i := 0; i < count; i++ {
		select {
		case <-t.ctx.Done():
			return
		case t.tokens <- struct{}{}:
		default:
			log.Println("null ACK!")
		}
	}
}

func (t *Transmitter) ACK() {
	if t == nil {
		return
	}
	select {
	case <-t.ctx.Done():
		return
	default:
	}
	select {
	case <-t.ctx.Done():
		return
	case tokens := <-t.writeCommands:
		t.freeTokens(tokens)
	default:
	}
}

func (t *Transmitter) getSize(cmd []byte) int {
	if t.settings.ByCommands {
		return 1
	}
	return len(cmd)
}
