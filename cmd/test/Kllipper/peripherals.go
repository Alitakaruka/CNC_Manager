package klipper

import (
	"context"
	"fmt"
	"time"
)

// ButtonPin defines a single button input within a Buttons group (up to 8 buttons per OID).
type ButtonPin struct {
	Pin    any
	PullUp bool
}

// ButtonsConfig configures a Klipper debounced button group (1..8 pins).
type ButtonsConfig struct {
	Pins []ButtonPin
}

// ButtonsState represents an asynchronous "buttons_state" notification.
type ButtonsState struct {
	OID      uint8
	AckCount uint8
	State    []byte
}

// Buttons represents a configured Klipper button group OID.
type Buttons struct {
	mcu *MCU
	oid uint8
}

// Buttons registers a group of up to 8 button inputs on the ConfigBuilder.
func (cb *ConfigBuilder) Buttons(cfg ButtonsConfig) (*Buttons, error) {
	if len(cfg.Pins) == 0 || len(cfg.Pins) > 8 {
		return nil, fmt.Errorf("%w: buttons count must be 1..8, got %d", ErrInvalidParam, len(cfg.Pins))
	}
	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}
	if err := cb.AddCommand("config_buttons", Params{
		"oid":          oid,
		"button_count": uint8(len(cfg.Pins)),
	}); err != nil {
		return nil, err
	}
	for i, bp := range cfg.Pins {
		pinVal := bp.Pin
		pullUp := bp.PullUp
		if s, ok := bp.Pin.(string); ok {
			ps := ParsePinSpec(s)
			pinVal = ps.Name
			pullUp = pullUp || ps.PullUp
		}
		if err := cb.AddCommand("buttons_add", Params{
			"oid":     oid,
			"pos":     uint8(i),
			"pin":     pinVal,
			"pull_up": pullUp,
		}); err != nil {
			return nil, err
		}
	}
	return &Buttons{mcu: cb.mcu, oid: oid}, nil
}

// OID returns the MCU object ID assigned to this button group.
func (b *Buttons) OID() uint8 { return b.oid }

// Query starts (or stops) periodic button polling on the MCU.
func (b *Buttons) Query(ctx context.Context, clock, restTicks uint32, retransmitCount, invert uint8) error {
	return b.mcu.Send(ctx, "buttons_query", Params{
		"oid":              b.oid,
		"clock":            clock,
		"rest_ticks":       restTicks,
		"retransmit_count": retransmitCount,
		"invert":           invert,
	})
}

// Ack acknowledges receipt of count button state updates.
func (b *Buttons) Ack(ctx context.Context, count uint8) error {
	return b.mcu.Send(ctx, "buttons_ack", Params{
		"oid":   b.oid,
		"count": count,
	})
}

// OnState registers a callback invoked on each "buttons_state" message for this OID.
func (b *Buttons) OnState(fn func(ButtonsState)) func() {
	if fn == nil {
		return func() {}
	}
	return b.mcu.OnResponseOID("buttons_state", b.oid, func(msg Message) {
		fn(ButtonsState{
			OID:      b.oid,
			AckCount: msg.Uint8("ack_count"),
			State:    msg.Bytes("state"),
		})
	})
}

// CounterConfig configures a Klipper pulse counter input (e.g. tachometer or flow sensor).
type CounterConfig struct {
	Pin    any
	PullUp bool
}

// CounterState represents a "counter_state" measurement reported by the MCU.
type CounterState struct {
	OID        uint8
	NextClock  uint32
	Count      uint32
	CountClock uint32
}

// Counter represents a configured Klipper pulse counter OID.
type Counter struct {
	mcu *MCU
	oid uint8
}

// Counter registers a pulse counter input on the ConfigBuilder.
func (cb *ConfigBuilder) Counter(cfg CounterConfig) (*Counter, error) {
	pinVal := cfg.Pin
	pullUp := cfg.PullUp
	if s, ok := cfg.Pin.(string); ok {
		ps := ParsePinSpec(s)
		pinVal = ps.Name
		pullUp = pullUp || ps.PullUp
	}
	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}
	if err := cb.AddCommand("config_counter", Params{
		"oid":     oid,
		"pin":     pinVal,
		"pull_up": pullUp,
	}); err != nil {
		return nil, err
	}
	return &Counter{mcu: cb.mcu, oid: oid}, nil
}

