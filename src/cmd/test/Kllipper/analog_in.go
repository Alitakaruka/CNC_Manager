package klipper

import (
	"context"
	"sync/atomic"
	"time"
)

// AnalogInConfig configures a Klipper ADC (analog input) pin.
type AnalogInConfig struct {
	// Pin is a symbolic ADC pin name (e.g. "PC0", "ADC_TEMPERATURE") or numeric pin ID.
	Pin any
}

// AnalogQueryParams configures periodic ADC sampling on the MCU.
type AnalogQueryParams struct {
	Clock           uint32
	SampleTicks     uint32
	SampleCount     uint8
	RestTicks       uint32
	MinValue        uint16
	MaxValue        uint16
	RangeCheckCount uint8
}

// AnalogReading represents a single ADC measurement reported by "analog_in_state".
type AnalogReading struct {
	OID        uint8
	NextClock  uint32
	RawValue   uint16
	Normalized float64 // RawValue / (ADC_MAX * SampleCount), clamped to [0, 1].
}

// AnalogIn represents a configured Klipper analog input (ADC) OID.
type AnalogIn struct {
	mcu         *MCU
	oid         uint8
	adcMax      uint16
	sampleCount atomic.Uint32
}

// AnalogIn registers an analog input pin on the ConfigBuilder and returns its handle.
func (cb *ConfigBuilder) AnalogIn(cfg AnalogInConfig) (*AnalogIn, error) {
	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}
	err = cb.AddCommand("config_analog_in", Params{
		"oid": oid,
		"pin": cfg.Pin,
	})
	if err != nil {
		return nil, err
	}

	adcMax := cb.mcu.Info().ADCMax
	if adcMax == 0 {
		adcMax = 4095
	}
	a := &AnalogIn{
		mcu:    cb.mcu,
		oid:    oid,
		adcMax: adcMax,
	}
	a.sampleCount.Store(1)
	return a, nil
}

// OID returns the MCU object ID assigned to this analog input.
func (a *AnalogIn) OID() uint8 { return a.oid }

// MaxValue returns the single-sample ADC_MAX reported by the MCU dictionary.
func (a *AnalogIn) MaxValue() uint16 { return a.adcMax }

// Query configures periodic ADC sampling on the MCU.
// Set SampleCount=0 (or RestTicks=0) to stop periodic reporting.
func (a *AnalogIn) Query(ctx context.Context, p AnalogQueryParams) error {
	if p.SampleCount > 0 {
		a.sampleCount.Store(uint32(p.SampleCount))
	}
	return a.mcu.Send(ctx, "query_analog_in", Params{
		"oid":               a.oid,
		"clock":             p.Clock,
		"sample_ticks":      p.SampleTicks,
		"sample_count":      p.SampleCount,
		"rest_ticks":        p.RestTicks,
		"min_value":         p.MinValue,
		"max_value":         p.MaxValue,
		"range_check_count": p.RangeCheckCount,
	})
}

func (a *AnalogIn) parseReading(msg Message) AnalogReading {
	raw := msg.Uint16("value")
	sc := a.sampleCount.Load()
	if sc == 0 {
		sc = 1
	}
	denom := float64(uint32(a.adcMax) * sc)
	var norm float64
	if denom > 0 {
		norm = clamp01(float64(raw) / denom)
	}
	return AnalogReading{
		OID:        a.oid,
		NextClock:  msg.Uint32("next_clock"),
		RawValue:   raw,
		Normalized: norm,
	}
}

// OnReading registers an asynchronous callback invoked on each "analog_in_state" message for this OID.
func (a *AnalogIn) OnReading(fn func(AnalogReading)) func() {
	if fn == nil {
		return func() {}
	}
	return a.mcu.OnResponseOID("analog_in_state", a.oid, func(msg Message) {
		fn(a.parseReading(msg))
	})
}

// ReadOnce triggers a single ADC reading after startDelay (or 20ms if <=0) and waits for the result.
func (a *AnalogIn) ReadOnce(ctx context.Context, sampleDuration time.Duration, sampleCount uint8, startDelay time.Duration) (AnalogReading, error) {
	if sampleCount == 0 {
		sampleCount = 1
	}
	if startDelay <= 0 {
		startDelay = 20 * time.Millisecond
	}
	if sampleDuration <= 0 {
		sampleDuration = time.Millisecond
	}

	ch := make(chan AnalogReading, 1)
	unsub := a.OnReading(func(r AnalogReading) {
		select {
		case ch <- r:
		default:
		}
	})
	defer unsub()

	startClock := a.mcu.Clock().FutureClock32(startDelay)
	sampleTicks := uint32(a.mcu.Clock().DurationToTicks(sampleDuration))
	if sampleTicks == 0 {
		sampleTicks = 1
	}
	maxVal := uint16(0xffff)
	if uint32(a.adcMax)*uint32(sampleCount) < 0xffff {
		maxVal = a.adcMax * uint16(sampleCount)
	}

	err := a.Query(ctx, AnalogQueryParams{
		Clock:           startClock,
		SampleTicks:     sampleTicks,
		SampleCount:     sampleCount,
		RestTicks:       sampleTicks * 10,
		MinValue:        0,
		MaxValue:        maxVal,
		RangeCheckCount: 0,
	})
	if err != nil {
		return AnalogReading{}, err
	}

	select {
	case r := <-ch:
		return r, nil
	case <-ctx.Done():
		return AnalogReading{}, ctx.Err()
	}
}
