package Marlin

import (
	"CNCManager/CNC/CNCService"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

type logRecord struct {
	level string
	msg   string
}

type mockCore struct {
	mu      sync.Mutex
	acks    atomic.Int32
	charges atomic.Int32
	logs    []logRecord
	sent    []string
	sendErr error

	limitMaxLen     int
	limitBufferSize int
	limitByCommands bool
}

func (mc *mockCore) heandles() CNCService.CoreHeandles {
	return CNCService.CoreHeandles{
		DeviceACK: func() {
			mc.acks.Add(1)
		},
		ModifyCharge: func() {
			mc.charges.Add(1)
		},
		WriteLog: func(level, msg string) {
			mc.mu.Lock()
			mc.logs = append(mc.logs, logRecord{level: level, msg: msg})
			mc.mu.Unlock()
		},
		SetLimitsByWriting: func(maxLen, bufferSize int, byCommands bool) {
			mc.mu.Lock()
			mc.limitMaxLen = maxLen
			mc.limitBufferSize = bufferSize
			mc.limitByCommands = byCommands
			mc.mu.Unlock()
		},
		SendMessage: func(message []byte) error {
			mc.mu.Lock()
			defer mc.mu.Unlock()
			if mc.sendErr != nil {
				return mc.sendErr
			}
			mc.sent = append(mc.sent, string(message))
			return nil
		},
		Close: func(cause string) {},
	}
}

func newTestDevice() (*MarlinDevice, *mockCore, *CNCService.CNC_DTO) {
	dev := &MarlinDevice{}
	mc := &mockCore{}
	dev.GetHeandles().SetHandShake(mc.heandles())
	dto := &CNCService.CNC_DTO{}
	return dev, mc, dto
}

func TestIsMarlinPackage(t *testing.T) {
	tests := []struct {
		name string
		pkg  string
		want bool
	}{
		{"empty", "", false},
		{"klipper_json", `{"jsonrpc":"2.0","method":"notify_status_update"}` + "\n", false},
		{"boot_banner", "start\necho:Marlin 2.1.2\n", true},
		{"m115", "FIRMWARE_NAME:Marlin 2.1.2.1 PROTOCOL_VERSION:1.0 MACHINE_TYPE:Ender-3\nok\n", true},
		{"ok_temp", "ok T:25.10 /0.00 B:24.50 /0.00 @:0 B@:0\n", true},
		{"position", "X:10.00 Y:20.00 Z:5.00 E:0.00 Count X:800 Y:1600 Z:2000\n", true},
		{"wait", "wait\n", true},
		{"random_noise", "hello world without protocol", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsMarlinPackage([]byte(tc.pkg)); got != tc.want {
				t.Fatalf("IsMarlinPackage(%q) = %v, want %v", tc.pkg, got, tc.want)
			}
		})
	}
}

func TestParseCommand_ACKAndTemperatures(t *testing.T) {
	dev, mc, dto := newTestDevice()

	// Plain ok
	dev.ParseCommand(dto, "ok\r\n")
	if got := mc.acks.Load(); got != 1 {
		t.Fatalf("acks = %d, want 1", got)
	}

	// ok + M105 temperatures on the same line
	dev.ParseCommand(dto, "ok T:200.50 /205.00 B:60.25 /65.00 @:64 B@:127\n")
	if got := mc.acks.Load(); got != 2 {
		t.Fatalf("acks = %d, want 2", got)
	}
	if dev.Extruder1.CurTemp != 200.5 || dev.Extruder1.NeedTemp != 205.0 {
		t.Fatalf("Extruder1 = %+v, want 200.5/205.0", dev.Extruder1)
	}
	if dev.Bed.CurTemp != 60.25 || dev.Bed.NeedTemp != 65.0 {
		t.Fatalf("Bed = %+v, want 60.25/65.0", dev.Bed)
	}

	// Heating wait line without target must preserve NeedTemp
	dev.ParseCommand(dto, "T:198.40 E:0 W:?")
	if dev.Extruder1.CurTemp != 198.4 || dev.Extruder1.NeedTemp != 205.0 {
		t.Fatalf("Extruder1 after M109 line = %+v, want 198.4/205.0", dev.Extruder1)
	}

	// Multi-extruder + chamber without space before slash
	dev.ParseCommand(dto, "T:210.0/215.0 B:59.5/60.0 T0:210.0/215.0 T1:180.5/190.0 C:38.2/40.0 @:0 B@:0")
	if dev.Extruder1.CurTemp != 210.0 || dev.Extruder1.NeedTemp != 215.0 {
		t.Fatalf("Extruder1 = %+v, want 210/215", dev.Extruder1)
	}
	if dev.Extruder2.CurTemp != 180.5 || dev.Extruder2.NeedTemp != 190.0 {
		t.Fatalf("Extruder2 = %+v, want 180.5/190", dev.Extruder2)
	}
	if dev.Chamber.CurTemp != 38.2 || dev.Chamber.NeedTemp != 40.0 {
		t.Fatalf("Chamber = %+v, want 38.2/40", dev.Chamber)
	}

	// ADVANCED_OK format
	dev.ParseCommand(dto, "ok N42 P15 B3")
	if got := mc.acks.Load(); got != 3 {
		t.Fatalf("acks after ADVANCED_OK = %d, want 3", got)
	}
}

