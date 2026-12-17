package Connectors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type IPConnector struct {
	trackCloser
	conn   net.Conn
	Adress string
	Port   string
}

func (C *IPConnector) Write(p []byte) (int, error) {
	if C.conn == nil {
		return C.trackCloser.Write(p)
	}

	C.Wmu.Lock()
	defer C.Wmu.Unlock()

	if err := C.conn.SetWriteDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return 0, err
	}
	defer C.conn.SetWriteDeadline(time.Time{})

	total := 0
	for total < len(p) {
		n, err := C.conn.Write(p[total:])
		total += n
		if err != nil {
			log.Printf("[IP-WRITE] error writing %d bytes: %v", len(p), err)
			return total, err
		}
		if n == 0 {
			return total, io.ErrNoProgress
		}
	}

	return total, nil
}

type WSReadWriteCloser struct {
	conn   *websocket.Conn
	reader io.Reader
}

func (w *WSReadWriteCloser) Read(p []byte) (int, error) {
	for {
		if w.reader == nil {
			_, r, err := w.conn.NextReader()
			if err != nil {
				return 0, err
			}
			w.reader = r
		}

		n, err := w.reader.Read(p)

		if err == io.EOF {
			w.reader = nil
			if n > 0 {
				return n, nil
			}
			continue
		}

		return n, err
	}
}

func (w *WSReadWriteCloser) Write(p []byte) (int, error) {

	err := w.conn.WriteMessage(websocket.BinaryMessage, p)
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

func (w *WSReadWriteCloser) Close() error {
	return w.conn.Close()
}

func NewIpConnector(Adress, port string) *IPConnector {
	return &IPConnector{Adress: Adress, Port: port}
}

func (SC *IPConnector) Connect() error {
	fmt.Printf("SC.Adress: %v\n", SC.Adress)
	fmt.Printf("SC.Port: %v\n", SC.Port)

	if strings.TrimSpace(SC.Adress) == "" {
		return errors.New("empty adress")
	}

	if strings.Contains(SC.Adress, "ws:") {
		return SC.ConnectWS()
	}
	ctx, cancale := context.WithTimeout(context.Background(), time.Second*5)
	defer cancale()
	dialer := net.Dialer{
		KeepAliveConfig: net.KeepAliveConfig{
			Enable:   true,
			Idle:     30 * time.Second,
			Interval: 15 * time.Second,
			Count:    12,
		},
	}
	adr := SC.Adress + ":" + SC.Port
	conn, err := dialer.DialContext(ctx, "tcp", adr)
	if err != nil {
		return err
	}
	if tcpConn, ok := conn.(*net.TCPConn); ok {
		_ = tcpConn.SetNoDelay(true)
	}
	SC.conn = conn
	fmt.Printf("conn: %v\n", conn)
	SC.trackCloser.InitTracker(conn)
	return nil
}

func (SC *IPConnector) ConnectWS() error {

	fmt.Printf("SC.Port: %v\n", SC.Port)
	fmt.Printf("SC.Adress: %v\n", SC.Adress)
	conn, _, err := websocket.DefaultDialer.Dial(
		SC.Adress,
		http.Header{},
	)

	if err != nil {
		return (err)
	}

	wsRwCloser := &WSReadWriteCloser{conn: conn}
	SC.InitTracker(wsRwCloser)
	return nil
}

func (SC *IPConnector) GetConnectionString() string {
	return SC.Adress + ":" + SC.Port
}
func (SC *IPConnector) Reconnect() error {
	if SC.ReadWriteCloser != nil {
		SC.Close()
	}
	ex := SC.Connect()
	if ex != nil {
		return ex
	}
	return nil
}
func (SC *IPConnector) ReadWithContext(ctx context.Context) []byte {
	result := make([]byte, 0, 1024)
	if SC.conn == nil {
		return result
	}
	buf := make([]byte, 128)
	for {
		SC.conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		select {
		case <-ctx.Done():
			SC.conn.SetReadDeadline(time.Time{})
			return result
		default:
			n, _ := SC.conn.Read(buf)
			if n > 0 {
				result = append(result, buf[:n]...)
			}
		}
	}
}
