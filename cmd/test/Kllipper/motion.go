package klipper

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"
)

// StepSegment represents a single compressed Klipper "queue_step" command.
type StepSegment struct {
	Interval uint32
	Count    uint16
	Add      int16
}

// TrapezoidProfile describes a symmetric trapezoidal (or triangular) velocity profile
// over a total distance in millimeters.
type TrapezoidProfile struct {
	Distance    float64 // Total travel distance (mm), > 0.
	MaxVelocity float64 // Requested max cruise speed (mm/s).
	PeakVel     float64 // Actual peak speed reached (mm/s).
	Accel       float64 // Acceleration/deceleration rate (mm/s^2).
	AccelDist   float64 // Distance spent accelerating (mm).
	CruiseDist  float64 // Distance spent at constant PeakVel (mm).
	AccelTime   float64 // Duration of acceleration phase (s).
	CruiseTime  float64 // Duration of cruise phase (s).
	TotalTime   float64 // Total move duration (s).
}

// PlanTrapezoid computes a smooth symmetric trapezoidal (or triangular) velocity profile.
func PlanTrapezoid(distance, maxVel, accel float64) (TrapezoidProfile, error) {
	if distance <= 0 {
		return TrapezoidProfile{}, fmt.Errorf("%w: distance must be > 0", ErrInvalidParam)
	}
	if maxVel <= 0 {
		return TrapezoidProfile{}, fmt.Errorf("%w: velocity must be > 0", ErrInvalidParam)
	}
	if accel <= 0 {
		return TrapezoidProfile{}, fmt.Errorf("%w: acceleration must be > 0", ErrInvalidParam)
	}

	p := TrapezoidProfile{
		Distance:    distance,
		MaxVelocity: maxVel,
		Accel:       accel,
	}
	fullAccelDist := (maxVel * maxVel) / (2 * accel)
	if 2*fullAccelDist <= distance {
		p.PeakVel = maxVel
		p.AccelDist = fullAccelDist
		p.CruiseDist = distance - 2*fullAccelDist
		p.AccelTime = maxVel / accel
		p.CruiseTime = p.CruiseDist / maxVel
		p.TotalTime = 2*p.AccelTime + p.CruiseTime
	} else {
		p.PeakVel = math.Sqrt(accel * distance)
		p.AccelDist = distance / 2
		p.CruiseDist = 0
		p.AccelTime = p.PeakVel / accel
		p.CruiseTime = 0
		p.TotalTime = 2 * p.AccelTime
	}
	return p, nil
}

// TimeAtDistance returns the exact elapsed time (in seconds) when the profile reaches distance s.
func (p TrapezoidProfile) TimeAtDistance(s float64) float64 {
	if s <= 0 {
		return 0
	}
	if s >= p.Distance {
		return p.TotalTime
	}
	if s <= p.AccelDist {
		return math.Sqrt(2 * s / p.Accel)
	}
	if s <= p.AccelDist+p.CruiseDist {
		return p.AccelTime + (s-p.AccelDist)/p.PeakVel
	}
	rem := p.Distance - s
	if rem < 0 {
		rem = 0
	}
	return p.TotalTime - math.Sqrt(2*rem/p.Accel)
}

// GenerateStepTimes computes strictly increasing MCU clock timestamps for numSteps steps
// distributed along the given TrapezoidProfile starting at startClock.
func GenerateStepTimes(startClock uint64, clockFreq float64, profile TrapezoidProfile, numSteps int, minStepTicks uint64) []uint64 {
	if numSteps <= 0 {
		return nil
	}
	if minStepTicks == 0 {
		minStepTicks = 1
	}
	out := make([]uint64, numSteps)
	prev := startClock
	nFloat := float64(numSteps)
	for k := 0; k < numSteps; k++ {
		s := profile.Distance * (float64(k) + 0.5) / nFloat
		t := profile.TimeAtDistance(s)
		tick := startClock + uint64(math.Round(t*clockFreq))
		if tick < prev+minStepTicks {
			tick = prev + minStepTicks
		}
		out[k] = tick
		prev = tick
	}
	return out
}

