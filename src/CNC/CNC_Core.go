package CNC

import (
	"CNCManager/src/CNC/CNCService"
	gcode "CNCManager/src/CNC/CNCService/Commands"
	"CNCManager/src/CNC/CNCService/Connectors"
	threedprinters "CNCManager/src/CNC/ThreeDPrinters"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	BaseTimeout        = 11
	initDeviceTimeout  = 5 * time.Second
	initProbeDelay     = 300 * time.Millisecond
	initRetryDelay     = 2 * time.Second
	maxInitBufferBytes = 16 * 1024
)

type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

type CNCCore struct {
	dto CNCService.CNC_DTO
	_   noCopy

	once sync.Once

	ReceiveBuffer chan byte
	commands      chan string

	handles     CNCService.Handles
	currentTask *CNCService.Task
	mutex       sync.RWMutex
	deviceName  atomic.Value
	watchDog    *CNCService.WatchDog
	Transmitter *CNCService.Transmitter
	Connection  Connectors.CNCConnector

	LogFile *os.File `json:"-"`

	IsChange  chan struct{}
	IsClose   chan struct{}
	IsTaskEnd chan struct{}
	Logs      chan CNCService.Log
}

func NewCNCCore() *CNCCore {
	core := CNCCore{
		IsChange:      make(chan struct{}, 1),
		ReceiveBuffer: make(chan byte, 2048),
		Logs:          make(chan CNCService.Log, 512),
		IsClose:       make(chan struct{}, 1),
		IsTaskEnd:     make(chan struct{}),
		commands:      make(chan string, 100),
	}
	return &core
}

func (cnc *CNCCore) StartTask(file []byte) error {
	if cnc.currentTask == nil || cnc.currentTask.IsCancel() {
		cnc.currentTask = CNCService.NewTask(file)
	} else if !cnc.currentTask.IsCancel() {
		return errors.New("task already exists")
	}

	setExecuting := func(executing bool) {
		cnc.mutex.Lock()
		cnc.dto.Flags.IsExecutingTask = executing
		cnc.mutex.Unlock()
	}

	go func() {
		setExecuting(true)
		cnc.handles.ExecuteTask(cnc.currentTask)
		cnc.currentTask.Finish()
		setExecuting(false)
	}()

	go func() {
		for {
			state, ok := cnc.currentTask.GetChange()
			if !ok {
				break
			}
			cnc.mutex.Lock()
			cnc.dto.Progress = state.Progress
			cnc.dto.Flags.Pause = state.Paused
			cnc.dto.Flags.IsStoppedTask = state.Stopped
			cnc.mutex.Unlock()
			cnc.ModifyChange()
		}
	}()

	return nil
}

func (cnc *CNCCore) CNCStart() {
	// cnc.CreateLogFile()

	go func() {
		select {
		case <-cnc.Connection.WaitClosed():
			cnc.CloseConnection("Connection closed")
		case <-cnc.IsClose:
			return
		}
	}()
}

func (cnc *CNCCore) readResponses() {
	if cnc.handles.ParseCommand == nil {
		cnc.CloseConnection(`missing "ParseCommand" handler`)
		return
	}
	for {
		select {
		case <-cnc.IsClose:
			return
		case command := <-cnc.commands:
			cnc.mutex.Lock()
			cnc.handles.ParseCommand(&cnc.dto, command)
			name := cnc.dto.CNCName
			cnc.mutex.Unlock()
			cnc.deviceName.Store(name)
		}
	}
}

func (cnc *CNCCore) StartWatchDog() {
	if cnc.handles.StartWatchDog != nil {
		cnc.watchDog = cnc.handles.StartWatchDog()
	}
}

