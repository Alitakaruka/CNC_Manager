package klipper

import (
	"CNCManager/src/CNC/CNCService"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sync"
)

const (
	MaxTempNozzle = 300
	MinTempNozzle = -14
	MaxTempBed    = 100
	MinTempBed    = -14
)

type KlipperDevice struct {
	mut         sync.Mutex
	coreHandles CNCService.CoreHandles
	Extruder1   struct {
		CurTemp  float32
		NeedTemp float32
	}
	Extruder2 struct {
		CurTemp  float32
		NeedTemp float32
	}
	Bed struct {
		CurTemp  float32
		NeedTemp float32
	}

	Fans map[int]uint8
}

func IsKlipperPackage(pkg []byte) bool {
	reader := bytes.NewReader(pkg)
	decoder := json.NewDecoder(reader)
	var pac Package
	return decoder.Decode(&pac) == nil
}

func (k *KlipperDevice) GetHandles() CNCService.Handles {
	return CNCService.Handles{
		Init:            k.Init,
		GetJsonData:     k.GetJsonData,
		ParseCommand:    k.ParseCommand,
		PrepareCommands: k.PrepareCommands,
		ExecuteTask:     k.ExecuteTask,
		SetHandShake: func(handles CNCService.CoreHandles) {
			k.coreHandles = handles
		},
		SyncBuffers: k.SyncBuffers,
	}
}

func (k *KlipperDevice) Init() error {
	k.coreHandles.SendMessage([]byte(startUpdateDevices))
	return nil
}

func (k *KlipperDevice) GetJsonData() any {
	var jsonData struct {
		NozzleTemp string        `json:"nozzleTemp"`
		BedTemp    string        `json:"bedTemp"`
		Fans       map[int]uint8 `json:"fans"`
	}

	k.mut.Lock()
	jsonData.NozzleTemp = fmt.Sprintf("%f / %f", k.Extruder1.CurTemp, k.Extruder1.NeedTemp)
	jsonData.BedTemp = fmt.Sprintf("%f / %f", k.Bed.CurTemp, k.Bed.NeedTemp)

	jsonData.Fans = make(map[int]uint8, len(k.Fans))
	for fanIdx, speed := range k.Fans {
		jsonData.Fans[fanIdx] = speed
	}
	k.mut.Unlock()
	return jsonData
}

func (k *KlipperDevice) PrepareCommands(ctx context.Context, rx chan string, tx chan byte) {
	buffer := make([]byte, 0, 1024)

	for {
		select {
		case <-ctx.Done():
			return
		case b, ok := <-tx:
			if !ok {
				return
			}

			buffer = append(buffer, b)

			var pac Package
			if err := json.Unmarshal(buffer, &pac); err == nil {
				select {
				case rx <- string(buffer):
				case <-ctx.Done():
					return
				}
				buffer = buffer[:0]
			}
		}
	}
}

func (k *KlipperDevice) ExecuteTask(task *CNCService.Task) {}

func (k *KlipperDevice) ParseCommand(dto *CNCService.CNC_DTO, command string) {
	var pac Package
	if err := json.Unmarshal([]byte(command), &pac); err != nil {
		return
	}

	switch pac.Method {
	case ProcUpdate:
		return
	case UpdatePrinterData:
		var params NotifyParamsHeaters
		if err := json.Unmarshal(pac.Params[0], &params); err != nil {
			return
		}
		k.SetTemps(float32(params.Extruder.Temperature), float32(params.HeaterBed.Power))
	case GCodeResponce:
	}
}

func (k *KlipperDevice) SetTemps(extruder, bed float32) {
	k.Extruder1.CurTemp = extruder
	k.Bed.NeedTemp = bed
	k.coreHandles.ModifyChange()
}

func (k *KlipperDevice) SyncBuffers() {}
