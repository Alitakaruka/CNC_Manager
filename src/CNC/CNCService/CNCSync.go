package CNCService

import (
	"context"
	"errors"
	"io"
	"log"
	"sync"
	"time"
)

// var (
// 	ErrTransmitterClosed = errors.New("transmitter is closed")
// 	ErrCommandTooLarge   = errors.New("command exceeds maximum allowed size")
// 	ErrNilWriter         = errors.New("transmitter writer is nil")
// )

// type TransmitterSettings struct {
// 	LimitPerCommand int
// 	CurrentFree     int
// 	ByCommands      bool
// 	IsNeedcheck     bool
// }

// type Transmitter struct {
// 	writer io.WriteCloser
// 	queue  chan []byte

// 	writeMu sync.Mutex
// 	mu      sync.Mutex
// 	cond    *sync.Cond

// 	settings    TransmitterSettings
// 	currentFree int
// 	commands    []int
// 	closed      bool
// }

// func NewTransmitter(writer io.WriteCloser) *Transmitter {
// 	t := &Transmitter{
// 		writer:      writer,
// 		currentFree: 128,
// 		queue:       make(chan []byte, 256),
// 		settings: TransmitterSettings{
// 			LimitPerCommand: 128,
// 			CurrentFree:     128,
// 		},
// 	}
// 	t.cond = sync.NewCond(&t.mu)

// 	return t
// }

// func (t *Transmitter) Write(data []byte) (int, error) {
// 	if len(data) == 0 {
// 		return 0, nil
// 	}

// 	t.writeMu.Lock()
// 	defer t.writeMu.Unlock()

// 	cost, err := t.reserve(len(data))
// 	if err != nil {
// 		return 0, err
// 	}

// 	n, err := t.writer.Write(data)
// 	if err != nil {
// 		t.release(cost)
// 		return n, err
// 	}
// 	return n, nil
// }

// func (t *Transmitter) Send(data []byte) error {
// 	_, err := t.Write(data)
// 	return err
// }

// func (t *Transmitter) ACK() {
// 	t.mu.Lock()
// 	defer t.mu.Unlock()

// 	if len(t.commands) == 0 {
// 		fmt.Println("nil ack!")
// 		return
// 	}

// 	val := t.commands[0]
// 	copy(t.commands, t.commands[1:])
// 	t.commands = t.commands[:len(t.commands)-1]

// 	t.currentFree += val
// 	t.cond.Signal()
// }

// func (t *Transmitter) SetSettings(settings TransmitterSettings) {
// 	t.mu.Lock()
// 	t.settings = settings
// 	t.currentFree = settings.CurrentFree
// 	t.commands = t.commands[:0]
// 	t.cond.Broadcast()
// 	t.mu.Unlock()
// }

// func (t *Transmitter) Close() error {
// 	t.mu.Lock()
// 	if t.closed {
// 		t.mu.Unlock()
// 		return nil
// 	}
// 	t.closed = true
// 	t.cond.Broadcast()
// 	t.mu.Unlock()

// 	if t.writer != nil {
// 		return t.writer.Close()
// 	}
// 	return nil
// }

// func (t *Transmitter) reserve(size int) (int, error) {
// 	t.mu.Lock()
// 	defer t.mu.Unlock()

// 	for {
// 		if t.closed {
// 			return 0, ErrTransmitterClosed
// 		}
// 		if t.writer == nil {
// 			return 0, ErrNilWriter
// 		}
// 		if !t.settings.IsNeedcheck {
// 			return 0, nil
// 		}
// 		if t.settings.LimitPerCommand > 0 && size > t.settings.LimitPerCommand {
// 			return 0, ErrCommandTooLarge
// 		}

// 		cost := size
// 		if t.settings.ByCommands {
// 			cost = 1
// 		}
// 		if t.currentFree >= cost {
// 			t.currentFree -= cost
// 			t.commands = append(t.commands, cost)
// 			return cost, nil
// 		}
// 		t.cond.Wait()
// 	}
// }

// func (t *Transmitter) release(cost int) {
// 	if cost == 0 {
// 		return
// 	}
// 	t.mu.Lock()
// 	defer t.mu.Unlock()

// 	if len(t.commands) > 0 {
// 		t.commands = t.commands[:len(t.commands)-1]
// 		t.currentFree += cost
// 		t.cond.Signal()
// 	}
// }

// //////////////////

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

type Transmitter struct {
	ctx           context.Context
	close         context.CancelFunc
	once          sync.Once
	writer        io.WriteCloser
	queueCommands chan struct {
		cmd []byte
		req chan error
	}
	tokens        chan struct{}
	writeCommands chan int
	settings      TransmitterSettings
}

func NewTransmitter(writer io.WriteCloser, settings TransmitterSettings) *Transmitter {
	ctx, c := context.WithCancel(context.Background())
	t := &Transmitter{
		ctx:           ctx,
		close:         c,
		writer:        writer,
		tokens:        make(chan struct{}, settings.FreeSpace),
		writeCommands: make(chan int, settings.FreeSpace),
		queueCommands: make(chan struct {
			cmd []byte
			req chan error
		}, settings.FreeSpace),
		settings: settings,
	}
	t.freeTokens(settings.FreeSpace)
	go t.run()
	return t
}

func (t *Transmitter) DeleteTransmittor() {
	t.once.Do(func() {
		t.close()
		close(t.queueCommands)
		close(t.tokens)
		close(t.writeCommands)

	})
}

func (t *Transmitter) run() {
	go func() {
		for {
			time.Sleep(time.Second)
		}
	}()
	for cmd := range t.queueCommands {
		// fmt.Printf("cmd: %v\n", string(cmd.cmd))
		t.write(cmd)
	}
}

func (t *Transmitter) write(request struct {
	cmd []byte
	req chan error
}) {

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
		return errors.New("commands is too large")
	}
	ch := make(chan error)

	t.queueCommands <- struct {
		cmd []byte
		req chan error
	}{
		cmd: msg,
		req: ch,
	}
	return <-ch
}

func (t *Transmitter) waitTokens(c int) {
	counter := 0
	for counter < c {
		<-t.tokens
		counter++
	}
}

func (t *Transmitter) freeTokens(c int) {
	counter := 0
	for counter < c {
		select {
		case t.tokens <- struct{}{}:
		case <-t.ctx.Done():
			return
		default:
			log.Println("null ACK!")
		}
		counter++
	}
}

func (t *Transmitter) ACK() {
	select {
	case tokens := <-t.writeCommands:

		for i := 0; i < tokens; i++ {
			select {
			case t.tokens <- struct{}{}:
			case <-t.ctx.Done():
				return
			default:
				log.Println("null ACK!")
			}
		}
	default:

	}
}

func (t *Transmitter) resetTokens(size int) {
	newTokens := make(chan struct{}, size)

	for i := 0; i < size; i++ {
		newTokens <- struct{}{}
	}

	t.tokens = newTokens
}

func (t *Transmitter) getSize(cmd []byte) int {
	if t.settings.ByCommands {
		return 1
	}
	return len(cmd)
}
