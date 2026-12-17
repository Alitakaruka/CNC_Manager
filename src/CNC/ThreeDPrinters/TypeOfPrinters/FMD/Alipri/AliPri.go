package AliPri

import (
	"CNCManager/src/CNC/CNCService"
	"bytes"
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	MaxTempNozzle = 300
	MinTempNozzle = -14
	MaxTempBed    = 100
	MinTempBed    = -14
)

type AliPriDevice struct {
	coreHandles CNCService.CoreHandles
	mut         sync.Mutex
	Extruder1   struct {
		CurTemp  int
		NeedTemp int
	}
	Extruder2 struct {
		CurTemp  int
		NeedTemp int
	}
	Bed struct {
		CurTemp  int
		NeedTemp int
	}

	Fans map[int]uint8
}

func IsAlipriPackage(pkg []byte) bool {
	return len(AliPriReadCommands(pkg)) > 1
}

func (a *AliPriDevice) GetHandles() CNCService.Handles {
	return CNCService.Handles{
		Init:            a.Init,
		GetJsonData:     a.GetJsonData,
		ParseCommand:    a.ParseCommand,
		PrepareCommands: a.PrepareCommands,
		ExecuteTask:     a.ExecuteTask,
		SetHandShake: func(handles CNCService.CoreHandles) {
			a.coreHandles = handles
		},
		SyncBuffers:     a.SyncBuffers,
		CheckConnection: a.CheckConnection,
		StartWatchDog:   a.StartWatchDog,
		SendGCode: func(command []byte) error {
			return a.coreHandles.SendMessage(append(command, []byte(EndOfData)...))
		},
	}
}

func (a *AliPriDevice) StartWatchDog() *CNCService.WatchDog {
	return CNCService.NewWatchDog(10, func() {
		a.coreHandles.Close("The machine timeout!")
	})
}

func (a *AliPriDevice) Init() error {
	limitSettings := CNCService.TransmitterSettings{
		LimitPerCommand: 128,
		FreeSpace:       128,
		ByCommands:      false,
	}

	a.coreHandles.InitTransmitter(limitSettings)
	a.Fans = make(map[int]uint8)

	if err := a.coreHandles.SendMessage([]byte(EndOfData + Identification + EndOfData)); err != nil {
		return err
	}
	if err := a.coreHandles.SendMessage([]byte(EndOfData + SYNC + EndOfData)); err != nil {
		return err
	}
	return nil
}

func AliPriReadCommands(txBytes []byte) []string {
	command := make([]byte, 0, 128)
	result := make([]string, 0, 20)
	for _, b := range txBytes {
		command = append(command, b)
		if bytes.HasSuffix(command, []byte(EndOfData)) {
			result = append(result, string(command))
			command = command[:0]
		}
	}
	return result
}

func (a *AliPriDevice) GetJsonData() any {
	var jsonData struct {
		NozzleTemp string        `json:"nozzleTemp"`
		BedTemp    string        `json:"bedTemp"`
		Fans       map[int]uint8 `json:"fans"`
	}

	a.mut.Lock()
	jsonData.NozzleTemp = strconv.Itoa(a.Extruder1.CurTemp) + " / " + strconv.Itoa(a.Extruder1.NeedTemp)
	jsonData.BedTemp = strconv.Itoa(a.Bed.CurTemp) + " / " + strconv.Itoa(a.Bed.NeedTemp)

	jsonData.Fans = make(map[int]uint8, len(a.Fans))
	for k, v := range a.Fans {
		jsonData.Fans[k] = v
	}
	a.mut.Unlock()
	return jsonData
}

func (a *AliPriDevice) PrepareCommands(ctx context.Context, rx chan string, tx chan byte) {
	command := make([]byte, 0, 128)
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-tx:
			command = append(command, b)
			if bytes.HasSuffix(command, []byte(EndOfData)) {
				rx <- string(command)
				command = command[:0]
			}
		}
	}
}

func (a *AliPriDevice) ExecuteTask(task *CNCService.Task) {
	a.coreHandles.WriteLog(CNCService.LogLevelInformation, "start printing!")
	lines := strings.Split(string(task.File), "\n")
	currentCommands := 0
	for _, line := range lines {
		task.Wait()
		if task.IsCancel() {
			return
		}
		res := DeleteComments_GCode(line)
		if res == "" || res == EndOfData {
			continue
		}
		if err := a.coreHandles.SendMessage([]byte(res + EndOfData)); err != nil {
			a.coreHandles.WriteLog(CNCService.LogLevelError, err.Error())
			log.Println(err)
		}
		currentCommands++
		progress := currentCommands / len(lines)
		task.SetProgress(float32(progress))
	}
}

