package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type FirmwareProfile string

const (
	FirmwareMarlin  FirmwareProfile = "Marlin"
	FirmwareAliPri  FirmwareProfile = "AliPri"
	FirmwareKlipper FirmwareProfile = "Klipper"
)

type ProtocolHandler interface {
	Name() FirmwareProfile
	Banner(p *VirtualPrinter) [][]byte
	HandleCommand(p *VirtualPrinter, rawLine string) [][]byte
	TelemetryTick(p *VirtualPrinter, tick int64, emitLog bool) [][]byte
}

func newProtocolHandler(profile FirmwareProfile) ProtocolHandler {
	switch profile {
	case FirmwareAliPri:
		return &aliPriProtocol{}
	case FirmwareKlipper:
		return &klipperProtocol{}
	default:
		return &marlinProtocol{}
	}
}

// ---------- Marlin Protocol (LF terminated) ----------

type marlinProtocol struct{}

func (m *marlinProtocol) Name() FirmwareProfile { return FirmwareMarlin }

func (m *marlinProtocol) Banner(p *VirtualPrinter) [][]byte {
	return [][]byte{
		[]byte("start\n"),
		[]byte("echo:Marlin 2.1.2\n"),
		[]byte(fmt.Sprintf(
			"FIRMWARE_NAME:Marlin 2.1.2 (Mock) PROTOCOL_VERSION:1.0 MACHINE_TYPE:%s EXTRUDER_COUNT:1 UUID:%s\n",
			p.name, p.id,
		)),
		[]byte("Cap:AUTOREPORT_TEMP:1\n"),
		[]byte("Cap:SDCARD:1\n"),
	}
}

