package Marlin

import (
	"CNCManager/src/CNC/CNCService"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	// Matches M115 keys like FIRMWARE_NAME:, PROTOCOL_VERSION:, MACHINE_TYPE:, EXTRUDER_COUNT:, UUID:
	firmwareKeyRe = regexp.MustCompile(`(?:^|\s)([A-Z][A-Z0-9_]*):`)

	// Matches Marlin temperature tokens: T:200.1 /200.0, T0:200.0/200.0, T1:180.0 /190.0, B:60.0 /60.0, C:35.0 /40.0, or T:185.4
	tempTokenRe = regexp.MustCompile(`(?:^|\s)(T\d*|B|C):(-?\d+(?:\.\d+)?)(?:\s*/\s*(-?\d+(?:\.\d+)?))?`)

	// Matches M114 coordinate tokens: X:10.00 Y:20.50 Z:0.20 E:5.12
	posAxisRe = regexp.MustCompile(`(?:^|\s)([XYZE]):(-?\d+(?:\.\d+)?)`)

	// Matches M211 soft endstops max limits: Max: X235.00 Y235.00 Z250.00
	softEndstopMaxRe = regexp.MustCompile(`Max:\s*X(-?\d+(?:\.\d+)?)\s+Y(-?\d+(?:\.\d+)?)\s+Z(-?\d+(?:\.\d+)?)`)

	// Matches M27 SD progress: "SD printing byte 12345/67890" (standard Marlin) or "M27 42" (MKS Robin)
	sdProgressRe      = regexp.MustCompile(`SD printing byte\s+(\d+)\s*/\s*(\d+)`)
	sdRobinProgressRe = regexp.MustCompile(`^M27\s+(\d+)$`)
	sdRobinStateRe    = regexp.MustCompile(`(?i)^M997\s+(IDLE|PRINTING|PAUSE)\b`)

	// Matches fan reports: "Fan 0: 255", "FAN0: 128", or "M106 P0 S255" / "M106 S200"
	fanReportRe = regexp.MustCompile(`(?i)^fan\s*(\d+)\s*:\s*(\d+)`)
	fanGCodeRe  = regexp.MustCompile(`(?i)^M106(?:\s+P(\d+))?(?:\s+S(\d+))?`)

	// Matches Marlin M119 endstop lines: x_min: open, z_min: TRIGGERED, z_probe: open, filament: TRIGGERED
	endstopRe = regexp.MustCompile(`^([xyz]_(?:min|max)|z_probe|filament)\s*:\s*(\S+)`)
)

type parsedTemp struct {
	cur       float32
	target    float32
	hasTarget bool
}

type parsedPosition struct {
	x, y, z, e float32
	hasE       bool
}

