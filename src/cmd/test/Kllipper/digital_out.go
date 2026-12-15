package klipper

import (
	"context"
	"fmt"
	"math"
	"time"
)

// DigitalOutConfig configures a managed digital output (and optional software PWM) pin.
type DigitalOutConfig struct {
	// Pin is a symbolic pin name (e.g. "PA5" or "!PA5" for active-low) or numeric pin ID.
	Pin any
	// InitialValue is the logical pin state immediately after configuration.
	InitialValue bool
	// DefaultValue is the safe logical state applied when the MCU enters shutdown.
	DefaultValue bool
	// MaxDuration limits how long the pin may remain away from DefaultValue (0 disables).
	MaxDuration time.Duration
	// MaxDurationTicks overrides MaxDuration when non-zero.
	MaxDurationTicks uint32
	// SoftPWMCycle configures an optional software PWM period (0 disables soft PWM).
	SoftPWMCycle time.Duration
	// SoftPWMCycleTicks overrides SoftPWMCycle when non-zero.
	SoftPWMCycleTicks uint32
	// Invert flips logical true/false to hardware low/high.
	Invert bool
}

// DigitalOut represents a configured Klipper digital output OID.
type DigitalOut struct {
	mcu        *MCU
	oid        uint8
	pin        any
	invert     bool
	cycleTicks uint32
}

// DigitalOut registers a digital output pin on the ConfigBuilder and returns its handle.
func (cb *ConfigBuilder) DigitalOut(cfg DigitalOutConfig) (*DigitalOut, error) {
	pinVal, invert := resolvePinAndInvert(cfg.Pin, cfg.Invert)
	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}

	maxDur := cfg.MaxDurationTicks
	if maxDur == 0 && cfg.MaxDuration > 0 {
		maxDur = uint32(cb.mcu.Clock().DurationToTicks(cfg.MaxDuration))
	}

	initHW := cfg.InitialValue != invert
	defHW := cfg.DefaultValue != invert

	err = cb.AddCommand("config_digital_out", Params{
		"oid":           oid,
		"pin":           pinVal,
		"value":         initHW,
		"default_value": defHW,
		"max_duration":  maxDur,
	})
	if err != nil {
		return nil, err
	}

	cycleTicks := cfg.SoftPWMCycleTicks
	if cycleTicks == 0 && cfg.SoftPWMCycle > 0 {
		cycleTicks = uint32(cb.mcu.Clock().DurationToTicks(cfg.SoftPWMCycle))
	}
	if cycleTicks > 0 {
		err = cb.AddCommand("set_digital_out_pwm_cycle", Params{
			"oid":         oid,
			"cycle_ticks": cycleTicks,
		})
		if err != nil {
			return nil, err
		}
	}

	return &DigitalOut{
		mcu:        cb.mcu,
		oid:        oid,
		pin:        pinVal,
		invert:     invert,
		cycleTicks: cycleTicks,
	}, nil
}

// OID returns the MCU object ID assigned to this digital output.
func (d *DigitalOut) OID() uint8 { return d.oid }

// CycleTicks returns the configured software PWM cycle in MCU ticks (0 if not enabled).
func (d *DigitalOut) CycleTicks() uint32 { return d.cycleTicks }

// Set immediately updates the output pin value (only valid when no timed queue updates are pending).
func (d *DigitalOut) Set(ctx context.Context, value bool) error {
	hwVal := value != d.invert
	return d.mcu.Send(ctx, "update_digital_out", Params{
		"oid":   d.oid,
		"value": hwVal,
	})
}

// Queue schedules a state change or software PWM duty (onTicks) at the specified MCU clock tick.
func (d *DigitalOut) Queue(ctx context.Context, clock uint32, onTicks uint32) error {
	return d.mcu.Send(ctx, "queue_digital_out", Params{
		"oid":      d.oid,
		"clock":    clock,
		"on_ticks": onTicks,
	})
}

// QueueBool schedules a logical high/low state change at the specified MCU clock tick.
func (d *DigitalOut) QueueBool(ctx context.Context, clock uint32, value bool) error {
	hwVal := value != d.invert
	var onTicks uint32
	if hwVal {
		if d.cycleTicks > 0 {
			onTicks = d.cycleTicks
		} else {
			onTicks = 1
		}
	}
	return d.Queue(ctx, clock, onTicks)
}

// QueueDuty schedules a software PWM duty cycle in [0.0, 1.0] at the given MCU clock tick.
// Requires SoftPWMCycle / SoftPWMCycleTicks to have been configured.
func (d *DigitalOut) QueueDuty(ctx context.Context, clock uint32, duty float64) error {
	if d.cycleTicks == 0 {
		return fmt.Errorf("%w: soft PWM cycle ticks not configured for oid %d", ErrInvalidParam, d.oid)
	}
	duty = clamp01(duty)
	if d.invert {
		duty = 1.0 - duty
	}
	onTicks := uint32(math.Round(duty * float64(d.cycleTicks)))
	return d.Queue(ctx, clock, onTicks)
}

// SetPWMCycle updates the software PWM cycle period (only valid when no timed queue updates are pending).
func (d *DigitalOut) SetPWMCycle(ctx context.Context, cycleTicks uint32) error {
	if err := d.mcu.Send(ctx, "set_digital_out_pwm_cycle", Params{
		"oid":         d.oid,
		"cycle_ticks": cycleTicks,
	}); err != nil {
		return err
	}
	d.cycleTicks = cycleTicks
	return nil
}

func resolvePinAndInvert(pin any, invert bool) (any, bool) {
	if s, ok := pin.(string); ok {
		ps := ParsePinSpec(s)
		return ps.Name, invert != ps.Invert
	}
	return pin, invert
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
