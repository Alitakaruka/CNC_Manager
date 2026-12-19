package Connectors

import (
	"context"
	"errors"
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
	conn    net.Conn
	wsConn  *WSReadWriteCloser
	Address string
	Port    string
}

func (c *IPConnector) Write(p []byte) (int, error) {
	if c.conn == nil {
		return c.trackCloser.Write(p)
	}

	c.Wmu.Lock()
	defer c.Wmu.Unlock()

	if err := c.conn.SetWriteDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return 0, err
	}
	defer c.conn.SetWriteDeadline(time.Time{})

	total := 0
	for total < len(p) {
		n, err := c.conn.Write(p[total:])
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
	if err := w.conn.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (w *WSReadWriteCloser) Close() error {
	return w.conn.Close()
}

func NewIpConnector(address, port string) *IPConnector {
	return &IPConnector{Address: address, Port: port}
}

func (c *IPConnector) Connect() error {
	if strings.TrimSpace(c.Address) == "" {
		return errors.New("empty address")
	}

	if strings.Contains(c.Address, "ws:") || strings.Contains(c.Address, "wss:") {
		return c.ConnectWS()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	dialer := net.Dialer{
		KeepAliveConfig: net.KeepAliveConfig{
			Enable:   true,
			Idle:     30 * time.Second,
			Interval: 15 * time.Second,
			Count:    12,
		},
	}

	addr := c.Address + ":" + c.Port
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	if tcpConn, ok := conn.(*net.TCPConn); ok {
		_ = tcpConn.SetNoDelay(true)
	}
	c.wsConn = nil
	c.conn = conn
	c.trackCloser.InitTracker(conn)
	return nil
}

func (c *IPConnector) ConnectWS() error {
	conn, _, err := websocket.DefaultDialer.Dial(c.Address, http.Header{})
	if err != nil {
		return err
	}

	wsRwCloser := &WSReadWriteCloser{conn: conn}
	c.conn = nil
	c.wsConn = wsRwCloser
	c.InitTracker(wsRwCloser)
	return nil
}

func (c *IPConnector) GetConnectionString() string {
	return c.Address + ":" + c.Port
}

func (c *IPConnector) Reconnect() error {
	if c.ReadWriteCloser != nil {
		c.Close()
	}
	return c.Connect()
}

const initReadPollInterval = 50 * time.Millisecond

func (c *IPConnector) ReadWithContext(ctx context.Context, onData func([]byte) bool) error {
	if c.conn == nil && c.wsConn == nil {
		return errors.New("connection is not established")
	}

	buf := make([]byte, 1024)

	if c.conn == nil {
		if deadline, ok := ctx.Deadline(); ok {
			_ = c.wsConn.conn.SetReadDeadline(deadline)
		}
		defer c.wsConn.conn.SetReadDeadline(time.Time{})

		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			n, err := c.wsConn.Read(buf)
			if n > 0 && onData != nil && onData(buf[:n]) {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}

	defer c.conn.SetReadDeadline(time.Time{})
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		deadline := time.Now().Add(initReadPollInterval)
		if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
			deadline = ctxDeadline
		}
		if err := c.conn.SetReadDeadline(deadline); err != nil {
			return err
		}

		n, err := c.conn.Read(buf)
		if n > 0 && onData != nil && onData(buf[:n]) {
			return nil
		}
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				continue
			}
			return err
		}
	}
}
