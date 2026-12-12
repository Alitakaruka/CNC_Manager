package klipper

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"
)

func TestTrapezoidProfileAndStepCompression(t *testing.T) {
	// Case 1: Full trapezoid (distance 50mm, maxVel 50mm/s, accel 500mm/s^2 -> accelDist=2.5mm)
	p, err := PlanTrapezoid(50, 50, 500)
	if err != nil {
		t.Fatalf("PlanTrapezoid: %v", err)
	}
	if math.Abs(p.PeakVel-50) > 1e-6 || math.Abs(p.AccelDist-2.5) > 1e-6 || math.Abs(p.CruiseDist-45) > 1e-6 {
		t.Fatalf("unexpected trapezoid profile: %+v", p)
	}
	if math.Abs(p.TotalTime-1.1) > 1e-6 {
		t.Fatalf("expected TotalTime=1.1s, got %f", p.TotalTime)
	}

	// Case 2: Triangle (short distance 1mm -> never reaches 50mm/s)
	tri, err := PlanTrapezoid(1, 50, 500)
	if err != nil {
		t.Fatalf("PlanTrapezoid triangle: %v", err)
	}
	if tri.CruiseDist != 0 || tri.PeakVel >= 50 {
		t.Fatalf("expected triangular profile, got %+v", tri)
	}

	// Generate step timestamps for 800 steps (10mm @ 80 steps/mm) and compress into queue_step segments
	prof, err := PlanTrapezoid(10, 50, 500)
	if err != nil {
		t.Fatal(err)
	}
	const freq = 168_000_000.0
	const startClk = uint64(1_000_000)
	const numSteps = 800
	times := GenerateStepTimes(startClk, freq, prof, numSteps, 10)
	if len(times) != numSteps {
		t.Fatalf("expected %d step times, got %d", numSteps, len(times))
	}
	for i := 1; i < len(times); i++ {
		if times[i] <= times[i-1] {
			t.Fatalf("step times not strictly increasing at %d: %d <= %d", i, times[i], times[i-1])
		}
	}

	segs := CompressStepTimes(startClk, times, 2)
	if len(segs) >= numSteps/2 {
		t.Fatalf("expected strong step compression, got %d segments for %d steps", len(segs), numSteps)
	}

	// Simulate Klipper MCU stepper execution of compressed segments and verify exact step count & timing bound!
	curClk := startClk
	idx := 0
	var maxErr int64
	for _, seg := range segs {
		if seg.Count == 0 || seg.Interval == 0 {
			t.Fatalf("invalid segment: %+v", seg)
		}
		iv := int64(seg.Interval)
		for j := uint16(0); j < seg.Count; j++ {
			if iv <= 0 {
				t.Fatalf("non-positive step interval %d in segment %+v at step %d", iv, seg, j)
			}
			curClk += uint64(iv)
			diff := int64(curClk) - int64(times[idx])
			if diff < 0 {
				diff = -diff
			}
			if diff > maxErr {
				maxErr = diff
			}
			iv += int64(seg.Add)
			idx++
		}
	}
	if idx != numSteps {
		t.Fatalf("compressed segments executed %d steps, want %d", idx, numSteps)
	}
	if maxErr > 2 {
		t.Fatalf("timing error %d ticks exceeded tolerance 2", maxErr)
	}
}

func TestThermistorBetaConversion(t *testing.T) {
	s := &TemperatureSensor{
		cfg: ThermistorConfig{
			PullupResistor:    4700,
			NominalTempC:      25.0,
			NominalResistance: 100000,
			Beta:              3950,
		},
	}
	// At 25°C, R_ntc = 100k => normalized voltage = 100000 / (100000 + 4700)
	v25 := 100000.0 / (100000.0 + 4700.0)
	tempC, ok := s.NormalizedToTempC(v25)
	if !ok || math.Abs(tempC-25.0) > 0.01 {
		t.Fatalf("expected 25.0°C, got %.3f°C (ok=%v)", tempC, ok)
	}
	// Open / shorted ADC must report invalid.
	if _, ok := s.NormalizedToTempC(0); ok {
		t.Fatal("expected invalid at v=0")
	}
	if _, ok := s.NormalizedToTempC(1); ok {
		t.Fatal("expected invalid at v=1")
	}
}

