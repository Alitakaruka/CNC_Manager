package klipper

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"
)

// SwitchStatus is a JSON-serializable snapshot of a digital Switch.
type SwitchStatus struct {
	Name string `json:"name"`
	On   bool   `json:"on"`
}

// Switch is a high-level control abstraction over a DigitalOut (relays, coolant, vacuum, LEDs).
type Switch struct {
	name string
	out  *DigitalOut
	mcu  *MCU

	mu    sync.RWMutex
	state bool
}

func registerSwitch(cb *ConfigBuilder, name string, cfg DigitalOutConfig) (*Switch, error) {
	if name == "" {
		return nil, fmt.Errorf("%w: switch name is required", ErrInvalidParam)
	}
	out, err := cb.DigitalOut(cfg)
	if err != nil {
		return nil, fmt.Errorf("switch %q: %w", name, err)
	}
	return &Switch{
		name:  name,
		out:   out,
		mcu:   cb.MCU(),
		state: cfg.InitialValue,
	}, nil
}

// Name returns the switch name.
func (s *Switch) Name() string { return s.name }

// DigitalOut returns the underlying low-level DigitalOut handle.
func (s *Switch) DigitalOut() *DigitalOut { return s.out }

// State returns the last commanded logical state.
func (s *Switch) State() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

// Status returns a JSON-serializable snapshot of the switch.
func (s *Switch) Status() SwitchStatus {
	return SwitchStatus{Name: s.name, On: s.State()}
}

// Set sets the switch logical state immediately.
func (s *Switch) Set(ctx context.Context, on bool) error {
	if err := s.out.Set(ctx, on); err != nil {
		return err
	}
	s.mu.Lock()
	s.state = on
	s.mu.Unlock()
	return nil
}

// On turns the switch on.
func (s *Switch) On(ctx context.Context) error { return s.Set(ctx, true) }

// Off turns the switch off.
func (s *Switch) Off(ctx context.Context) error { return s.Set(ctx, false) }

// Toggle inverts the switch state.
func (s *Switch) Toggle(ctx context.Context) error { return s.Set(ctx, !s.State()) }

// Pulse schedules a hardware-timed pulse ON for the specified duration, then OFF.
func (s *Switch) Pulse(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		return fmt.Errorf("%w: pulse duration must be > 0", ErrInvalidParam)
	}
	clk := s.mcu.Clock()
	if !clk.IsSynced() {
		if err := clk.Sync(ctx); err != nil {
			return err
		}
	}
	tOn := clk.FutureClock32(20 * time.Millisecond)
	tOff := tOn + uint32(clk.DurationToTicks(duration))
	if err := s.out.QueueBool(ctx, tOn, true); err != nil {
		return err
	}
	if err := s.out.QueueBool(ctx, tOff, false); err != nil {
		return err
	}
	s.mu.Lock()
	s.state = false
	s.mu.Unlock()
	return nil
}

// PWMOutputConfig configures a normalized 0..100% power output (fan, spindle, laser, heater element)
// backed by either hardware PWM or software PWM on a digital pin.
type PWMOutputConfig struct {
	Pin          any
	Invert       bool
	HardwarePWM  bool          // True uses config_pwm_out; false uses soft PWM on config_digital_out.
	CycleTime    time.Duration // PWM period (default 10ms for soft PWM, 1ms for hardware PWM).
	MaxDuration  time.Duration // Safety watchdog duration (0 disables).
	InitialPower float64       // Initial power in [0.0, 1.0].
	DefaultPower float64       // Safe shutdown power in [0.0, 1.0].
	MaxRPM       float64       // Optional RPM scale for spindles (enables SetRPM / RPM).
}

// PWMOutputStatus is a JSON-serializable snapshot of a PWMOutput.
type PWMOutputStatus struct {
	Name    string  `json:"name"`
	Power   float64 `json:"power"`   // 0.0 .. 1.0
	Percent float64 `json:"percent"` // 0.0 .. 100.0
	RPM     float64 `json:"rpm,omitempty"`
}

// PWMOutput provides unified power/percent/RPM control over hardware or software PWM.
type PWMOutput struct {
	name   string
	mcu    *MCU
	hwPWM  *PWMOut
	softDO *DigitalOut
	maxRPM float64

	mu    sync.RWMutex
	power float64
}