// CompressStepTimes packs sorted step clock timestamps into compact Klipper queue_step
// segments (interval, count, add) while bounding timing error to maxErrorTicks.
func CompressStepTimes(startClock uint64, stepTimes []uint64, maxErrorTicks int64) []StepSegment {
	n := len(stepTimes)
	if n == 0 {
		return nil
	}
	if maxErrorTicks < 0 {
		maxErrorTicks = 0
	}

	segments := make([]StepSegment, 0, n/8+1)
	lastClock := startClock
	i := 0
	for i < n {
		iv64 := int64(stepTimes[i]) - int64(lastClock)
		if iv64 < 1 {
			iv64 = 1
		}
		if iv64 > math.MaxUint32 {
			iv64 = math.MaxUint32
		}
		iv := uint32(iv64)

		// Single remaining step.
		if i+1 == n {
			segments = append(segments, StepSegment{Interval: iv, Count: 1, Add: 0})
			lastClock += uint64(iv)
			break
		}

		// Estimate candidate add from the next interval.
		d1 := int64(stepTimes[i+1]) - int64(stepTimes[i])
		add64 := d1 - iv64
		if add64 < math.MinInt16 || add64 > math.MaxInt16 {
			segments = append(segments, StepSegment{Interval: iv, Count: 1, Add: 0})
			lastClock += uint64(iv)
			i++
			continue
		}

		bestCount := uint16(1)
		bestEndClock := lastClock + uint64(iv)
		predClock := bestEndClock

		limit := n - i
		if limit > math.MaxUint16 {
			limit = math.MaxUint16
		}
		for j := 1; j < limit; j++ {
			stepDelay := iv64 + int64(j)*add64
			if stepDelay < 1 || stepDelay > math.MaxUint32 {
				break
			}
			predClock += uint64(stepDelay)
			errTicks := int64(predClock) - int64(stepTimes[i+j])
			if errTicks < 0 {
				errTicks = -errTicks
			}
			if errTicks > maxErrorTicks {
				break
			}
			bestCount = uint16(j + 1)
			bestEndClock = predClock
		}

		add := int16(add64)
		if bestCount == 1 {
			add = 0
		}
		segments = append(segments, StepSegment{
			Interval: iv,
			Count:    bestCount,
			Add:      add,
		})
		lastClock = bestEndClock
		i += int(bestCount)
	}
	return segments
}

// AxisConfig defines a physical motion axis (e.g. X, Y, Z, E) backed by a Klipper Stepper
// and optional enable pin and homing endstop.
type AxisConfig struct {
	Name string

	// Stepper hardware configuration.
	StepPin           any
	DirPin            any
	EnablePin         any // Optional (e.g. "!PA2" for active-low TMC/A4988 enable).
	InvertStep        bool
	InvertDir         bool
	StepPulseDuration time.Duration
	StepPulseTicks    uint32

	// Mechanical calibration: set StepsPerMM directly, OR set RotationDistance +
	// FullStepsPerRotation (default 200) + Microsteps (default 16).
	StepsPerMM           float64
	RotationDistance     float64
	FullStepsPerRotation int
	Microsteps           int

	// Motion limits.
	MaxVelocity float64 // mm/s (default 100).
	MaxAccel    float64 // mm/s^2 (default 500).

	// Optional soft travel limits (applied when EnableSoftLimits is true).
	EnableSoftLimits bool
	MinPos           float64
	MaxPos           float64

	// Optional homing endstop configuration.
	EndstopPin        any     // e.g. "^!PA1"; leave nil if axis has no endstop.
	EndstopPullUp     bool
	EndstopInvert     bool
	HomingSpeed       float64 // mm/s (default 25).
	HomingSecondSpeed float64 // mm/s for second slow touch (0 disables second touch).
	HomingRetract     float64 // mm retract between first and second touch (default 5).
	HomingPositiveDir bool    // True if homing moves in +direction toward MaxPos.
	HomePosition      float64 // Logical coordinate assigned upon homing (e.g. 0.0).
	HomingMaxTravel   float64 // Safety max travel distance during homing (default 300mm).
}