func TestParseCommand_PositionAndCoreXY(t *testing.T) {
	dev, _, dto := newTestDevice()

	// Standard M114 with step counts after Count
	dev.ParseCommand(dto, "X:10.50 Y:20.25 Z:0.40 E:5.12 Count X:840 Y:1620 Z:160\n")
	if dto.Position.X != 10.5 || dto.Position.Y != 20.25 || dto.Position.Z != 0.4 {
		t.Fatalf("Position = %+v, want X=10.5 Y=20.25 Z=0.4", dto.Position)
	}
	if dev.ExtruderPos != 5.12 {
		t.Fatalf("ExtruderPos = %v, want 5.12", dev.ExtruderPos)
	}

	// CoreXY M114 with Count A:... B:... Z:... must NOT corrupt bed temp!
	dev.ParseCommand(dto, "X:100.00 Y:50.00 Z:12.00 E:0.00 Count A:12000 B:4000 Z:4800")
	if dto.Position.X != 100 || dto.Position.Y != 50 || dto.Position.Z != 12 {
		t.Fatalf("CoreXY Position = %+v, want 100/50/12", dto.Position)
	}
	if dev.Bed.CurTemp != 0 {
		t.Fatalf("Bed temp was falsely overwritten by CoreXY Count B: %v", dev.Bed.CurTemp)
	}
}

func TestParseCommand_FirmwareInfoAndCapabilities(t *testing.T) {
	dev, _, dto := newTestDevice()

	line := "FIRMWARE_NAME:Marlin 2.1.2.1 (Aug 10 2023) SOURCE_CODE_URL:https://github.com/MarlinFirmware/Marlin PROTOCOL_VERSION:1.0 MACHINE_TYPE:Ender-3 V2 EXTRUDER_COUNT:2 UUID:cede2a2f-41a2-4748-9b12-c55c62f367ff"
	dev.ParseCommand(dto, line)

	if !dto.Flags.IsMarlin {
		t.Fatal("expected dto.Flags.IsMarlin = true")
	}
	if dto.CNCName != "Ender-3 V2" {
		t.Fatalf("dto.CNCName = %q, want %q", dto.CNCName, "Ender-3 V2")
	}
	if dto.CncType != DefaultMachineType {
		t.Fatalf("dto.CncType = %q, want %q", dto.CncType, DefaultMachineType)
	}
	if dto.Device_Chip_Name != "Marlin 2.1.2.1 (Aug 10 2023)" {
		t.Fatalf("dto.Device_Chip_Name = %q", dto.Device_Chip_Name)
	}
	if dev.Firmware.ExtruderCount != 2 {
		t.Fatalf("ExtruderCount = %d, want 2", dev.Firmware.ExtruderCount)
	}
	if dev.Firmware.ProtocolVersion != "1.0" {
		t.Fatalf("ProtocolVersion = %q, want 1.0", dev.Firmware.ProtocolVersion)
	}
	if dev.Firmware.UUID != "cede2a2f-41a2-4748-9b12-c55c62f367ff" {
		t.Fatalf("UUID = %q", dev.Firmware.UUID)
	}

	dev.ParseCommand(dto, "Cap:AUTOREPORT_TEMP:1")
	dev.ParseCommand(dto, "Cap:SDCARD:1")
	if !dev.Capabilities["AUTOREPORT_TEMP"] || !dev.Capabilities["SDCARD"] {
		t.Fatalf("Capabilities = %+v", dev.Capabilities)
	}
	if !dto.FileStorage || dto.StorageFilesFMT != DefaultStorageFMT {
		t.Fatalf("SD capability not applied to DTO: FileStorage=%v FMT=%q", dto.FileStorage, dto.StorageFilesFMT)
	}
}

