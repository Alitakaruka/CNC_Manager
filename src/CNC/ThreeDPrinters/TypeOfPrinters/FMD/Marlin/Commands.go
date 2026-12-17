package Marlin

import "strings"

const Identification = "M115"

// Protocol constants
const (
	EndOfData            = "\n"
	DefaultCommandBuffer = 4
	MaxLineLength        = 4096
)

// Machine type label used in CNC_DTO
const (
	DefaultMachineType = "FDM 3D PRINTER"
	DefaultMachineName = "Marlin"
	DefaultStorageFMT  = ".gcode"
)

// Basic commands
const (
	GetFirmwareInfo = "M115"
	GetTemps        = "M105"
	GetPosition     = "M114"
	GetEndstops     = "M119"
	GetSoftEndstops = "M211"
	GetPrintStatus  = "M27"
	GetRobinStatus  = "M997"
	GetSettings     = "M503"
	ResetSettings   = "M502"
	SaveSettings    = "M500"
	LoadSettings    = "M501"
	AutoReportTemps = "M155 S%d"
)

// Print control
const (
	InitMemory        = "M21"
	CheckMemory       = "M20"
	SelectFile        = "M23"
	StartPrint        = "M24"
	PausePrint        = "M25"
	SetSDPosition     = "M26 S0"
	StartWriteFile    = "M28"
	StopWriteFile     = "M29"
	StopPrint         = "M524"
	EmergencyStop     = "M112"
	QuickStop         = "M410"
	WaitForMoves      = "M400"
	DefaultSDFileName = "job.gco"
)

// Extruder
const (
	SetExtruderTemp  = "M104 T%d S%d"
	WaitExtruderTemp = "M109 T%d S%d"
	ExtruderOff      = "M104 S0"
)

// Bed
const (
	SetBedTemp  = "M140 S%d"
	WaitBedTemp = "M190 S%d"
	BedOff      = "M140 S0"
)

// Fan
const (
	SetFanSpeed = "M106 S%d"
	FanOn       = "M106"
	FanOff      = "M107"
)

// Movement
const (
	HomeAll = "G28"
	HomeX   = "G28 X"
	HomeY   = "G28 Y"
	HomeZ   = "G28 Z"

	AbsolutePositioning = "G90"
	RelativePositioning = "G91"

	SetPosition = "G92 X%.3f Y%.3f Z%.3f E%.3f"

	MoveLinear   = "G1 X%.3f Y%.3f Z%.3f F%d"
	MoveExtruder = "G1 E%.3f F%d"
)

// SD card
const (
	ListSDFiles   = "M20"
	SelectSDFile  = "M23 %s"
	StartSDPrint  = "M24"
	PauseSDPrint  = "M25"
	GetSDStatus   = "M27"
	ReleaseSDCard = "M22"
	InitializeSD  = "M21"
	DeleteSDFile  = "M30 %s"
)

// G-code response prefixes
const (
	BufferACK    = "ok"
	StartBanner  = "start"
	EchoPrefix   = "echo:"
	CapPrefix    = "Cap:"
	ActionPrefix = "//action:"
	Error        = "Error:"
	Warning      = "Warning:"
	Resend       = "Resend:"
	ResendShort  = "rs "
	Busy         = "busy:"
	Wait         = "wait"

	FirmwareName    = "FIRMWARE_NAME:"
	ProtocolVersion = "PROTOCOL_VERSION:"
	MachineType     = "MACHINE_TYPE:"
	ExtruderCount   = "EXTRUDER_COUNT:"
	UUID            = "UUID:"

	TemperatureExtruder = "T:"
	TemperatureBed      = "B:"
	TemperatureChamber  = "C:"
	PositionX           = "X:"
	PositionY           = "Y:"
	PositionZ           = "Z:"
	PositionE           = "E:"
)

// Temperature response formats
const (
	ExtruderTemp = "T:%f /%f"
	BedTemp      = "B:%f /%f"
)

// Print status responses
const (
	SDPrintingByte   = "SD printing byte"
	NotSDPrinting    = "Not SD printing"
	DonePrintingFile = "Done printing file"
)

// Endstop prefixes
const (
	EndstopXMin   = "x_min:"
	EndstopXMax   = "x_max:"
	EndstopYMin   = "y_min:"
	EndstopYMax   = "y_max:"
	EndstopZMin   = "z_min:"
	EndstopZMax   = "z_max:"
	EndstopZProbe = "z_probe:"
	EndstopFilRun = "filament:"
)

// Timeouts (in seconds)
const (
	PrinterTimeOut        = 10
	InformationUpdateTime = 4
)

// DeleteGCodeComments strips G-code inline comments starting with ';' and trims surrounding whitespace.
func DeleteGCodeComments(command string) string {
	before, _, _ := strings.Cut(command, ";")
	return strings.TrimSpace(before)
}

// DeleteComments_GCode is kept for backward compatibility.
func DeleteComments_GCode(command string) string {
	return DeleteGCodeComments(command)
}