// EffectiveStepsPerMM returns the calibrated steps-per-millimeter value for this config.
func (c AxisConfig) EffectiveStepsPerMM() (float64, error) {
	if c.StepsPerMM > 0 {
		return c.StepsPerMM, nil
	}
	if c.RotationDistance > 0 {
		full := c.FullStepsPerRotation
		if full <= 0 {
			full = 200
		}
		micro := c.Microsteps
		if micro <= 0 {
			micro = 16
		}
		return float64(full*micro) / c.RotationDistance, nil
	}
	return 0, fmt.Errorf("%w: axis %q requires StepsPerMM or RotationDistance", ErrInvalidParam, c.Name)
}

// AxisStatus is a JSON-serializable snapshot of an Axis's current state.
type AxisStatus struct {
	Name        string  `json:"name"`
	PositionMM  float64 `json:"position_mm"`
	Steps       int64   `json:"steps"`
	Homed       bool    `json:"homed"`
	Enabled     bool    `json:"enabled"`
	MaxVelocity float64 `json:"max_velocity"`
	MaxAccel    float64 `json:"max_accel"`
	StepsPerMM  float64 `json:"steps_per_mm"`
}

// Axis is a high-level motion control abstraction over a Klipper Stepper (with optional
// motor enable pin, endstop, TRSync, trapezoidal planner, and soft limits).
type Axis struct {
	mcu        *MCU
	cfg        AxisConfig
	stepsPerMM float64
	stepper    *Stepper
	enableOut  *DigitalOut
	endstop    *Endstop
	trsync     *TRSync

	mu           sync.RWMutex
	posSteps     int64
	homed        bool
	enabled      bool
	busyUntilClk uint64
}

func registerAxis(cb *ConfigBuilder, cfg AxisConfig) (*Axis, error) {
	if cfg.Name == "" {
		return nil, fmt.Errorf("%w: axis name is required", ErrInvalidParam)
	}
	stepsPerMM, err := cfg.EffectiveStepsPerMM()
	if err != nil {
		return nil, err
	}
	if cfg.MaxVelocity <= 0 {
		cfg.MaxVelocity = 100
	}
	if cfg.MaxAccel <= 0 {
		cfg.MaxAccel = 500
	}
	if cfg.HomingSpeed <= 0 {
		cfg.HomingSpeed = 25
	}
	if cfg.HomingMaxTravel <= 0 {
		cfg.HomingMaxTravel = 300
	}

	st, err := cb.Stepper(StepperConfig{
		StepPin:           cfg.StepPin,
		DirPin:            cfg.DirPin,
		InvertStep:        cfg.InvertStep,
		InvertDir:         cfg.InvertDir,
		StepPulseDuration: cfg.StepPulseDuration,
		StepPulseTicks:    cfg.StepPulseTicks,
	})
	if err != nil {
		return nil, fmt.Errorf("axis %q stepper: %w", cfg.Name, err)
	}

	var enOut *DigitalOut
	if cfg.EnablePin != nil {
		enOut, err = cb.DigitalOut(DigitalOutConfig{
			Pin:          cfg.EnablePin,
			InitialValue: false,
			DefaultValue: false,
		})
		if err != nil {
			return nil, fmt.Errorf("axis %q enable pin: %w", cfg.Name, err)
		}
	}

	var es *Endstop
	var tr *TRSync
	if cfg.EndstopPin != nil {
		es, err = cb.Endstop(EndstopConfig{
			Pin:    cfg.EndstopPin,
			PullUp: cfg.EndstopPullUp,
			Invert: cfg.EndstopInvert,
		})
		if err != nil {
			return nil, fmt.Errorf("axis %q endstop: %w", cfg.Name, err)
		}
		tr, err = cb.TRSync()
		if err != nil {
			return nil, fmt.Errorf("axis %q trsync: %w", cfg.Name, err)
		}
	}

	return &Axis{
		mcu:        cb.MCU(),
		cfg:        cfg,
		stepsPerMM: stepsPerMM,
		stepper:    st,
		enableOut:  enOut,
		endstop:    es,
		trsync:     tr,
	}, nil
}

