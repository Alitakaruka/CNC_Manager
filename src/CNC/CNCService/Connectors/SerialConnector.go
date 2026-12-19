package Connectors

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	serial "go.bug.st/serial"
)

type SerialConnector struct {
	trackCloser
	serialPort serial.Port
	PortName   string
	BaudRate   int
}

func NewSerialConnector(portName string, baudRate int) *SerialConnector {
	return &SerialConnector{PortName: portName, BaudRate: baudRate}
}

func (sc *SerialConnector) Connect() error {
	fmt.Printf("sc.PortName: %v\n", sc.PortName)
	fmt.Printf("sc.BaudRate: %v\n", sc.BaudRate)
	mode := serial.Mode{
		BaudRate: sc.BaudRate,
		DataBits: 8,
		StopBits: serial.OneStopBit,
		Parity:   serial.NoParity,
	}

	port, err := serial.Open(sc.PortName, &mode)
	if err != nil {
		return err
	}
	sc.serialPort = port
	sc.trackCloser.InitTracker(port)
	return nil
}

func (sc *SerialConnector) GetConnectionString() string {
	return sc.PortName + ":" + strconv.Itoa(sc.BaudRate)
}

func (sc *SerialConnector) Reconnect() error {
	if sc.ReadWriteCloser != nil {
		sc.Close()
	}
	return sc.Connect()
}

func (sc *SerialConnector) ReadWithContext(ctx context.Context, onData func([]byte) bool) error {
	if sc.serialPort == nil {
		return errors.New("serial port is not connected")
	}

	if err := sc.serialPort.SetReadTimeout(50 * time.Millisecond); err != nil {
		return err
	}
	defer sc.serialPort.SetReadTimeout(serial.NoTimeout)

	buf := make([]byte, 1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		n, err := sc.serialPort.Read(buf)
		if n > 0 && onData != nil && onData(buf[:n]) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