// ParseCommand parses a single response line received from a Marlin controller
// and updates both MarlinDevice telemetry and CNC_DTO state.
func (m *MarlinDevice) ParseCommand(dto *CNCService.CNC_DTO, command string) {
	if dto != nil && dto.ConnectionString != "" {
		m.rememberConnection(dto.ConnectionString)
	}
	line := normalizeLine(command)
	if line == "" {
		return
	}

	// Marlin may attach temperature or ADVANCED_OK data right after "ok ".
	isOK, rest := parseOKPrefix(line)
	if isOK {
		m.ack()
		if rest == "" {
			return
		}
		line = rest
	}

	// Ignore idle keepalive lines cleanly.
	if line == Wait {
		return
	}

	if line == StartBanner {
		m.writeLog(CNCService.LogLevelInformation, "Marlin controller started")
		return
	}

	if strings.HasPrefix(line, Error) || strings.HasPrefix(line, "!!") {
		msg := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, Error), "!!"))
		if isSDErrorText(msg) {
			m.setSDError(msg)
		}
		m.writeLog(CNCService.LogLevelError, msg)
		// m.ack()
		return
	}

	if strings.HasPrefix(line, Warning) {
		msg := strings.TrimSpace(strings.TrimPrefix(line, Warning))
		m.writeLog(CNCService.LogLevelWarning, msg)
		// m.ack()
		return
	}

	if lineNum, ok := parseResend(line); ok {
		m.writeLog(CNCService.LogLevelWarning, "Resend requested for line "+strconv.Itoa(lineNum))
		return
	}

	if action, arg, ok := parseHostAction(line); ok {
		if m.applyHostAction(dto, action, arg) {
			m.notifyChanged()
		}
		return
	}

	if strings.HasPrefix(line, EchoPrefix) {
		if m.handleEcho(dto, strings.TrimSpace(strings.TrimPrefix(line, EchoPrefix))) {
			m.notifyChanged()
		}
		return
	}

	if strings.HasPrefix(line, Busy) {
		if m.handleBusy(dto, strings.TrimSpace(strings.TrimPrefix(line, Busy))) {
			m.notifyChanged()
		}
		return
	}

	if name, enabled, ok := parseCapability(line); ok {
		if m.applyCapability(dto, name, enabled) {
			m.notifyChanged()
		}
		return
	}

	if strings.Contains(line, FirmwareName) {
		if fields := parseFirmwareInfo(line); len(fields) > 0 {
			m.applyFirmwareInfo(dto, fields)
			m.notifyChanged()
		}
		return
	}

	if state, ok := parseRobinState(line); ok {
		m.applyRobinState(dto, state)
		m.notifyChanged()
		return
	}

	if printing, done, cur, total, ok := parseSDStatus(line); ok {
		m.applySDStatus(dto, printing, done, cur, total)
		m.notifyChanged()
		return
	}

	// Parse M114 position BEFORE temperatures so CoreXY "Count A:0 B:0 Z:0"
	// cannot be mistaken for a bed temperature "B:0".
	if pos, ok := parsePosition(line); ok {
		m.applyPosition(dto, pos)
		m.notifyChanged()
		return
	}

	if temps, ok := parseTemperatures(line); ok {
		m.applyTemperatures(temps)
		m.notifyChanged()
		return
	}

	if name, state, ok := parseEndstop(line); ok {
		m.mut.Lock()
		m.ensureMapsLocked()
		m.Endstops[name] = state
		m.mut.Unlock()
		return
	}

	if idx, speed, ok := parseFanSpeed(line); ok {
		m.mut.Lock()
		m.ensureMapsLocked()
		m.Fans[idx] = speed
		m.mut.Unlock()
		m.notifyChanged()
		return
	}
}

// ParseByDto applies Marlin protocol responses directly to CNC_DTO.
func ParseByDto(dto *CNCService.CNC_DTO, command string) {
	if dto == nil {
		return
	}
	line := normalizeLine(command)
	if line == "" {
		return
	}

	if _, rest := parseOKPrefix(line); rest != "" {
		line = rest
	}

	if action, _, ok := parseHostAction(line); ok {
		applyHostActionToDTO(dto, action)
		return
	}

	if strings.HasPrefix(line, EchoPrefix) {
		payload := strings.TrimSpace(strings.TrimPrefix(line, EchoPrefix))
		applyEchoToDTO(dto, payload)
		return
	}

	if name, enabled, ok := parseCapability(line); ok {
		if name == "SDCARD" {
			dto.FileStorage = enabled
			if enabled && dto.StorageFilesFMT == "" {
				dto.StorageFilesFMT = DefaultStorageFMT
			}
		}
		return
	}

	if strings.Contains(line, FirmwareName) {
		if fields := parseFirmwareInfo(line); len(fields) > 0 {
			applyFirmwareToDTO(dto, fields)
		}
		return
	}

	if printing, done, cur, total, ok := parseSDStatus(line); ok {
		applySDStatusToDTO(dto, printing, done, cur, total)
		return
	}

	if pos, ok := parsePosition(line); ok {
		dto.Position.X = pos.x
		dto.Position.Y = pos.y
		dto.Position.Z = pos.z
	}
}

func normalizeLine(command string) string {
	cleaned := strings.ReplaceAll(command, "\x00", "")
	return strings.TrimSpace(strings.TrimRight(cleaned, "\r\n"))
}