// Name returns the axis name (e.g. "X").
func (a *Axis) Name() string { return a.cfg.Name }

// Stepper returns the underlying low-level Stepper handle.
func (a *Axis) Stepper() *Stepper { return a.stepper }

// Endstop returns the underlying Endstop handle, or nil if none was configured.
func (a *Axis) Endstop() *Endstop { return a.endstop }

// StepsPerMM returns the axis's steps-per-millimeter ratio.
func (a *Axis) StepsPerMM() float64 { return a.stepsPerMM }

// Position returns the current logical axis position in millimeters.
func (a *Axis) Position() float64 {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return float64(a.posSteps) / a.stepsPerMM
}

// SetPosition overrides the logical axis position in millimeters (analogous to G92).
func (a *Axis) SetPosition(mm float64) {
	a.mu.Lock()
	a.posSteps = int64(math.Round(mm * a.stepsPerMM))
	a.mu.Unlock()
}

// IsHomed reports whether the axis has completed homing.
func (a *Axis) IsHomed() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.homed
}

// Status returns a snapshot of the axis state.
func (a *Axis) Status() AxisStatus {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return AxisStatus{
		Name:        a.cfg.Name,
		PositionMM:  float64(a.posSteps) / a.stepsPerMM,
		Steps:       a.posSteps,
		Homed:       a.homed,
		Enabled:     a.enabled,
		MaxVelocity: a.cfg.MaxVelocity,
		MaxAccel:    a.cfg.MaxAccel,
		StepsPerMM:  a.stepsPerMM,
	}
}

// Enable energizes the stepper driver (when an EnablePin is configured).
func (a *Axis) Enable(ctx context.Context) error {
	if a.enableOut != nil {
		if err := a.enableOut.Set(ctx, true); err != nil {
			return err
		}
	}
	a.mu.Lock()
	a.enabled = true
	a.mu.Unlock()
	return nil
}

// Disable de-energizes the stepper driver (when an EnablePin is configured).
func (a *Axis) Disable(ctx context.Context) error {
	if a.enableOut != nil {
		if err := a.enableOut.Set(ctx, false); err != nil {
			return err
		}
	}
	a.mu.Lock()
	a.enabled = false
	a.homed = false
	a.mu.Unlock()
	return nil
}

// QueryMCUStepPosition queries the exact hardware step count directly from the MCU.
func (a *Axis) QueryMCUStepPosition(ctx context.Context) (int32, error) {
	return a.stepper.GetPosition(ctx)
}

// EndstopTriggered queries the MCU for the axis's endstop trigger state.
func (a *Axis) EndstopTriggered(ctx context.Context) (bool, error) {
	if a.endstop == nil {
		return false, fmt.Errorf("%w: axis %q has no endstop configured", ErrUnsupported, a.cfg.Name)
	}
	st, err := a.endstop.QueryState(ctx)
	if err != nil {
		return false, err
	}
	return st.Triggered, nil
}

func (a *Axis) checkSoftLimits(targetMM float64) error {
	if !a.cfg.EnableSoftLimits {
		return nil
	}
	if targetMM < a.cfg.MinPos-1e-6 || targetMM > a.cfg.MaxPos+1e-6 {
		return fmt.Errorf("%w: axis %q target %.3fmm outside soft limits [%.3f, %.3f]",
			ErrInvalidParam, a.cfg.Name, targetMM, a.cfg.MinPos, a.cfg.MaxPos)
	}
	return nil
}

