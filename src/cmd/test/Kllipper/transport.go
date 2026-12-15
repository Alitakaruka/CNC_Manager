package klipper

import (
	"context"
	"fmt"
	"io"
	"net"
	"time"

	serial "go.bug.st/serial"
)

// Transport abstracts the underlying byte stream to a Klipper MCU
// (serial port, Unix socket, TCP bridge, or in-memory mock).
type Transport interface {
	io.ReadWriteCloser
}

// ReadTimeoutSetter is an optional interface implemented by transports
// that support per-read timeouts (e.g. serial ports).
type ReadTimeoutSetter interface {
	SetReadTimeout(t time.Duration) error
}

// InputResetter is an optional interface implemented by transports
// that can flush buffered unread bytes before handshake.
type InputResetter interface {
	ResetInputBuffer() error
}

// SerialConfig configures a serial port connection to a Klipper MCU.
type SerialConfig struct {
	Port        string
	BaudRate    int           // Defaults to DefaultBaudRate (250000).
	ReadTimeout time.Duration // Defaults to 50ms.
	DataBits    int           // Defaults to 8.
	Parity      serial.Parity
	StopBits    serial.StopBits
}

// SerialTransport wraps a go.bug.st/serial.Port as a Transport.
type SerialTransport struct {
	port serial.Port
	name string
}

// OpenSerialTransport opens a serial port configured for Klipper communication.
func OpenSerialTransport(cfg SerialConfig) (*SerialTransport, error) {
	baud := cfg.BaudRate
	if baud <= 0 {
		baud = DefaultBaudRate
	}
	dataBits := cfg.DataBits
	if dataBits <= 0 {
		dataBits = 8
	}
	readTimeout := cfg.ReadTimeout
	if readTimeout <= 0 {
		readTimeout = 50 * time.Millisecond
	}

	mode := &serial.Mode{
		BaudRate: baud,
		DataBits: dataBits,
		Parity:   cfg.Parity,
		StopBits: cfg.StopBits,
	}
	port, err := serial.Open(cfg.Port, mode)
	if err != nil {
		return nil, fmt.Errorf("klipper: open serial %q: %w", cfg.Port, err)
	}
	_ = port.SetReadTimeout(readTimeout)
	_ = port.ResetInputBuffer()
	return &SerialTransport{port: port, name: cfg.Port}, nil
}

func (s *SerialTransport) Read(p []byte) (int, error) {
	return s.port.Read(p)
}

func (s *SerialTransport) Write(p []byte) (int, error) {
	return s.port.Write(p)
}

func (s *SerialTransport) Close() error {
	return s.port.Close()
}

func (s *SerialTransport) SetReadTimeout(t time.Duration) error {
	return s.port.SetReadTimeout(t)
}

func (s *SerialTransport) ResetInputBuffer() error {
	return s.port.ResetInputBuffer()
}

// PortName returns the underlying OS serial port path.
func (s *SerialTransport) PortName() string {
	return s.name
}

// SetDTR sets the DTR modem control line (useful for triggering board reset on some MCUs).
func (s *SerialTransport) SetDTR(dtr bool) error {
	return s.port.SetDTR(dtr)
}

// SetRTS sets the RTS modem control line.
func (s *SerialTransport) SetRTS(rts bool) error {
	return s.port.SetRTS(rts)
}

// ConnTransport wraps a net.Conn (TCP or Unix domain socket) as a Transport.
type ConnTransport struct {
	conn net.Conn
}

// DialTCP opens a TCP connection to a serial-to-TCP Klipper bridge.
func DialTCP(ctx context.Context, addr string) (*ConnTransport, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("klipper: dial tcp %q: %w", addr, err)
	}
	return &ConnTransport{conn: conn}, nil
}

// DialUnix opens a Unix domain socket connection (e.g. to klipper Linux host MCU /tmp/klipper_host_mcu).
func DialUnix(ctx context.Context, socketPath string) (*ConnTransport, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("klipper: dial unix %q: %w", socketPath, err)
	}
	return &ConnTransport{conn: conn}, nil
}

func (c *ConnTransport) Read(p []byte) (int, error) {
	return c.conn.Read(p)
}

func (c *ConnTransport) Write(p []byte) (int, error) {
	return c.conn.Write(p)
}

func (c *ConnTransport) Close() error {
	return c.conn.Close()
}

// ListSerialPorts enumerates available serial ports on the host system.
func ListSerialPorts() ([]string, error) {
	ports, err := serial.GetPortsList()
	if err != nil {
		return nil, fmt.Errorf("klipper: list serial ports: %w", err)
	}
	return ports, nil
}

// DiscoveredMCU describes a Klipper MCU found during serial port probing.
type DiscoveredMCU struct {
	Port     string
	BaudRate int
	Info     MCUInfo
}

// ProbeSerial connects to a serial port, verifies that a Klipper MCU responds,
// fetches its dictionary to populate MCUInfo, and closes the port.
func ProbeSerial(ctx context.Context, port string, baudRate int) (DiscoveredMCU, error) {
	if baudRate <= 0 {
		baudRate = DefaultBaudRate
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	mcu, err := OpenSerial(probeCtx, port, baudRate, WithTimeout(300*time.Millisecond), WithRetries(3))
	if err != nil {
		return DiscoveredMCU{}, err
	}
	info := mcu.Info()
	_ = mcu.Close()
	return DiscoveredMCU{
		Port:     port,
		BaudRate: baudRate,
		Info:     info,
	}, nil
}

// DiscoverMCUs scans all host serial ports and returns every responding Klipper MCU.
// If baudRates is empty, DefaultBaudRate (250000) is tried.
func DiscoverMCUs(ctx context.Context, baudRates ...int) ([]DiscoveredMCU, error) {
	if len(baudRates) == 0 {
		baudRates = []int{DefaultBaudRate}
	}
	ports, err := ListSerialPorts()
	if err != nil {
		return nil, err
	}
	var found []DiscoveredMCU
	for _, port := range ports {
		if ctx.Err() != nil {
			return found, ctx.Err()
		}
		for _, baud := range baudRates {
			if ctx.Err() != nil {
				return found, ctx.Err()
			}
			d, err := ProbeSerial(ctx, port, baud)
			if err == nil {
				found = append(found, d)
				break
			}
		}
	}
	return found, nil
}