func TestControllerEndToEndMotionActuatorsAndCommands(t *testing.T) {
	dictJSON := loadTestDictionaryJSON(t)
	mock := newMockMCU(t, dictJSON, 2)
	defer mock.Close()

	// Enhance mock for endstop_home -> trsync trigger and endstop_query_state -> not triggered.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mcu, err := Connect(ctx, mock.Transport(), WithRetryTimeout(50*time.Millisecond))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer mcu.Close()

	ctrl := NewController(mcu)

	axX, err := ctrl.AddAxis(AxisConfig{
		Name:              "X",
		StepPin:           "PE9",
		DirPin:            "!PF1",
		EnablePin:         "!PF2",
		RotationDistance:  40,
		Microsteps:        16, // 80 steps/mm
		MaxVelocity:       100,
		MaxAccel:          1000,
		EnableSoftLimits:  true,
		MinPos:            0,
		MaxPos:            200,
		EndstopPin:        "^!PA1", // Mock returns pin_value=true => inverted => triggered=false!
		HomingSpeed:       50,
		HomingRetract:     2,
		HomingSecondSpeed: 20,
		HomePosition:      0,
	})
	if err != nil {
		t.Fatalf("AddAxis X: %v", err)
	}
	axY, err := ctrl.AddAxis(AxisConfig{
		Name:        "Y",
		StepPin:     "PE11",
		DirPin:      "PE8",
		StepsPerMM:  80,
		MaxVelocity: 100,
		MaxAccel:    1000,
	})
	if err != nil {
		t.Fatalf("AddAxis Y: %v", err)
	}

	sw, err := ctrl.AddSwitch("coolant", DigitalOutConfig{Pin: "PD12"})
	if err != nil {
		t.Fatalf("AddSwitch: %v", err)
	}
	spindle, err := ctrl.AddPWMOutput("spindle", PWMOutputConfig{
		Pin:         "PB0",
		HardwarePWM: true,
		MaxRPM:      10000,
	})
	if err != nil {
		t.Fatalf("AddPWMOutput: %v", err)
	}
	sensor, err := ctrl.AddThermistor("bed_temp", ThermistorConfig{
		Pin:            "PC1",
		SampleInterval: 200 * time.Millisecond,
		SampleCount:    4,
	})
	if err != nil {
		t.Fatalf("AddThermistor: %v", err)
	}
	bedPWM, err := ctrl.AddPWMOutput("bed_pwm", PWMOutputConfig{
		Pin:       "PD13",
		CycleTime: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("AddPWMOutput bed_pwm: %v", err)
	}
	heater, err := ctrl.AddHeater("bed", HeaterConfig{
		Sensor:   sensor,
		Output:   bedPWM,
		MaxTempC: 120,
		Interval: 40 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("AddHeater: %v", err)
	}

	if err := ctrl.Init(ctx); err != nil {
		t.Fatalf("ctrl.Init: %v", err)
	}
	defer ctrl.Shutdown(context.Background())

	// 1. Soft limit check
	if err := ctrl.MoveTo(ctx, MoveTarget{"X": 250}, 50); !errors.Is(err, ErrInvalidParam) {
		t.Fatalf("expected soft-limit ErrInvalidParam, got %v", err)
	}

	// 2. Coordinated linear move X=10mm, Y=5mm (800 steps X, 400 steps Y)
	if err := ctrl.MoveTo(ctx, MoveTarget{"X": 10, "Y": 5}, 80); err != nil {
		t.Fatalf("MoveTo: %v", err)
	}
	if math.Abs(axX.Position()-10.0) > 1e-3 || math.Abs(axY.Position()-5.0) > 1e-3 {
		t.Fatalf("unexpected positions: X=%.3f Y=%.3f", axX.Position(), axY.Position())
	}
	if posX, err := axX.QueryMCUStepPosition(ctx); err != nil || posX != 800 {
		t.Fatalf("MCU X step count = (%d, %v), want 800", posX, err)
	}
	if posY, err := axY.QueryMCUStepPosition(ctx); err != nil || posY != 400 {
		t.Fatalf("MCU Y step count = (%d, %v), want 400", posY, err)
	}

	// 3. Relative move
	if err := ctrl.MoveBy(ctx, MoveTarget{"X": -2, "Y": 3}, 80); err != nil {
		t.Fatalf("MoveBy: %v", err)
	}
	if math.Abs(axX.Position()-8.0) > 1e-3 || math.Abs(axY.Position()-8.0) > 1e-3 {
		t.Fatalf("unexpected positions after MoveBy: X=%.3f Y=%.3f", axX.Position(), axY.Position())
	}

	// 4. Hardware homing flow (mockMCU triggers trsync upon endstop_home for both passes)
	if err := ctrl.Home(ctx, "X"); err != nil {
		t.Fatalf("ctrl.Home(X): %v", err)
	}
	if !axX.IsHomed() || axX.Position() != 0 {
		t.Fatalf("expected X homed at 0, got homed=%v pos=%.3f", axX.IsHomed(), axX.Position())
	}

	// 5. Switch + Pulse + Spindle RPM + Heater PID
	if err := sw.On(ctx); err != nil || !sw.State() {
		t.Fatalf("sw.On: %v state=%v", err, sw.State())
	}
	if err := sw.Pulse(ctx, 10*time.Millisecond); err != nil {
		t.Fatalf("sw.Pulse: %v", err)
	}
	if err := spindle.SetRPM(ctx, 5000); err != nil {
		t.Fatalf("spindle.SetRPM: %v", err)
	}
	if math.Abs(spindle.Status().RPM-5000) > 1e-6 {
		t.Fatalf("expected 5000 RPM, got %+v", spindle.Status())
	}

	// Feed a 25°C ADC sample to sensor and set heater target to 60°C -> PID must drive PWM > 0
	raw25 := uint16(math.Round((100000.0 / 104700.0) * float64(mcu.Info().ADCMax) * 4))
	mock.emitResponse("analog_in_state", Params{
		"oid": sensor.AnalogIn().OID(), "next_clock": uint32(mock.currentClock64()), "value": raw25,
	})
	if err := heater.SetTarget(60); err != nil {
		t.Fatalf("heater.SetTarget: %v", err)
	}
	time.Sleep(120 * time.Millisecond)
	if hst := heater.Status(); !hst.Active || hst.Power <= 0 || math.Abs(hst.TempC-25.0) > 0.5 {
		t.Fatalf("unexpected HeaterStatus after PID step: %+v", hst)
	}

	// 6. ExecuteCommand API
	cmds := []string{
		"HELP",
		"INFO",
		"PING hello",
		"SWITCH coolant ON",
		"SWITCH coolant TOGGLE",
		"PWM spindle 75%",
		"HEATER bed OFF",
		"SET_POS X=12.5 Y=3.5",
		"MOVE_REL X=2.5 F=50",
		"STATUS",
	}
	for _, line := range cmds {
		res, err := ctrl.ExecuteCommand(ctx, line)
		if err != nil {
			t.Fatalf("ExecuteCommand(%q): %v", line, err)
		}
		if res.Command == "" {
			t.Fatalf("empty CommandResult for %q", line)
		}
	}
	if math.Abs(axX.Position()-15.0) > 1e-3 {
		t.Fatalf("expected X=15.0 after SET_POS + MOVE_REL, got %.3f", axX.Position())
	}
	if math.Abs(spindle.Power()-0.75) > 1e-6 {
		t.Fatalf("expected spindle=0.75 after PWM 75%%, got %.3f", spindle.Power())
	}

	// 7. JSON telemetry serialization & SubscribeStatus
	subCh := make(chan MachineStatus, 1)
	stopSub := ctrl.SubscribeStatus(ctx, 20*time.Millisecond, func(st MachineStatus) {
		select {
		case subCh <- st:
		default:
		}
	})
	select {
	case st := <-subCh:
		b, err := json.Marshal(st)
		if err != nil || len(b) == 0 {
			t.Fatalf("json.Marshal(MachineStatus): %v", err)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for SubscribeStatus")
	}
	stopSub()

	// 8. EmergencyStop & Recover
	if err := ctrl.EmergencyStop(ctx); err != nil {
		t.Fatalf("EmergencyStop: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	if !mcu.IsShutdown() {
		t.Fatal("expected MCU shutdown after EmergencyStop")
	}
	if err := ctrl.Recover(ctx); err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if mcu.IsShutdown() {
		t.Fatal("expected MCU cleared after Recover")
	}
}