func (a *Axis) minStepTicks() uint64 {
	if a.cfg.StepPulseTicks > 0 {
		return uint64(a.cfg.StepPulseTicks) + 2
	}
	if a.cfg.StepPulseDuration > 0 {
		return a.mcu.Clock().DurationToTicks(a.cfg.StepPulseDuration) + 2
	}
	return 2
}

// MoveTo performs a smooth trapezoidal move of this axis to targetMM at feedrateMMs (mm/s).
// If feedrateMMs <= 0, the axis's MaxVelocity is used.
func (a *Axis) MoveTo(ctx context.Context, targetMM, feedrateMMs float64) error {
	if err := a.checkSoftLimits(targetMM); err != nil {
		return err
	}
	a.mu.RLock()
	curSteps := a.posSteps
	a.mu.RUnlock()

	targetSteps := int64(math.Round(targetMM * a.stepsPerMM))
	deltaSteps := targetSteps - curSteps
	if deltaSteps == 0 {
		return nil
	}
	return a.moveSteps(ctx, deltaSteps, feedrateMMs, a.cfg.MaxAccel)
}

// MoveBy performs a smooth relative trapezoidal move of this axis by deltaMM at feedrateMMs.
func (a *Axis) MoveBy(ctx context.Context, deltaMM, feedrateMMs float64) error {
	return a.MoveTo(ctx, a.Position()+deltaMM, feedrateMMs)
}

func (a *Axis) moveSteps(ctx context.Context, deltaSteps int64, feedrateMMs, accel float64) error {
	if deltaSteps == 0 {
		return nil
	}
	if err := a.Enable(ctx); err != nil {
		return err
	}

	if feedrateMMs <= 0 || feedrateMMs > a.cfg.MaxVelocity {
		feedrateMMs = a.cfg.MaxVelocity
	}
	if accel <= 0 || accel > a.cfg.MaxAccel {
		accel = a.cfg.MaxAccel
	}

	forward := deltaSteps > 0
	absSteps := int(deltaSteps)
	if !forward {
		absSteps = int(-deltaSteps)
	}
	distMM := float64(absSteps) / a.stepsPerMM

	profile, err := PlanTrapezoid(distMM, feedrateMMs, accel)
	if err != nil {
		return err
	}

	clk := a.mcu.Clock()
	if !clk.IsSynced() {
		if err := clk.Sync(ctx); err != nil {
			return err
		}
	}

	a.mu.RLock()
	busyUntil := a.busyUntilClk
	a.mu.RUnlock()

	// Schedule slightly in the future (25ms lead) or right after previous move finishes.
	startClock := clk.EstimatedClockAt(time.Now().Add(25 * time.Millisecond))
	if busyUntil > startClock {
		startClock = busyUntil + clk.DurationToTicks(2*time.Millisecond)
	}

	freq := float64(clk.Freq())
	stepTimes := GenerateStepTimes(startClock, freq, profile, absSteps, a.minStepTicks())
	segs := CompressStepTimes(startClock, stepTimes, 2)

	cmds := make([]CommandCall, 0, len(segs)+2)
	cmds = append(cmds,
		CommandCall{Name: "reset_step_clock", Params: Params{"oid": a.stepper.OID(), "clock": uint32(startClock)}},
		CommandCall{Name: "set_next_step_dir", Params: Params{"oid": a.stepper.OID(), "dir": forward != a.stepper.invertDir}},
	)
	for _, seg := range segs {
		cmds = append(cmds, CommandCall{
			Name: "queue_step",
			Params: Params{
				"oid":      a.stepper.OID(),
				"interval": seg.Interval,
				"count":    seg.Count,
				"add":      seg.Add,
			},
		})
	}

	if err := a.mcu.SendBatch(ctx, cmds); err != nil {
		return err
	}

	endClock := stepTimes[len(stepTimes)-1]
	a.mu.Lock()
	a.posSteps += deltaSteps
	a.busyUntilClk = endClock
	a.mu.Unlock()
	return nil
}

