package klipper

import (
	"context"
	"math"
	"time"
)

// PWMOutConfig configures a hardware PWM output pin.
type PWMOutConfig struct {
	// Pin is a symbolic pin name (e.g. "PB0" or "!PB0") or numeric pin ID.
	Pin any
	// CycleDuration is the PWM period (e.g. 1ms for 1 kHz).
	CycleDuration time.Duration
	// CycleTicks overrides CycleDuration when non-zero.
	CycleTicks uint32
	// InitialValue is the raw initial hardware PWM value (0..PWM_MAX).
	InitialValue uint16
	// DefaultValue is the safe raw PWM value applied on MCU shutdown.
	DefaultValue uint16
	// MaxDuration limits how long the PWM may remain away from DefaultValue (0 disables).
	MaxDuration time.Duration
	// MaxDurationTicks overrides MaxDuration when non-zero.
	MaxDurationTicks uint32
	// Invert flips logical duty (0.0 -> PWM_MAX, 1.0 -> 0).
	Invert bool
}

// PWMOut represents a configured Klipper hardware PWM output OID.
type PWMOut struct {
	mcu        *MCU
	oid        uint8
	cycleTicks uint32
	pwmMax     uint16
	invert     bool
}

// PWMOut registers a hardware PWM output on the ConfigBuilder and returns its handle.
func (cb *ConfigBuilder) PWMOut(cfg PWMOutConfig) (*PWMOut, error) {
	pinVal, invert := resolvePinAndInvert(cfg.Pin, cfg.Invert)
	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}

	cycleTicks := cfg.CycleTicks
	if cycleTicks == 0 && cfg.CycleDuration > 0 {
		cycleTicks = uint32(cb.mcu.Clock().DurationToTicks(cfg.CycleDuration))
	}
	maxDur := cfg.MaxDurationTicks
	if maxDur == 0 && cfg.MaxDuration > 0 {
		maxDur = uint32(cb.mcu.Clock().DurationToTicks(cfg.MaxDuration))
	}

	err = cb.AddCommand("config_pwm_out", Params{
		"oid":           oid,
		"pin":           pinVal,
		"cycle_ticks":   cycleTicks,
		"value":         cfg.InitialValue,
		"default_value": cfg.DefaultValue,
		"max_duration":  maxDur,
	})
	if err != nil {
		return nil, err
	}

	pwmMax := cb.mcu.Info().PWMMax
	if pwmMax == 0 {
		pwmMax = 255
	}

	return &PWMOut{
		mcu:        cb.mcu,
		oid:        oid,
		cycleTicks: cycleTicks,
		pwmMax:     pwmMax,
		invert:     invert,
	}, nil
}

// OID returns the MCU object ID assigned to this PWM output.
func (p *PWMOut) OID() uint8 { return p.oid }

// MaxValue returns the hardware PWM_MAX value reported by the MCU dictionary.
func (p *PWMOut) MaxValue() uint16 { return p.pwmMax }

// CycleTicks returns the configured PWM cycle period in MCU ticks.
func (p *PWMOut) CycleTicks() uint32 { return p.cycleTicks }

// Queue schedules a raw PWM value (0..MaxValue) at the specified MCU clock tick.
func (p *PWMOut) Queue(ctx context.Context, clock uint32, value uint16) error {
	return p.mcu.Send(ctx, "queue_pwm_out", Params{
		"oid":   p.oid,
		"clock": clock,
		"value": value,
	})
}

// SetDuty schedules a normalized PWM duty cycle in [0.0, 1.0] at the specified MCU clock tick.
func (p *PWMOut) SetDuty(ctx context.Context, clock uint32, duty float64) error {
	duty = clamp01(duty)
	if p.invert {
		duty = 1.0 - duty
	}
	raw := uint16(math.Round(duty * float64(p.pwmMax)))
	return p.Queue(ctx, clock, raw)
}
