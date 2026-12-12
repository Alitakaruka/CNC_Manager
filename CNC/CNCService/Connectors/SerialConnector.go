package Connectors

import (
	"context"
	"math"
	"strconv"
	"time"

	Serial "go.bug.st/serial"
)

type SerialConnector struct {
	trackCloser
	serialPort Serial.Port
	PortName   string
	BaudRate   int
}

func NewSerialConnector(PortName string, BaudRate int) *SerialConnector {
	return &SerialConnector{PortName: PortName, BaudRate: BaudRate}
}

func round(f float64) float64 {
	return math.Floor(f + 0.5)
}

func (SC *SerialConnector) Connect() error {
	mode := Serial.Mode{
		BaudRate: SC.BaudRate,
		DataBits: 8,
		StopBits: Serial.OneStopBit,
		// :       1,
		Parity: Serial.NoParity,
	}

	// fmt.Printf("uint(round(float64(options.InterCharacterTimeout)/100.0) * 100): %v\n", uint(round(float64(options.InterCharacterTimeout)/100.0)*100))

	port, ex := Serial.Open(SC.PortName, &mode)
	if ex != nil {
		return ex
	}
	SC.serialPort = port

	SC.trackCloser.InitTracker(port)
	return nil
}

func (SC *SerialConnector) GetConnectionString() string {
	return SC.PortName + ":" + strconv.Itoa(SC.BaudRate)
}

func (SC *SerialConnector) Reconnect() error {
	if SC.ReadWriteCloser != nil {
		SC.Close()
	}

	ex := SC.Connect()
	if ex != nil {
		return ex
	}
	return nil
}

func (SC *SerialConnector) ReadWithContext(ctx context.Context) []byte {
	SC.serialPort.SetReadTimeout(time.Millisecond * 100)
	result := make([]byte, 0, 1024)
	buf := make([]byte, 128)

	for {
		select {
		case <-ctx.Done():
			SC.serialPort.SetReadTimeout(Serial.NoTimeout)
			return result
		default:
			n, _ := SC.serialPort.Read(buf)
			if n > 0 {
				result = append(result, buf[:n]...)
			}
		}
	}
}
