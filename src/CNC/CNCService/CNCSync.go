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
	t.once.Do(func() {
		t.close()
		close(t.queueCommands)
		close(t.tokens)
		close(t.writeCommands)
	})
}

func (t *Transmitter) run() {
	for cmd := range t.queueCommands {
		t.write(cmd)
	}
}

func (t *Transmitter) write(request transmitRequest) {
	size := t.getSize(request.cmd)
	t.waitTokens(size)
	_, err := t.writer.Write(request.cmd)
	if err != nil {
		t.freeTokens(size)
	} else {
		t.writeCommands <- size
	}
	request.req <- err
}

func (t *Transmitter) Send(msg []byte) error {
	if len(msg) == 0 {
		return nil
	}
	if len(msg) > t.settings.LimitPerCommand {
		return ErrCommandTooLarge
	}

	ch := make(chan error)
	t.queueCommands <- transmitRequest{
		cmd: msg,
		req: ch,
	}
	return <-ch
}

func (t *Transmitter) waitTokens(count int) {
	for i := 0; i < count; i++ {
		<-t.tokens
	}
}

func (t *Transmitter) freeTokens(count int) {
	for i := 0; i < count; i++ {
		select {
		case <-t.ctx.Done():
			return
		default:
		}
		select {
		case t.tokens <- struct{}{}:
		default:
			log.Println("null ACK!")
		}
	}
}

func (t *Transmitter) ACK() {
	select {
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
