package CNCService

import (
	"sync"
)

type Transmitter struct {
	CurrentFreeBytes int
	MaxBytes         int
	mutex            sync.Mutex
	cond             *sync.Cond
	byCommands       bool
	Commands         []int
}

func (T *Transmitter) Trainsmit(bytes int) {
	T.mutex.Lock()
	T.CurrentFreeBytes -= bytes
	T.Commands = append(T.Commands, bytes)
	T.mutex.Unlock()
}

func (T *Transmitter) ByCommands() bool {
	return T.byCommands
}

func (T *Transmitter) Lock() {
	T.mutex.Lock()
}

func (T *Transmitter) Unlock() {
	T.mutex.Unlock()
}

func (T *Transmitter) ACK() {
	if len(T.Commands) == 0 {
		return
	}
	// fmt.Printf("T.CurrentFreeBytes: %v\n", T.CurrentFreeBytes)
	T.mutex.Lock()
	// fmt.Println("ACK")
	val := T.Commands[0]
	T.CurrentFreeBytes += val
	T.Commands = T.Commands[1:]
	T.cond.Signal()
	T.mutex.Unlock()
}

func (T *Transmitter) SetLimits(MaxBytes, CurrentFreeBytes int, byCommands bool) {
	T.mutex.Lock()
	T.byCommands = true
	T.MaxBytes = MaxBytes
	T.CurrentFreeBytes = CurrentFreeBytes
	T.mutex.Unlock()
}

func (transmitter *Transmitter) Wait(bytes int) bool {
	if bytes > transmitter.MaxBytes {
		return false
	}
	transmitter.mutex.Lock()
	for transmitter.CurrentFreeBytes < bytes {
		transmitter.cond.Wait()
	}
	transmitter.mutex.Unlock()
	return true
}

func NewTransmitter() *Transmitter {
	transmitter := &Transmitter{MaxBytes: 128, CurrentFreeBytes: 128}
	transmitter.cond = sync.NewCond(&transmitter.mutex)
	transmitter.Commands = make([]int, 0)
	return transmitter
}

type FileTransmitter struct {
	// Transmitter *Transmitter
	fileData []byte
}

func (F *FileTransmitter) SetNewData(data []byte) {
	copy(F.fileData, data)
}

func (F *FileTransmitter) GetNewPage(pageLength, offset int) []byte {
	End := offset + pageLength
	if End == len(F.fileData) {
		End = len(F.fileData)
	}
	data := F.fileData[offset:End]
	return data
}

// type TimeoutReader struct {
// 	reader  io.Reader
// 	TimeOut time.Duration
// 	buffer  []byte
// }

// func NewTimeoutReader(r io.Reader, timeout time.Duration) *TimeoutReader {
// 	return &TimeoutReader{reader: r, TimeOut: timeout}
// }

// func (PR *TimeoutReader) ReadBytes() []byte {
// 	readBuf := make([]byte, 256)
// 	PR.buffer = PR.buffer[:0]

// 	timer := time.NewTimer(PR.TimeOut)
// 	defer timer.Stop()

// 	for {
// 		select {
// 		case <-timer.C:
// 			return PR.buffer
// 		default:
// 			n, err := PR.reader.Read(readBuf)
// 			if err != nil {
// 				return PR.buffer
// 			}

// 			if n > 0 {
// 				PR.buffer = append(PR.buffer, readBuf[:n]...)

// 				if !timer.Stop() {
// 					<-timer.C // clear chan
// 				}
// 				timer.Reset(PR.TimeOut)
// 			}
// 		}
// 	}
// }

// func (PR *TimeoutReader) Read() string {
// 	readBuf := make([]byte, 1024)
// 	PR.buffer = PR.buffer[:0]
// 	for {
// 		timer := time.NewTimer(PR.TimeOut)
// 		n, err := PR.readWithTimeout(readBuf, timer)
// 		timer.Stop()
// 		if err != nil {
// 			log.Println(err)
// 			return string(PR.buffer)
// 		}
// 		if n > 0 {
// 			PR.buffer = append(PR.buffer, readBuf[:n]...)
// 			continue
// 		}
// 		return string(PR.buffer)
// 	}
// }

// func (PR *TimeoutReader) readWithTimeout(buf []byte, timer *time.Timer) (int, error) {
// 	done := make(chan struct {
// 		n   int
// 		err error
// 	})

// 	go func() {
// 		n, err := PR.reader.Read(buf)
// 		done <- struct {
// 			n   int
// 			err error
// 		}{n, err}
// 	}()

// 	select {
// 	case result := <-done:
// 		return result.n, result.err
// 	case <-timer.C:
// 		return 0, nil // timeout
// 	}
// }

// // type CNCBuffer
