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
	watchDog     *CNCService.WatchDog
	coreHeandles CNCService.CoreHeandles
	mut          sync.Mutex
	Extruder1    struct {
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

func (A *AliPriDevice) GetHeandles() CNCService.Heandles {
	return CNCService.Heandles{
		Init:            A.Init,
		GetJsonData:     A.GetJsonData,
		ParseCommand:    A.ParseCommand,
		PrepareCommands: A.PrepareCommands,
		ExecuteTask:     A.ExecuteTask,
		SetHandShake: func(heandles CNCService.CoreHeandles) {
			A.coreHeandles = heandles
		},
		SyncBuffers:     A.SyncBuffers,
		CheckConnection: A.CheckConnection,
		StartWatchcDog:  A.StartWatchcDog,
		SendGCode: func(command []byte) error {
			return A.coreHeandles.SendMessage(append(command, []byte(EndOfData)...))
		},
	}
}

func (A *AliPriDevice) StartWatchcDog() *CNCService.WatchDog {
	return CNCService.NewWatchDog(10, func() {
		A.coreHeandles.Close("The machine timeot!")
	})
}
func (A *AliPriDevice) Init() error {
	limitSetings := CNCService.TransmitterSettings{
		LimitPerCommand: 128,
		FreeSpace:       128,
		ByCommands:      false,
	}

	A.coreHeandles.InitTransitter(limitSetings)

	A.Fans = make(map[int]uint8)

	err := A.coreHeandles.SendMessage([]byte(EndOfData + Identification + EndOfData))
	if err != nil {
		return err
	}
	err = A.coreHeandles.SendMessage([]byte(EndOfData + SYNC + EndOfData))
	if err != nil {
		return err
	}
	return nil
}

func AliPriReadCommands(TxBytes []byte) []string {
	command := make([]byte, 0, 128)
	result := make([]string, 0, 20)
	for _, b := range TxBytes {
		command = append(command, b)
		if bytes.HasSuffix(command, []byte(EndOfData)) {
			result = append(result, string(command))
			command = command[:0]
		}
	}
	return result
}

func (A *AliPriDevice) GetJsonData() any {
	var jsonData struct {
		NozzleTemp string        `json:"nozzleTemp"`
		BedTemp    string        `json:"bedTemp"`
		Fans       map[int]uint8 `json:"fans"`
	}

	A.mut.Lock()
	jsonData.NozzleTemp = strconv.Itoa(A.Extruder1.CurTemp) + " / " + strconv.Itoa(A.Extruder1.NeedTemp)
	jsonData.BedTemp = strconv.Itoa(A.Bed.CurTemp) + " / " + strconv.Itoa(A.Bed.NeedTemp)

	jsonData.Fans = make(map[int]uint8, len(A.Fans))
	for k, v := range A.Fans {
		jsonData.Fans[k] = v
	}
	A.mut.Unlock()
	return jsonData
}

func (A *AliPriDevice) PrepareCommands(ctx context.Context, Rx chan string, Tx chan byte) {
	command := make([]byte, 0, 128)
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-Tx:
			command = append(command, b)
			if bytes.HasSuffix(command, []byte(EndOfData)) {
				Rx <- string(command)
				command = command[:0]
			}
		}
	}
}
func (A *AliPriDevice) ExecuteTask(task *CNCService.Task) {
	A.coreHeandles.WriteLog(CNCService.LogLevelInformation, "start printing!")
	lines := strings.Split(string(task.File), "\n")
	CurrentCommands := 0
	for _, line := range lines {

		task.Wait()

		if task.IsCancel() {
			return
		}
		res := DeleteComments_GCode(line)
		if res == "" || res == EndOfData {
			continue
		}
		err := A.coreHeandles.SendMessage([]byte(res + EndOfData))

		if err != nil {
			A.coreHeandles.WriteLog(CNCService.LogLevelError, err.Error())
			log.Println(err)
		}
		CurrentCommands++
		p := CurrentCommands / len(lines)
		task.SetProgress(float32(p))
	}

}

