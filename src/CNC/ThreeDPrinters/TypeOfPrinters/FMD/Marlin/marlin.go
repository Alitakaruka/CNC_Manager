package Marlin

import (
	"CNCManager/src/CNC/CNCService"
	"bytes"
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
)

const (
	MaxTempNozzle = 300
	MinTempNozzle = -14
	MaxTempBed    = 100
	MinTempBed    = -14
)

type HeaterState struct {
	CurTemp  float32
	NeedTemp float32
}

type FirmwareInfo struct {
	Name            string
	ProtocolVersion string
	MachineType     string
	ExtruderCount   int
	UUID            string
}

type marlinExtrasJSON struct {
	NozzleTemp string        `json:"nozzleTemp"`
	BedTemp    string        `json:"bedTemp"`
	Fans       map[int]uint8 `json:"fans"`
}

type MarlinDevice struct {
	coreHeandles CNCService.CoreHeandles
	mut          sync.Mutex

	Extruder1 HeaterState
	Extruder2 HeaterState
	Bed       HeaterState
	Chamber   HeaterState

	ExtruderPos float32

	Fans         map[int]uint8
	Endstops     map[string]string
	Capabilities map[string]bool
	Firmware     FirmwareInfo
}

// IsMarlinPackage reports whether an initial byte payload looks like Marlin serial output.
func IsMarlinPackage(pkg []byte) bool {
	trimmed := bytes.TrimSpace(pkg)
	if len(trimmed) == 0 {
		return false
	}
	// Reject JSON payloads (e.g. Klipper/Moonraker RPC) immediately.
	if trimmed[0] == '{' || trimmed[0] == '[' {
		return false
	}

	lines := MarlinReadCommands(pkg)
	if len(lines) == 0 {
		lines = strings.Split(string(trimmed), EndOfData)
	}

	for _, raw := range lines {
		if isMarlinLine(normalizeLine(raw)) {
			return true
		}
	}
	return false
}

func isMarlinLine(line string) bool {
	if line == "" {
		return false
	}

	if strings.Contains(strings.ToLower(line), "marlin") {
		return true
	}

	switch {
	case line == StartBanner,
		line == BufferACK,
		line == Wait,
		strings.HasPrefix(line, BufferACK+" "),
		strings.HasPrefix(line, EchoPrefix),
		strings.HasPrefix(line, CapPrefix),
		strings.HasPrefix(line, FirmwareName),
		strings.HasPrefix(line, ActionPrefix),
		strings.HasPrefix(line, Error),
		strings.HasPrefix(line, Warning),
		strings.HasPrefix(line, Resend):
		return true
	}

	if _, ok := parsePosition(line); ok {
		return true
	}
	if _, ok := parseTemperatures(line); ok {
		return true
	}
	if _, _, _, _, ok := parseSDStatus(line); ok {
		return true
	}
	if _, _, ok := parseEndstop(line); ok {
		return true
	}

	return false
}

// MarlinReadCommands splits a raw byte stream into complete newline-terminated lines.
func MarlinReadCommands(txBytes []byte) []string {
	lineBuf := make([]byte, 0, 128)
	result := make([]string, 0, 16)
	suffix := []byte(EndOfData)

	for _, b := range txBytes {
		lineBuf = append(lineBuf, b)
		if bytes.HasSuffix(lineBuf, suffix) {
			result = append(result, string(lineBuf))
			lineBuf = lineBuf[:0]
		}
	}
	return result
}

func (m *MarlinDevice) GetHeandles() CNCService.Heandles {
	return CNCService.Heandles{
		Init:            m.Init,
		GetJsonData:     m.GetJsonData,
		ParseCommand:    m.ParseCommand,
		PrepareCommands: m.PrepareCommands,
		ExecuteTask:     m.ExecuteTask,
		SetHandShake: func(heandles CNCService.CoreHeandles) {
			m.coreHeandles = heandles
		},

		SyncBuffers:     m.SyncBuffers,
		CheckConnection: nil,
		StartWatchcDog:  nil,
		SendGCode: func(command []byte) error {
			return m.coreHeandles.SendMessage(append(command, []byte(EndOfData)...))
		},
	}
}

func (m *MarlinDevice) Init() error {
	m.mut.Lock()
	m.ensureMapsLocked()
	m.mut.Unlock()

	limitSetings := CNCService.TransmitterSettings{
		LimitPerCommand: 128,
		FreeSpace:       1,
		ByCommands:      true,
	}

	m.coreHeandles.InitTransitter(limitSetings)

	// Send initial discovery commands (fewer than DefaultCommandBuffer so Init never blocks
	// before CNCCore starts reading "ok" acknowledgements).
	initCommands := []string{
		GetFirmwareInfo,
		GetTemps,
		GetPosition,
	}
	// fmt.Print("init\n")
	for _, cmd := range initCommands {
		if err := m.sendCommand(cmd); err != nil {
			return err
		}
	}
	return nil
}

func (m *MarlinDevice) GetJsonData() any {
	m.mut.Lock()
	defer m.mut.Unlock()

	fans := make(map[int]uint8, len(m.Fans))
	for k, v := range m.Fans {
		fans[k] = v
	}

	return marlinExtrasJSON{
		NozzleTemp: formatTempPair(m.Extruder1),
		BedTemp:    formatTempPair(m.Bed),
		Fans:       fans,
	}
}

