package Marlin

import (
	"CNCManager/src/CNC/CNCService"
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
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

const (
	sdFlushDelay         = 300 * time.Millisecond
	sdSelectDelay        = 200 * time.Millisecond
	robinPostUploadDelay = 500 * time.Millisecond
	robinSilentAckWait   = 900 * time.Millisecond
	sdStartGracePeriod   = 6 * time.Second
	sdPollInterval       = 3 * time.Second
	sdControlTick        = 250 * time.Millisecond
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

	// SD upload & SD print tracking (protected by mut).
	connectionAddr string
	ackSeq         uint64
	sdUploading    bool
	sdPrinting     bool
	sdSeenActive   bool
	sdDone         bool
	sdProgress     float32
	sdStartedAt    time.Time
	sdError        string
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
		FreeSpace:       DefaultCommandBuffer,
		ByCommands:      true,
	}

	m.coreHeandles.InitTransitter(limitSetings)

	initCommands := []string{
		GetFirmwareInfo,
		GetTemps,
		GetPosition,
	}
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

// ExecuteTask uploads the G-code file to the printer's SD card (via fast MKS Robin HTTP
// upload when available, or standard M28/M29 otherwise), starts SD execution (M23/M24),
// and monitors progress via M27/M997 with Pause/Resume/Stop support.
func (m *MarlinDevice) ExecuteTask(task *CNCService.Task) {
	commands := extractGCodeCommands(task.File)
	if len(commands) == 0 {
		m.writeLog(CNCService.LogLevelWarning, "Empty G-code file")
		return
	}

	fileName := DefaultSDFileName
	usedFastHTTP := false

	// Phase 1: Upload G-code to SD card.
	// Prefer fast HTTP POST /upload on port 80 for MKS Robin WiFi printers.
	if host := m.getRobinHTTPHost(); host != "" {
		payload := []byte(strings.Join(commands, EndOfData) + EndOfData)
		err := m.uploadToRobinHTTP(task, host, fileName, payload)
		if err == nil {
			usedFastHTTP = true
		} else if errors.Is(err, errRobinHTTPConnect) {
			log.Printf("[Marlin] Robin HTTP port 80 unavailable (%v), falling back to M28/M29", err)
			m.writeLog(CNCService.LogLevelWarning, "Fast HTTP upload unavailable, falling back to M28/M29")
		} else {
			m.writeLog(CNCService.LogLevelError, err.Error())
			log.Printf("[Marlin] Robin HTTP upload error: %v", err)
			return
		}
	}

	if !usedFastHTTP {
		if err := m.uploadToSD(task, fileName, commands); err != nil {
			m.writeLog(CNCService.LogLevelError, err.Error())
			log.Printf("[Marlin] SD upload error: %v", err)
			return
		}
	}
	if task.IsCancel() {
		return
	}

	// Phase 2: Select file and start printing from SD card.
	if err := m.startSDPrint(fileName, usedFastHTTP); err != nil {
		m.writeLog(CNCService.LogLevelError, err.Error())
		log.Printf("[Marlin] SD start error: %v", err)
		return
	}

	// Phase 3: Monitor SD print progress and handle Pause / Resume / Stop.
	m.monitorSDPrint(task)
}

func extractGCodeCommands(file []byte) []string {
	rawLines := strings.Split(string(file), "\n")
	commands := make([]string, 0, len(rawLines))
	for _, rawLine := range rawLines {
		cmd := DeleteGCodeComments(rawLine)
		if cmd != "" {
			commands = append(commands, cmd)
		}
	}
	return commands
}

func (m *MarlinDevice) uploadToSD(task *CNCService.Task, fileName string, commands []string) error {
	m.mut.Lock()
	m.sdUploading = true
	m.sdPrinting = false
	m.sdDone = false
	m.sdSeenActive = false
	m.sdProgress = 0
	m.sdError = ""
	m.mut.Unlock()

	defer func() {
		m.mut.Lock()
		m.sdUploading = false
		m.mut.Unlock()
	}()
	var (
		wdMu      sync.Mutex
		wdStopped bool
		wd        *CNCService.WatchDog
		wfKill    func()
	)

	wfKill = func() {
		wdMu.Lock()
		if wdStopped {
			wdMu.Unlock()
			return
		}
		m.ack()
		wd = CNCService.NewWatchDog(5, wfKill)
		wdMu.Unlock()
	}

	wdAlive := func() {
		wdMu.Lock()
		if !wdStopped && wd != nil {
			wd.Alive()
		}
		wdMu.Unlock()
	}

	wd = CNCService.NewWatchDog(5, wfKill)
	defer func() {
		wdMu.Lock()
		wdStopped = true
		if wd != nil {
			wd.Close()
		}
		wdMu.Unlock()
	}()

	log.Printf("[Marlin] Uploading %d G-code lines to SD file %s", len(commands), fileName)
	m.writeLog(CNCService.LogLevelInformation, fmt.Sprintf("Uploading %d lines to SD (%s)...", len(commands), fileName))

	if err := m.sendCommand(InitMemory); err != nil {
		return fmt.Errorf("SD init (M21) failed: %w", err)
	}
	wdAlive()
	if err := m.sendCommand(fmt.Sprintf(DeleteSDFile, fileName)); err != nil {
		return fmt.Errorf("SD delete old file (M30) failed: %w", err)
	}
	wdAlive()

	if err := m.sendCommand(StartWriteFile + " " + fileName); err != nil {
		return fmt.Errorf("SD open file (M28) failed: %w", err)
	}
	wdAlive()

	total := len(commands)
	for i, cmd := range commands {
		task.Wait()
		if task.IsCancel() {
			log.Printf("[Marlin] SD upload cancelled at line %d/%d", i, total)
			_ = m.sendCommand(StopWriteFile)
			_ = m.sendCommand(fmt.Sprintf(DeleteSDFile, fileName))
			m.writeLog(CNCService.LogLevelWarning, "SD upload cancelled")
			return nil
		}

		if sdErr := m.getSDError(); sdErr != "" {
			_ = m.sendCommand(StopWriteFile)
			return fmt.Errorf("SD card error during upload: %s", sdErr)
		}

		if err := m.sendCommand(cmd); err != nil {
			return fmt.Errorf("upload failed at line %d/%d (%s): %w", i+1, total, cmd, err)
		}
		wdAlive()

		p := float32(i+1) / float32(total) * 100.0
		task.SetProgress(p)
	}

	if err := m.sendCommand(StopWriteFile); err != nil {
		return fmt.Errorf("SD close file (M29) failed: %w", err)
	}

	time.Sleep(sdFlushDelay)

	if sdErr := m.getSDError(); sdErr != "" {
		return fmt.Errorf("SD card error after upload: %s", sdErr)
	}

	log.Printf("[Marlin] Upload to %s finished (%d lines)", fileName, total)
	m.writeLog(CNCService.LogLevelSuccess, fmt.Sprintf("Uploaded to SD (%s), starting print", fileName))
	return nil
}

func (m *MarlinDevice) startSDPrint(fileName string, allowSilentAck bool) error {
	m.mut.Lock()
	m.sdPrinting = true
	m.sdSeenActive = false
	m.sdDone = false
	m.sdProgress = 0
	m.sdStartedAt = time.Now()
	m.sdError = ""
	m.mut.Unlock()

	if allowSilentAck {
		time.Sleep(robinPostUploadDelay)
	}

	sendStart := func(cmd string) error {
		if allowSilentAck {
			return m.sendCommandAllowSilent(cmd, robinSilentAckWait)
		}
		return m.sendCommand(cmd)
	}

	if err := sendStart(SelectFile + " " + fileName); err != nil {
		m.clearSDPrinting()
		return fmt.Errorf("SD select file (M23) failed: %w", err)
	}

	time.Sleep(sdSelectDelay)

	if err := sendStart(StartPrint); err != nil {
		m.clearSDPrinting()
		return fmt.Errorf("SD start print (M24) failed: %w", err)
	}

	log.Printf("[Marlin] Started SD print: %s", fileName)
	m.writeLog(CNCService.LogLevelInformation, "SD print started: "+fileName)
	return nil
}

// sendCommandAllowSilent sends a command and waits briefly for an ACK.
// On MKS Robin WiFi right after an HTTP port 80 upload, M23/M24 execute cleanly
// on the printer without returning "ok\n" on port 8080; releasing the token once
// prevents leaking Transmitter buffer slots across consecutive prints.
func (m *MarlinDevice) sendCommandAllowSilent(cmd string, wait time.Duration) error {
	before := m.getAckSeq()
	if err := m.sendCommand(cmd); err != nil {
		return err
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if m.getAckSeq() > before {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	m.ack()
	return nil
}

func (m *MarlinDevice) monitorSDPrint(task *CNCService.Task) {
	defer m.clearSDPrinting()

	task.SetProgress(0)
	sdPaused := false
	lastPoll := time.Now()

	ticker := time.NewTicker(sdControlTick)
	defer ticker.Stop()

	for range ticker.C {
		if task.IsCancel() {
			log.Printf("[Marlin] Stopping SD print on user cancel")
			_ = m.sendCommand(PausePrint)
			_ = m.sendCommand(StopPrint)
			_ = m.sendCommand(SetSDPosition)
			_ = m.sendCommand(ExtruderOff)
			_ = m.sendCommand(BedOff)
			m.writeLog(CNCService.LogLevelWarning, "SD print stopped")
			return
		}

		wantPause := task.IsPaused()
		if wantPause && !sdPaused {
			if err := m.sendCommand(PausePrint); err != nil {
				log.Printf("[Marlin] Pause SD print (M25) failed: %v", err)
				m.writeLog(CNCService.LogLevelError, err.Error())
				return
			}
			sdPaused = true
			m.writeLog(CNCService.LogLevelWarning, "SD print paused")
		} else if !wantPause && sdPaused {
			if err := m.sendCommand(StartPrint); err != nil {
				log.Printf("[Marlin] Resume SD print (M24) failed: %v", err)
				m.writeLog(CNCService.LogLevelError, err.Error())
				return
			}
			sdPaused = false
			m.writeLog(CNCService.LogLevelInformation, "SD print resumed")
		}

		m.mut.Lock()
		done := m.sdDone
		progress := m.sdProgress
		m.mut.Unlock()

		if progress > 0 {
			task.SetProgress(progress)
		}
		if done {
			task.SetProgress(100.0)
			log.Printf("[Marlin] SD print finished")
			m.writeLog(CNCService.LogLevelSuccess, "Print task finished")
			return
		}

		if !sdPaused && time.Since(lastPoll) >= sdPollInterval {
			lastPoll = time.Now()
			if err := m.sendCommand(GetPrintStatus); err != nil {
				log.Printf("[Marlin] M27 poll failed: %v", err)
				m.writeLog(CNCService.LogLevelError, err.Error())
				return
			}
			if m.isRobinFirmware() {
				if err := m.sendCommand(GetRobinStatus); err != nil {
					log.Printf("[Marlin] M997 poll failed: %v", err)
					m.writeLog(CNCService.LogLevelError, err.Error())
					return
				}
			}
		}
	}
}

func (m *MarlinDevice) isRobinFirmware() bool {
	m.mut.Lock()
	defer m.mut.Unlock()
	return strings.Contains(strings.ToLower(m.Firmware.Name), "robin")
}

func (m *MarlinDevice) rememberConnection(connStr string) {
	m.mut.Lock()
	if m.connectionAddr == "" {
		m.connectionAddr = connStr
	}
	m.mut.Unlock()
}

func (m *MarlinDevice) getRobinHTTPHost() string {
	m.mut.Lock()
	isRobin := strings.Contains(strings.ToLower(m.Firmware.Name), "robin")
	connStr := m.connectionAddr
	m.mut.Unlock()
	if !isRobin {
		return ""
	}
	return extractHTTPHost(connStr)
}

func (m *MarlinDevice) getAckSeq() uint64 {
	m.mut.Lock()
	defer m.mut.Unlock()
	return m.ackSeq
}

func (m *MarlinDevice) clearSDPrinting() {
	m.mut.Lock()
	m.sdPrinting = false
	m.mut.Unlock()
}

func (m *MarlinDevice) setSDError(msg string) {
	m.mut.Lock()
	if m.sdError == "" {
		m.sdError = msg
	}
	m.mut.Unlock()
}

func (m *MarlinDevice) getSDError() string {
	m.mut.Lock()
	defer m.mut.Unlock()
	return m.sdError
}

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
	m.mut.Lock()
	m.ackSeq++
	m.mut.Unlock()
	if m.coreHeandles.DeviceACK != nil {
		m.coreHeandles.DeviceACK()
	}
}

func (m *MarlinDevice) notifyChanged() {
	if m.coreHeandles.ModifyChange != nil {
		m.coreHeandles.ModifyChange()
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