// WaitIdle blocks until all scheduled steps for this axis have completed on the MCU.
func (a *Axis) WaitIdle(ctx context.Context) error {
	a.mu.RLock()
	endClk := a.busyUntilClk
	a.mu.RUnlock()
	return waitUntilClock(ctx, a.mcu.Clock(), endClk)
}

// Home executes a hardware-synchronized Klipper homing cycle using the axis's endstop
// and TRSync, optionally performing a retract and slow second touch.
func (a *Axis) Home(ctx context.Context) error {
	if a.endstop == nil || a.trsync == nil {
		return fmt.Errorf("%w: axis %q has no endstop configured for homing", ErrUnsupported, a.cfg.Name)
	}
	if err := a.Enable(ctx); err != nil {
		return err
	}
	if err := a.WaitIdle(ctx); err != nil {
		return err
	}

	if err := a.homePass(ctx, a.cfg.HomingSpeed, a.cfg.HomingMaxTravel); err != nil {
		return err
	}

	// Optional Klipper-style retract + slow second touch for repeatability.
	if a.cfg.HomingSecondSpeed > 0 {
		retract := a.cfg.HomingRetract
		if retract <= 0 {
			retract = 5.0
		}
		dirSign := 1.0
		if a.cfg.HomingPositiveDir {
			dirSign = -1.0
		}
		retractSteps := int64(math.Round(dirSign * retract * a.stepsPerMM))
		if err := a.moveSteps(ctx, retractSteps, a.cfg.HomingSpeed, a.cfg.MaxAccel); err != nil {
			return err
		}
		if err := a.WaitIdle(ctx); err != nil {
			return err
		}
		if err := a.homePass(ctx, a.cfg.HomingSecondSpeed, retract*2+2); err != nil {
			return err
		}
	}

	a.mu.Lock()
	a.posSteps = int64(math.Round(a.cfg.HomePosition * a.stepsPerMM))
	a.homed = true
	a.mu.Unlock()
	return nil
}

