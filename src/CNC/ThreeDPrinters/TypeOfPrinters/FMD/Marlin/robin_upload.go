package Marlin

import (
	"CNCManager/src/CNC/CNCService"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"time"
)

const (
	robinHTTPPort         = "80"
	robinHTTPDialTimeout  = 5 * time.Second
	robinHTTPWriteTimeout = 30 * time.Second
	robinHTTPReadTimeout  = 30 * time.Second
	robinHTTPChunkSize    = 4096
)

var errRobinHTTPConnect = errors.New("failed to connect to MKS Robin HTTP port 80")

// extractHTTPHost returns the IP/hostname from CNC_DTO.ConnectionString if it is
// a TCP/IP connection (not Serial and not WebSocket), otherwise "".
func extractHTTPHost(connStr string) string {
	s := strings.TrimSpace(connStr)
	if s == "" {
		return ""
	}
	upper := strings.ToUpper(s)
	if strings.HasPrefix(upper, "COM") ||
		strings.HasPrefix(upper, "/DEV/TTY") ||
		strings.HasPrefix(upper, "/DEV/SERIAL/") ||
		strings.HasPrefix(upper, "WS://") ||
		strings.HasPrefix(upper, "WSS://") {
		return ""
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		return strings.TrimSpace(host)
	}
	if idx := strings.IndexByte(s, ':'); idx > 0 {
		return strings.TrimSpace(s[:idx])
	}
	return s
}

// uploadToRobinHTTP uploads a G-code payload to an MKS Robin WiFi module over its
// native high-speed HTTP endpoint (POST /upload?X-Filename=<name> on port 80).
// Raw TCP framing is used intentionally because MKS WiFi firmware parses HTTP
// headers case-sensitively ("Content-Length", "Content-Type") and does not
// support chunked transfer encoding.
func (m *MarlinDevice) uploadToRobinHTTP(task *CNCService.Task, host, fileName string, payload []byte) error {
	return m.uploadToRobinHTTPAddr(task, net.JoinHostPort(host, robinHTTPPort), host, fileName, payload)
}

func (m *MarlinDevice) uploadToRobinHTTPAddr(task *CNCService.Task, addr, hostHeader, fileName string, payload []byte) error {
	m.mut.Lock()
	m.sdUploading = true
	m.sdPrinting = false
	m.sdDone = false
	m.sdSeenActive = false
	m.sdProgress = 0
	m.sdError = ""
	m.mut.Unlock()

	defer func() {
		m.mut.Lock()
		m.sdUploading = false
		m.mut.Unlock()
	}()

	conn, err := net.DialTimeout("tcp", addr, robinHTTPDialTimeout)
	if err != nil {
		return fmt.Errorf("%w (%s): %v", errRobinHTTPConnect, addr, err)
	}
	defer conn.Close()

	if tcpConn, ok := conn.(*net.TCPConn); ok {
		_ = tcpConn.SetNoDelay(true)
	}

	total := len(payload)
	started := time.Now()
	log.Printf("[Marlin/Robin] Fast HTTP upload started: %s (%d bytes) -> http://%s/upload?X-Filename=%s",
		fileName, total, addr, fileName)
	m.writeLog(CNCService.LogLevelInformation, fmt.Sprintf("Fast upload to Robin SD (%s, %.1f KB)...", fileName, float64(total)/1024.0))

	header := fmt.Sprintf(
		"POST /upload?X-Filename=%s HTTP/1.1\r\n"+
			"Host: %s\r\n"+
			"Content-Type: application/octet-stream\r\n"+
			"Content-Length: %d\r\n"+
			"Connection: close\r\n"+
			"\r\n",
		fileName, hostHeader, total,
	)

	if err := conn.SetWriteDeadline(time.Now().Add(robinHTTPWriteTimeout)); err != nil {
		return err
	}
	if _, err := conn.Write([]byte(header)); err != nil {
		return fmt.Errorf("robin HTTP header write failed: %w", err)
	}

	sent := 0
	for sent < total {
		task.Wait()
		if task.IsCancel() {
			log.Printf("[Marlin/Robin] Fast HTTP upload cancelled at %d/%d bytes", sent, total)
			m.writeLog(CNCService.LogLevelWarning, "SD upload cancelled")
			return nil
		}

		end := sent + robinHTTPChunkSize
		if end > total {
			end = total
		}
		if err := conn.SetWriteDeadline(time.Now().Add(robinHTTPWriteTimeout)); err != nil {
			return err
		}
		n, err := conn.Write(payload[sent:end])
		sent += n
		if err != nil {
			return fmt.Errorf("robin HTTP body write failed at %d/%d bytes: %w", sent, total, err)
		}

		p := float32(sent) / float32(total) * 100.0
		if p > 99.0 {
			// Reserve 100% until printer confirms {"err":0} after SD flush.
			p = 99.0
		}
		task.SetProgress(p)
	}

	if err := conn.SetReadDeadline(time.Now().Add(robinHTTPReadTimeout)); err != nil {
		return err
	}
	respBytes, err := io.ReadAll(io.LimitReader(conn, 8192))
	if err != nil && len(respBytes) == 0 {
		return fmt.Errorf("robin HTTP response read failed: %w", err)
	}

	if err := validateRobinUploadResponse(respBytes); err != nil {
		return err
	}

	task.SetProgress(100.0)
	dur := time.Since(started)
	speedKBs := 0.0
	if dur.Seconds() > 0 {
		speedKBs = float64(total) / 1024.0 / dur.Seconds()
	}
	log.Printf("[Marlin/Robin] Fast HTTP upload finished: %s (%d bytes in %v, %.1f KB/s)",
		fileName, total, dur.Round(time.Millisecond), speedKBs)
	m.writeLog(CNCService.LogLevelSuccess, fmt.Sprintf("Fast upload complete (%s, %.1f KB/s), starting print", fileName, speedKBs))
	return nil
}

func validateRobinUploadResponse(raw []byte) error {
	if len(raw) == 0 {
		return errors.New("empty HTTP response from MKS Robin")
	}

	headerPart, bodyPart, hasSep := bytes.Cut(raw, []byte("\r\n\r\n"))
	if !hasSep {
		headerPart, bodyPart, _ = bytes.Cut(raw, []byte("\n\n"))
	}

	statusLine := strings.TrimSpace(string(bytes.SplitN(headerPart, []byte("\n"), 2)[0]))
	if !strings.Contains(statusLine, " 200") {
		return fmt.Errorf("robin HTTP upload failed: %s (%s)", statusLine, strings.TrimSpace(string(bodyPart)))
	}

	body := bytes.TrimSpace(bodyPart)
	if len(body) > 0 && body[0] == '{' {
		var parsed struct {
			Err int `json:"err"`
		}
		if err := json.Unmarshal(body, &parsed); err == nil && parsed.Err != 0 {
			return fmt.Errorf("robin HTTP upload returned err=%d (%s)", parsed.Err, string(body))
		}
	}
	return nil
}