func (cnc *CNCCore) InitDevice() (err error) {
	defer func() {
		if err != nil {
			cnc.CloseConnection(err.Error())
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), initDeviceTimeout)
	defer cancel()

	probeDone := make(chan struct{})
	go func() {
		defer close(probeDone)
		probeCmd := []byte(gcode.Identification + "\r\n")

		timer := time.NewTimer(initProbeDelay)
		defer timer.Stop()

		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			_, _ = cnc.Connection.Write(probeCmd)
		}

		timer.Reset(initRetryDelay - initProbeDelay)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			_, _ = cnc.Connection.Write(probeCmd)
		}
	}()

	var (
		handles CNCService.Handles
		ok      bool
		acc     = make([]byte, 0, 1024)
	)

	readErr := cnc.Connection.ReadWithContext(ctx, func(chunk []byte) bool {
		acc = append(acc, chunk...)
		if h, matched := threedprinters.InitDeviceByCommand(acc); matched {
			handles = h
			ok = true
			return true
		}
		return len(acc) >= maxInitBufferBytes
	})

	cancel()
	<-probeDone

	if !ok {
		if readErr != nil && !errors.Is(readErr, context.DeadlineExceeded) && !errors.Is(readErr, context.Canceled) {
			return fmt.Errorf("device initialization failed: %w", readErr)
		}
		return errors.New("device initialization failed")
	}
	cnc.handles = handles

	cnc.handles.SetHandShake(CNCService.CoreHandles{
		DeviceACK: func() {
			if cnc.Transmitter == nil {
				cnc.WriteLog(CNCService.LogLevelError, CNCService.ErrNilWriter.Error())
				return
			}
			cnc.Transmitter.ACK()
		},
		ModifyChange: cnc.ModifyChange,
		WriteLog:     cnc.WriteLog,
		InitTransmitter: func(settings CNCService.TransmitterSettings) {
			if cnc.Transmitter != nil {
				cnc.Transmitter.DeleteTransmitter()
			}
			cnc.Transmitter = CNCService.NewTransmitter(cnc.Connection, settings)
		},
		SendMessage: cnc.SendMessage,
		Close:       cnc.CloseConnection,
	})

	cnc.StartWatchDog()
	go cnc.readConnectionAsync()
	go cnc.readResponses()
	go cnc.prepareCommands()
	go cnc.checkConnectionAsync()

	err = cnc.handles.Init()
	if err != nil {
		return err
	}

	cnc.mutex.Lock()
	cnc.dto.Flags.Connected = true
	cnc.mutex.Unlock()
	return nil
}

func (cnc *CNCCore) getDeviceName() string {
	if v := cnc.deviceName.Load(); v != nil {
		if name, ok := v.(string); ok {
			return name
		}
	}
	return ""
}

func (cnc *CNCCore) WriteLog(logLevel, msg string) {
	if msg == "" {
		return
	}
	entry := CNCService.Log{Level: logLevel, Message: cnc.getDeviceName() + ":" + msg}
	select {
	case cnc.Logs <- entry:
	case <-cnc.IsClose:
		return
	}
	cnc.ModifyChange()
}

func (cnc *CNCCore) readConnectionAsync() {
	reader := bufio.NewReader(cnc.Connection)

	for {
		b, err := reader.ReadByte()
		if err != nil {
			cnc.WriteLog(CNCService.LogLevelError, err.Error())
			cnc.CloseConnection(err.Error())
			return
		}
		cnc.watchDog.Alive()
		select {
		case cnc.ReceiveBuffer <- b:
		case <-cnc.IsClose:
			return
		default:
			log.Println("ReceiveBuffer overflow!")
			time.Sleep(time.Second)
		}
	}
}

func (cnc *CNCCore) checkConnectionAsync() {
	if cnc.handles.CheckConnection == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	go cnc.handles.CheckConnection(ctx)
	<-cnc.IsClose
	cancel()
}

// func (cnc *CNCCore) CreateLogFile() {
// 	file, err := os.OpenFile(
// 		cnc.dto.CNCName+".log",
// 		os.O_APPEND|os.O_CREATE|os.O_WRONLY,
// 		0666,
// 	)
// 	if err != nil {
// 		return
// 	}
// 	cnc.LogFile = file
// }

func (cnc *CNCCore) GetDTO() CNCService.CNC_DTO {
	cnc.mutex.RLock()
	defer cnc.mutex.RUnlock()
	return cnc.dto
}

func (cnc *CNCCore) SetDTO(dto CNCService.CNC_DTO) {
	cnc.mutex.Lock()
	cnc.dto = dto
	cnc.mutex.Unlock()
	cnc.deviceName.Store(dto.CNCName)
}