// OID returns the MCU object ID assigned to this counter.
func (c *Counter) OID() uint8 { return c.oid }

// Query configures periodic counter polling on the MCU.
func (c *Counter) Query(ctx context.Context, clock, pollTicks, sampleTicks uint32) error {
	return c.mcu.Send(ctx, "query_counter", Params{
		"oid":          c.oid,
		"clock":        clock,
		"poll_ticks":   pollTicks,
		"sample_ticks": sampleTicks,
	})
}

// OnState registers a callback invoked on each "counter_state" message for this OID.
func (c *Counter) OnState(fn func(CounterState)) func() {
	if fn == nil {
		return func() {}
	}
	return c.mcu.OnResponseOID("counter_state", c.oid, func(msg Message) {
		fn(CounterState{
			OID:        c.oid,
			NextClock:  msg.Uint32("next_clock"),
			Count:      msg.Uint32("count"),
			CountClock: msg.Uint32("count_clock"),
		})
	})
}

// NeopixelConfig configures an addressable WS2812/SK6812 LED strip on the MCU.
type NeopixelConfig struct {
	Pin            any
	DataSize       uint16 // Total color bytes (e.g. numLEDs * 3 for RGB, numLEDs * 4 for RGBW).
	BitMaxDuration time.Duration
	BitMaxTicks    uint32 // Defaults to ~4us if both BitMaxTicks and BitMaxDuration are 0.
	ResetMinDur    time.Duration
	ResetMinTicks  uint32 // Defaults to ~50us if both ResetMinTicks and ResetMinDur are 0.
}

// Neopixel represents a configured Klipper neopixel strip OID.
type Neopixel struct {
	mcu      *MCU
	oid      uint8
	dataSize uint16
}

// Neopixel registers an addressable LED strip on the ConfigBuilder.
func (cb *ConfigBuilder) Neopixel(cfg NeopixelConfig) (*Neopixel, error) {
	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}
	bitMax := cfg.BitMaxTicks
	if bitMax == 0 {
		d := cfg.BitMaxDuration
		if d == 0 {
			d = 4 * time.Microsecond
		}
		bitMax = uint32(cb.mcu.Clock().DurationToTicks(d))
	}
	resetMin := cfg.ResetMinTicks
	if resetMin == 0 {
		d := cfg.ResetMinDur
		if d == 0 {
			d = 50 * time.Microsecond
		}
		resetMin = uint32(cb.mcu.Clock().DurationToTicks(d))
	}
	if err := cb.AddCommand("config_neopixel", Params{
		"oid":             oid,
		"pin":             cfg.Pin,
		"data_size":       cfg.DataSize,
		"bit_max_ticks":   bitMax,
		"reset_min_ticks": resetMin,
	}); err != nil {
		return nil, err
	}
	return &Neopixel{mcu: cb.mcu, oid: oid, dataSize: cfg.DataSize}, nil
}

// OID returns the MCU object ID assigned to this neopixel strip.
func (n *Neopixel) OID() uint8 { return n.oid }

// Update writes raw color bytes into the MCU neopixel buffer starting at byte offset pos,
// automatically splitting large buffers into protocol-safe chunks.
func (n *Neopixel) Update(ctx context.Context, pos uint16, data []byte) error {
	const maxChunk = 48
	for off := 0; off < len(data); off += maxChunk {
		end := off + maxChunk
		if end > len(data) {
			end = len(data)
		}
		if err := n.mcu.Send(ctx, "neopixel_update", Params{
			"oid":  n.oid,
			"pos":  pos + uint16(off),
			"data": data[off:end],
		}); err != nil {
			return err
		}
	}
	return nil
}

