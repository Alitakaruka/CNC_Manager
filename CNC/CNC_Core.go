package CNC

import (
	"CNCManager/CNC/CNCService"
	"CNCManager/CNC/CNCService/Connectors"
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
)

var Machines = map[string]RealizeCNC{}

const BaseTimeout = 11

type RealizeCNC interface {
	ParseCommand(Prefix, dataStr string)
	InitRealization() error
	GetJsonData() any
	SetCore(core *CNCCore)
}

type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

type CNCCore struct {
	dto CNC_DTO
	_   noCopy

	Realize RealizeCNC

	ReceiveBuffer chan byte
	commands      chan string

	currentTask *CNCService.Task
	// fileBytes   chan int
	mutex       sync.RWMutex
	watchDog    *CNCService.WatchDog
	transmitter *CNCService.Transmitter
	Connection  Connectors.CNCConnector

	FileTransmitter2 *CNCService.FileTransmitter
	FileTransmitter  *CNCService.Transmitter
	LogFile          *os.File `json:"-"`

	//events
	IsCharge     chan struct{}
	IsClose      chan struct{}
	IsTaskEnd    chan struct{}
	Logs         chan CNCService.Log

	oldPosition struct {
		X float32 `json:"X"`
		Y float32 `json:"Y"`
		Z float32 `json:"Z"`
	}
}

func NewCNCCore() *CNCCore {
	Core := CNCCore{IsCharge: make(chan struct{}, 1),
		ReceiveBuffer: make(chan byte, 1024),
		Logs:          make(chan CNCService.Log, 1024),
		IsClose:       make(chan struct{}, 1),
		IsTaskEnd:     make(chan struct{}),
		commands:      make(chan string, 10),
	}
	return &Core
}

type CNC_DTO struct {
	Extras any `json:"Extras"`

	CNCName          string  `json:"CNCName"`
	CncType          string  `json:"CncType"`
	UniqueKey        string  `json:"uniqueKey"`
	ExecutingTask    bool    `json:"executingTask"`
	TypeOfConnection string  `json:"typeOfConnection"`
	Progress         float32 `json:"progress"`
	TimeRemaining    int     `json:"timeRemaining"`
	FileStorage      bool    `json:"fileStorage"`
	StorageFilesFMT  string  `json:"storageFilesFMT"`
	Device_Chip_Name string
	TaskProgres      float32 `json:"taskProgres"`

	Position struct {
		X float32 `json:"X"`
		Y float32 `json:"Y"`
		Z float32 `json:"Z"`
	} `json:"position"`
	Immutable struct {
		Width  int `json:"width"`
		Length int `json:"length"`
		Height int `json:"height"`
	} `json:"immutable"`
	Light struct {
		HasLight bool `json:"hasLight"`
		RgbLight bool `json:"rgbLight"`
	} `json:"light"`

	Flags struct {
		IsExecutingTask bool `json:"IsExecutingTask"`
		Connected       bool `json:"Connected"`
		Pause           bool `json:"Pause"`
	} `json:"Flags"`
}

func (cnc *CNCCore) StartTask(file []byte) error {

	setTasks := func(ex bool) {
		cnc.mutex.Lock()
		cnc.dto.Flags.IsExecutingTask = ex
		cnc.mutex.Unlock()
	}

	if cnc.currentTask != nil && !cnc.currentTask.IsExecuted() {
		return errors.New("the task is already running")
	}
	cnc.currentTask = CNCService.NewTask(file)
	chargeCh := cnc.currentTask.Start(cnc.SendMessage)
	setTasks(true)
	go func() {
		for _ = range chargeCh {
			cnc.mutex.Lock()
			cnc.dto.Flags.Pause,
				cnc.dto.Flags.IsExecutingTask,
				cnc.dto.Progress = cnc.currentTask.GetState()
			cnc.mutex.Unlock()
			cnc.ModifyCharge()
		}
	}()
	return nil
}

func (cnc *CNCCore) CNCStart() {
	cnc.CreateLogFile()

	go cnc.StartWatchcDog()
	go cnc.CheckConnection_Async()
	go func() {
		select {
		case <-cnc.Connection.WaitClosed():
			cnc.CloseConnection("Connection closed")
		case <-cnc.IsClose:
			return
		}

	}()

	cnc.SyncBuffers()
}

func (cnc *CNCCore) SyncBuffers() {
	err := cnc.SendMessage([]byte(CNCService.EndOfData + CNCService.SYNC + CNCService.EndOfData))
	if err != nil {
		cnc.WriteLog(CNCService.LogLevelError, err.Error())
		log.Println(err)
	}
}