func (a *Axis) homePass(ctx context.Context, speedMMs, maxTravelMM float64) error {
	clk := a.mcu.Clock()
	if err := clk.Sync(ctx); err != nil {
		return err
	}

	// Check if already triggered before starting motion.
	st, err := a.endstop.QueryState(ctx)
	if err != nil {
		return err
	}
	if st.Triggered {
		return nil
	}

	const (
		reasonEndstopHit = uint8(1)
		reasonExpire     = uint8(4)
	)

	stateCh := make(chan TRSyncState, 8)
	unsub := a.trsync.OnState(func(s TRSyncState) {
		select {
		case stateCh <- s:
		default:
		}
	})
	defer unsub()

	startClk64 := clk.EstimatedClockAt(time.Now().Add(25 * time.Millisecond))
	startClk := uint32(startClk64)
	reportTicks := uint32(clk.DurationToTicks(25 * time.Millisecond))
	timeoutTicks := uint32(clk.DurationToTicks(200 * time.Millisecond))
	sampleTicks := uint32(clk.DurationToTicks(15 * time.Microsecond))
	if sampleTicks == 0 {
		sampleTicks = 1
	}
	restTicks := uint32(clk.DurationToTicks(1 * time.Millisecond))
	if restTicks == 0 {
		restTicks = 1
	}

	// 1. Arm TRSync, bind stepper stop-on-trigger, and start endstop monitoring.
	if err := a.trsync.Start(ctx, startClk+reportTicks, reportTicks, reasonExpire); err != nil {
		return err
	}
	if err := a.trsync.SetTimeout(ctx, startClk+timeoutTicks); err != nil {
		return err
	}
	if err := a.stepper.StopOnTrigger(ctx, a.trsync); err != nil {
		return err
	}
	if err := a.endstop.Home(ctx, EndstopHomeParams{
		Clock:         startClk,
		SampleTicks:   sampleTicks,
		SampleCount:   4,
		RestTicks:     restTicks,
		PinValue:      true,
		TRSync:        a.trsync,
		TriggerReason: reasonEndstopHit,
	}); err != nil {
		return err
	}

	defer func() {
		disarmCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		_ = a.endstop.Home(disarmCtx, EndstopHomeParams{SampleCount: 0})
		_ = a.trsync.Trigger(disarmCtx, reasonExpire)
	}()

	// 2. Queue constant-speed homing travel toward the endstop.
	steps := int32(math.Round(maxTravelMM * a.stepsPerMM))
	if !a.cfg.HomingPositiveDir {
		steps = -steps
	}
	stepInterval := uint32(math.Round(float64(clk.Freq()) / (speedMMs * a.stepsPerMM)))
	if stepInterval < uint32(a.minStepTicks()) {
		stepInterval = uint32(a.minStepTicks())
	}
	if err := a.stepper.MoveConstantSpeed(ctx, startClk, steps, stepInterval); err != nil {
		return err
	}

	// 3. Keep TRSync timeout alive while waiting for trigger or completion.
	maxDur := time.Duration(float64(time.Second)*(maxTravelMM/speedMMs)) + 500*time.Millisecond
	deadline := time.NewTimer(maxDur)
	defer deadline.Stop()
	renewTicker := time.NewTicker(50 * time.Millisecond)
	defer renewTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("%w: axis %q endstop did not trigger within %.1fmm", ErrTimeout, a.cfg.Name, maxTravelMM)
		case <-renewTicker.C:
			_ = a.trsync.SetTimeout(ctx, clk.FutureClock32(200*time.Millisecond))
		case ts := <-stateCh:
			if !ts.CanTrigger {
				if ts.TriggerReason == reasonEndstopHit {
					return nil
				}
				return fmt.Errorf("klipper: axis %q homing aborted (trsync reason=%d)", a.cfg.Name, ts.TriggerReason)
			}
		}
	}
}