func (a *AliPriDevice) ParseCommand(dto *CNCService.CNC_DTO, command string) {
	prefix := command[:strings.Index(command, ":")+1]
	dataStr := strings.TrimSpace(command[strings.Index(command, ":")+1:])
	command, _ = strings.CutSuffix(command, EndOfData)

	if len(command) == 0 {
		return
	}
	if command == BufferACK {
		a.coreHandles.DeviceACK()
		return
	}
	copyDto := *dto
	ParseByDto(dto, command)
	if copyDto != *dto {
		a.coreHandles.ModifyChange()
		return
	}

	switch prefix {
	case Error:
		a.coreHandles.WriteLog(CNCService.LogLevelError, dataStr)
	case Warning:
		a.coreHandles.WriteLog(CNCService.LogLevelWarning, dataStr)
	case Information:
		a.coreHandles.WriteLog(CNCService.LogLevelInformation, dataStr)
	case Success:
		a.coreHandles.WriteLog(CNCService.LogLevelSuccess, dataStr)
	case MyBufferLen:
		dataInt, _ := strconv.Atoi(dataStr)
		limitSettings := CNCService.TransmitterSettings{
			LimitPerCommand: 128,
			FreeSpace:       dataInt,
			ByCommands:      false,
		}
		a.coreHandles.InitTransmitter(limitSettings)
	}

	switch prefix {
	case ExtruderTempPref:
		parts := strings.Split(dataStr, "/")
		if len(parts) == 2 {
			a.Extruder1.CurTemp, _ = strconv.Atoi(parts[0])
			a.Extruder1.NeedTemp, _ = strconv.Atoi(parts[1])
		}
		a.coreHandles.ModifyChange()
	case BedTempPref:
		parts := strings.Split(dataStr, "/")
		if len(parts) == 2 {
			a.Bed.CurTemp, _ = strconv.Atoi(parts[0])
			a.Bed.NeedTemp, _ = strconv.Atoi(parts[1])
		}
		a.coreHandles.ModifyChange()
	case FanSpeedPref:
		var index int
		var value uint8
		_, err := fmt.Sscanf(prefix+dataStr, FanSpeed, &index, &value)
		if err != nil {
			log.Println(err)
			a.coreHandles.WriteLog(CNCService.LogLevelError, err.Error())
		}
		if a.Fans != nil {
			a.mut.Lock()
			a.Fans[index] = value
			a.mut.Unlock()
		}
		a.coreHandles.ModifyChange()
	}
}

func (a *AliPriDevice) CheckConnection(ctx context.Context) {
	checker := time.NewTicker(5 * time.Second)
	defer checker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-checker.C:
			if err := a.coreHandles.SendMessage([]byte(EndOfData)); err != nil {
				a.coreHandles.WriteLog(CNCService.LogLevelError, err.Error())
				log.Println(err)
			}
		}
	}
}

func (a *AliPriDevice) SyncBuffers() {
	if err := a.coreHandles.SendMessage([]byte(EndOfData + SYNC + EndOfData)); err != nil {
		a.coreHandles.WriteLog(CNCService.LogLevelError, err.Error())
		log.Println(err)
	}
}

func ParseByDto(dto *CNCService.CNC_DTO, command string) {
	prefix := command[:strings.Index(command, ":")+1]
	dataStr := strings.TrimSpace(command[strings.Index(command, ":")+1:])
	dataF32, _ := strconv.ParseFloat(dataStr, 32)
	dataInt, _ := strconv.Atoi(dataStr)

	switch prefix {
	case Firmware:
		dto.Firmware = dataStr
	case MyType:
		dto.CncType = dataStr
	case MyPositionX:
		dto.Position.X = float32(dataF32)
	case MyPositionY:
		dto.Position.Y = float32(dataF32)
	case MyPositionZ:
		dto.Position.Z = float32(dataF32)
	case MyWidth:
		dto.Immutable.Width = dataInt
	case MyLength:
		dto.Immutable.Length = dataInt
	case MyHeight:
		dto.Immutable.Height = dataInt
	}
}