func (cnc *CNCCore) readResponces() {
	for {
		select {
		case <-cnc.IsClose:
			return
		case command := <-cnc.commands:
			cnc.parseCommand(command)
		}
	}
}

func (cnc *CNCCore) StartWatchcDog() {
	cnc.watchDog = CNCService.NewWatchDog(10, nil)
	for {
		select {
		case <-cnc.watchDog.Wait():
			cnc.WriteLog(CNCService.LogLevelError, "The machine timeot!")
			cnc.watchDog.Close()
			cnc.CloseConnection("Watch dog timeout")
		case <-cnc.IsClose:
			cnc.watchDog.Close()
			return
		}
	}
}

func (cnc *CNCCore) startReadProcess() {
	go cnc.readConnectionAsync()
	go cnc.readResponces()
	go cnc.prepareCommands()
}

func (cnc *CNCCore) InitDevice() (err error) {
	cnc.transmitter = CNCService.NewTransmitter()
	cnc.FileTransmitter = CNCService.NewTransmitter()

	cnc.FileTransmitter.SetLimits(1, 1)
	defer func() {
		if err != nil {
			cnc.CloseConnection(err.Error())
		}
	}()

	cnc.startReadProcess()

	err = cnc.SendMessage([]byte(CNCService.EndOfData + CNCService.Identification + CNCService.EndOfData))
	if err != nil {
		return err
	}

	time.Sleep(time.Second * 5)
	dto := cnc.GetDTO()

	if dto.CNCName == "" || dto.CncType == "" {
		return errors.New("the device did not respond as expected")
	}

	if targer, ok := Machines[dto.Device_Chip_Name]; !ok {
		return errors.New("the device dint register")
	} else {
		targer.SetCore(cnc)
		cnc.Realize = targer
		err = cnc.Realize.InitRealization() //todo это потом поправить
		if err != nil {
			return err
		}
		cnc.dto.Flags.Connected = true
		cnc.ModifyCharge()
		// cnc.isInitEnd = true
		return err
	}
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

		if cnc.watchDog != nil {
			cnc.watchDog.Alive()
		}

		select {
		case cnc.ReceiveBuffer <- Byte:

		case <-cnc.IsClose:
			return
		default:
			log.Println("ReceiveBuffer overflow!")
			time.Sleep(time.Second)
		}
	}
}

