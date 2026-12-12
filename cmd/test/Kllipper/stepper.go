package klipper

import (
	"context"
	"fmt"
	"time"
)

// StepperConfig configures a Klipper stepper motor channel.
type StepperConfig struct {
	// StepPin is the step pulse pin (e.g. "PE9" or "!PE9").
	StepPin any
	// DirPin is the direction pin (e.g. "PF1" or "!PF1").
	DirPin any
	// InvertStep sets the step pulse polarity (automatically combined with '!' on StepPin).
	InvertStep bool
	// InvertDir flips logical direction passed to SetNextDirection / MoveConstantSpeed.
	InvertDir bool
	// StepPulseDuration sets the step pulse width (0 enables double-edge stepping if STEPPER_BOTH_EDGE=1).
	StepPulseDuration time.Duration
	// StepPulseTicks overrides StepPulseDuration when non-zero.
	StepPulseTicks uint32
}

// Stepper represents a configured Klipper stepper motor OID.
type Stepper struct {
	mcu       *MCU
	oid       uint8
	invertDir bool
}

// Stepper registers a stepper motor channel on the ConfigBuilder and returns its handle.
func (cb *ConfigBuilder) Stepper(cfg StepperConfig) (*Stepper, error) {
	stepPin, invertStep := resolvePinAndInvert(cfg.StepPin, cfg.InvertStep)
	dirPin, invertDir := resolvePinAndInvert(cfg.DirPin, cfg.InvertDir)

	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}

	pulseTicks := cfg.StepPulseTicks
	if pulseTicks == 0 && cfg.StepPulseDuration > 0 {
		pulseTicks = uint32(cb.mcu.Clock().DurationToTicks(cfg.StepPulseDuration))
	}

	params := Params{
		"oid":         oid,
		"step_pin":    stepPin,
		"dir_pin":     dirPin,
		"invert_step": invertStep,
	}
	if spec, ok := cb.mcu.Dictionary().Command("config_stepper"); ok {
		for _, p := range spec.Params {
			if p.Name == "step_pulse_ticks" {
				params["step_pulse_ticks"] = pulseTicks
			}
		}
	}

	if err := cb.AddCommand("config_stepper", params); err != nil {
		return nil, err
	}

	return &Stepper{
		mcu:       cb.mcu,
		oid:       oid,
		invertDir: invertDir,
	}, nil
}

// OID returns the MCU object ID assigned to this stepper.
func (s *Stepper) OID() uint8 { return s.oid }

// ResetStepClock sets the stepper's internal next-step base clock.
// Only valid when the stepper move queue is empty.
func (s *Stepper) ResetStepClock(ctx context.Context, clock uint32) error {
	return s.mcu.Send(ctx, "reset_step_clock", Params{
		"oid":   s.oid,
		"clock": clock,
	})
}

// SetNextDirection sets the direction for subsequent queued steps.
func (s *Stepper) SetNextDirection(ctx context.Context, forward bool) error {
	dir := forward != s.invertDir
	return s.mcu.Send(ctx, "set_next_step_dir", Params{
		"oid": s.oid,
		"dir": dir,
	})
}

// QueueStep queues count steps starting after interval ticks, incrementing the interval by add after each step.
func (s *Stepper) QueueStep(ctx context.Context, interval uint32, count uint16, add int16) error {
	if count == 0 {
		return fmt.Errorf("%w: queue_step count must be > 0", ErrInvalidParam)
	}
	return s.mcu.Send(ctx, "queue_step", Params{
		"oid":      s.oid,
		"interval": interval,
		"count":    count,
		"add":      add,
	})
}

// GetPosition queries the stepper's current signed step counter on the MCU.
func (s *Stepper) GetPosition(ctx context.Context) (int32, error) {
	msg, err := s.mcu.CallOID(ctx, "stepper_get_position", "stepper_position", s.oid, Params{
		"oid": s.oid,
	})
	if err != nil {
		return 0, err
	}
	return msg.Int32("pos"), nil
}

// StopOnTrigger binds this stepper to stop immediately when the given TRSync triggers (used for homing/probing).
func (s *Stepper) StopOnTrigger(ctx context.Context, trsync *TRSync) error {
	if trsync == nil {
		return fmt.Errorf("%w: trsync is nil", ErrInvalidParam)
	}
	return s.mcu.Send(ctx, "stepper_stop_on_trigger", Params{
		"oid":        s.oid,
		"trsync_oid": trsync.OID(),
	})
}

// MoveConstantSpeed resets the step clock to startClock, sets direction according to the sign of steps,
// and batches queue_step commands to execute |steps| steps at stepIntervalTicks per step.
func (s *Stepper) MoveConstantSpeed(ctx context.Context, startClock uint32, steps int32, stepIntervalTicks uint32) error {
	if steps == 0 {
		return nil
	}
	if stepIntervalTicks == 0 {
		return fmt.Errorf("%w: stepIntervalTicks must be > 0", ErrInvalidParam)
	}

	forward := steps > 0
	remaining := uint64(steps)
	if !forward {
		remaining = uint64(-int64(steps))
	}
	dir := forward != s.invertDir

	cmds := []CommandCall{
		{Name: "reset_step_clock", Params: Params{"oid": s.oid, "clock": startClock}},
		{Name: "set_next_step_dir", Params: Params{"oid": s.oid, "dir": dir}},
	}
	const maxChunk = uint64(65535)
	for remaining > 0 {
		n := remaining
		if n > maxChunk {
			n = maxChunk
		}
		cmds = append(cmds, CommandCall{
			Name: "queue_step",
			Params: Params{
				"oid":      s.oid,
				"interval": stepIntervalTicks,
				"count":    uint16(n),
				"add":      int16(0),
			},
		})
		remaining -= n
	}
	return s.mcu.SendBatch(ctx, cmds)
}