func (A *AliPriDevice) ParseCommand(dto *CNCService.CNC_DTO, command string) {

	prefix := command[:strings.Index(command, ":")+1]
	dataStr := strings.TrimSpace(command[strings.Index(command, ":")+1:])
	command, _ = strings.CutSuffix(command, EndOfData)

	if len(command) == 0 {
		return
	}
	if command == BufferACK {
		A.coreHeandles.DeviceACK()
		return
	}
	copydto := *dto
	ParseByDto(dto, command)
	if copydto != *dto {
		A.coreHeandles.ModifyCharge()
		return
	}

	switch prefix {
	case Error:
		A.coreHeandles.WriteLog(CNCService.LogLevelError, dataStr)
	case Warning:
		A.coreHeandles.WriteLog(CNCService.LogLevelWarning, dataStr)
	case Information:
		A.coreHeandles.WriteLog(CNCService.LogLevelInformation, dataStr)
	case Success:
		A.coreHeandles.WriteLog(CNCService.LogLevelSuccess, dataStr)
	case FileReadPrefix:
	case MyBufferLen:
		dataInt, _ := strconv.Atoi(dataStr)
		limitSetings := CNCService.TransmitterSettings{
			LimitPerCommand: 128,
			FreeSpace:       dataInt,
			ByCommands:      false,
		}

		A.coreHeandles.InitTransitter(limitSetings)
	}

	switch prefix {
	case ExtruderTempPref:
		strs := strings.Split(dataStr, "/")
		if len(strs) == 2 {
			A.Extruder1.CurTemp, _ = strconv.Atoi(strs[0])
			A.Extruder1.NeedTemp, _ = strconv.Atoi(strs[1])
		}
		A.coreHeandles.ModifyCharge()
	case BedTempPref:
		strs := strings.Split(dataStr, "/")

		if len(strs) == 2 {
			A.Bed.CurTemp, _ = strconv.Atoi(strs[0])
			A.Bed.NeedTemp, _ = strconv.Atoi(strs[1])
		} else {
			fmt.Printf("Prefix: %v\n", prefix)
			fmt.Printf("dataStr: %v\n", dataStr)
		}
		A.coreHeandles.ModifyCharge()
	case FanSpeedPref:
		var index int
		var value uint8
		_, err := fmt.Sscanf(prefix+dataStr, FanSpeed, &index, &value)
		if err != nil {
			log.Println(err)
			A.coreHeandles.WriteLog(CNCService.LogLevelError, err.Error())
		}
		if A.Fans != nil {
			A.mut.Lock()

			A.Fans[index] = uint8(value)
			A.mut.Unlock()

		}
		A.coreHeandles.ModifyCharge()
	}
}

func (A *AliPriDevice) CheckConnection(ctx context.Context) {
	checker := time.NewTicker(5 * time.Second)
	defer checker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-checker.C:
			err := A.coreHeandles.SendMessage([]byte(EndOfData))
			if err != nil {
				A.coreHeandles.WriteLog(CNCService.LogLevelError, err.Error())
				log.Println(err)
			}
		}
	}
}

func (A *AliPriDevice) SyncBuffers() {
	err := A.coreHeandles.SendMessage([]byte(EndOfData + SYNC + EndOfData))
	if err != nil {
		A.coreHeandles.WriteLog(CNCService.LogLevelError, err.Error())
		log.Println(err)
	}
}

func ParseByDto(dto *CNCService.CNC_DTO, command string) {
	prefix := command[:strings.Index(command, ":")+1]
	dataStr := strings.TrimSpace(command[strings.Index(command, ":")+1:])
	dataF32, _ := strconv.ParseFloat(dataStr, 32)
	dataInt, _ := strconv.Atoi(dataStr)

	switch prefix {
	case DEVICE_CHIP_NAME:
		dto.Device_Chip_Name = dataStr
	case MyName:
		dto.CNCName = dataStr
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
		// A.Core.sendFilePage(Command)
	}
}