func (cnc *CNCCore) CheckConnection_Async() {
	checker := time.NewTicker(5 * time.Second)
	defer checker.Stop()
	for {
		select {
		case <-cnc.IsClose:
			return
		case <-checker.C:
			if cnc.dto.Flags.IsExecutingTask {
				continue
			}
			err := cnc.SendMessage([]byte(CNCService.EndOfData))
			if err != nil {
				cnc.WriteLog(CNCService.LogLevelError, err.Error())
				log.Println(err)
			}
		}
	}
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

func (cnc *CNCCore) GetDTO() CNC_DTO {
	return cnc.dto
}

func (cnc *CNCCore) SetDTO(dto CNC_DTO) {
	cnc.dto = dto
}

func (cnc *CNCCore) prepareCommands() {
	command := make([]byte, 0, 128)
	for {
		select {
		case <-cnc.IsClose:
			return
		case b := <-cnc.ReceiveBuffer:
			command = append(command, b)
			if bytes.HasSuffix(command, []byte(CNCService.EndOfData)) {
				cnc.commands <- string(command)
				command = command[:0]
			}
		}
	}
}

func (cnc *CNCCore) SendMessage(message []byte) error {

	if cnc.transmitter.Wait(len(message)) {
		cnc.transmitter.Trainsmit(len(message))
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

func (cnc *CNCCore) UploadFileInMemory(base64file []byte) {

	pg := make(chan string)
	go cnc.CreatePages(pg, base64file)

	for {
		data := <-pg
		if data != "" {
			if cnc.FileTransmitter.Wait(1) {
				cnc.FileTransmitter.Trainsmit(1)
				log.Println(string(debug.Stack()))
				log.Printf("cnc.FileTransmitter.MaxBytes: %v\n", cnc.FileTransmitter.MaxBytes)
				cnc.SendMessage([]byte(CNCService.Filedata + data + CNCService.EndOfData))
			} else {
				log.Println(debug.Stack())
			}
		}
	}
}

func (cnc *CNCCore) CreatePages(pg chan string, base64Str []byte) {
	MaxBytes := cnc.transmitter.MaxBytes - len(CNCService.Filedata) - len(CNCService.EndOfData)
	MaxBytes -= MaxBytes % 4 //base64  encoded data = 4

	fmt.Printf("MaxBytes: %v\n", MaxBytes)
	log.Println(len(base64Str) / MaxBytes)

	Page := CNCService.Filedata
	for _, val := range base64Str {
		Page += string(val)
		if len(Page) == MaxBytes {
			pg <- Page
			Page = CNCService.Filedata
		}
	}
	close(pg)
}

func (cnc *CNCCore) Pause() error {
	cnc.currentTask.Pause()

	if cnc.transmitter.Wait(cnc.transmitter.MaxBytes) {
		cnc.WriteLog(CNCService.LogLevelError, "something wrong. MaxBytes more then MaxBytes")
		return errors.New("something wrong. MaxBytes more then MaxBytes")
	}
	//save position
	cnc.oldPosition = cnc.GetDTO().Position
	return nil
}

func (cnc *CNCCore) Resume() error {
	if cnc.currentTask == nil {
		return errors.New("no have a task to resume")
	}
	isPause, _, _ := cnc.currentTask.GetState()
	if cnc.currentTask == nil || !isPause {
		return errors.New("the device is not paused")
	}
	cnc.currentTask.Resume()
	return nil
}

func (cnc *CNCCore) StopTask() {
	if cnc.currentTask != nil {
		cnc.currentTask.Stop()
	}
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

	if cnc.watchDog != nil {
		cnc.watchDog.Close()
	}
	close(cnc.IsClose)
	close(cnc.IsCharge)
	close(cnc.IsTaskEnd)
	cnc.dto.Progress = 0.0
	cnc.dto.Flags.Connected = false
}

func RegisterCNC(name string, f func() RealizeCNC) {
	Machines[name] = f()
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

func (cnc *CNCCore) sendFilePage(Command string) {
	var DataLen, Offset int
	_, err := fmt.Sscanf(Command, CNCService.GetNewFileData, &DataLen, &Offset)
	if err != nil {
		fileData := cnc.FileTransmitter2.GetNewPage(DataLen, Offset)
		resultStr := fmt.Sprintf(CNCService.FileDataRecieve, DataLen, Offset, string(fileData))
		go cnc.SendMessage([]byte(resultStr))
	}
}

func (cnc *CNCCore) parseCommand(Command string) {
	copydto := cnc.GetDTO()
	Command, _ = strings.CutSuffix(Command, CNCService.EndOfData)
	if len(Command) == 0 {
		return
	}
	if Command == CNCService.BufferACK {
		cnc.transmitter.ACK()
		return
	}
	if Command == CNCService.FileACK {
		cnc.FileTransmitter.ACK()
		return
	}

	prefix := Command[:strings.Index(Command, ":")+1]
	dataStr := strings.TrimSpace(Command[strings.Index(Command, ":")+1:])
	dataF32, _ := strconv.ParseFloat(dataStr, 32)
	dataInt, _ := strconv.Atoi(dataStr)

	switch prefix {
	case CNCService.DEVICE_CHIP_NAME:
		copydto.Device_Chip_Name = dataStr
	case CNCService.MyName:
		copydto.CNCName = dataStr
	case CNCService.MyType:
		copydto.CncType = dataStr
	case CNCService.MyPositionX:
		copydto.Position.X = float32(dataF32)
	case CNCService.MyPositionY:
		copydto.Position.Y = float32(dataF32)
	case CNCService.MyPositionZ:
		copydto.Position.Z = float32(dataF32)
	case CNCService.MyBufferLen:
		cnc.transmitter.SetLimits(dataInt, dataInt)
	case CNCService.MyWidth:
		copydto.Immutable.Width = dataInt
	case CNCService.MyLength:
		copydto.Immutable.Length = dataInt
	case CNCService.MyHeight:
		copydto.Immutable.Height = dataInt
	case CNCService.Error:
		cnc.WriteLog(CNCService.LogLevelError, dataStr)
	case CNCService.Warning:
		cnc.WriteLog(CNCService.LogLevelWarning, dataStr)
	case CNCService.Information:
		cnc.WriteLog(CNCService.LogLevelInformation, dataStr)
	case CNCService.Success:
		cnc.WriteLog(CNCService.LogLevelSuccess, dataStr)
	case CNCService.FileReadPrefix:
		cnc.sendFilePage(Command)
	default:
		if cnc.Realize != nil {
			cnc.Realize.ParseCommand(prefix, dataStr)
		}
	}
	if copydto != cnc.GetDTO() {
		cnc.SetDTO(copydto)
		cnc.ModifyCharge()
	}
}

func (cnc *CNCCore) GetJson() ([]byte, error) {
	dto := cnc.GetDTO()
	dto.Extras = cnc.Realize.GetJsonData()

	return json.Marshal(dto)
}
