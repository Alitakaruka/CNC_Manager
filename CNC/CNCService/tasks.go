package CNCService

import (
	"context"
	"log"
	"strings"
	"sync"
)

type Task struct {
	ctx      context.Context
	cancel   context.CancelFunc
	file     []byte
	mu       sync.Mutex
	cond     *sync.Cond
	pause    bool
	Progress float32
}

func NewTask(file []byte) *Task {
	ctx, cancel := context.WithCancel(context.Background())
	task := Task{file: file, ctx: ctx, cancel: cancel}
	task.cond = sync.NewCond(&task.mu)
	return &task
}

func (T *Task) Start(messageFunc func(msg []byte) error) chan struct{} {

	data := strings.Split(string(T.file), "\n")
	MaxCommands := len(data)
	charge := make(chan struct{}, MaxCommands)
	CurrentCommands := 0

	go func() {
		defer close(charge)
		for _, Data := range data {

			T.mu.Lock()
			for T.pause {
				T.cond.Wait()
			}

			select {
			case <-T.ctx.Done():
				T.mu.Unlock()
				return

			default:
			}
			T.mu.Unlock()

			res := DeleteComments_GCode(Data)
			if res == "" || res == EndOfData {
				continue
			}
			err := messageFunc([]byte(res + EndOfData))

			if err != nil {
				log.Println(err)
			}
			CurrentCommands++
			T.mu.Lock()
			T.Progress = (float32(CurrentCommands) / float32(MaxCommands)) * 100
			T.mu.Unlock()
			charge <- struct{}{}
		}
		T.cancel()
	}()
	return charge
}

func (T *Task) GetProgress() float32 {
	T.mu.Lock()
	defer T.mu.Unlock()

	return T.Progress
}

func (T *Task) IsExecuted() bool {
	select {
	case <-T.ctx.Done():
		return true
	default:
		return false
	}
}

func (T *Task) GetState() (isPause, done bool, progress float32) {
	T.mu.Lock()
	isPause = T.pause
	select {
	case <-T.ctx.Done():
		done = true
	default:
		done = false
	}
	progress = T.Progress
	T.mu.Unlock()
	return
}

func (T *Task) Pause() {
	T.mu.Lock()
	defer T.mu.Unlock()

	T.pause = true
}


func (T *Task) Resume() {
	T.mu.Lock()
	defer T.mu.Unlock()

	T.pause = false
	T.cond.Broadcast()
}

func (T *Task) Stop() {
	T.cancel()

	T.mu.Lock()
	T.pause = false
	T.cond.Broadcast()
	T.mu.Unlock()
}
