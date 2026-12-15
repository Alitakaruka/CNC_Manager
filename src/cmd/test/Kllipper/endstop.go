package klipper

import (
	"context"
	"fmt"
)

// TRSyncState represents a "trsync_state" status update reported by the MCU.
type TRSyncState struct {
	OID           uint8
	CanTrigger    bool
	TriggerReason uint8
	Clock         uint32
}

// TRSync represents a Klipper trigger synchronization object used to coordinate
// endstop/probe triggers with stepper stop-on-trigger events.
type TRSync struct {
	mcu *MCU
	oid uint8
}

// TRSync registers a trigger synchronization object on the ConfigBuilder.
func (cb *ConfigBuilder) TRSync() (*TRSync, error) {
	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}
	if err := cb.AddCommand("config_trsync", Params{"oid": oid}); err != nil {
		return nil, err
	}
	return &TRSync{mcu: cb.mcu, oid: oid}, nil
}

// OID returns the MCU object ID assigned to this TRSync.
func (t *TRSync) OID() uint8 { return t.oid }

// Start arms trigger synchronization and configures periodic status reporting.
func (t *TRSync) Start(ctx context.Context, reportClock, reportTicks uint32, expireReason uint8) error {
	return t.mcu.Send(ctx, "trsync_start", Params{
		"oid":           t.oid,
		"report_clock":  reportClock,
		"report_ticks":  reportTicks,
		"expire_reason": expireReason,
	})
}

// SetTimeout updates the expiration timeout clock for an active TRSync.
func (t *TRSync) SetTimeout(ctx context.Context, clock uint32) error {
	return t.mcu.Send(ctx, "trsync_set_timeout", Params{
		"oid":   t.oid,
		"clock": clock,
	})
}

// Trigger manually triggers (or ends) the TRSync with the given reason code.
func (t *TRSync) Trigger(ctx context.Context, reason uint8) error {
	return t.mcu.Send(ctx, "trsync_trigger", Params{
		"oid":    t.oid,
		"reason": reason,
	})
}

// OnState registers a callback invoked on each "trsync_state" message for this OID.
func (t *TRSync) OnState(fn func(TRSyncState)) func() {
	if fn == nil {
		return func() {}
	}
	return t.mcu.OnResponseOID("trsync_state", t.oid, func(msg Message) {
		fn(TRSyncState{
			OID:           t.oid,
			CanTrigger:    msg.Bool("can_trigger"),
			TriggerReason: msg.Uint8("trigger_reason"),
			Clock:         msg.Uint32("clock"),
		})
	})
}

// EndstopConfig configures a Klipper endstop input pin.
type EndstopConfig struct {
	// Pin is a symbolic pin name (e.g. "^PA1" or "^!PA1") or numeric pin ID.
	Pin    any
	PullUp bool
	Invert bool
}

// EndstopState represents the response to "endstop_query_state".
type EndstopState struct {
	OID       uint8
	Homing    bool
	NextClock uint32
	PinValue  bool
	Triggered bool // PinValue adjusted for Invert.
}

// EndstopHomeParams configures an "endstop_home" homing/probing operation.
type EndstopHomeParams struct {
	Clock         uint32
	SampleTicks   uint32
	SampleCount   uint8
	RestTicks     uint32
	PinValue      bool // Expected logical triggered state (automatically adjusted for Invert).
	TRSync        *TRSync
	TriggerReason uint8
}

// Endstop represents a configured Klipper endstop OID.
type Endstop struct {
	mcu    *MCU
	oid    uint8
	invert bool
}

// Endstop registers an endstop input pin on the ConfigBuilder and returns its handle.
func (cb *ConfigBuilder) Endstop(cfg EndstopConfig) (*Endstop, error) {
	pinVal := cfg.Pin
	pullUp := cfg.PullUp
	invert := cfg.Invert
	if s, ok := cfg.Pin.(string); ok {
		ps := ParsePinSpec(s)
		pinVal = ps.Name
		pullUp = pullUp || ps.PullUp
		invert = invert != ps.Invert
	}

	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}
	err = cb.AddCommand("config_endstop", Params{
		"oid":     oid,
		"pin":     pinVal,
		"pull_up": pullUp,
	})
	if err != nil {
		return nil, err
	}
	return &Endstop{mcu: cb.mcu, oid: oid, invert: invert}, nil
}

// OID returns the MCU object ID assigned to this endstop.
func (e *Endstop) OID() uint8 { return e.oid }

// QueryState queries the current endstop pin state and homing status from the MCU.
func (e *Endstop) QueryState(ctx context.Context) (EndstopState, error) {
	msg, err := e.mcu.CallOID(ctx, "endstop_query_state", "endstop_state", e.oid, Params{
		"oid": e.oid,
	})
	if err != nil {
		return EndstopState{}, err
	}
	pinVal := msg.Bool("pin_value")
	return EndstopState{
		OID:       e.oid,
		Homing:    msg.Bool("homing"),
		NextClock: msg.Uint32("next_clock"),
		PinValue:  pinVal,
		Triggered: pinVal != e.invert,
	}, nil
}

// Home starts (or stops, when SampleCount == 0) hardware endstop monitoring linked to a TRSync.
func (e *Endstop) Home(ctx context.Context, p EndstopHomeParams) error {
	var trsyncOID uint8
	if p.TRSync != nil {
		trsyncOID = p.TRSync.OID()
	} else if p.SampleCount > 0 {
		return fmt.Errorf("%w: EndstopHomeParams.TRSync is required when SampleCount > 0", ErrInvalidParam)
	}
	hwPinVal := p.PinValue != e.invert
	return e.mcu.Send(ctx, "endstop_home", Params{
		"oid":            e.oid,
		"clock":          p.Clock,
		"sample_ticks":   p.SampleTicks,
		"sample_count":   p.SampleCount,
		"rest_ticks":     p.RestTicks,
		"pin_value":      hwPinVal,
		"trsync_oid":     trsyncOID,
		"trigger_reason": p.TriggerReason,
	})
}
