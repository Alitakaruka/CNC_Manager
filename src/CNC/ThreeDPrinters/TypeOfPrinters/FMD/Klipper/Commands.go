package klipper

import "encoding/json"

type Inform struct {
	Jsonrpc string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  []struct {
		MoonrakerStats struct {
			Time     float64 `json:"time"`
			CPUUsage float64 `json:"cpu_usage"`
			Memory   int     `json:"memory"`
			MemUnits string  `json:"mem_units"`
		} `json:"moonraker_stats"`
		CPUTemp interface{} `json:"cpu_temp"`
		Network struct {
			Lo struct {
				RxBytes   int     `json:"rx_bytes"`
				TxBytes   int     `json:"tx_bytes"`
				RxPackets int     `json:"rx_packets"`
				TxPackets int     `json:"tx_packets"`
				RxErrs    int     `json:"rx_errs"`
				TxErrs    int     `json:"tx_errs"`
				RxDrop    int     `json:"rx_drop"`
				TxDrop    int     `json:"tx_drop"`
				Bandwidth float64 `json:"bandwidth"`
			} `json:"lo"`
			Enp9S0 struct {
				RxBytes   int     `json:"rx_bytes"`
				TxBytes   int     `json:"tx_bytes"`
				RxPackets int     `json:"rx_packets"`
				TxPackets int     `json:"tx_packets"`
				RxErrs    int     `json:"rx_errs"`
				TxErrs    int     `json:"tx_errs"`
				RxDrop    int     `json:"rx_drop"`
				TxDrop    int     `json:"tx_drop"`
				Bandwidth float64 `json:"bandwidth"`
			} `json:"enp9s0"`
			Wlp5S0 struct {
				RxBytes   int     `json:"rx_bytes"`
				TxBytes   int     `json:"tx_bytes"`
				RxPackets int     `json:"rx_packets"`
				TxPackets int     `json:"tx_packets"`
				RxErrs    int     `json:"rx_errs"`
				TxErrs    int     `json:"tx_errs"`
				RxDrop    int     `json:"rx_drop"`
				TxDrop    int     `json:"tx_drop"`
				Bandwidth float64 `json:"bandwidth"`
			} `json:"wlp5s0"`
		} `json:"network"`
		SystemCPUUsage struct {
			CPU  float64 `json:"cpu"`
			CPU0 float64 `json:"cpu0"`
			CPU1 float64 `json:"cpu1"`
		} `json:"system_cpu_usage"`
		SystemMemory struct {
			Total     int `json:"total"`
			Available int `json:"available"`
			Used      int `json:"used"`
		} `json:"system_memory"`
		WebsocketConnections int `json:"websocket_connections"`
	} `json:"params"`
}

type Package struct {
	Jsonrpc string            `json:"jsonrpc"`
	Method  string            `json:"method"`
	Params  []json.RawMessage `json:"params"`
}

const (
	GCodeResponce     = `notify_gcode_response`
	ProcUpdate        = `notify_proc_stat_update`
	UpdatePrinterData = "notify_status_update"
)

type NotifyParamsHeaters struct {
	Extruder struct {
		Temperature float64 `json:"temperature"`
	} `json:"extruder"`

	HeaterBed struct {
		Power float64 `json:"power"`
	} `json:"heater_bed"`

	PrintStats struct {
		TotalDuration float64 `json:"total_duration"`
		PrintDuration float64 `json:"print_duration"`
		FilamentUsed  float64 `json:"filament_used"`
	} `json:"print_stats"`

	VirtualSDCard struct {
		Progress     float64 `json:"progress"`
		FilePosition int64   `json:"file_position"`
	} `json:"virtual_sdcard"`

	Toolhead struct {
		PrintTime          float64    `json:"print_time"`
		EstimatedPrintTime float64    `json:"estimated_print_time"`
		Position           [4]float64 `json:"position"`
	} `json:"toolhead"`
}

const startUpdateDevices = `{
  "jsonrpc": "2.0",
  "method": "printer.objects.subscribe",
  "params": {
    "objects": {
      "extruder": null,
      "heater_bed": null,
      "print_stats": null,
      "virtual_sdcard": null,
      "toolhead": null,
      "fan": null
    }
  },
  "id": 10
}`

const UpdateAll = `{
  "jsonrpc": "2.0",
  "method": "printer.objects.list",
  "params": {},
  "id": 1
}`

const FullPrinterInfo = `{
    "jsonrpc": "2.0",
    "method": "printer.info",
    "id": 5445
}`