func registerPWMOutput(cb *ConfigBuilder, name string, cfg PWMOutputConfig) (*PWMOutput, error) {
	if name == "" {
		return nil, fmt.Errorf("%w: PWM output name is required", ErrInvalidParam)
	}
	initP := clamp01(cfg.InitialPower)
	defP := clamp01(cfg.DefaultPower)

	p := &PWMOutput{
		name:   name,
		mcu:    cb.MCU(),
		maxRPM: cfg.MaxRPM,
		power:  initP,
	}

	if cfg.HardwarePWM {
		cycle := cfg.CycleTime
		if cycle <= 0 {
			cycle = time.Millisecond
		}
		pwmMax := cb.MCU().Info().PWMMax
		if pwmMax == 0 {
			pwmMax = 255
		}
		initHW := initP
		defHW := defP
		if cfg.Invert {
			initHW = 1.0 - initHW
			defHW = 1.0 - defHW
		}
		hw, err := cb.PWMOut(PWMOutConfig{
			Pin:           cfg.Pin,
			CycleDuration: cycle,
			InitialValue:  uint16(math.Round(initHW * float64(pwmMax))),
			DefaultValue:  uint16(math.Round(defHW * float64(pwmMax))),
			MaxDuration:   cfg.MaxDuration,
			Invert:        cfg.Invert,
		})
		if err != nil {
			return nil, fmt.Errorf("pwm %q: %w", name, err)
		}
		p.hwPWM = hw
	} else {
		cycle := cfg.CycleTime
		if cycle <= 0 {
			cycle = 10 * time.Millisecond
		}
		do, err := cb.DigitalOut(DigitalOutConfig{
			Pin:          cfg.Pin,
			InitialValue: initP >= 0.5,
			DefaultValue: defP >= 0.5,
			MaxDuration:  cfg.MaxDuration,
			SoftPWMCycle: cycle,
			Invert:       cfg.Invert,
		})
		if err != nil {
			return nil, fmt.Errorf("soft-pwm %q: %w", name, err)
		}
		p.softDO = do
	}
	return p, nil
}

// Name returns the PWM output name.
func (p *PWMOutput) Name() string { return p.name }

// Power returns the last commanded power ratio in [0.0, 1.0].
func (p *PWMOutput) Power() float64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.power
}

// Status returns a JSON-serializable snapshot of this PWM output.
func (p *PWMOutput) Status() PWMOutputStatus {
	pw := p.Power()
	st := PWMOutputStatus{
		Name:    p.name,
		Power:   pw,
		Percent: pw * 100,
	}
	if p.maxRPM > 0 {
		st.RPM = pw * p.maxRPM
	}
	return st
}

// SetPower sets the output duty cycle in [0.0, 1.0] scheduled slightly ahead on the MCU clock.
func (p *PWMOutput) SetPower(ctx context.Context, power float64) error {
	power = clamp01(power)
	clk := p.mcu.Clock()
	if !clk.IsSynced() {
		if err := clk.Sync(ctx); err != nil {
			return err
		}
	}
	targetClk := clk.FutureClock32(20 * time.Millisecond)

	var err error
	if p.hwPWM != nil {
		err = p.hwPWM.SetDuty(ctx, targetClk, power)
	} else {
		err = p.softDO.QueueDuty(ctx, targetClk, power)
	}
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.power = power
	p.mu.Unlock()
	return nil
}

// SetPercent sets the output duty cycle in [0, 100]%.
func (p *PWMOutput) SetPercent(ctx context.Context, percent float64) error {
	return p.SetPower(ctx, percent/100.0)
}

// SetRPM sets spindle speed in RPM (requires MaxRPM > 0 in PWMOutputConfig).
func (p *PWMOutput) SetRPM(ctx context.Context, rpm float64) error {
	if p.maxRPM <= 0 {
		return fmt.Errorf("%w: PWM output %q has no MaxRPM configured", ErrInvalidParam, p.name)
	}
	return p.SetPower(ctx, rpm/p.maxRPM)
}

// Off sets the output power to 0.
func (p *PWMOutput) Off(ctx context.Context) error { return p.SetPower(ctx, 0) }

// ThermistorConfig configures an NTC thermistor connected to an MCU ADC pin.
type ThermistorConfig struct {
	Pin               any
	PullupResistor    float64       // Ohms (default 4700).
	NominalTempC      float64       // Reference temperature in °C (default 25.0).
	NominalResistance float64       // Resistance at NominalTempC in Ohms (default 100000).
	Beta              float64       // Beta coefficient in K (default 3950).
	SampleInterval    time.Duration // Reporting period (default 300ms).
	SampleCount       uint8         // Oversampling count per report (default 8).
	MinTempC          float64       // Optional safety lower bound (default -20°C).
	MaxTempC          float64       // Optional safety upper bound (default 300°C).
}