func (m *marlinProtocol) HandleCommand(p *VirtualPrinter, rawLine string) [][]byte {
	line := strings.TrimSpace(rawLine)
	if idx := strings.IndexByte(line, ';'); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if line == "" {
		return [][]byte{[]byte("ok\n")}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.sdUploading {
		if strings.HasPrefix(strings.ToUpper(line), "M29") {
			p.sdUploading = false
			return [][]byte{
				[]byte("Done saving file.\n"),
				[]byte("ok\n"),
			}
		}
		p.sdTotalBytes += int64(len(line)) + 1
		return [][]byte{[]byte("ok\n")}
	}

	fields := strings.Fields(line)
	cmd := strings.ToUpper(fields[0])

	switch cmd {
	case "M115":
		return [][]byte{
			[]byte(fmt.Sprintf(
				"FIRMWARE_NAME:Marlin 2.1.2 (Mock) PROTOCOL_VERSION:1.0 MACHINE_TYPE:%s EXTRUDER_COUNT:1 UUID:%s\n",
				p.name, p.id,
			)),
			[]byte("Cap:AUTOREPORT_TEMP:1\n"),
			[]byte("Cap:SDCARD:1\n"),
			[]byte("ok\n"),
		}
	case "M105":
		return [][]byte{
			[]byte(fmt.Sprintf(
				"ok T:%.1f /%.1f B:%.1f /%.1f @:0 B@:0\n",
				p.nozzleTemp, p.nozzleTarget, p.bedTemp, p.bedTarget,
			)),
		}
	case "M114":
		return [][]byte{
			[]byte(fmt.Sprintf(
				"X:%.2f Y:%.2f Z:%.2f E:%.2f Count X:0 Y:0 Z:0\n",
				p.x, p.y, p.z, p.e,
			)),
			[]byte("ok\n"),
		}
	case "M27":
		if p.printing {
			done := int64(float64(p.sdTotalBytes) * float64(p.progress) / 100.0)
			return [][]byte{
				[]byte(fmt.Sprintf("SD printing byte %d/%d\n", done, p.sdTotalBytes)),
				[]byte("ok\n"),
			}
		}
		return [][]byte{
			[]byte("Not SD printing\n"),
			[]byte("ok\n"),
		}
	case "M28":
		p.sdUploading = true
		p.sdTotalBytes = 0
		fileName := "job.gco"
		if len(fields) > 1 {
			fileName = fields[1]
		}
		return [][]byte{
			[]byte(fmt.Sprintf("Writing to file: %s\n", fileName)),
			[]byte("ok\n"),
		}
	case "M23":
		fileName := "job.gco"
		if len(fields) > 1 {
			fileName = fields[1]
		}
		if p.sdTotalBytes == 0 {
			p.sdTotalBytes = 100000
		}
		return [][]byte{
			[]byte(fmt.Sprintf("File opened: %s Size: %d\n", fileName, p.sdTotalBytes)),
			[]byte("File selected\n"),
			[]byte("ok\n"),
		}
	case "M24":
		p.printing = true
		p.paused = false
		if p.nozzleTarget < 180 {
			p.nozzleTarget = 210
		}
		if p.bedTarget < 40 {
			p.bedTarget = 60
		}
		p.fanSpeed = 200
		return [][]byte{[]byte("ok\n")}
	case "M25":
		p.paused = true
		return [][]byte{[]byte("ok\n")}
	case "M524":
		p.printing = false
		p.paused = false
		p.progress = 0
		return [][]byte{[]byte("ok\n")}
	case "M104", "M109":
		if val, ok := parseParamFloat(fields[1:], 'S'); ok {
			p.nozzleTarget = float32(val)
		}
		return [][]byte{[]byte("ok\n")}
	case "M140", "M190":
		if val, ok := parseParamFloat(fields[1:], 'S'); ok {
			p.bedTarget = float32(val)
		}
		return [][]byte{[]byte("ok\n")}
	case "M106":
		if val, ok := parseParamFloat(fields[1:], 'S'); ok {
			p.fanSpeed = clampUint8(val)
		} else {
			p.fanSpeed = 255
		}
		return [][]byte{[]byte("ok\n")}
	case "M107":
		p.fanSpeed = 0
		return [][]byte{[]byte("ok\n")}
	case "G90":
		p.relativeMode = false
		return [][]byte{[]byte("ok\n")}
	case "G91":
		p.relativeMode = true
		return [][]byte{[]byte("ok\n")}
	case "G28":
		applyHomeLocked(p, fields[1:])
		return [][]byte{[]byte("ok\n")}
	case "G0", "G1":
		applyMoveLocked(p, fields[1:])
		return [][]byte{[]byte("ok\n")}
	default:
		return [][]byte{[]byte("ok\n")}
	}
}

func (m *marlinProtocol) TelemetryTick(p *VirtualPrinter, tick int64, emitLog bool) [][]byte {
	p.mu.Lock()
	nozzle, nozzleT := p.nozzleTemp, p.nozzleTarget
	bed, bedT := p.bedTemp, p.bedTarget
	x, y, z, e := p.x, p.y, p.z, p.e
	printing, paused := p.printing, p.paused
	progress, total := p.progress, p.sdTotalBytes
	p.mu.Unlock()

	frames := [][]byte{
		[]byte(fmt.Sprintf("T:%.1f /%.1f B:%.1f /%.1f\n", nozzle, nozzleT, bed, bedT)),
		[]byte(fmt.Sprintf("X:%.2f Y:%.2f Z:%.2f E:%.2f Count X:0 Y:0 Z:0\n", x, y, z, e)),
	}

	if printing {
		if paused {
			frames = append(frames, []byte("//action:paused\n"))
		} else {
			done := int64(float64(total) * float64(progress) / 100.0)
			frames = append(frames, []byte(fmt.Sprintf("SD printing byte %d/%d\n", done, total)))
		}
	}

	if emitLog && tick%10 == 0 {
		frames = append(frames, []byte(fmt.Sprintf("echo:mock telemetry tick=%d temp=%.1f\n", tick, nozzle)))
	}

	return frames
}

// ---------- AliPri Protocol (CRLF terminated) ----------

type aliPriProtocol struct{}

func (a *aliPriProtocol) Name() FirmwareProfile { return FirmwareAliPri }

func (a *aliPriProtocol) Banner(p *VirtualPrinter) [][]byte {
	return [][]byte{
		[]byte("Firmware:AliPri 1.1\r\n"),
		[]byte("M_Type:FDM 3D PRINTER\r\n"),
		[]byte("M_Width:250\r\n"),
		[]byte("M_Length:250\r\n"),
		[]byte("M_Height:300\r\n"),
		[]byte("M_Buff_Len:128\r\n"),
	}
}

func (a *aliPriProtocol) HandleCommand(p *VirtualPrinter, rawLine string) [][]byte {
	line := strings.TrimSpace(rawLine)
	if idx := strings.IndexByte(line, ';'); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if line == "" {
		// Keepalive ping from AliPri.CheckConnection
		return [][]byte{[]byte("ok\r\n")}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	fields := strings.Fields(line)
	cmd := strings.ToUpper(fields[0])

	switch cmd {
	case "M115", "SYNC":
		return append(a.Banner(p), []byte("ok\r\n"))
	case "M104", "M109":
		if val, ok := parseParamFloat(fields[1:], 'S'); ok {
			p.nozzleTarget = float32(val)
		}
	case "M140", "M190":
		if val, ok := parseParamFloat(fields[1:], 'S'); ok {
			p.bedTarget = float32(val)
		}
	case "M106":
		if val, ok := parseParamFloat(fields[1:], 'S'); ok {
			p.fanSpeed = clampUint8(val)
		} else {
			p.fanSpeed = 255
		}
	case "M107":
		p.fanSpeed = 0
	case "G90":
		p.relativeMode = false
	case "G91":
		p.relativeMode = true
	case "G28":
		applyHomeLocked(p, fields[1:])
	case "G0", "G1":
		applyMoveLocked(p, fields[1:])
	}

	return [][]byte{[]byte("ok\r\n")}
}

func (a *aliPriProtocol) TelemetryTick(p *VirtualPrinter, tick int64, emitLog bool) [][]byte {
	p.mu.Lock()
	nozzle, nozzleT := int(p.nozzleTemp), int(p.nozzleTarget)
	bed, bedT := int(p.bedTemp), int(p.bedTarget)
	fan := p.fanSpeed
	x, y, z := p.x, p.y, p.z
	p.mu.Unlock()

	frames := [][]byte{
		[]byte(fmt.Sprintf("N0:%d/%d\r\n", nozzle, nozzleT)),
		[]byte(fmt.Sprintf("B0:%d/%d\r\n", bed, bedT)),
		[]byte(fmt.Sprintf("FAN:F0/T%d\r\n", fan)),
		[]byte(fmt.Sprintf("X:%.2f\r\n", x)),
		[]byte(fmt.Sprintf("Y:%.2f\r\n", y)),
		[]byte(fmt.Sprintf("Z:%.2f\r\n", z)),
	}

	if emitLog && tick%10 == 0 {
		frames = append(frames, []byte(fmt.Sprintf("Information:mock tick %d (nozzle %dC)\r\n", tick, nozzle)))
	}

	return frames
}

// ---------- Klipper Protocol (JSON-RPC frames) ----------

type klipperProtocol struct{}

func (k *klipperProtocol) Name() FirmwareProfile { return FirmwareKlipper }

func (k *klipperProtocol) Banner(p *VirtualPrinter) [][]byte {
	return k.TelemetryTick(p, 0, false)
}

func (k *klipperProtocol) HandleCommand(p *VirtualPrinter, rawLine string) [][]byte {
	return k.TelemetryTick(p, 0, false)
}

func (k *klipperProtocol) TelemetryTick(p *VirtualPrinter, _ int64, _ bool) [][]byte {
	p.mu.Lock()
	nozzle := float64(p.nozzleTemp)
	bed := float64(p.bedTemp)
	x, y, z, e := float64(p.x), float64(p.y), float64(p.z), float64(p.e)
	progress := float64(p.progress) / 100.0
	p.mu.Unlock()

	payload := map[string]any{
		"jsonrpc": "2.0",
		"method":  "notify_status_update",
		"params": []any{
			map[string]any{
				"extruder": map[string]any{
					"temperature": nozzle,
				},
				"heater_bed": map[string]any{
					"power": bed,
				},
				"toolhead": map[string]any{
					"position": []float64{x, y, z, e},
				},
				"virtual_sdcard": map[string]any{
					"progress": progress,
				},
			},
		},
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return nil
	}
	return [][]byte{raw}
}

// ---------- Shared G-code helpers ----------

func parseParamFloat(args []string, prefix byte) (float64, bool) {
	for _, arg := range args {
		if len(arg) > 1 && (arg[0] == prefix || arg[0] == prefix+32) {
			val, err := strconv.ParseFloat(arg[1:], 64)
			if err == nil {
				return val, true
			}
		}
	}
	return 0, false
}

func clampUint8(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func clampCoord(v, max float32) float32 {
	if v < 0 {
		return 0
	}
	if v > max {
		return max
	}
	return v
}

func applyHomeLocked(p *VirtualPrinter, args []string) {
	if len(args) == 0 {
		p.x, p.y, p.z = 0, 0, 0
		return
	}
	for _, arg := range args {
		u := strings.ToUpper(arg)
		if strings.HasPrefix(u, "X") {
			p.x = 0
		}
		if strings.HasPrefix(u, "Y") {
			p.y = 0
		}
		if strings.HasPrefix(u, "Z") {
			p.z = 0
		}
	}
}

func applyMoveLocked(p *VirtualPrinter, args []string) {
	if v, ok := parseParamFloat(args, 'X'); ok {
		if p.relativeMode {
			p.x = clampCoord(p.x+float32(v), 250)
		} else {
			p.x = clampCoord(float32(v), 250)
		}
	}
	if v, ok := parseParamFloat(args, 'Y'); ok {
		if p.relativeMode {
			p.y = clampCoord(p.y+float32(v), 250)
		} else {
			p.y = clampCoord(float32(v), 250)
		}
	}
	if v, ok := parseParamFloat(args, 'Z'); ok {
		if p.relativeMode {
			p.z = clampCoord(p.z+float32(v), 300)
		} else {
			p.z = clampCoord(float32(v), 300)
		}
	}
	if v, ok := parseParamFloat(args, 'E'); ok {
		if p.relativeMode {
			p.e += float32(v)
		} else {
			p.e = float32(v)
		}
	}
}
