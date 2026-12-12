package CNC

import (
	"CNCManager/CNC/CNCService"
	gcode "CNCManager/CNC/CNCService/Commands"
	"CNCManager/CNC/CNCService/Connectors"
	threedprinters "CNCManager/CNC/ThreeDPrinters"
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
	"time"
)

const BaseTimeout = 11

type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

type CNCCore struct {
	dto CNCService.CNC_DTO
	_   noCopy

	ReceiveBuffer chan byte
	commands      chan string

	heandles CNCService.Heandles
	// currentTask *CNCService.Task

	currentTask struct {
		cancel context.CancelFunc
		ctx    context.Context
	}
	// fileBytes   chan int
	mutex       sync.RWMutex
	watchDog    *CNCService.WatchDog
	Transmitter *CNCService.Transmitter
	Connection  Connectors.CNCConnector

	LogFile *os.File `json:"-"`

	//events
	IsCharge  chan struct{}
	IsClose   chan struct{}
	IsTaskEnd chan struct{}
	Logs      chan CNCService.Log

	oldPosition struct {
		X float32 `json:"X"`
		Y float32 `json:"Y"`
		Z float32 `json:"Z"`
	}
}

func NewCNCCore() *CNCCore {
	Core := CNCCore{IsCharge: make(chan struct{}, 1),
		ReceiveBuffer: make(chan byte, 2048),
		Logs:          make(chan CNCService.Log, 512),
		IsClose:       make(chan struct{}, 1),
		IsTaskEnd:     make(chan struct{}),
		commands:      make(chan string, 100),
	}
	return &Core
}

func (cnc *CNCCore) StartTask(file []byte) error {
	taskIsWork := false
	if cnc.currentTask.ctx != nil {
		select {
		case <-cnc.currentTask.ctx.Done():
			taskIsWork = true
		default:
		}
	} 

	if taskIsWork {
		return errors.New("task already exist")
	}
	setTasks := func(ex bool) {
		cnc.mutex.Lock()
		cnc.dto.Flags.IsExecutingTask = ex
		cnc.mutex.Unlock()
	}

	cnc.currentTask.ctx, cnc.currentTask.cancel = context.WithCancel(context.Background())
	go func() {
		setTasks(true)
		cnc.heandles.ExecuteTask(cnc.currentTask.ctx, file)
		setTasks(false)
	}()
	return nil
}

func (cnc *CNCCore) CNCStart() {
	cnc.CreateLogFile()

	go cnc.StartWatchcDog()
	go cnc.readConnectionAsync()
	go cnc.readResponces()
	go cnc.prepareCommands() //TODO!

	go cnc.CheckConnection_Async()
	go func() {
		select {
		case <-cnc.Connection.WaitClosed():
			cnc.CloseConnection("Connection closed")
		case <-cnc.IsClose:
			return
		}

	}()

}

func (cnc *CNCCore) readResponces() {
	if cnc.heandles.ParseCommand == nil {
		cnc.CloseConnection(`no have a function "ParseCommand"`)
	}
	for {
		select {
		case <-cnc.IsClose:
			return
		case command := <-cnc.commands:
			go cnc.heandles.ParseCommand(&cnc.dto, command)
		}
	}
}

func (cnc *CNCCore) StartWatchcDog() {
	if cnc.heandles.StartWatchcDog != nil {
		cnc.watchDog = cnc.heandles.StartWatchcDog()
	}
}