// parseOKPrefix detects Marlin's "ok" acknowledgement and returns any trailing payload.
func parseOKPrefix(line string) (bool, string) {
	if line == BufferACK {
		return true, ""
	}
	if strings.HasPrefix(line, BufferACK+" ") || strings.HasPrefix(line, BufferACK+"\t") {
		return true, strings.TrimSpace(line[len(BufferACK):])
	}
	// Some Marlin builds concatenate "ok" directly before a temperature payload (e.g. "okT:200.0 /200.0").
	if strings.HasPrefix(line, BufferACK+"T:") || strings.HasPrefix(line, BufferACK+"T0:") {
		return true, strings.TrimSpace(line[len(BufferACK):])
	}
	return false, line
}

// parseResend parses "Resend:123" or "rs 123".
func parseResend(line string) (int, bool) {
	if strings.HasPrefix(line, Resend) {
		raw := strings.TrimSpace(strings.TrimPrefix(line, Resend))
		n, err := strconv.Atoi(raw)
		return n, err == nil
	}
	if strings.HasPrefix(line, ResendShort) {
		raw := strings.TrimSpace(strings.TrimPrefix(line, ResendShort))
		n, err := strconv.Atoi(raw)
		return n, err == nil
	}
	return 0, false
}

// parseHostAction parses Marlin HOST_ACTION_COMMANDS lines like "//action:pause" or "//action:notification Printing...".
func parseHostAction(line string) (string, string, bool) {
	if !strings.HasPrefix(line, ActionPrefix) {
		return "", "", false
	}
	body := strings.TrimSpace(strings.TrimPrefix(line, ActionPrefix))
	if body == "" {
		return "", "", false
	}
	action, arg, _ := strings.Cut(body, " ")
	return strings.ToLower(strings.TrimSpace(action)), strings.TrimSpace(arg), true
}

// parseCapability parses M115 capability lines: "Cap:AUTOREPORT_TEMP:1".
func parseCapability(line string) (string, bool, bool) {
	if !strings.HasPrefix(line, CapPrefix) {
		return "", false, false
	}
	rest := strings.TrimPrefix(line, CapPrefix)
	name, val, found := strings.Cut(rest, ":")
	if !found || name == "" {
		return "", false, false
	}
	return strings.TrimSpace(name), strings.TrimSpace(val) == "1", true
}

// parseFirmwareInfo parses M115 responses where values may contain spaces and URLs.
// Example:
//
//	FIRMWARE_NAME:Marlin 2.1.2 (Aug 10 2023) SOURCE_CODE_URL:https://github.com/MarlinFirmware/Marlin PROTOCOL_VERSION:1.0 MACHINE_TYPE:Ender-3 EXTRUDER_COUNT:1 UUID:abc
func parseFirmwareInfo(line string) map[string]string {
	matches := firmwareKeyRe.FindAllStringSubmatchIndex(line, -1)
	if len(matches) == 0 {
		return nil
	}

	result := make(map[string]string, len(matches))
	for i, match := range matches {
		key := line[match[2]:match[3]]
		valStart := match[1]
		valEnd := len(line)
		if i+1 < len(matches) {
			valEnd = matches[i+1][0]
		}
		result[key] = strings.TrimSpace(line[valStart:valEnd])
	}
	return result
}

// parseTemperatures parses Marlin temperature lines such as:
//   - T:200.12 /200.00 B:60.05 /60.00 @:64 B@:0
//   - T:200.00/200.00 B:60.00/60.00 T0:200.00/200.00 T1:180.50/190.00 C:35.00/40.00
//   - T:185.40 E:0 W:?
func parseTemperatures(line string) (map[string]parsedTemp, bool) {
	if strings.Contains(line, "Count") {
		return nil, false
	}

	matches := tempTokenRe.FindAllStringSubmatch(line, -1)
	if len(matches) == 0 {
		return nil, false
	}

	hasSlash := strings.Contains(line, "/")
	hasThermContext := hasSlash ||
		strings.Contains(line, "T:") ||
		strings.Contains(line, "T0:") ||
		strings.Contains(line, "@:") ||
		strings.Contains(line, "W:")
	if !hasThermContext {
		return nil, false
	}

	temps := make(map[string]parsedTemp, len(matches))
	for _, m := range matches {
		key := m[1]
		cur, err := strconv.ParseFloat(m[2], 32)
		if err != nil {
			continue
		}
		entry := parsedTemp{cur: float32(cur)}
		if m[3] != "" {
			if target, err := strconv.ParseFloat(m[3], 32); err == nil {
				entry.target = float32(target)
				entry.hasTarget = true
			}
		}
		temps[key] = entry
	}
	return temps, len(temps) > 0
}