// Send transmits the buffered color data to the LED strip and returns whether transmission succeeded.
func (n *Neopixel) Send(ctx context.Context) (bool, error) {
	msg, err := n.mcu.CallOID(ctx, "neopixel_send", "neopixel_result", n.oid, Params{
		"oid": n.oid,
	})
	if err != nil {
		return false, err
	}
	return msg.Bool("success"), nil
}

// ThermocoupleConfig configures an SPI thermocouple reader (MAX31855, MAX31856, MAX31865, MAX6675).
type ThermocoupleConfig struct {
	SPI  *SPI
	Type any // Symbolic enum name (e.g. "MAX31855", "MAX31865") or numeric ID.
}

// ThermocoupleResult represents a "thermocouple_result" reading from the MCU.
type ThermocoupleResult struct {
	OID       uint8
	NextClock uint32
	Value     uint32
	Fault     uint8
}

// Thermocouple represents a configured Klipper SPI thermocouple OID.
type Thermocouple struct {
	mcu *MCU
	oid uint8
}

// Thermocouple registers a thermocouple sensor attached to an SPI bus on the ConfigBuilder.
func (cb *ConfigBuilder) Thermocouple(cfg ThermocoupleConfig) (*Thermocouple, error) {
	if cfg.SPI == nil {
		return nil, fmt.Errorf("%w: ThermocoupleConfig.SPI is required", ErrInvalidParam)
	}
	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}
	if err := cb.AddCommand("config_thermocouple", Params{
		"oid":               oid,
		"spi_oid":           cfg.SPI.OID(),
		"thermocouple_type": cfg.Type,
	}); err != nil {
		return nil, err
	}
	return &Thermocouple{mcu: cb.mcu, oid: oid}, nil
}

// OID returns the MCU object ID assigned to this thermocouple.
func (t *Thermocouple) OID() uint8 { return t.oid }

// Query starts (or stops) periodic thermocouple polling on the MCU.
func (t *Thermocouple) Query(ctx context.Context, clock, restTicks, minVal, maxVal uint32, maxInvalidCount uint8) error {
	return t.mcu.Send(ctx, "query_thermocouple", Params{
		"oid":               t.oid,
		"clock":             clock,
		"rest_ticks":        restTicks,
		"min_value":         minVal,
		"max_value":         maxVal,
		"max_invalid_count": maxInvalidCount,
	})
}

// OnResult registers a callback invoked on each "thermocouple_result" message for this OID.
func (t *Thermocouple) OnResult(fn func(ThermocoupleResult)) func() {
	if fn == nil {
		return func() {}
	}
	return t.mcu.OnResponseOID("thermocouple_result", t.oid, func(msg Message) {
		fn(ThermocoupleResult{
			OID:       t.oid,
			NextClock: msg.Uint32("next_clock"),
			Value:     msg.Uint32("value"),
			Fault:     msg.Uint8("fault"),
		})
	})
}

// AccelData represents a bulk accelerometer sample packet ("adxl345_data" or "mpu9250_data").
type AccelData struct {
	OID      uint8
	Sequence uint16
	Data     []byte
}

// AccelStatus represents the response to "query_adxl345_status" or "query_mpu9250_status".
type AccelStatus struct {
	OID          uint8
	Clock        uint32
	QueryTicks   uint32
	NextSequence uint16
	Buffered     uint8
	FIFO         uint32
	LimitCount   uint16
}

// ADXL345 represents a configured Klipper ADXL345 SPI accelerometer OID.
type ADXL345 struct {
	mcu *MCU
	oid uint8
}

// ADXL345 registers an ADXL345 accelerometer attached to an SPI bus on the ConfigBuilder.
func (cb *ConfigBuilder) ADXL345(spi *SPI) (*ADXL345, error) {
	if spi == nil {
		return nil, fmt.Errorf("%w: SPI is required for ADXL345", ErrInvalidParam)
	}
	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}
	if err := cb.AddCommand("config_adxl345", Params{
		"oid":     oid,
		"spi_oid": spi.OID(),
	}); err != nil {
		return nil, err
	}
	return &ADXL345{mcu: cb.mcu, oid: oid}, nil
}

// OID returns the MCU object ID assigned to this ADXL345.
func (a *ADXL345) OID() uint8 { return a.oid }