func TestParseCommand_SDStatusEndstopsDimensionsFansAndActions(t *testing.T) {
	dev, mc, dto := newTestDevice()

	// SD printing progress
	dev.ParseCommand(dto, "SD printing byte 250/1000")
	if !dto.Flags.IsExecutingTask || !dto.ExecutingTask || dto.Progress != 25 || dto.TaskProgres != 25 {
		t.Fatalf("SD progress mismatch: executing=%v/%v progress=%v", dto.ExecutingTask, dto.Flags.IsExecutingTask, dto.Progress)
	}

	// Host actions
	dev.ParseCommand(dto, "//action:pause")
	if !dto.Flags.Pause {
		t.Fatal("expected Pause = true")
	}
	dev.ParseCommand(dto, "//action:resume")
	if dto.Flags.Pause {
		t.Fatal("expected Pause = false")
	}

	// Done printing
	dev.ParseCommand(dto, "Done printing file")
	if dto.Flags.IsExecutingTask || dto.Progress != 100 {
		t.Fatalf("Done printing mismatch: executing=%v progress=%v", dto.Flags.IsExecutingTask, dto.Progress)
	}

	// Soft endstops (M211) -> dimensions
	dev.ParseCommand(dto, "echo:Soft endstops: On  Min: X0.00 Y0.00 Z0.00  Max: X235.00 Y235.00 Z250.00")
	if dto.Immutable.Width != 235 || dto.Immutable.Length != 235 || dto.Immutable.Height != 250 {
		t.Fatalf("Dimensions = %+v, want 235x235x250", dto.Immutable)
	}

	// Endstops (M119)
	dev.ParseCommand(dto, "x_min: open")
	dev.ParseCommand(dto, "z_min: TRIGGERED")
	if dev.Endstops["x_min"] != "open" || dev.Endstops["z_min"] != "TRIGGERED" {
		t.Fatalf("Endstops = %+v", dev.Endstops)
	}

	// Fans
	dev.ParseCommand(dto, "M106 P0 S200")
	dev.ParseCommand(dto, "Fan 1: 128")
	if dev.Fans[0] != 200 || dev.Fans[1] != 128 {
		t.Fatalf("Fans = %+v, want {0:200, 1:128}", dev.Fans)
	}
	dev.ParseCommand(dto, "M107 P0")
	if dev.Fans[0] != 0 {
		t.Fatalf("Fan 0 after M107 = %d, want 0", dev.Fans[0])
	}

	// Error, Warning, Resend
	dev.ParseCommand(dto, "Error:Thermal Runaway, system stopped!")
	dev.ParseCommand(dto, "Warning:Low voltage")
	dev.ParseCommand(dto, "Resend:17")
	dev.ParseCommand(dto, "echo:busy: paused for user")
	if !dto.Flags.Pause {
		t.Fatal("expected Pause = true on busy: paused for user")
	}

	if len(mc.logs) < 4 {
		t.Fatalf("expected logs to be recorded, got %+v", mc.logs)
	}
}

func TestParseCommand_ConcurrentAndNilSafety(t *testing.T) {
	// Zero-value device with no handshake and nil DTO must never panic.
	zeroDev := &MarlinDevice{}
	zeroDev.ParseCommand(nil, "ok T:200.0 /200.0 B:60.0 /60.0")
	zeroDev.ParseCommand(nil, "X:1.0 Y:2.0 Z:3.0")
	zeroDev.ParseCommand(nil, "Error:test")

	// Race-safety check: CNCCore spawns a goroutine per ParseCommand call.
	dev, _, dto := newTestDevice()
	var wg sync.WaitGroup
	lines := []string{
		"ok T:201.2 /205.0 B:60.1 /60.0 @:64 B@:0",
		"X:10.00 Y:20.00 Z:5.00 E:1.00 Count X:800 Y:1600 Z:2000",
		"SD printing byte 500/1000",
		"x_min: open",
		"Fan 0: 255",
		"Cap:SDCARD:1",
		"FIRMWARE_NAME:Marlin 2.1.2 MACHINE_TYPE:Prusa MK3",
	}

	for i := 0; i < 20; i++ {
		for _, line := range lines {
			wg.Add(1)
			go func(l string) {
				defer wg.Done()
				dev.ParseCommand(dto, l)
				_ = dev.GetJsonData()
			}(line)
		}
	}
	wg.Wait()
}