func (m *MarlinDevice) PrepareCommands(ctx context.Context, rx chan string, tx chan byte) {
	lineBuf := make([]byte, 0, 128)
	suffix := []byte(EndOfData)

	for {
		select {
		case <-ctx.Done():
			return
		case b, ok := <-tx:
			if !ok {
				return
			}
			lineBuf = append(lineBuf, b)
			if bytes.HasSuffix(lineBuf, suffix) {
				line := string(lineBuf)
				lineBuf = lineBuf[:0]
				select {
				case rx <- line:
				case <-ctx.Done():
					return
				}
				continue
			}
			if len(lineBuf) >= MaxLineLength {
				lineBuf = lineBuf[:0]
			}
		}
	}
}

func (m *MarlinDevice) ExecuteTask(task *CNCService.Task) {
	m.writeLog(CNCService.LogLevelInformation, "Start printing")

	lines := strings.Split(string(task.File), "\n")
	counter := 0
	// m.coreHeandles.SendMessage([]byte(InitMemory + EndOfData))

	// m.coreHeandles.SendMessage([]byte(CheckMemory + EndOfData))
	// m.coreHeandles.SendMessage([]byte(StartWriteFile + " test.gcode" + EndOfData))

	// limitSetings := CNCService.TransmitterSettings{
	// 	LimitPerCommand: 96,
	// 	CurrentFree:     DefaultCommandBuffer,
	// 	ByCommands:      true,
	// 	IsNeedcheck:     false}

	// m.coreHeandles.SetLimitsByWriting(limitSetings)
	// pkgCounter := 0
	// pkg := ""
	// for _, rawLine := range lines {
	// 	counter++
	// 	fmt.Printf("p: %v\n", p)
	// 	task.SetProgress(p)

	// 	if pkgCounter == 10 {
	// 		m.coreHeandles.SendMessage([]byte(pkg))
	// 		pkg = ""
	// 		pkgCounter = 0
	// 	}
	// 	cmd := DeleteGCodeComments(rawLine)
	// 	if cmd == "" {
	// 		continue
	// 	}
	// 	pkg += cmd
	// 	pkgCounter++
	// 	time.Sleep(time.Millisecond * 100)
	// }

	// limitSetings.IsNeedcheck = true
	// m.coreHeandles.SetLimitsByWriting(limitSetings)

	// m.coreHeandles.SetLimitsByWriting(limitSetings)
	// m.coreHeandles.SendMessage([]byte(StopWriteFile + EndOfData))
	// m.coreHeandles.SendMessage([]byte(SelectFile + " test.gcode"))
	// m.coreHeandles.SendMessage([]byte(StartPrint))

	for _, rawLine := range lines {
		counter++
		task.Wait()

		if task.IsCancel() {
			return
		}

		cmd := DeleteGCodeComments(rawLine)
		if cmd == "" {
			continue
		}

		if err := m.sendCommand(cmd); err != nil {
			m.writeLog(CNCService.LogLevelError, err.Error())
			log.Println(err)
			return
		}
		p := float32(counter) / float32(len(lines)) * 100.0

		task.SetProgress(float32(p))
	}

	m.writeLog(CNCService.LogLevelSuccess, "Print task finished")
}

// func (m *MarlinDevice) CheckConnection(ctx context.Context) {
// 	checker := time.NewTicker(InformationUpdateTime * time.Second)
// 	defer checker.Stop()

// 	for {
// 		select {
// 		case <-ctx.Done():
// 			return
// 		case <-checker.C:
// 			if err := m.sendCommand(GetTemps); err != nil {
// 				m.writeLog(CNCService.LogLevelError, err.Error())
// 				log.Println(err)
// 			}
// 		}
// 	}
// }

func (m *MarlinDevice) SyncBuffers() {
	if err := m.sendCommand(WaitForMoves); err != nil {
		m.writeLog(CNCService.LogLevelError, err.Error())
		log.Println(err)
	}
}

func (m *MarlinDevice) ensureMapsLocked() {
	if m.Fans == nil {
		m.Fans = make(map[int]uint8)
	}
	if m.Endstops == nil {
		m.Endstops = make(map[string]string)
	}
	if m.Capabilities == nil {
		m.Capabilities = make(map[string]bool)
	}
}

func (m *MarlinDevice) ack() {
	if m.coreHeandles.DeviceACK != nil {
		m.coreHeandles.DeviceACK()
	}
}

func (m *MarlinDevice) notifyChanged() {
	if m.coreHeandles.ModifyCharge != nil {
		m.coreHeandles.ModifyCharge()
	}
}

func (m *MarlinDevice) writeLog(level, msg string) {
	if msg != "" && m.coreHeandles.WriteLog != nil {
		m.coreHeandles.WriteLog(level, msg)
	}
}

func (m *MarlinDevice) sendCommand(cmd string) error {
	if m.coreHeandles.SendMessage == nil {
		return nil
	}
	return m.coreHeandles.SendMessage([]byte(cmd + EndOfData))
}

func (m *MarlinDevice) closeConn(reason string) {
	if m.coreHeandles.Close != nil {
		m.coreHeandles.Close(reason)
	}
}

func formatTempPair(h HeaterState) string {
	return fmt.Sprintf("%.1f / %.1f", h.CurTemp, h.NeedTemp)
}
