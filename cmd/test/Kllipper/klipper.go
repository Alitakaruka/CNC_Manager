// Package klipper implements a portable, idiomatic Go client library for the
// Klipper microcontroller (MCU) binary protocol.
//
// It supports connecting over serial ports, Unix domain sockets, TCP bridges,
// or any custom io.ReadWriteCloser transport; automatically synchronizes wire
// sequence numbers; downloads and parses the MCU's compressed data dictionary
// (commands, responses, pin/bus enumerations, and hardware constants); provides
// host-to-MCU clock synchronization; and exposes both dynamic command/response
// invocation and high-level hardware abstractions (digital/PWM outputs, steppers,
// endstops/TRSync, analog inputs, SPI, I2C, TMC UART, buttons, counters,
// neopixels, thermocouples, and accelerometers).
package klipper

import (
	"context"
	"time"
)

// Logger is a minimal printf-style logger interface used for optional diagnostics.
type Logger interface {
	Printf(format string, args ...any)
}

// Option configures an MCU connection.
type Option func(*mcuOptions)

type mcuOptions struct {
	callTimeout       time.Duration
	retryTimeout      time.Duration
	retries           int
	identifyChunkSize int
	skipClockSync     bool
	autoClockSync     time.Duration
	logger            Logger
	onShutdown        []func(ShutdownEvent)
	onStats           []func(Stats)
}

func defaultOptions() mcuOptions {
	return mcuOptions{
		callTimeout:       2 * time.Second,
		retryTimeout:      150 * time.Millisecond,
		retries:           10,
		identifyChunkSize: DefaultIdentifyChunkSize,
	}
}

// WithTimeout sets the default timeout for synchronous Call operations when
// the caller's context has no deadline.
func WithTimeout(d time.Duration) Option {
	return func(o *mcuOptions) {
		if d > 0 {
			o.callTimeout = d
		}
	}
}

// WithRetryTimeout sets how long to wait for an ACK before retransmitting a frame.
func WithRetryTimeout(d time.Duration) Option {
	return func(o *mcuOptions) {
		if d > 0 {
			o.retryTimeout = d
		}
	}
}

// WithRetries sets the maximum number of transmission attempts per frame.
func WithRetries(n int) Option {
	return func(o *mcuOptions) {
		if n > 0 {
			o.retries = n
		}
	}
}

// WithIdentifyChunkSize sets the byte count requested per identify call (1..48).
func WithIdentifyChunkSize(n int) Option {
	return func(o *mcuOptions) {
		if n > 0 && n <= 48 {
			o.identifyChunkSize = n
		}
	}
}

// WithSkipClockSync disables automatic initial clock synchronization during Connect.
func WithSkipClockSync() Option {
	return func(o *mcuOptions) {
		o.skipClockSync = true
	}
}

// WithAutoClockSync enables periodic background clock synchronization at the given interval.
func WithAutoClockSync(interval time.Duration) Option {
	return func(o *mcuOptions) {
		o.autoClockSync = interval
	}
}

// WithLogger attaches an optional logger for protocol diagnostics.
func WithLogger(l Logger) Option {
	return func(o *mcuOptions) {
		o.logger = l
	}
}

// WithOnShutdown registers a callback invoked whenever the MCU reports shutdown/is_shutdown.
func WithOnShutdown(fn func(ShutdownEvent)) Option {
	return func(o *mcuOptions) {
		if fn != nil {
			o.onShutdown = append(o.onShutdown, fn)
		}
	}
}

// WithOnStats registers a callback invoked whenever the MCU reports periodic stats.
func WithOnStats(fn func(Stats)) Option {
	return func(o *mcuOptions) {
		if fn != nil {
			o.onStats = append(o.onStats, fn)
		}
	}
}

// OpenSerial opens a serial port, synchronizes with the Klipper MCU, downloads its
// data dictionary, and optionally synchronizes the hardware clock.
func OpenSerial(ctx context.Context, port string, baudRate int, opts ...Option) (*MCU, error) {
	return OpenSerialConfig(ctx, SerialConfig{
		Port:     port,
		BaudRate: baudRate,
	}, opts...)
}

// OpenSerialConfig opens a serial port with full serial configuration and connects to the MCU.
func OpenSerialConfig(ctx context.Context, cfg SerialConfig, opts ...Option) (*MCU, error) {
	tr, err := OpenSerialTransport(cfg)
	if err != nil {
		return nil, err
	}
	mcu, err := Connect(ctx, tr, opts...)
	if err != nil {
		_ = tr.Close()
		return nil, err
	}
	return mcu, nil
}

// ConnectTCP connects to a Klipper MCU over a TCP bridge.
func ConnectTCP(ctx context.Context, addr string, opts ...Option) (*MCU, error) {
	tr, err := DialTCP(ctx, addr)
	if err != nil {
		return nil, err
	}
	mcu, err := Connect(ctx, tr, opts...)
	if err != nil {
		_ = tr.Close()
		return nil, err
	}
	return mcu, nil
}

// ConnectUnix connects to a Klipper MCU over a Unix domain socket (e.g. Linux host MCU).
func ConnectUnix(ctx context.Context, socketPath string, opts ...Option) (*MCU, error) {
	tr, err := DialUnix(ctx, socketPath)
	if err != nil {
		return nil, err
	}
	mcu, err := Connect(ctx, tr, opts...)
	if err != nil {
		_ = tr.Close()
		return nil, err
	}
	return mcu, nil
}

// Connect connects to a Klipper MCU over any Transport, synchronizes wire sequence
// numbers, downloads and parses the MCU dictionary, and initializes clock sync.
func Connect(ctx context.Context, tr Transport, opts ...Option) (*MCU, error) {
	mcu, err := ConnectRaw(ctx, tr, opts...)
	if err != nil {
		return nil, err
	}
	if _, err := mcu.Identify(ctx); err != nil {
		_ = mcu.Close()
		return nil, err
	}
	if !mcu.opts.skipClockSync && (mcu.HasCommand("get_uptime") || mcu.HasCommand("get_clock")) {
		_ = mcu.Clock().Sync(ctx)
	}
	if mcu.opts.autoClockSync > 0 {
		mcu.stopAutoSync = mcu.Clock().StartAutoSync(mcu.baseCtx, mcu.opts.autoClockSync)
	}
	return mcu, nil
}

// ConnectRaw initializes an MCU session and synchronizes wire sequence numbers
// without automatically running Identify or Clock.Sync.
func ConnectRaw(ctx context.Context, tr Transport, opts ...Option) (*MCU, error) {
	o := defaultOptions()
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	mcu := newMCU(tr, o)
	if err := mcu.syncSequence(ctx); err != nil {
		_ = mcu.Close()
		return nil, err
	}
	return mcu, nil
}
