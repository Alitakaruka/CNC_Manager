package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestVirtualPrintersProtocolsAndStats(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	metrics := NewMetrics()

	marlinPrinter := NewVirtualPrinter(PrinterConfig{
		ID:              "test-marlin",
		Name:            "Mock-Marlin-001",
		Host:            "127.0.0.1",
		Port:            19101,
		Profile:         FirmwareMarlin,
		TelemetryPeriod: 80 * time.Millisecond,
		SimulateJobs:    true,
		EmitLogs:        true,
	}, metrics)
	if err := marlinPrinter.Start(ctx); err != nil {
		t.Fatalf("start marlin printer: %v", err)
	}

	aliPriPrinter := NewVirtualPrinter(PrinterConfig{
		ID:              "test-alipri",
		Name:            "Mock-AliPri-001",
		Host:            "127.0.0.1",
		Port:            19102,
		Profile:         FirmwareAliPri,
		TelemetryPeriod: 80 * time.Millisecond,
		SimulateJobs:    true,
		EmitLogs:        true,
	}, metrics)
	if err := aliPriPrinter.Start(ctx); err != nil {
		t.Fatalf("start alipri printer: %v", err)
	}

	// Verify Marlin TCP handshake & command response
	mConn, err := net.DialTimeout("tcp", marlinPrinter.Address(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial marlin: %v", err)
	}
	defer mConn.Close()
	_ = mConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	mReader := bufio.NewReader(mConn)
	firstLine, err := mReader.ReadString('\n')
	if err != nil || strings.TrimSpace(firstLine) != "start" {
		t.Fatalf("unexpected marlin banner first line: %q (err=%v)", firstLine, err)
	}
	if strings.HasSuffix(firstLine, "\r\n") {
		t.Fatalf("marlin banner must use LF, not CRLF")
	}
	if _, err := mConn.Write([]byte("M105\n")); err != nil {
		t.Fatalf("write M105: %v", err)
	}
	foundTemp := false
	for i := 0; i < 10; i++ {
		line, err := mReader.ReadString('\n')
		if err != nil {
			t.Fatalf("read marlin response: %v", err)
		}
		if strings.Contains(line, "T:") && strings.Contains(line, "B:") {
			foundTemp = true
			break
		}
	}
	if !foundTemp {
		t.Fatalf("expected Marlin temperature response")
	}

	// Verify AliPri TCP handshake (CRLF) & ACK
	aConn, err := net.DialTimeout("tcp", aliPriPrinter.Address(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial alipri: %v", err)
	}
	defer aConn.Close()
	_ = aConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	aReader := bufio.NewReader(aConn)
	aLine, err := aReader.ReadString('\n')
	if err != nil || !strings.HasSuffix(aLine, "\r\n") || !strings.Contains(aLine, "Firmware:AliPri") {
		t.Fatalf("unexpected alipri banner line: %q (err=%v)", aLine, err)
	}
	if _, err := aConn.Write([]byte("G28\r\n")); err != nil {
		t.Fatalf("write G28: %v", err)
	}

	time.Sleep(150 * time.Millisecond)

	// Verify HTTP stats endpoint
	printers := []*VirtualPrinter{marlinPrinter, aliPriPrinter}
	srv := startStatsHTTPServer("127.0.0.1:19099", metrics, func() []*VirtualPrinter { return printers })
	defer srv.Close()

	time.Sleep(50 * time.Millisecond)
	resp, err := http.Get("http://127.0.0.1:19099/stats")
	if err != nil {
		t.Fatalf("GET /stats: %v", err)
	}
	defer resp.Body.Close()

	var snap StatsSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		t.Fatalf("decode /stats JSON: %v", err)
	}

	if snap.TotalPrinters != 2 {
		t.Fatalf("expected 2 total printers, got %d", snap.TotalPrinters)
	}
	if snap.ActiveTCPConns != 2 {
		t.Fatalf("expected 2 active TCP conns, got %d", snap.ActiveTCPConns)
	}
	if snap.TxMessages == 0 || snap.RxMessages == 0 {
		t.Fatalf("expected non-zero TX/RX messages, got tx=%d rx=%d", snap.TxMessages, snap.RxMessages)
	}
}

func TestManagerDriverCleanupRemovesDevicesAndArtifacts(t *testing.T) {
	var mu sync.Mutex
	devices := map[string]managerMachineDTO{}
	deleted := map[string]bool{}
	upgrader := websocket.Upgrader{}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var env wsEnvelope
			if err := json.Unmarshal(raw, &env); err != nil {
				continue
			}

			switch env.Type {
			case "addDevice":
				var req struct {
					CNCName          string `json:"CNCName"`
					ConnectionString string `json:"connectionString"`
				}
				_ = json.Unmarshal(env.Data, &req)
				key := "key-" + req.CNCName
				mu.Lock()
				devices[key] = managerMachineDTO{
					CNCName:          req.CNCName,
					UniqueKey:        key,
					ConnectionString: req.ConnectionString,
				}
				mu.Unlock()
			case "GetMachines":
				mu.Lock()
				items := make([]string, 0, len(devices))
				for _, d := range devices {
					b, _ := json.Marshal(d)
					items = append(items, string(b))
				}
				mu.Unlock()
				payload, _ := json.Marshal(map[string]any{"type": "printers", "data": items})
				_ = conn.WriteMessage(websocket.TextMessage, payload)
			case "connect":
				var req struct {
					UniqueKey string `json:"uniqueKey"`
				}
				_ = json.Unmarshal(env.Data, &req)
				mu.Lock()
				if d, ok := devices[req.UniqueKey]; ok {
					d.Flags.Connected = true
					devices[req.UniqueKey] = d
				}
				mu.Unlock()
			case "deleteDevice":
				var req struct {
					UniqueKey string `json:"uniqueKey"`
				}
				_ = json.Unmarshal(env.Data, &req)
				mu.Lock()
				delete(devices, req.UniqueKey)
				deleted[req.UniqueKey] = true
				mu.Unlock()
			}

			ack, _ := json.Marshal(map[string]any{
				"type":  "ack",
				"reqId": env.ReqId,
				"data":  map[string]bool{"ok": true},
			})
			_ = conn.WriteMessage(websocket.TextMessage, ack)
		}
	}))
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	metrics := NewMetrics()

	runCtx, runCancel := context.WithCancel(context.Background())
	printers := []*VirtualPrinter{
		NewVirtualPrinter(PrinterConfig{
			ID:      "c-1",
			Name:    "Mock-Marlin-001",
			Host:    "127.0.0.1",
			Port:    19301,
			Profile: FirmwareMarlin,
		}, metrics),
		NewVirtualPrinter(PrinterConfig{
			ID:      "c-2",
			Name:    "Mock-AliPri-002",
			Host:    "127.0.0.1",
			Port:    19302,
			Profile: FirmwareAliPri,
		}, metrics),
	}

	driver := NewManagerDriver(wsURL, metrics)
	if err := driver.Connect(runCtx); err != nil {
		t.Fatalf("driver connect: %v", err)
	}
	defer driver.Close()

	if err := driver.ProvisionAndConnect(runCtx, printers, 2); err != nil {
		t.Fatalf("provision: %v", err)
	}

	// Simulate manager-created local artifacts (.log, Data/Files/<key>, Data/Reports/<key>)
	tmpDir := t.TempDir()
	for _, p := range printers {
		key := "key-" + p.Name()
		_ = os.WriteFile(filepath.Join(tmpDir, p.Name()+".log"), []byte("log"), 0644)
		_ = os.MkdirAll(filepath.Join(tmpDir, "Data", "Files", key), 0755)
		_ = os.WriteFile(filepath.Join(tmpDir, "Data", "Files", key, "test.gcode"), []byte("G28"), 0644)
		_ = os.MkdirAll(filepath.Join(tmpDir, "Data", "Reports"), 0755)
		_ = os.WriteFile(filepath.Join(tmpDir, "Data", "Reports", key), []byte("{}"), 0644)
	}
	// Create a non-mock file that must NOT be deleted
	realLog := filepath.Join(tmpDir, "RealPrinter.log")
	_ = os.WriteFile(realLog, []byte("keep"), 0644)

	// Cancel runCtx (simulating Ctrl+C / -duration) BEFORE running Cleanup
	runCancel()
	driver.Cleanup(printers, tmpDir)

	mu.Lock()
	remaining := len(devices)
	delCount := len(deleted)
	mu.Unlock()
	if remaining != 0 || delCount != 2 {
		t.Fatalf("expected all 2 mock devices deleted, remaining=%d deleted=%d", remaining, delCount)
	}

	for _, p := range printers {
		key := "key-" + p.Name()
		for _, path := range []string{
			filepath.Join(tmpDir, p.Name()+".log"),
			filepath.Join(tmpDir, "Data", "Files", key),
			filepath.Join(tmpDir, "Data", "Reports", key),
		} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("expected artifact %s to be deleted", path)
			}
		}
	}
	if _, err := os.Stat(realLog); err != nil {
		t.Fatalf("real printer log should not be deleted: %v", err)
	}
}

func TestStartPrintersSkipsBusyPorts(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Occupy one port in the middle of the range
	blocker, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen blocker: %v", err)
	}
	defer blocker.Close()

	blockedPort := blocker.Addr().(*net.TCPAddr).Port
	basePort := blockedPort - 1
	if basePort < 1024 {
		basePort = blockedPort
	}

	metrics := NewMetrics()
	printers, _, _, skipped, err := startPrinters(
		ctx, 3, "127.0.0.1", basePort, "mixed",
		time.Second, false, false, 0, 0, metrics,
	)
	if err != nil {
		t.Fatalf("startPrinters failed: %v", err)
	}
	if len(printers) != 3 {
		t.Fatalf("expected 3 printers, got %d", len(printers))
	}

	foundSkipped := false
	for _, p := range skipped {
		if p == blockedPort {
			foundSkipped = true
			break
		}
	}
	if !foundSkipped {
		t.Fatalf("expected blocked port %d to be skipped, got skipped=%v", blockedPort, skipped)
	}
}