func (cnc *CNCCore) prepareCommands() {
	if cnc.handles.PrepareCommands == nil {
		cnc.CloseConnection(fmt.Sprintf(`device "%s" has no "PrepareCommands" handler`, cnc.dto.CNCName))
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	go cnc.handles.PrepareCommands(ctx, cnc.commands, cnc.ReceiveBuffer)
	<-cnc.IsClose
	cancel()
}

func (cnc *CNCCore) SendGCode(command []byte) error {
	if cnc.handles.SendGCode == nil {
		return cnc.SendMessage(command)
	}
	return cnc.handles.SendGCode(command)
}

func (cnc *CNCCore) SendMessage(message []byte) error {
	if cnc.Transmitter == nil {
		return CNCService.ErrNilWriter
	}
	return cnc.Transmitter.Send(message)
}

func (cnc *CNCCore) Connect() error {
	select {
	case <-cnc.IsClose:
		cnc.once = sync.Once{}
		cnc.IsClose = make(chan struct{}, 1)
		cnc.IsTaskEnd = make(chan struct{})
		cnc.IsChange = make(chan struct{}, 1)
	default:
	}

	connector, err := GetConnector(cnc.dto.ConnectionString)
	if err != nil {
		return err
	}
	cnc.Connection = connector
	return cnc.Connection.Connect()
}

func isSerialPort(connection string) bool {
	upper := strings.ToUpper(connection)
	return strings.HasPrefix(upper, "COM") ||
		strings.HasPrefix(upper, "/DEV/TTY") ||
		strings.HasPrefix(upper, "/DEV/SERIAL/")
}

func GetConnector(connectionString string) (Connectors.CNCConnector, error) {
	connectionString = strings.TrimSpace(connectionString)
	if connectionString == "" {
		return nil, errors.New("empty connection string")
	}

	if isSerialPort(connectionString) {
		parts := strings.Split(connectionString, ":")
		port := parts[0]
		baudRate := 9600

		if len(parts) == 2 {
			var err error
			baudRate, err = strconv.Atoi(parts[1])
			if err != nil {
				return nil, fmt.Errorf("invalid baud rate: %w", err)
			}
		} else if len(parts) > 2 {
			return nil, errors.New("invalid serial connection string")
		}

		if baudRate <= 0 {
			return nil, errors.New("baud rate must be positive")
		}

		return Connectors.NewSerialConnector(port, baudRate), nil
	}

	lower := strings.ToLower(connectionString)
	if strings.HasPrefix(lower, "ws://") || strings.HasPrefix(lower, "wss://") {
		return Connectors.NewIpConnector(connectionString, ""), nil
	}

	host := connectionString
	port := "8080"
	if strings.Contains(connectionString, ":") {
		host, port, _ = strings.Cut(connectionString, ":")
		if host == "" || port == "" {
			return nil, errors.New("invalid IP connection string")
		}
	}

	return Connectors.NewIpConnector(host, port), nil
}

func (cnc *CNCCore) StopTask() error {

	cnc.dto.ExecutingTask = false
	cnc.dto.Progress = 0
	cnc.dto.Flags.IsExecutingTask = false
	if cnc.currentTask == nil {
		return errors.New("the task is not exists")
	}

	if cnc.currentTask.IsCancel() {
		return errors.New("the task is cancel")
	}
	cnc.currentTask.Stop()
	return nil
}

func (cnc *CNCCore) ResumeTask() error {
	if cnc.currentTask == nil {
		return errors.New("the task is not exists")
	}

	if cnc.currentTask.IsCancel() {
		return errors.New("the task is cancel")
	}
	cnc.currentTask.Resume()
	return nil
}

func (cnc *CNCCore) PauseTask() error {
	if cnc.currentTask == nil {
		return errors.New("the task is not exists")
	}

	if cnc.currentTask.IsCancel() {
		return errors.New("the task is cancel")
	}
	cnc.currentTask.Pause()
	return nil
}

func (cnc *CNCCore) CloseConnection(cause string) {
	cnc.once.Do(func() {
		cnc.WriteLog(CNCService.LogLevelError, "The device was close!")
		log.Printf("Connection closed. Cause: %v\n", cause)

		if cnc.Transmitter != nil {
			cnc.Transmitter.DeleteTransmitter()
		}
		if cnc.Connection != nil {
			cnc.Connection.Close()
		}

		cnc.watchDog.Close()
		if cnc.currentTask != nil {
			cnc.currentTask.Stop()
		}

		cnc.mutex.Lock()
		cnc.dto.Progress = 0.0
		cnc.dto.Flags.Connected = false
		cnc.mutex.Unlock()

		close(cnc.IsClose)
		close(cnc.IsTaskEnd)
	})
}

func (cnc *CNCCore) ModifyChange() {
	select {
	case <-cnc.IsClose:
		return
	default:
	}
	select {
	case cnc.IsChange <- struct{}{}:
	default:
	}
}

func (cnc *CNCCore) GetJson() ([]byte, error) {
	dto := cnc.GetDTO()
	if cnc.handles.GetJsonData != nil {
		dto.Extras = cnc.handles.GetJsonData()
	}
	return json.Marshal(dto)
}