func (cnc *CNCCore) InitDevice() (err error) {

	cnc.Transmitter = CNCService.NewTransmitter()

	defer func() {
		if err != nil {
			cnc.CloseConnection(err.Error())
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	buf := cnc.Connection.ReadWithContext(ctx)

	heandles, ok := threedprinters.InitDeviceByCommand(buf)

	if len(buf) == 0 {
		cnc.SendMessage([]byte(gcode.Identification))
		cnc.Connection.Read(buf)
		heandles, ok = threedprinters.InitDeviceByCommand(buf)

	}

	if !ok {
		return errors.New("the device is not init!")
	}
	cnc.heandles = heandles

	cnc.heandles.SetHandShake(CNCService.CoreHeandles{
		DeviceACK:          cnc.Transmitter.ACK,
		ModifyCharge:       cnc.ModifyCharge,
		WriteLog:           cnc.WriteLog,
		SetLimitsByWriting: cnc.Transmitter.SetLimits,
		SendMessage:        cnc.SendMessage,
		Close:              cnc.CloseConnection,
	})
	err = cnc.heandles.Init()
	if err != nil {
		return err
	}

	cnc.dto.Flags.Connected = true
	return err
}

func (cnc *CNCCore) WriteLog(logLevel, Log string) {
	if Log == "" {
		return
	}
	dto := cnc.GetDTO()
	Log = dto.CNCName + ":" + Log
	cnc.Logs <- CNCService.Log{Level: logLevel, Message: Log}
	cnc.ModifyCharge()
}

func (cnc *CNCCore) readConnectionAsync() {
	reader := bufio.NewReader(cnc.Connection)

	for {
		Byte, ex := reader.ReadByte()
		if ex != nil {
			cnc.WriteLog(CNCService.LogLevelError, ex.Error())
			cnc.CloseConnection(ex.Error())
			return
		}
		cnc.watchDog.Alive()
		select {
		case cnc.ReceiveBuffer <- Byte:

		case <-cnc.IsClose:
			return
		default:
			log.Println("ReceiveBuffer overflow!")
			time.Sleep(time.Second)
		}
		// fmt.Printf("len(cnc.ReceiveBuffer): %v\n", len(cnc.ReceiveBuffer))
	}
}

func (cnc *CNCCore) CheckConnection_Async() {
	if cnc.heandles.CheckConnection == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	go cnc.heandles.CheckConnection(ctx)
	<-cnc.IsClose
	cancel()
}

func (cnc *CNCCore) CreateLogFile() {
	var err error
	cnc.LogFile, err = os.OpenFile(cnc.dto.CNCName+".log",
		os.O_APPEND|os.O_CREATE|os.O_WRONLY,
		0666)
	if err != nil {
		// panic(err)
	}
}

func (cnc *CNCCore) LoadFileForWork(file []byte) error {
	// clear(cnc.WorkFile)
	// DataFile := string(file)
	// if cnc.Connection == nil {
	// 	return errors.New("device is not connected")
	// }
	// cnc.WorkFile = strings.Split(DataFile, "\n")
	return nil
}

func (cnc *CNCCore) GetDTO() CNCService.CNC_DTO {
	return cnc.dto
}

func (cnc *CNCCore) SetDTO(dto CNCService.CNC_DTO) {
	cnc.dto = dto
}

func (cnc *CNCCore) prepareCommands() error {

	if cnc.heandles.PrepareCommands == nil {
		cnc.CloseConnection(fmt.Sprintf(`the device "%s" dont have a function "prepareCommands"`, cnc.dto.CNCName))
	}

	ctx, cancel := context.WithCancel(context.Background())
	go cnc.heandles.PrepareCommands(ctx, cnc.commands, cnc.ReceiveBuffer)

	<-cnc.IsClose
	cancel()

	return nil
}

func (cnc *CNCCore) SendGCode(command []byte) error {
	if cnc.heandles.SendGCode == nil {
		return cnc.SendMessage(command)
	} else {
		return cnc.heandles.SendGCode(command)
	}

}
func (cnc *CNCCore) SendMessage(message []byte) error {
	// fmt.Printf("message: %v\n", message)
	var cmdlen int
	if cnc.Transmitter.ByCommands() {
		cmdlen = 1
	} else {
		cmdlen = len(message)
	}
	if cnc.Transmitter.Wait(cmdlen) {
		cnc.Transmitter.Trainsmit(cmdlen)
		_, err := cnc.Connection.Write(message)

		if err != nil {
			cnc.CloseConnection(err.Error())
			return err
		}
	} else {
		err := fmt.Errorf("the commadn: %s is not executed! Command too large!", string(message))
		cnc.WriteLog(CNCService.LogLevelWarning, err.Error())
		return err
	}
	return nil
}

func (cnc *CNCCore) Connect() error {
	// New chans
	select {
	case <-cnc.IsClose:
		cnc.IsClose = make(chan struct{}, 1)
		cnc.IsTaskEnd = make(chan struct{})
		cnc.IsCharge = make(chan struct{})
	default:

	}
	err := cnc.Connection.Connect()
	if err != nil {
		return err
	}
	return nil
}

func Connect(typeOfConnection string, connectionData string) (*CNCCore, error) {
	// fmt.Println("Connect(typeOfConnection string, connectionData string)")
	Core := NewCNCCore()
	strs := strings.Split(connectionData, ":")

	switch typeOfConnection {
	case "COM":
		var port, Baud string
		if len(strs) == 2 {
			port = strs[0]
			Baud = strs[1]
			BaudRate, err := strconv.Atoi(Baud)
			if err != nil {
				return nil, err
			}
			Core.Connection = Connectors.NewSerialConnector(port, BaudRate)
		} else if len(strs) == 1 {
			Core.Connection = Connectors.NewSerialConnector(connectionData, 9600)
		}
	case "IP", "WIFI":
		var ip, port string
		if len(strs) == 2 {
			ip = strs[0]
			port = strs[1]

		} else {
			ip = strings.TrimSpace(connectionData)
			port = "8080"
		}
		Core.Connection = Connectors.NewIpConnector(ip, port)
	case "later":

	default:
		return nil, errors.New("undefined type of connection")
	}

	Core.dto.TypeOfConnection = connectionData
	err := Core.Connection.Connect()
	if err != nil {
		log.Println("Connection error:" + err.Error())
		return nil, err
	} else {
		return Core, nil
	}
}

func GetConnector(ConData, ConString string) Connectors.CNCConnector {
	switch ConData {
	case "COM":
		strs := strings.Split(ConString, ":")
		var port, Baud string
		if len(strs) == 2 {
			port = strs[0]
			Baud = strs[1]
			BaudRate, err := strconv.Atoi(Baud)
			if err != nil {
				return nil
			}
			return Connectors.NewSerialConnector(port, BaudRate)
		} else if len(strs) == 1 {
			return Connectors.NewSerialConnector(ConString, 9600)
		}
	case "IP":
		strs := strings.Split(ConString, ":")
		var ip, port string
		if len(strs) == 2 {
			ip = strs[0]
			port = strs[1]

		} else {
			ip = strings.TrimSpace(ConString)
			port = "8080"
		}
		return Connectors.NewIpConnector(ip, port)
	case "later":
	}
	return nil
}

func (cnc *CNCCore) UploadFile(filename string, base64file []byte) {

}

func (cnc *CNCCore) StopTask() {
	cnc.currentTask.cancel()
}

func (cnc *CNCCore) CloseConnection(cause string) {

	cnc.mutex.Lock()
	defer cnc.mutex.Unlock()
	select {
	case <-cnc.IsClose:
		return
	default:

	}
	cnc.WriteLog(CNCService.LogLevelError, "The device was close!")
	log.Printf("Connection closed. Cause: %v\n", cause)
	cnc.Connection.Close()

	cnc.watchDog.Close()
	if cnc.currentTask.cancel != nil {
		cnc.currentTask.cancel()
	}
	close(cnc.IsClose)
	close(cnc.IsCharge)
	close(cnc.IsTaskEnd)
	cnc.dto.Progress = 0.0
	cnc.dto.Flags.Connected = false
}

func (cnc *CNCCore) ModifyCharge() {
	select {
	case <-cnc.IsClose:
		return
	default:
	}
	select {
	case cnc.IsCharge <- struct{}{}:
	default:
	}
}

// func (cnc *CNCCore) sendFilePage(Command string) {
// 	var DataLen, Offset int
// 	_, err := fmt.Sscanf(Command, CNCService.GetNewFileData, &DataLen, &Offset)
// 	if err != nil {
// 		fileData := cnc.FileTransmitter2.GetNewPage(DataLen, Offset)
// 		resultStr := fmt.Sprintf(CNCService.FileDataRecieve, DataLen, Offset, string(fileData))
// 		go cnc.SendMessage([]byte(resultStr))
// 	}
// }

func (cnc *CNCCore) GetJson() ([]byte, error) {
	dto := cnc.GetDTO()

	if cnc.heandles.GetJsonData == nil {
		return nil, errors.New("no have a jsonConverterFunction")
	}

	dto.Extras = cnc.heandles.GetJsonData()

	return json.Marshal(dto)
}
