package CNCService

import (
	"context"
)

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
		IsAlipri        bool `json:"IsAliPri"`
		IsKlipper       bool `json:"IsKlipper"`
		IsMarlin        bool `json:"IsMarlin"`
	} `json:"Flags"`
}

type Heandles struct {
	Init            func() error
	GetJsonData     func() any
	ParseCommand    func(dto *CNC_DTO, cmd string)
	PrepareCommands func(ctx context.Context, Rx chan string, Tx chan byte)
	ExecuteTask     func(ctx context.Context, file []byte)
	SetHandShake    func(CoreHeandles)
	SyncBuffers     func()
	CheckConnection func(ctx context.Context)
	StartWatchcDog  func() *WatchDog
	GetEndOfData    func()
	SendGCode       func(command []byte) error
}

type CoreHeandles struct {
	DeviceACK          func()
	ModifyCharge       func()
	WriteLog           func(level, msg string)
	SetLimitsByWriting func(maxLenCommand, BufferSize int, byCommands bool)
	SendMessage        func(message []byte) error
	Close              func(couse string)
}