// TemperatureStatus is a JSON-serializable snapshot of a TemperatureSensor.
type TemperatureStatus struct {
	Name      string    `json:"name"`
	TempC     float64   `json:"temp_c"`
	Valid     bool      `json:"valid"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

// TemperatureSensor converts periodic MCU AnalogIn readings into Celsius using the Beta model.
type TemperatureSensor struct {
	name string
	mcu  *MCU
	adc  *AnalogIn
	cfg  ThermistorConfig

	mu        sync.RWMutex
	tempC     float64
	valid     bool
	updatedAt time.Time
	unsub     func()
	callbacks []func(float64)
}

func registerThermistor(cb *ConfigBuilder, name string, cfg ThermistorConfig) (*TemperatureSensor, error) {
	if name == "" {
		return nil, fmt.Errorf("%w: sensor name is required", ErrInvalidParam)
	}
	if cfg.PullupResistor <= 0 {
		cfg.PullupResistor = 4700
	}
	if cfg.NominalResistance <= 0 {
		cfg.NominalResistance = 100000
	}
	if cfg.NominalTempC == 0 {
		cfg.NominalTempC = 25.0
	}
	if cfg.Beta <= 0 {
		cfg.Beta = 3950
	}
	if cfg.SampleInterval <= 0 {
		cfg.SampleInterval = 300 * time.Millisecond
	}
	if cfg.SampleCount == 0 {
		cfg.SampleCount = 8
	}
	if cfg.MaxTempC == 0 {
		cfg.MaxTempC = 300
	}

	adc, err := cb.AnalogIn(AnalogInConfig{Pin: cfg.Pin})
	if err != nil {
		return nil, fmt.Errorf("thermistor %q: %w", name, err)
	}
	return &TemperatureSensor{
		name: name,
		mcu:  cb.MCU(),
		adc:  adc,
		cfg:  cfg,
	}, nil
}

// Name returns the temperature sensor name.
func (t *TemperatureSensor) Name() string { return t.name }

// AnalogIn returns the underlying low-level AnalogIn handle.
func (t *TemperatureSensor) AnalogIn() *AnalogIn { return t.adc }

// NormalizedToTempC converts a normalized ADC reading in (0, 1) to degrees Celsius.
func (t *TemperatureSensor) NormalizedToTempC(v float64) (float64, bool) {
	if v <= 1e-6 || v >= 1.0-1e-6 {
		return 0, false
	}
	r := t.cfg.PullupResistor * v / (1.0 - v)
	if r <= 0 {
		return 0, false
	}
	invT0 := 1.0 / (t.cfg.NominalTempC + 273.15)
	invT := invT0 + math.Log(r/t.cfg.NominalResistance)/t.cfg.Beta
	if invT <= 0 {
		return 0, false
	}
	return (1.0 / invT) - 273.15, true
}

// Start begins periodic ADC sampling on the MCU and updates cached temperature readings.
func (t *TemperatureSensor) Start(ctx context.Context) error {
	t.mu.Lock()
	if t.unsub != nil {
		t.unsub()
	}
	t.unsub = t.adc.OnReading(func(r AnalogReading) {
		tempC, ok := t.NormalizedToTempC(r.Normalized)
		t.mu.Lock()
		t.tempC = tempC
		t.valid = ok
		t.updatedAt = time.Now()
		cbs := make([]func(float64), len(t.callbacks))
		copy(cbs, t.callbacks)
		t.mu.Unlock()
		if ok {
			for _, fn := range cbs {
				fn(tempC)
			}
		}
	})
	t.mu.Unlock()

	clk := t.mcu.Clock()
	if !clk.IsSynced() {
		if err := clk.Sync(ctx); err != nil {
			return err
		}
	}
	sampleTicks := uint32(clk.DurationToTicks(time.Millisecond))
	if sampleTicks == 0 {
		sampleTicks = 1
	}
	restTicks := uint32(clk.DurationToTicks(t.cfg.SampleInterval))
	if restTicks == 0 {
		restTicks = sampleTicks * 10
	}
	maxRaw := uint16(0xffff)
	if uint32(t.adc.MaxValue())*uint32(t.cfg.SampleCount) < 0xffff {
		maxRaw = t.adc.MaxValue() * uint16(t.cfg.SampleCount)
	}

	return t.adc.Query(ctx, AnalogQueryParams{
		Clock:           clk.FutureClock32(30 * time.Millisecond),
		SampleTicks:     sampleTicks,
		SampleCount:     t.cfg.SampleCount,
		RestTicks:       restTicks,
		MinValue:        0,
		MaxValue:        maxRaw,
		RangeCheckCount: 0,
	})
}

// Stop halts periodic ADC reporting and unsubscribes callbacks.
func (t *TemperatureSensor) Stop(ctx context.Context) error {
	t.mu.Lock()
	if t.unsub != nil {
		t.unsub()
		t.unsub = nil
	}
	t.mu.Unlock()
	return t.adc.Query(ctx, AnalogQueryParams{SampleCount: 0})
}

// Temperature returns the latest temperature in °C, timestamp, and validity flag.
func (t *TemperatureSensor) Temperature() (float64, time.Time, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.tempC, t.updatedAt, t.valid
}

// Status returns a JSON-serializable snapshot of the temperature sensor.
func (t *TemperatureSensor) Status() TemperatureStatus {
	tempC, ts, ok := t.Temperature()
	return TemperatureStatus{
		Name:      t.name,
		TempC:     tempC,
		Valid:     ok,
		UpdatedAt: ts,
	}
}

// OnTemperature registers a callback invoked whenever a valid temperature sample arrives.
func (t *TemperatureSensor) OnTemperature(fn func(float64)) {
	if fn == nil {
		return
	}
	t.mu.Lock()
	t.callbacks = append(t.callbacks, fn)
	t.mu.Unlock()
}

// HeaterConfig configures a closed-loop PID temperature controller.
type HeaterConfig struct {
	Sensor   *TemperatureSensor
	Output   *PWMOutput
	Kp       float64       // Proportional gain (default 0.05).
	Ki       float64       // Integral gain (default 0.002).
	Kd       float64       // Derivative gain (default 0.1).
	MinTempC float64       // Safety lower bound (default -10°C).
	MaxTempC float64       // Safety upper bound (default 260°C).
	Interval time.Duration // PID control loop interval (default 300ms).
}

// HeaterStatus is a JSON-serializable snapshot of a Heater's state.
type HeaterStatus struct {
	Name        string  `json:"name"`
	TargetTempC float64 `json:"target_temp_c"`
	TempC       float64 `json:"temp_c"`
	Power       float64 `json:"power"`
	Active      bool    `json:"active"`
	Fault       string  `json:"fault,omitempty"`
}

// Heater implements a closed-loop PID temperature controller with safety cutoffs.
type Heater struct {
	name string
	cfg  HeaterConfig

	mu          sync.RWMutex
	targetC     float64
	integral    float64
	prevTempC   float64
	hasPrevTemp bool
	lastStepAt  time.Time
	fault       string
	cancel      context.CancelFunc
	done        chan struct{}
}

func newHeater(name string, cfg HeaterConfig) (*Heater, error) {
	if name == "" {
		return nil, fmt.Errorf("%w: heater name is required", ErrInvalidParam)
	}
	if cfg.Sensor == nil || cfg.Output == nil {
		return nil, fmt.Errorf("%w: heater %q requires both Sensor and Output", ErrInvalidParam, name)
	}
	if cfg.Kp == 0 && cfg.Ki == 0 && cfg.Kd == 0 {
		cfg.Kp = 0.05
		cfg.Ki = 0.002
		cfg.Kd = 0.1
	}
	if cfg.MaxTempC <= 0 {
		cfg.MaxTempC = 260
	}
	if cfg.MinTempC == 0 {
		cfg.MinTempC = -10
	}
	if cfg.Interval <= 0 {
		cfg.Interval = 300 * time.Millisecond
	}
	return &Heater{name: name, cfg: cfg}, nil
}

// Name returns the heater name.
func (h *Heater) Name() string { return h.name }

// Start launches the background PID control loop until ctx is cancelled or Stop is called.
func (h *Heater) Start(ctx context.Context) {
	h.mu.Lock()
	if h.cancel != nil {
		h.mu.Unlock()
		return
	}
	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	h.cancel = cancel
	h.done = done
	h.mu.Unlock()

	go func() {
		defer close(done)
		ticker := time.NewTicker(h.cfg.Interval)
		defer ticker.Stop()
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
				h.step(loopCtx)
			}
		}
	}()
}

// Stop halts the PID loop and turns the heater output off.
func (h *Heater) Stop(ctx context.Context) error {
	h.mu.Lock()
	cancel := h.cancel
	done := h.done
	h.cancel = nil
	h.done = nil
	h.targetC = 0
	h.integral = 0
	h.mu.Unlock()

	if cancel != nil {
		cancel()
		<-done
	}
	return h.cfg.Output.Off(ctx)
}

// SetTarget sets the desired temperature in °C (set <= 0 to turn heater off).
func (h *Heater) SetTarget(tempC float64) error {
	if tempC > h.cfg.MaxTempC {
		return fmt.Errorf("%w: heater %q target %.1f°C exceeds MaxTempC %.1f°C",
			ErrInvalidParam, h.name, tempC, h.cfg.MaxTempC)
	}
	h.mu.Lock()
	if tempC <= 0 {
		h.targetC = 0
		h.integral = 0
	} else {
		h.targetC = tempC
		h.fault = ""
	}
	h.mu.Unlock()
	return nil
}

// Off disables heating (sets target to 0°C and output power to 0).
func (h *Heater) Off(ctx context.Context) error {
	_ = h.SetTarget(0)
	return h.cfg.Output.Off(ctx)
}

// WaitTemperature blocks until the sensor reading is within ±toleranceC of the target temperature.
func (h *Heater) WaitTemperature(ctx context.Context, toleranceC float64) error {
	if toleranceC <= 0 {
		toleranceC = 2.0
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		st := h.Status()
		if st.Fault != "" {
			return fmt.Errorf("klipper: heater %q fault: %s", h.name, st.Fault)
		}
		if st.TargetTempC <= 0 {
			return nil
		}
		if _, _, ok := h.cfg.Sensor.Temperature(); ok && math.Abs(st.TempC-st.TargetTempC) <= toleranceC {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// Status returns a JSON-serializable snapshot of the heater.
func (h *Heater) Status() HeaterStatus {
	tempC, _, _ := h.cfg.Sensor.Temperature()
	h.mu.RLock()
	target := h.targetC
	fault := h.fault
	h.mu.RUnlock()
	return HeaterStatus{
		Name:        h.name,
		TargetTempC: target,
		TempC:       tempC,
		Power:       h.cfg.Output.Power(),
		Active:      target > 0 && fault == "",
		Fault:       fault,
	}
}

func (h *Heater) step(ctx context.Context) {
	h.mu.Lock()
	target := h.targetC
	h.mu.Unlock()

	if target <= 0 {
		if h.cfg.Output.Power() > 0 {
			_ = h.cfg.Output.Off(ctx)
		}
		return
	}

	tempC, _, valid := h.cfg.Sensor.Temperature()
	if !valid {
		return
	}
	if tempC < h.cfg.MinTempC || tempC > h.cfg.MaxTempC {
		h.mu.Lock()
		h.fault = fmt.Sprintf("temperature %.1f°C out of safe range [%.1f, %.1f]", tempC, h.cfg.MinTempC, h.cfg.MaxTempC)
		h.targetC = 0
		h.integral = 0
		h.mu.Unlock()
		_ = h.cfg.Output.Off(ctx)
		return
	}

	now := time.Now()
	h.mu.Lock()
	dt := h.cfg.Interval.Seconds()
	if !h.lastStepAt.IsZero() {
		if d := now.Sub(h.lastStepAt).Seconds(); d > 0.001 && d < 5.0 {
			dt = d
		}
	}
	h.lastStepAt = now

	errC := target - tempC
	pTerm := h.cfg.Kp * errC

	var dTerm float64
	if h.hasPrevTemp {
		dTerm = -h.cfg.Kd * ((tempC - h.prevTempC) / dt)
	}
	h.prevTempC = tempC
	h.hasPrevTemp = true

	// Conditional integration (anti-windup).
	candI := clamp01(h.integral + h.cfg.Ki*errC*dt)
	rawOut := pTerm + candI + dTerm
	if (rawOut >= 0 && rawOut <= 1) || (rawOut > 1 && errC < 0) || (rawOut < 0 && errC > 0) {
		h.integral = candI
	}
	out := clamp01(pTerm + h.integral + dTerm)
	h.mu.Unlock()

	_ = h.cfg.Output.SetPower(ctx, out)
}
