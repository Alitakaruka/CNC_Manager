package klipper

import (
	"CNCManager/CNC/CNCService"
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
	mut          sync.Mutex
	coreHeandles CNCService.CoreHeandles
	Extruder1    struct {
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
	pac := Package{}
	err := decoder.Decode(&pac)

	return err == nil
}

func (K *KlipperDevice) GetHeandles() CNCService.Heandles {
	return CNCService.Heandles{
		Init:            K.Init,
		GetJsonData:     K.GetJsonData,
		ParseCommand:    K.ParseCommand,
		PrepareCommands: K.PrepareCommands,
		ExecuteTask:     K.ExecuteTask,
		SetHandShake: func(heandles CNCService.CoreHeandles) {
			K.coreHeandles = heandles
		},
		SyncBuffers:     K.SyncBuffers,
		CheckConnection: nil,
		StartWatchcDog:  nil,
		SendGCode:       nil,
	}
}

func (K *KlipperDevice) Init() error {
	K.coreHeandles.SetLimitsByWriting(1024, 1024, false)
	K.coreHeandles.SendMessage([]byte(startUpdateDevices))
	return nil
}

func AliPriReadCommands(TxBytes []byte) []string {
	return nil
}

func (K *KlipperDevice) GetJsonData() any {
	var jsonData struct {
		NozzleTemp string        `json:"nozzleTemp"`
		BedTemp    string        `json:"bedTemp"`
		Fans       map[int]uint8 `json:"fans"`
	}

	K.mut.Lock()
	jsonData.NozzleTemp = fmt.Sprintf("%f", K.Extruder1.CurTemp) + " / " + fmt.Sprintf("%f", (K.Extruder1.NeedTemp))
	jsonData.BedTemp = fmt.Sprintf("%f", (K.Bed.CurTemp)) + " / " + fmt.Sprintf("%f", (K.Bed.NeedTemp))

	jsonData.Fans = make(map[int]uint8, len(K.Fans))
	for k, v := range K.Fans {
		jsonData.Fans[k] = v
	}
	K.mut.Unlock()
	return jsonData
}

func (K *KlipperDevice) PrepareCommands(
	ctx context.Context,
	Rx chan string,
	Tx chan byte,
) {
	buffer := make([]byte, 0, 1024)

	for {
		select {
		case <-ctx.Done():
			return

		case b, ok := <-Tx:
			if !ok {
				return
			}

			buffer = append(buffer, b)

			var pac Package

			if err := json.Unmarshal(buffer, &pac); err == nil {
				select {
				case Rx <- string(buffer):
				case <-ctx.Done():
					return
				}

				buffer = buffer[:0]
			}
		}
	}
}

func (K *KlipperDevice) ExecuteTask(ctx context.Context, file []byte) {

}

func (K *KlipperDevice) ParseCommand(dto *CNCService.CNC_DTO, command string) {

	// fmt.Printf("command: %v\n", command)
	pac := Package{}
	if err := json.Unmarshal([]byte(command), &pac); err != nil {
		return
	}

	switch pac.Method {
	case ProcUpdate:
		return
	case UpdatePrinterData:
		params := NotifyParamsHeaters{}
		err := json.Unmarshal(pac.Params[0], &params)
		if err != nil {
			return
		}
		K.SetTemps(float32(params.Extruder.Temperature), float32(params.HeaterBed.Power))

	case GCodeResponce:

	}

	fmt.Printf("command: %v\n", command)
}

func (K *KlipperDevice) SetTemps(extruder, bed float32) {
	K.Extruder1.CurTemp = extruder
	K.Bed.NeedTemp = bed
	K.coreHeandles.ModifyCharge()
}

func (K *KlipperDevice) CheckConnection(ctx context.Context) {

}

func (K *KlipperDevice) SyncBuffers() {

}

func ParseByDto(dto *CNCService.CNC_DTO, command string) {

}
