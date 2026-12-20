package CNCService

import (
	"context"
)

const (
	StatusRunning = "Running"
	StatusPause   = "Pause"
	StatusNone    = "None"
)

type MutableData struct {
	ExecutingTask bool    `json:"executingTask"`
	Progress      float32 `json:"progress"`
	CncType       string  `json:"CncType"`
	Position      struct {
		X float32 `json:"X"`
		Y float32 `json:"Y"`
		Z float32 `json:"Z"`
	} `json:"position"`

	Width  int `json:"width"`
	Length int `json:"length"`
	Height int `json:"height"`

	Printer3D struct {
		Extruder1 struct {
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
	}

	Fans map[int]uint8
}

type CNC_DTO struct {
	Extras any `json:"Extras"`

	CNCName          string  `json:"CNCName"`
	CncType          string  `json:"CncType"`
	UniqueKey        string  `json:"uniqueKey"`
	ExecutingTask    bool    `json:"executingTask"`
	ConnectionString string  `json:"connectionString"`
	Progress         float32 `json:"progress"`
	TimeRemaining    int     `json:"timeRemaining"`
	FileStorage      bool    `json:"fileStorage"`
	StorageFilesFMT  string  `json:"storageFilesFMT"`
	Firmware         string  `json:"firmware"`
	Connected        bool    `json:"Connected"`
	Task             struct {
		Status   string  `json:"status"`
		Progress float32 `json:"progress"`
	}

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
		IsStoppedTask   bool `json:"IsStoppedTask"`
		IsAliPri        bool `json:"IsAliPri"`
		IsKlipper       bool `json:"IsKlipper"`
		IsMarlin        bool `json:"IsMarlin"`
	} `json:"Flags"`
}

type Handles struct {
	Init            func() error
	GetJsonData     func() any
	ParseCommand    func(dto *CNC_DTO, cmd string)
	PrepareCommands func(ctx context.Context, rx chan string, tx chan byte)
	ExecuteTask     func(*Task)
	SetHandShake    func(CoreHandles)
	SyncBuffers     func()
	CheckConnection func(ctx context.Context)
	StartWatchDog   func() *WatchDog
	SendGCode       func(command []byte) error
}

type CoreHandles struct {
	DeviceACK       func()
	ModifyChange    func()
	WriteLog        func(level, msg string)
	InitTransmitter func(settings TransmitterSettings)
	SendMessage     func(message []byte) error
	Close           func(cause string)
}