// parsePosition parses M114 output ("X:10.00 Y:20.50 Z:0.20 E:5.12 Count X:800 Y:1640 Z:800"),
// ignoring stepper step counts after "Count".
func parsePosition(line string) (parsedPosition, bool) {
	beforeCount, _, _ := strings.Cut(line, "Count")
	matches := posAxisRe.FindAllStringSubmatch(beforeCount, -1)
	if len(matches) < 3 {
		return parsedPosition{}, false
	}

	var (
		pos              parsedPosition
		hasX, hasY, hasZ bool
	)
	for _, m := range matches {
		val, err := strconv.ParseFloat(m[2], 32)
		if err != nil {
			continue
		}
		switch m[1] {
		case "X":
			pos.x = float32(val)
			hasX = true
		case "Y":
			pos.y = float32(val)
			hasY = true
		case "Z":
			pos.z = float32(val)
			hasZ = true
		case "E":
			pos.e = float32(val)
			pos.hasE = true
		}
	}

	return pos, hasX && hasY && hasZ
}

// parseSDStatus parses M27 SD print status responses (standard Marlin and MKS Robin).
func parseSDStatus(line string) (printing bool, done bool, current uint64, total uint64, ok bool) {
	if strings.Contains(line, NotSDPrinting) {
		return false, false, 0, 0, true
	}
	if strings.Contains(line, DonePrintingFile) {
		return false, true, 100, 100, true
	}
	if m := sdProgressRe.FindStringSubmatch(line); len(m) == 3 {
		cur, err1 := strconv.ParseUint(m[1], 10, 64)
		tot, err2 := strconv.ParseUint(m[2], 10, 64)
		if err1 == nil && err2 == nil {
			return true, false, cur, tot, true
		}
	}
	if m := sdRobinProgressRe.FindStringSubmatch(line); len(m) == 2 {
		pct, err := strconv.ParseUint(m[1], 10, 64)
		if err == nil {
			if pct >= 100 {
				return false, true, 100, 100, true
			}
			return true, false, pct, 100, true
		}
	}
	return false, false, 0, 0, false
}

// parseRobinState parses MKS Robin M997 status responses ("M997 IDLE", "M997 PRINTING", "M997 PAUSE").
func parseRobinState(line string) (string, bool) {
	m := sdRobinStateRe.FindStringSubmatch(line)
	if len(m) != 2 {
		return "", false
	}
	return strings.ToUpper(m[1]), true
}

func isSDErrorText(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "sd init fail") ||
		strings.Contains(lower, "no sd card") ||
		strings.Contains(lower, "open failed")
}

// parseEndstop parses M119 endstop status lines like "x_min: open" or "z_min: TRIGGERED".
func parseEndstop(line string) (string, string, bool) {
	m := endstopRe.FindStringSubmatch(line)
	if len(m) != 3 {
		return "", "", false
	}
	return m[1], m[2], true
}

