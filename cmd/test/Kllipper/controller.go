package klipper

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MachineStatus is a JSON-serializable telemetry snapshot of the entire managed machine.
type MachineStatus struct {
	Timestamp      time.Time                    `json:"timestamp"`
	MCU            MCUInfo                      `json:"mcu"`
	Initialized    bool                         `json:"initialized"`
	ConfigCRC      uint32                       `json:"config_crc"`
	Shutdown       bool                         `json:"shutdown"`
	ShutdownReason string                       `json:"shutdown_reason,omitempty"`
	Stats          Stats                        `json:"stats"`
	EstimatedClock uint64                       `json:"estimated_clock"`
	Axes           map[string]AxisStatus        `json:"axes,omitempty"`
	Switches       map[string]SwitchStatus      `json:"switches,omitempty"`
	PWMOutputs     map[string]PWMOutputStatus   `json:"pwm_outputs,omitempty"`
	Sensors        map[string]TemperatureStatus `json:"sensors,omitempty"`
	Heaters        map[string]HeaterStatus      `json:"heaters,omitempty"`
}

// CommandResult is returned by Controller.ExecuteCommand.
type CommandResult struct {
	Command string `json:"command"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Controller is a high-level machine interaction and control façade over a Klipper MCU.
//
// It manages declarative hardware registration (axes, switches, PWM outputs, sensors, heaters),
// applies the MCU configuration in one transaction, coordinates synchronized multi-axis motion,
// provides structured JSON telemetry, and supports a human-readable command interface.
type Controller struct {
	mcu *MCU
	cb  *ConfigBuilder

	mu          sync.RWMutex
	initialized bool
	configCRC   uint32

	axesOrder []string
	axes      map[string]*Axis
	switches  map[string]*Switch
	pwms      map[string]*PWMOutput
	sensors   map[string]*TemperatureSensor
	heaters   map[string]*Heater

	motionMu sync.Mutex
}

// NewController creates a high-level Controller attached to an already-connected MCU.
func NewController(mcu *MCU) *Controller {
	return &Controller{
		mcu:      mcu,
		cb:       mcu.NewConfig(),
		axes:     make(map[string]*Axis),
		switches: make(map[string]*Switch),
		pwms:     make(map[string]*PWMOutput),
		sensors:  make(map[string]*TemperatureSensor),
		heaters:  make(map[string]*Heater),
	}
}

// MCU returns the underlying MCU connection.
func (c *Controller) MCU() *MCU { return c.mcu }

// ConfigBuilder returns the shared ConfigBuilder so callers can also register
// custom/low-level peripherals (SPI, I2C, TMCUART, Neopixel, etc.) before Init.
func (c *Controller) ConfigBuilder() *ConfigBuilder { return c.cb }

// AddAxis registers a motion axis (stepper + optional enable pin + optional endstop/TRSync).
func (c *Controller) AddAxis(cfg AxisConfig) (*Axis, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.initialized {
		return nil, ErrAlreadyConfigured
	}
	key := strings.ToUpper(strings.TrimSpace(cfg.Name))
	if key == "" {
		return nil, fmt.Errorf("%w: axis name is required", ErrInvalidParam)
	}
	if _, exists := c.axes[key]; exists {
		return nil, fmt.Errorf("%w: duplicate axis %q", ErrInvalidParam, key)
	}
	cfg.Name = key
	ax, err := registerAxis(c.cb, cfg)
	if err != nil {
		return nil, err
	}
	c.axes[key] = ax
	c.axesOrder = append(c.axesOrder, key)
	return ax, nil
}

// AddSwitch registers a named digital output switch (coolant, relay, vacuum, indicator).
func (c *Controller) AddSwitch(name string, cfg DigitalOutConfig) (*Switch, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.initialized {
		return nil, ErrAlreadyConfigured
	}
	if _, exists := c.switches[name]; exists {
		return nil, fmt.Errorf("%w: duplicate switch %q", ErrInvalidParam, name)
	}
	sw, err := registerSwitch(c.cb, name, cfg)
	if err != nil {
		return nil, err
	}
	c.switches[name] = sw
	return sw, nil
}

// AddPWMOutput registers a named power-controlled PWM output (spindle, laser, fan, heater element).
func (c *Controller) AddPWMOutput(name string, cfg PWMOutputConfig) (*PWMOutput, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.initialized {
		return nil, ErrAlreadyConfigured
	}
	if _, exists := c.pwms[name]; exists {
		return nil, fmt.Errorf("%w: duplicate PWM output %q", ErrInvalidParam, name)
	}
	p, err := registerPWMOutput(c.cb, name, cfg)
	if err != nil {
		return nil, err
	}
	c.pwms[name] = p
	return p, nil
}

// AddThermistor registers a named NTC temperature sensor on an ADC pin.
func (c *Controller) AddThermistor(name string, cfg ThermistorConfig) (*TemperatureSensor, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.initialized {
		return nil, ErrAlreadyConfigured
	}
	if _, exists := c.sensors[name]; exists {
		return nil, fmt.Errorf("%w: duplicate sensor %q", ErrInvalidParam, name)
	}
	s, err := registerThermistor(c.cb, name, cfg)
	if err != nil {
		return nil, err
	}
	c.sensors[name] = s
	return s, nil
}

// AddHeater registers a named closed-loop PID heater combining a sensor and PWM output.
func (c *Controller) AddHeater(name string, cfg HeaterConfig) (*Heater, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.heaters[name]; exists {
		return nil, fmt.Errorf("%w: duplicate heater %q", ErrInvalidParam, name)
	}
	h, err := newHeater(name, cfg)
	if err != nil {
		return nil, err
	}
	c.heaters[name] = h
	if c.initialized {
		h.Start(c.mcu.baseCtx)
	}
	return h, nil
}

// Init finalizes the MCU configuration, synchronizes the hardware clock,
// and starts all registered temperature sensors and PID heaters.
func (c *Controller) Init(ctx context.Context) error {
	c.mu.Lock()
	if c.initialized {
		c.mu.Unlock()
		return nil
	}
	sensors := make([]*TemperatureSensor, 0, len(c.sensors))
	for _, s := range c.sensors {
		sensors = append(sensors, s)
	}
	heaters := make([]*Heater, 0, len(c.heaters))
	for _, h := range c.heaters {
		heaters = append(heaters, h)
	}
	c.mu.Unlock()

	crc, err := c.cb.Apply(ctx)
	if err != nil {
		return err
	}
	if err := c.mcu.Clock().Sync(ctx); err != nil {
		return err
	}
	for _, s := range sensors {
		if err := s.Start(ctx); err != nil {
			return fmt.Errorf("start sensor %q: %w", s.Name(), err)
		}
	}
	for _, h := range heaters {
		h.Start(c.mcu.baseCtx)
	}

	c.mu.Lock()
	c.initialized = true
	c.configCRC = crc
	c.mu.Unlock()
	return nil
}

// Shutdown gracefully stops all PID heaters and periodic sensors.
func (c *Controller) Shutdown(ctx context.Context) error {
	c.mu.RLock()
	heaters := make([]*Heater, 0, len(c.heaters))
	for _, h := range c.heaters {
		heaters = append(heaters, h)
	}
	sensors := make([]*TemperatureSensor, 0, len(c.sensors))
	for _, s := range c.sensors {
		sensors = append(sensors, s)
	}
	c.mu.RUnlock()

	for _, h := range heaters {
		_ = h.Stop(ctx)
	}
	for _, s := range sensors {
		_ = s.Stop(ctx)
	}
	return nil
}

// Axis looks up a registered axis by name (case-insensitive).
func (c *Controller) Axis(name string) (*Axis, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	a, ok := c.axes[strings.ToUpper(strings.TrimSpace(name))]
	return a, ok
}

// Axes returns registered axis names in registration order.
func (c *Controller) Axes() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]string(nil), c.axesOrder...)
}

// Switch looks up a registered switch by name.
func (c *Controller) Switch(name string) (*Switch, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s, ok := c.switches[name]
	return s, ok
}

// PWMOutput looks up a registered PWM output by name.
func (c *Controller) PWMOutput(name string) (*PWMOutput, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	p, ok := c.pwms[name]
	return p, ok
}

// Sensor looks up a registered temperature sensor by name.
func (c *Controller) Sensor(name string) (*TemperatureSensor, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s, ok := c.sensors[name]
	return s, ok
}

// Heater looks up a registered PID heater by name.
func (c *Controller) Heater(name string) (*Heater, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	h, ok := c.heaters[name]
	return h, ok
}

// EnableMotors enables stepper drivers for all registered axes.
func (c *Controller) EnableMotors(ctx context.Context) error {
	c.mu.RLock()
	axes := make([]*Axis, 0, len(c.axesOrder))
	for _, name := range c.axesOrder {
		axes = append(axes, c.axes[name])
	}
	c.mu.RUnlock()
	for _, a := range axes {
		if err := a.Enable(ctx); err != nil {
			return err
		}
	}
	return nil
}

// DisableMotors disables stepper drivers for all registered axes.
func (c *Controller) DisableMotors(ctx context.Context) error {
	c.mu.RLock()
	axes := make([]*Axis, 0, len(c.axesOrder))
	for _, name := range c.axesOrder {
		axes = append(axes, c.axes[name])
	}
	c.mu.RUnlock()
	for _, a := range axes {
		if err := a.Disable(ctx); err != nil {
			return err
		}
	}
	return nil
}

// MoveTo executes a coordinated multi-axis linear move to absolute target coordinates (in mm)
// at feedrateMMs (mm/s). Pass feedrateMMs <= 0 to use maximum axis velocity.
func (c *Controller) MoveTo(ctx context.Context, target MoveTarget, feedrateMMs float64) error {
	if len(target) == 0 {
		return nil
	}
	c.motionMu.Lock()
	defer c.motionMu.Unlock()

	axes := make([]*Axis, 0, len(target))
	deltas := make([]int64, 0, len(target))

	// Sort keys for deterministic command ordering.
	keys := make([]string, 0, len(target))
	for k := range target {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, rawName := range keys {
		a, ok := c.Axis(rawName)
		if !ok {
			return fmt.Errorf("%w: unknown axis %q", ErrInvalidParam, rawName)
		}
		destMM := target[rawName]
		if err := a.checkSoftLimits(destMM); err != nil {
			return err
		}
		a.mu.RLock()
		curSteps := a.posSteps
		a.mu.RUnlock()
		destSteps := int64(math.Round(destMM * a.stepsPerMM))
		axes = append(axes, a)
		deltas = append(deltas, destSteps-curSteps)
	}
	return ExecuteCoordinatedMove(ctx, c.mcu, axes, deltas, feedrateMMs)
}

// MoveBy executes a coordinated multi-axis relative move by delta coordinates (in mm)
// at feedrateMMs (mm/s).
func (c *Controller) MoveBy(ctx context.Context, delta MoveTarget, feedrateMMs float64) error {
	absTarget := make(MoveTarget, len(delta))
	for rawName, d := range delta {
		a, ok := c.Axis(rawName)
		if !ok {
			return fmt.Errorf("%w: unknown axis %q", ErrInvalidParam, rawName)
		}
		absTarget[rawName] = a.Position() + d
	}
	return c.MoveTo(ctx, absTarget, feedrateMMs)
}

// Home executes homing sequentially for the named axes (or all axes that have an endstop if none specified).
func (c *Controller) Home(ctx context.Context, axisNames ...string) error {
	c.motionMu.Lock()
	defer c.motionMu.Unlock()

	var targets []*Axis
	if len(axisNames) == 0 {
		c.mu.RLock()
		for _, name := range c.axesOrder {
			if a := c.axes[name]; a.Endstop() != nil {
				targets = append(targets, a)
			}
		}
		c.mu.RUnlock()
	} else {
		for _, name := range axisNames {
			a, ok := c.Axis(name)
			if !ok {
				return fmt.Errorf("%w: unknown axis %q", ErrInvalidParam, name)
			}
			targets = append(targets, a)
		}
	}

	for _, a := range targets {
		if err := a.Home(ctx); err != nil {
			return err
		}
	}
	return nil
}

// WaitIdle waits until all scheduled moves across all registered axes have completed.
func (c *Controller) WaitIdle(ctx context.Context) error {
	c.mu.RLock()
	var maxClk uint64
	for _, a := range c.axes {
		a.mu.RLock()
		if a.busyUntilClk > maxClk {
			maxClk = a.busyUntilClk
		}
		a.mu.RUnlock()
	}
	c.mu.RUnlock()
	return waitUntilClock(ctx, c.mcu.Clock(), maxClk)
}

// Position returns a map of current logical positions (in mm) for all registered axes.
func (c *Controller) Position() map[string]float64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]float64, len(c.axes))
	for name, a := range c.axes {
		out[name] = a.Position()
	}
	return out
}

// EmergencyStop immediately stops heaters and sends emergency_stop to the MCU.
func (c *Controller) EmergencyStop(ctx context.Context) error {
	c.mu.RLock()
	for _, h := range c.heaters {
		_ = h.SetTarget(0)
	}
	c.mu.RUnlock()
	return c.mcu.EmergencyStop(ctx)
}

// Recover clears an MCU shutdown condition and re-synchronizes the hardware clock.
func (c *Controller) Recover(ctx context.Context) error {
	if err := c.mcu.ClearShutdown(ctx); err != nil {
		return err
	}
	return c.mcu.Clock().Sync(ctx)
}

// Status captures a full JSON-serializable telemetry snapshot of the machine.
func (c *Controller) Status() MachineStatus {
	c.mu.RLock()
	st := MachineStatus{
		Timestamp:      time.Now(),
		MCU:            c.mcu.Info(),
		Initialized:    c.initialized,
		ConfigCRC:      c.configCRC,
		Shutdown:       c.mcu.IsShutdown(),
		Stats:          c.mcu.LastStats(),
		EstimatedClock: c.mcu.Clock().EstimatedClock(),
	}
	if se := c.mcu.ShutdownError(); se != nil {
		st.ShutdownReason = se.Reason
	}
	if len(c.axes) > 0 {
		st.Axes = make(map[string]AxisStatus, len(c.axes))
		for k, a := range c.axes {
			st.Axes[k] = a.Status()
		}
	}
	if len(c.switches) > 0 {
		st.Switches = make(map[string]SwitchStatus, len(c.switches))
		for k, sw := range c.switches {
			st.Switches[k] = sw.Status()
		}
	}
	if len(c.pwms) > 0 {
		st.PWMOutputs = make(map[string]PWMOutputStatus, len(c.pwms))
		for k, p := range c.pwms {
			st.PWMOutputs[k] = p.Status()
		}
	}
	if len(c.sensors) > 0 {
		st.Sensors = make(map[string]TemperatureStatus, len(c.sensors))
		for k, s := range c.sensors {
			st.Sensors[k] = s.Status()
		}
	}
	if len(c.heaters) > 0 {
		st.Heaters = make(map[string]HeaterStatus, len(c.heaters))
		for k, h := range c.heaters {
			st.Heaters[k] = h.Status()
		}
	}
	c.mu.RUnlock()
	return st
}

// SubscribeStatus streams periodic MachineStatus telemetry snapshots to fn until ctx is
// cancelled or the returned stop function is called.
func (c *Controller) SubscribeStatus(ctx context.Context, interval time.Duration, fn func(MachineStatus)) func() {
	if fn == nil {
		return func() {}
	}
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}
	subCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-subCtx.Done():
				return
			case <-ticker.C:
				fn(c.Status())
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// ExecuteCommand parses and runs a human-readable control command string, suitable for
// interactive CLIs, HTTP endpoints, or WebSocket consoles.
//
// Supported commands:
//
//	HELP
//	STATUS
//	INFO
//	PING [payload]
//	MOVE X=10 Y=20 [F=50]
//	MOVE_REL X=-5 [F=20]
//	HOME [X Y ...]
//	SET_POS X=0 [Y=0 ...]
//	WAIT
//	MOTORS ON|OFF
//	SWITCH <name> ON|OFF|TOGGLE
//	PWM <name> <percent%|ratio>
//	HEATER <name> <tempC|OFF>
//	ESTOP
//	RECOVER
//	RAW <mcu_command> [key=value ...]
func (c *Controller) ExecuteCommand(ctx context.Context, line string) (CommandResult, error) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) == 0 {
		return CommandResult{}, nil
	}
	verb := strings.ToUpper(fields[0])
	args := fields[1:]

	switch verb {
	case "HELP":
		const helpText = "Commands: STATUS | INFO | PING [msg] | MOVE X=<mm> [Y=<mm>] [F=<mm/s>] | " +
			"MOVE_REL X=<mm> [F=<mm/s>] | HOME [axes...] | SET_POS X=<mm> | WAIT | " +
			"MOTORS ON|OFF | SWITCH <name> ON|OFF|TOGGLE | PWM <name> <50%|0.5> | " +
			"HEATER <name> <tempC|OFF> | ESTOP | RECOVER | RAW <cmd> [k=v ...]"
		return CommandResult{Command: verb, Message: helpText}, nil

	case "STATUS":
		st := c.Status()
		return CommandResult{Command: verb, Message: "ok", Data: st}, nil

	case "INFO":
		info := c.mcu.Info()
		return CommandResult{
			Command: verb,
			Message: fmt.Sprintf("MCU=%s version=%s clock=%dHz", info.MCU, info.Version, info.ClockFreq),
			Data:    info,
		}, nil

	case "PING":
		payload := "ping"
		if len(args) > 0 {
			payload = strings.Join(args, " ")
		}
		resp, err := c.mcu.Ping(ctx, []byte(payload))
		if err != nil {
			return CommandResult{Command: verb}, err
		}
		return CommandResult{Command: verb, Message: fmt.Sprintf("pong: %s", string(resp)), Data: string(resp)}, nil

	case "MOVE", "MOVE_REL":
		target, feed, err := parseMoveArgs(args)
		if err != nil {
			return CommandResult{Command: verb}, err
		}
		if verb == "MOVE" {
			err = c.MoveTo(ctx, target, feed)
		} else {
			err = c.MoveBy(ctx, target, feed)
		}
		if err != nil {
			return CommandResult{Command: verb}, err
		}
		return CommandResult{Command: verb, Message: "scheduled", Data: c.Position()}, nil

	case "HOME":
		if err := c.Home(ctx, args...); err != nil {
			return CommandResult{Command: verb}, err
		}
		return CommandResult{Command: verb, Message: "homed", Data: c.Position()}, nil

	case "SET_POS":
		target, _, err := parseMoveArgs(args)
		if err != nil {
			return CommandResult{Command: verb}, err
		}
		for name, pos := range target {
			a, ok := c.Axis(name)
			if !ok {
				return CommandResult{Command: verb}, fmt.Errorf("%w: unknown axis %q", ErrInvalidParam, name)
			}
			a.SetPosition(pos)
		}
		return CommandResult{Command: verb, Message: "position updated", Data: c.Position()}, nil

	case "WAIT":
		if err := c.WaitIdle(ctx); err != nil {
			return CommandResult{Command: verb}, err
		}
		return CommandResult{Command: verb, Message: "idle"}, nil

	case "MOTORS":
		if len(args) != 1 {
			return CommandResult{Command: verb}, fmt.Errorf("%w: usage: MOTORS ON|OFF", ErrInvalidParam)
		}
		switch strings.ToUpper(args[0]) {
		case "ON", "1", "ENABLE":
			if err := c.EnableMotors(ctx); err != nil {
				return CommandResult{Command: verb}, err
			}
			return CommandResult{Command: verb, Message: "motors enabled"}, nil
		case "OFF", "0", "DISABLE":
			if err := c.DisableMotors(ctx); err != nil {
				return CommandResult{Command: verb}, err
			}
			return CommandResult{Command: verb, Message: "motors disabled"}, nil
		default:
			return CommandResult{Command: verb}, fmt.Errorf("%w: expected ON or OFF", ErrInvalidParam)
		}

	case "SWITCH":
		if len(args) != 2 {
			return CommandResult{Command: verb}, fmt.Errorf("%w: usage: SWITCH <name> ON|OFF|TOGGLE", ErrInvalidParam)
		}
		sw, ok := c.Switch(args[0])
		if !ok {
			return CommandResult{Command: verb}, fmt.Errorf("%w: unknown switch %q", ErrInvalidParam, args[0])
		}
		var err error
		switch strings.ToUpper(args[1]) {
		case "ON", "1", "TRUE":
			err = sw.On(ctx)
		case "OFF", "0", "FALSE":
			err = sw.Off(ctx)
		case "TOGGLE":
			err = sw.Toggle(ctx)
		default:
			return CommandResult{Command: verb}, fmt.Errorf("%w: expected ON, OFF, or TOGGLE", ErrInvalidParam)
		}
		if err != nil {
			return CommandResult{Command: verb}, err
		}
		return CommandResult{Command: verb, Message: fmt.Sprintf("%s=%v", sw.Name(), sw.State()), Data: sw.Status()}, nil

	case "PWM":
		if len(args) != 2 {
			return CommandResult{Command: verb}, fmt.Errorf("%w: usage: PWM <name> <50%%|0.5>", ErrInvalidParam)
		}
		p, ok := c.PWMOutput(args[0])
		if !ok {
			return CommandResult{Command: verb}, fmt.Errorf("%w: unknown PWM output %q", ErrInvalidParam, args[0])
		}
		raw := args[1]
		var err error
		if strings.HasSuffix(raw, "%") {
			pct, perr := strconv.ParseFloat(strings.TrimSuffix(raw, "%"), 64)
			if perr != nil {
				return CommandResult{Command: verb}, fmt.Errorf("%w: invalid percent %q", ErrInvalidParam, raw)
			}
			err = p.SetPercent(ctx, pct)
		} else {
			val, perr := strconv.ParseFloat(raw, 64)
			if perr != nil {
				return CommandResult{Command: verb}, fmt.Errorf("%w: invalid power %q", ErrInvalidParam, raw)
			}
			err = p.SetPower(ctx, val)
		}
		if err != nil {
			return CommandResult{Command: verb}, err
		}
		return CommandResult{Command: verb, Message: fmt.Sprintf("%s=%.1f%%", p.Name(), p.Power()*100), Data: p.Status()}, nil

	case "HEATER":
		if len(args) != 2 {
			return CommandResult{Command: verb}, fmt.Errorf("%w: usage: HEATER <name> <tempC|OFF>", ErrInvalidParam)
		}
		h, ok := c.Heater(args[0])
		if !ok {
			return CommandResult{Command: verb}, fmt.Errorf("%w: unknown heater %q", ErrInvalidParam, args[0])
		}
		if strings.EqualFold(args[1], "OFF") {
			if err := h.Off(ctx); err != nil {
				return CommandResult{Command: verb}, err
			}
			return CommandResult{Command: verb, Message: fmt.Sprintf("%s off", h.Name()), Data: h.Status()}, nil
		}
		tempC, err := strconv.ParseFloat(args[1], 64)
		if err != nil {
			return CommandResult{Command: verb}, fmt.Errorf("%w: invalid temperature %q", ErrInvalidParam, args[1])
		}
		if err := h.SetTarget(tempC); err != nil {
			return CommandResult{Command: verb}, err
		}
		return CommandResult{Command: verb, Message: fmt.Sprintf("%s target=%.1f°C", h.Name(), tempC), Data: h.Status()}, nil

	case "ESTOP":
		if err := c.EmergencyStop(ctx); err != nil {
			return CommandResult{Command: verb}, err
		}
		return CommandResult{Command: verb, Message: "emergency stop triggered"}, nil

	case "RECOVER":
		if err := c.Recover(ctx); err != nil {
			return CommandResult{Command: verb}, err
		}
		return CommandResult{Command: verb, Message: "shutdown cleared"}, nil

	case "RAW":
		if len(args) == 0 {
			return CommandResult{Command: verb}, fmt.Errorf("%w: usage: RAW <command_name> [k=v ...]", ErrInvalidParam)
		}
		cmdName := args[0]
		params := make(Params, len(args)-1)
		for _, tok := range args[1:] {
			eq := strings.IndexByte(tok, '=')
			if eq <= 0 {
				return CommandResult{Command: verb}, fmt.Errorf("%w: invalid param %q (expected key=val)", ErrInvalidParam, tok)
			}
			k := tok[:eq]
			v := tok[eq+1:]
			if iv, err := strconv.ParseInt(v, 0, 64); err == nil {
				params[k] = iv
			} else {
				params[k] = v
			}
		}
		if err := c.mcu.Send(ctx, cmdName, params); err != nil {
			return CommandResult{Command: verb}, err
		}
		return CommandResult{Command: verb, Message: fmt.Sprintf("sent %s", cmdName)}, nil

	default:
		return CommandResult{Command: verb}, fmt.Errorf("%w: unknown command %q (type HELP)", ErrInvalidParam, verb)
	}
}

func parseMoveArgs(args []string) (MoveTarget, float64, error) {
	if len(args) == 0 {
		return nil, 0, fmt.Errorf("%w: expected axis coordinates like X=10 Y=20 [F=50]", ErrInvalidParam)
	}
	target := make(MoveTarget)
	var feed float64
	for _, tok := range args {
		eq := strings.IndexByte(tok, '=')
		if eq <= 0 || eq == len(tok)-1 {
			return nil, 0, fmt.Errorf("%w: invalid token %q (expected AXIS=VALUE)", ErrInvalidParam, tok)
		}
		k := strings.ToUpper(tok[:eq])
		val, err := strconv.ParseFloat(tok[eq+1:], 64)
		if err != nil {
			return nil, 0, fmt.Errorf("%w: invalid numeric value in %q", ErrInvalidParam, tok)
		}
		if k == "F" || k == "FEED" || k == "SPEED" {
			feed = val
		} else {
			target[k] = val
		}
	}
	if len(target) == 0 {
		return nil, 0, fmt.Errorf("%w: no axis coordinates specified", ErrInvalidParam)
	}
	return target, feed, nil
}
