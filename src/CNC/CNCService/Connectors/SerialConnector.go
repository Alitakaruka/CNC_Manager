package Connectors

import (
	"context"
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

func (sc *SerialConnector) ReadWithContext(ctx context.Context) []byte {
	sc.serialPort.SetReadTimeout(100 * time.Millisecond)
	result := make([]byte, 0, 1024)
	buf := make([]byte, 128)

	for {
		select {
		case <-ctx.Done():
			sc.serialPort.SetReadTimeout(serial.NoTimeout)
			return result
		default:
			n, _ := sc.serialPort.Read(buf)
			if n > 0 {
				result = append(result, buf[:n]...)
			}
		}
	}
}