// Query starts (or stops when restTicks==0) bulk accelerometer streaming.
func (a *ADXL345) Query(ctx context.Context, clock, restTicks uint32) error {
	return a.mcu.Send(ctx, "query_adxl345", Params{
		"oid":        a.oid,
		"clock":      clock,
		"rest_ticks": restTicks,
	})
}

// Status queries the current ADXL345 sampling status and sequence counters.
func (a *ADXL345) Status(ctx context.Context) (AccelStatus, error) {
	msg, err := a.mcu.CallOID(ctx, "query_adxl345_status", "adxl345_status", a.oid, Params{
		"oid": a.oid,
	})
	if err != nil {
		return AccelStatus{}, err
	}
	return AccelStatus{
		OID:          a.oid,
		Clock:        msg.Uint32("clock"),
		QueryTicks:   msg.Uint32("query_ticks"),
		NextSequence: msg.Uint16("next_sequence"),
		Buffered:     msg.Uint8("buffered"),
		FIFO:         msg.Uint32("fifo"),
		LimitCount:   msg.Uint16("limit_count"),
	}, nil
}

// OnData registers a callback invoked on each "adxl345_data" bulk sample packet.
func (a *ADXL345) OnData(fn func(AccelData)) func() {
	if fn == nil {
		return func() {}
	}
	return a.mcu.OnResponseOID("adxl345_data", a.oid, func(msg Message) {
		fn(AccelData{
			OID:      a.oid,
			Sequence: msg.Uint16("sequence"),
			Data:     msg.Bytes("data"),
		})
	})
}

// MPU9250 represents a configured Klipper MPU9250/MPU6050 I2C accelerometer OID.
type MPU9250 struct {
	mcu *MCU
	oid uint8
}

// MPU9250 registers an MPU9250 accelerometer attached to an I2C bus on the ConfigBuilder.
func (cb *ConfigBuilder) MPU9250(i2c *I2C) (*MPU9250, error) {
	if i2c == nil {
		return nil, fmt.Errorf("%w: I2C is required for MPU9250", ErrInvalidParam)
	}
	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}
	if err := cb.AddCommand("config_mpu9250", Params{
		"oid":     oid,
		"i2c_oid": i2c.OID(),
	}); err != nil {
		return nil, err
	}
	return &MPU9250{mcu: cb.mcu, oid: oid}, nil
}

// OID returns the MCU object ID assigned to this MPU9250.
func (m *MPU9250) OID() uint8 { return m.oid }

// Query starts (or stops when restTicks==0) bulk accelerometer streaming.
func (m *MPU9250) Query(ctx context.Context, clock, restTicks uint32) error {
	return m.mcu.Send(ctx, "query_mpu9250", Params{
		"oid":        m.oid,
		"clock":      clock,
		"rest_ticks": restTicks,
	})
}

// Status queries the current MPU9250 sampling status and sequence counters.
func (m *MPU9250) Status(ctx context.Context) (AccelStatus, error) {
	msg, err := m.mcu.CallOID(ctx, "query_mpu9250_status", "mpu9250_status", m.oid, Params{
		"oid": m.oid,
	})
	if err != nil {
		return AccelStatus{}, err
	}
	return AccelStatus{
		OID:          m.oid,
		Clock:        msg.Uint32("clock"),
		QueryTicks:   msg.Uint32("query_ticks"),
		NextSequence: msg.Uint16("next_sequence"),
		Buffered:     msg.Uint8("buffered"),
		FIFO:         msg.Uint32("fifo"),
		LimitCount:   msg.Uint16("limit_count"),
	}, nil
}

// OnData registers a callback invoked on each "mpu9250_data" bulk sample packet.
func (m *MPU9250) OnData(fn func(AccelData)) func() {
	if fn == nil {
		return func() {}
	}
	return m.mcu.OnResponseOID("mpu9250_data", m.oid, func(msg Message) {
		fn(AccelData{
			OID:      m.oid,
			Sequence: msg.Uint16("sequence"),
			Data:     msg.Bytes("data"),
		})
	})
}