func waitUntilClock(ctx context.Context, clk *Clock, targetClk64 uint64) error {
	if targetClk64 == 0 || !clk.IsSynced() {
		return nil
	}
	for {
		nowClk := clk.EstimatedClock()
		if nowClk >= targetClk64 {
			return nil
		}
		rem := clk.TicksToDuration(targetClk64 - nowClk)
		if rem <= 0 {
			return nil
		}
		if rem > 50*time.Millisecond {
			rem = 50 * time.Millisecond
		}
		timer := time.NewTimer(rem)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// MoveTarget maps axis names (e.g. "X", "Y", "Z") to coordinates or deltas in millimeters.
type MoveTarget map[string]float64

// ExecuteCoordinatedMove plans and executes a synchronized multi-axis linear move
// with a shared trapezoidal velocity profile across all participating axes.
func ExecuteCoordinatedMove(ctx context.Context, mcu *MCU, axes []*Axis, deltasSteps []int64, feedrateMMs float64) error {
	if len(axes) == 0 || len(axes) != len(deltasSteps) {
		return nil
	}

	// Filter only axes that actually move and compute Euclidean distance + effective limits.
	type activeAxis struct {
		axis       *Axis
		deltaSteps int64
		absSteps   int
		forward    bool
		distMM     float64
	}
	var active []activeAxis
	var distSq float64
	for i, a := range axes {
		ds := deltasSteps[i]
		if ds == 0 {
			continue
		}
		fwd := ds > 0
		absS := int(ds)
		if !fwd {
			absS = int(-ds)
		}
		dmm := float64(absS) / a.stepsPerMM
		distSq += dmm * dmm
		active = append(active, activeAxis{
			axis:       a,
			deltaSteps: ds,
			absSteps:   absS,
			forward:    fwd,
			distMM:     dmm,
		})
	}
	if len(active) == 0 {
		return nil
	}

	totalDist := math.Sqrt(distSq)
	effVel := feedrateMMs
	effAccel := math.MaxFloat64

	for _, aa := range active {
		if err := aa.axis.Enable(ctx); err != nil {
			return err
		}
		ratio := aa.distMM / totalDist
		if ratio > 0 {
			maxVForAxis := aa.axis.cfg.MaxVelocity / ratio
			if effVel <= 0 || effVel > maxVForAxis {
				effVel = maxVForAxis
			}
			maxAForAxis := aa.axis.cfg.MaxAccel / ratio
			if effAccel > maxAForAxis {
				effAccel = maxAForAxis
			}
		}
	}

	profile, err := PlanTrapezoid(totalDist, effVel, effAccel)
	if err != nil {
		return err
	}

	clk := mcu.Clock()
	if !clk.IsSynced() {
		if err := clk.Sync(ctx); err != nil {
			return err
		}
	}

	startClock := clk.EstimatedClockAt(time.Now().Add(25 * time.Millisecond))
	for _, aa := range active {
		aa.axis.mu.RLock()
		busy := aa.axis.busyUntilClk
		aa.axis.mu.RUnlock()
		if busy > startClock {
			startClock = busy + clk.DurationToTicks(2*time.Millisecond)
		}
	}

	// Build reset_step_clock + set_next_step_dir for every active axis,
	// then interleave queue_step commands sorted by segment start clock so MCU move queues stay balanced.
	type timedCmd struct {
		clock uint64
		cmd   CommandCall
	}

	initCmds := make([]CommandCall, 0, len(active)*2)
	var stepCmds []timedCmd
	var maxEndClock uint64
	freq := float64(clk.Freq())

	for _, aa := range active {
		initCmds = append(initCmds,
			CommandCall{Name: "reset_step_clock", Params: Params{"oid": aa.axis.stepper.OID(), "clock": uint32(startClock)}},
			CommandCall{Name: "set_next_step_dir", Params: Params{"oid": aa.axis.stepper.OID(), "dir": aa.forward != aa.axis.stepper.invertDir}},
		)
		times := GenerateStepTimes(startClock, freq, profile, aa.absSteps, aa.axis.minStepTicks())
		if len(times) > 0 && times[len(times)-1] > maxEndClock {
			maxEndClock = times[len(times)-1]
		}
		segs := CompressStepTimes(startClock, times, 2)
		segClk := startClock
		for _, seg := range segs {
			stepCmds = append(stepCmds, timedCmd{
				clock: segClk,
				cmd: CommandCall{
					Name: "queue_step",
					Params: Params{
						"oid":      aa.axis.stepper.OID(),
						"interval": seg.Interval,
						"count":    seg.Count,
						"add":      seg.Add,
					},
				},
			})
			c := int64(seg.Count)
			segClk += uint64(c*int64(seg.Interval) + int64(seg.Add)*c*(c-1)/2)
		}
	}

	sort.SliceStable(stepCmds, func(i, j int) bool {
		return stepCmds[i].clock < stepCmds[j].clock
	})

	allCmds := make([]CommandCall, 0, len(initCmds)+len(stepCmds))
	allCmds = append(allCmds, initCmds...)
	for _, tc := range stepCmds {
		allCmds = append(allCmds, tc.cmd)
	}

	if err := mcu.SendBatch(ctx, allCmds); err != nil {
		return err
	}

	for _, aa := range active {
		aa.axis.mu.Lock()
		aa.axis.posSteps += aa.deltaSteps
		aa.axis.busyUntilClk = maxEndClock
		aa.axis.mu.Unlock()
	}
	return nil
}