// parseSoftEndstops parses M211 soft endstop bounds into integer build dimensions.
func parseSoftEndstops(line string) (width, length, height int, ok bool) {
	m := softEndstopMaxRe.FindStringSubmatch(line)
	if len(m) != 4 {
		return 0, 0, 0, false
	}
	x, err1 := strconv.ParseFloat(m[1], 64)
	y, err2 := strconv.ParseFloat(m[2], 64)
	z, err3 := strconv.ParseFloat(m[3], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return int(math.Round(x)), int(math.Round(y)), int(math.Round(z)), true
}

// parseFanSpeed parses fan speed lines such as "Fan 0: 255", "M106 P0 S128", "M106 S255", or "M107".
func parseFanSpeed(line string) (int, uint8, bool) {
	if m := fanReportRe.FindStringSubmatch(line); len(m) == 3 {
		idx, err1 := strconv.Atoi(m[1])
		val, err2 := strconv.Atoi(m[2])
		if err1 == nil && err2 == nil {
			return idx, clampUint8(val), true
		}
	}

	if strings.EqualFold(line, FanOff) || strings.HasPrefix(strings.ToUpper(line), FanOff+" ") {
		idx := 0
		fields := strings.Fields(line)
		for _, f := range fields[1:] {
			if strings.HasPrefix(strings.ToUpper(f), "P") {
				if parsed, err := strconv.Atoi(f[1:]); err == nil {
					idx = parsed
				}
			}
		}
		return idx, 0, true
	}

	if m := fanGCodeRe.FindStringSubmatch(line); len(m) == 3 && (m[1] != "" || m[2] != "") {
		idx := 0
		if m[1] != "" {
			if parsed, err := strconv.Atoi(m[1]); err == nil {
				idx = parsed
			}
		}
		speed := 255
		if m[2] != "" {
			if parsed, err := strconv.Atoi(m[2]); err == nil {
				speed = parsed
			}
		}
		return idx, clampUint8(speed), true
	}

	return 0, 0, false
}

func clampUint8(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func (m *MarlinDevice) handleEcho(dto *CNCService.CNC_DTO, payload string) bool {
	if payload == "" {
		return false
	}

	if strings.HasPrefix(payload, Busy) {
		return m.handleBusy(dto, strings.TrimSpace(strings.TrimPrefix(payload, Busy)))
	}

	m.mut.Lock()
	changed := applyEchoToDTO(dto, payload)
	if strings.HasPrefix(payload, "Marlin") && m.Firmware.Name == "" {
		m.Firmware.Name = payload
	}
	m.mut.Unlock()

	switch {
	case strings.HasPrefix(payload, "Unknown command:"):
		m.writeLog(CNCService.LogLevelWarning, payload)
	case strings.Contains(payload, "Settings Stored"):
		m.writeLog(CNCService.LogLevelSuccess, payload)
	case strings.Contains(payload, "SD init fail") || strings.Contains(payload, "No SD card") || strings.Contains(strings.ToLower(payload), "open failed"):
		m.setSDError(payload)
		m.writeLog(CNCService.LogLevelWarning, payload)
	default:
		m.writeLog(CNCService.LogLevelInformation, payload)
	}

	return changed
}

func (m *MarlinDevice) handleBusy(dto *CNCService.CNC_DTO, reason string) bool {
	if strings.Contains(strings.ToLower(reason), "paused") {
		m.mut.Lock()
		changed := false
		if dto != nil && !dto.Flags.Pause {
			dto.Flags.Pause = true
			changed = true
		}
		m.mut.Unlock()
		m.writeLog(CNCService.LogLevelWarning, "Printer busy: "+reason)
		return changed
	}
	return false
}

func (m *MarlinDevice) applyHostAction(dto *CNCService.CNC_DTO, action, arg string) bool {
	m.mut.Lock()
	changed := applyHostActionToDTO(dto, action)
	m.mut.Unlock()

	switch action {
	case "pause", "paused":
		m.writeLog(CNCService.LogLevelWarning, "Print paused by controller")
	case "resume", "resumed":
		m.writeLog(CNCService.LogLevelInformation, "Print resumed by controller")
	case "cancel":
		m.writeLog(CNCService.LogLevelWarning, "Print cancelled by controller")
	case "notification":
		if arg != "" {
			m.writeLog(CNCService.LogLevelInformation, arg)
		}
	}
	return changed
}

func (m *MarlinDevice) applyCapability(dto *CNCService.CNC_DTO, name string, enabled bool) bool {
	m.mut.Lock()
	defer m.mut.Unlock()

	m.ensureMapsLocked()
	m.Capabilities[name] = enabled

	if dto != nil && name == "SDCARD" {
		dto.FileStorage = enabled
		if enabled && dto.StorageFilesFMT == "" {
			dto.StorageFilesFMT = DefaultStorageFMT
		}
		return true
	}
	return false
}

func (m *MarlinDevice) applyFirmwareInfo(dto *CNCService.CNC_DTO, fields map[string]string) {
	m.mut.Lock()
	defer m.mut.Unlock()

	if v, ok := fields["FIRMWARE_NAME"]; ok {
		m.Firmware.Name = v
	}
	if v, ok := fields["PROTOCOL_VERSION"]; ok {
		m.Firmware.ProtocolVersion = v
	}
	if v, ok := fields["MACHINE_TYPE"]; ok {
		m.Firmware.MachineType = v
	}
	if v, ok := fields["EXTRUDER_COUNT"]; ok {
		if count, err := strconv.Atoi(v); err == nil {
			m.Firmware.ExtruderCount = count
		}
	}
	if v, ok := fields["UUID"]; ok {
		m.Firmware.UUID = v
	}

	applyFirmwareToDTO(dto, fields)
}

func (m *MarlinDevice) applyRobinState(dto *CNCService.CNC_DTO, state string) {
	notifyDone := false
	m.mut.Lock()
	switch state {
	case "PRINTING":
		if m.sdPrinting {
			m.sdSeenActive = true
		}
		if dto != nil {
			dto.ExecutingTask = true
			dto.Flags.IsExecutingTask = true
			dto.Flags.Pause = false
		}
	case "PAUSE":
		if m.sdPrinting {
			m.sdSeenActive = true
		}
		if dto != nil {
			dto.ExecutingTask = true
			dto.Flags.IsExecutingTask = true
			dto.Flags.Pause = true
		}
	case "IDLE":
		if m.sdPrinting && (m.sdSeenActive || time.Since(m.sdStartedAt) >= sdStartGracePeriod) {
			m.sdDone = true
			m.sdProgress = 100
			notifyDone = true
		}
		if dto != nil && !m.sdUploading {
			dto.ExecutingTask = false
			dto.Flags.IsExecutingTask = false
			dto.Flags.Pause = false
		}
	}
	m.mut.Unlock()

	if notifyDone {
		m.writeLog(CNCService.LogLevelSuccess, "SD print completed")
	}
}

func (m *MarlinDevice) applySDStatus(dto *CNCService.CNC_DTO, printing, done bool, current, total uint64) {
	notifyDone := false
	m.mut.Lock()
	if m.sdPrinting {
		if printing {
			m.sdSeenActive = true
			if total > 0 {
				progress := float32(float64(current) / float64(total) * 100.0)
				if progress > 100 {
					progress = 100
				}
				m.sdProgress = progress
			}
			applySDStatusToDTO(dto, true, false, current, total)
		} else if done {
			// Ignore stale "M27 100" from a previous job during the first seconds after M24.
			if m.sdSeenActive || time.Since(m.sdStartedAt) >= sdStartGracePeriod {
				m.sdDone = true
				m.sdProgress = 100
				notifyDone = true
				applySDStatusToDTO(dto, false, true, 100, 100)
			}
		} else if m.sdSeenActive {
			// Standard Marlin reports "Not SD printing" once the SD job finishes.
			m.sdDone = true
			m.sdProgress = 100
			notifyDone = true
			applySDStatusToDTO(dto, false, true, 100, 100)
		}
	} else if !m.sdUploading {
		// On MKS Robin, M27 keeps returning the last percentage (e.g. "M27 5") even when IDLE;
		// let M997 own the active/idle flags on Robin instead of flipping ExecutingTask back to true.
		if !strings.Contains(strings.ToLower(m.Firmware.Name), "robin") {
			applySDStatusToDTO(dto, printing, done, current, total)
		}
		notifyDone = done
	}
	m.mut.Unlock()

	if notifyDone {
		m.writeLog(CNCService.LogLevelSuccess, "SD print completed")
	}
}

func (m *MarlinDevice) applyPosition(dto *CNCService.CNC_DTO, pos parsedPosition) {
	m.mut.Lock()
	defer m.mut.Unlock()

	if pos.hasE {
		m.ExtruderPos = pos.e
	}
	if dto != nil {
		dto.Position.X = pos.x
		dto.Position.Y = pos.y
		dto.Position.Z = pos.z
	}
}

func (m *MarlinDevice) applyTemperatures(temps map[string]parsedTemp) {
	m.mut.Lock()
	defer m.mut.Unlock()

	// Apply T0 first if present, then T as fallback for Extruder1 when T0 is absent.
	if t0, ok := temps["T0"]; ok {
		updateHeater(&m.Extruder1, t0)
	} else if t, ok := temps["T"]; ok {
		updateHeater(&m.Extruder1, t)
	}

	if t1, ok := temps["T1"]; ok {
		updateHeater(&m.Extruder2, t1)
	}
	if b, ok := temps["B"]; ok {
		updateHeater(&m.Bed, b)
	}
	if c, ok := temps["C"]; ok {
		updateHeater(&m.Chamber, c)
	}
}

func updateHeater(h *HeaterState, parsed parsedTemp) {
	h.CurTemp = parsed.cur
	if parsed.hasTarget {
		h.NeedTemp = parsed.target
	}
}

func applyFirmwareToDTO(dto *CNCService.CNC_DTO, fields map[string]string) {
	if dto == nil {
		return
	}
	dto.Flags.IsMarlin = true

	if fwName := fields["FIRMWARE_NAME"]; fwName != "" {
		dto.Firmware = fwName
	}

	if dto.CncType == "" {
		dto.CncType = DefaultMachineType
	}
}

func applySDStatusToDTO(dto *CNCService.CNC_DTO, printing, done bool, current, total uint64) {
	if dto == nil {
		return
	}
	switch {
	case done:
		dto.Progress = 100
		dto.ExecutingTask = false
		dto.Flags.IsExecutingTask = false
		dto.Flags.Pause = false
	case printing:
		dto.ExecutingTask = true
		dto.Flags.IsExecutingTask = true
		if total > 0 {
			progress := float32(float64(current) / float64(total) * 100.0)
			if progress > 100 {
				progress = 100
			}
			dto.Progress = progress
		}
	default:
		dto.ExecutingTask = false
		dto.Flags.IsExecutingTask = false
	}
}

func applyHostActionToDTO(dto *CNCService.CNC_DTO, action string) bool {
	if dto == nil {
		return false
	}
	switch action {
	case "pause", "paused":
		dto.Flags.Pause = true
		return true
	case "resume", "resumed":
		dto.Flags.Pause = false
		return true
	case "cancel":
		dto.Flags.Pause = false
		dto.Flags.IsExecutingTask = false
		dto.ExecutingTask = false
		return true
	default:
		return false
	}
}

func applyEchoToDTO(dto *CNCService.CNC_DTO, payload string) bool {
	if dto == nil {
		return false
	}

	if w, l, h, ok := parseSoftEndstops(payload); ok {
		dto.Immutable.Width = w
		dto.Immutable.Length = l
		dto.Immutable.Height = h
		return true
	}

	switch {
	case strings.Contains(payload, "SD card ok"):
		dto.FileStorage = true
		if dto.StorageFilesFMT == "" {
			dto.StorageFilesFMT = DefaultStorageFMT
		}
		return true
	case strings.Contains(payload, "SD init fail") || strings.Contains(payload, "No SD card"):
		dto.FileStorage = false
		return true
	case strings.HasPrefix(payload, "Marlin"):
		dto.Flags.IsMarlin = true
		if dto.Firmware == "" {
			dto.Firmware = payload
		}
		if dto.CNCName == "" {
			dto.CNCName = DefaultMachineName
		}
		if dto.CncType == "" {
			dto.CncType = DefaultMachineType
		}
		return true
	}

	return false
}