func TestGetJsonData(t *testing.T) {
	dev, _, dto := newTestDevice()
	dev.ParseCommand(dto, "ok T:205.50 /210.00 B:60.00 /60.00")
	dev.ParseCommand(dto, "Fan 0: 128")

	raw, err := json.Marshal(dev.GetJsonData())
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if decoded["nozzleTemp"] != "205.5 / 210.0" {
		t.Fatalf("nozzleTemp = %v, want 205.5 / 210.0", decoded["nozzleTemp"])
	}
	if decoded["bedTemp"] != "60.0 / 60.0" {
		t.Fatalf("bedTemp = %v, want 60.0 / 60.0", decoded["bedTemp"])
	}
}

func TestInitSyncAndExecuteTask(t *testing.T) {
	dev, mc, _ := newTestDevice()
	if err := dev.Init(); err != nil {
		t.Fatalf("Init() error: %v", err)
	}

	if mc.limitMaxLen != 1 || mc.limitBufferSize != DefaultCommandBuffer || !mc.limitByCommands {
		t.Fatalf("unexpected limits: maxLen=%d buf=%d byCmd=%v", mc.limitMaxLen, mc.limitBufferSize, mc.limitByCommands)
	}
	if len(mc.sent) != 3 || mc.sent[0] != "M115\n" || mc.sent[1] != "M105\n" || mc.sent[2] != "M114\n" {
		t.Fatalf("unexpected init commands: %v", mc.sent)
	}

	dev.SyncBuffers()
	if mc.sent[len(mc.sent)-1] != "M400\n" {
		t.Fatalf("SyncBuffers sent %q, want M400\\n", mc.sent[len(mc.sent)-1])
	}

	mc.sent = nil
	gcodeFile := []byte("; Header comment\r\n\r\nG28 ; Home all\r\n  G1 X10 Y20 F1500 ; Move\n   ; full line comment\nM84\n")
	dev.ExecuteTask(context.Background(), gcodeFile)

	want := []string{"G28\n", "G1 X10 Y20 F1500\n", "M84\n"}
	if len(mc.sent) != len(want) {
		t.Fatalf("ExecuteTask sent %v, want %v", mc.sent, want)
	}
	for i := range want {
		if mc.sent[i] != want[i] {
			t.Fatalf("cmd[%d] = %q, want %q", i, mc.sent[i], want[i])
		}
	}

	// ExecuteTask stops immediately on SendMessage error
	mc.sent = nil
	mc.sendErr = errors.New("serial disconnected")
	dev.ExecuteTask(context.Background(), []byte("G28\nG1 X10\nG1 Y10\n"))
	if len(mc.sent) != 0 {
		t.Fatalf("expected no sent commands on error, got %v", mc.sent)
	}
}

func TestPrepareCommands(t *testing.T) {
	dev, _, _ := newTestDevice()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	rx := make(chan string, 4)
	tx := make(chan byte, 64)

	done := make(chan struct{})
	go func() {
		dev.PrepareCommands(ctx, rx, tx)
		close(done)
	}()

	payload := "start\nok T:25.0 /0.0\n"
	for i := 0; i < len(payload); i++ {
		tx <- payload[i]
	}
	close(tx)
	<-done

	if got := <-rx; got != "start\n" {
		t.Fatalf("first line = %q, want %q", got, "start\n")
	}
	if got := <-rx; got != "ok T:25.0 /0.0\n" {
		t.Fatalf("second line = %q, want %q", got, "ok T:25.0 /0.0\n")
	}
}

func TestParseByDto(t *testing.T) {
	dto := &CNCService.CNC_DTO{}
	ParseByDto(dto, "FIRMWARE_NAME:Marlin 2.1 MACHINE_TYPE:Voron 2.4")
	ParseByDto(dto, "X:12.5 Y:34.5 Z:6.25 E:0.0 Count X:1000 Y:2760 Z:2500")
	ParseByDto(dto, "SD printing byte 100/200")
	ParseByDto(dto, "echo:Soft endstops: On Min: X0.00 Y0.00 Z0.00 Max: X350.00 Y350.00 Z330.00")

	if !dto.Flags.IsMarlin || dto.CNCName != "Voron 2.4" {
		t.Fatalf("firmware DTO fields: %+v", dto)
	}
	if dto.Position.X != 12.5 || dto.Position.Y != 34.5 || dto.Position.Z != 6.25 {
		t.Fatalf("position DTO fields: %+v", dto.Position)
	}
	if dto.Progress != 50 {
		t.Fatalf("progress = %v, want 50", dto.Progress)
	}
	if dto.Immutable.Width != 350 || dto.Immutable.Length != 350 || dto.Immutable.Height != 330 {
		t.Fatalf("dimensions = %+v", dto.Immutable)
	}
}
