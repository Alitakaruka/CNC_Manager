package CNC

import (
	"CNCManager/src/CNC/CNCService"
	"bufio"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func startMockTCPDevice(t *testing.T, handler func(net.Conn)) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handler(conn)
		}
	}()

	return ln.Addr().String(), func() { _ = ln.Close() }
}

func drainCoreLogs(core *CNCCore) {
	isClose := core.IsClose
	go func() {
		for {
			select {
			case <-isClose:
				return
			case <-core.Logs:
			}
		}
	}()
}

func TestInitDeviceFastBannerMarlin(t *testing.T) {
	addr, stop := startMockTCPDevice(t, func(conn net.Conn) {
		defer conn.Close()
		_, _ = conn.Write([]byte("start\necho:Marlin 2.1.2\n"))
		reader := bufio.NewReader(conn)
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			if strings.HasPrefix(strings.TrimSpace(line), "M115") {
				_, _ = conn.Write([]byte("FIRMWARE_NAME:Marlin 2.1.2\nok\n"))
			} else {
				_, _ = conn.Write([]byte("ok\n"))
			}
		}
	})
	defer stop()

	core := NewCNCCore()
	core.SetDTO(CNCService.CNC_DTO{CNCName: "TestMarlin", ConnectionString: addr})
	drainCoreLogs(core)

	start := time.Now()
	if err := core.Connect(); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := core.InitDevice(); err != nil {
		t.Fatalf("InitDevice: %v", err)
	}
	elapsed := time.Since(start)
	defer core.CloseConnection("test done")

	if elapsed > 500*time.Millisecond {
		t.Fatalf("expected fast init (<500ms), took %v", elapsed)
	}

	// Ensure connection stays healthy past the old 100ms read deadline
	time.Sleep(250 * time.Millisecond)
	select {
	case <-core.IsClose:
		t.Fatalf("connection closed unexpectedly after InitDevice")
	default:
	}
}

func TestInitDeviceFastBannerAliPri(t *testing.T) {
	addr, stop := startMockTCPDevice(t, func(conn net.Conn) {
		defer conn.Close()
		// Send in separate chunks to test incremental buffering
		_, _ = conn.Write([]byte("Firmware:AliPri 1.1\r\n"))
		time.Sleep(20 * time.Millisecond)
		_, _ = conn.Write([]byte("M_Type:FDM 3D PRINTER\r\nM_Buff_Len:128\r\n"))

		reader := bufio.NewReader(conn)
		for {
			_, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte("ok\r\n"))
		}
	})
	defer stop()

	core := NewCNCCore()
	core.SetDTO(CNCService.CNC_DTO{CNCName: "TestAliPri", ConnectionString: addr})
	drainCoreLogs(core)

	start := time.Now()
	if err := core.Connect(); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := core.InitDevice(); err != nil {
		t.Fatalf("InitDevice: %v", err)
	}
	elapsed := time.Since(start)
	defer core.CloseConnection("test done")

	if elapsed > 500*time.Millisecond {
		t.Fatalf("expected fast AliPri init (<500ms), took %v", elapsed)
	}
}

func TestInitDeviceFastBannerKlipper(t *testing.T) {
	addr, stop := startMockTCPDevice(t, func(conn net.Conn) {
		defer conn.Close()
		_, _ = conn.Write([]byte(`{"jsonrpc":"2.0","method":"notify_status_update","params":[{"extruder":{"temperature":25.0}}]}`))
		buf := make([]byte, 256)
		for {
			if _, err := conn.Read(buf); err != nil {
				return
			}
		}
	})
	defer stop()

	core := NewCNCCore()
	core.SetDTO(CNCService.CNC_DTO{CNCName: "TestKlipper", ConnectionString: addr})
	drainCoreLogs(core)

	start := time.Now()
	if err := core.Connect(); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := core.InitDevice(); err != nil {
		t.Fatalf("InitDevice: %v", err)
	}
	elapsed := time.Since(start)
	defer core.CloseConnection("test done")

	if elapsed > 500*time.Millisecond {
		t.Fatalf("expected fast Klipper init (<500ms), took %v", elapsed)
	}
}

func TestInitDeviceSilentMarlinRespondsToProbe(t *testing.T) {
	addr, stop := startMockTCPDevice(t, func(conn net.Conn) {
		defer conn.Close()
		reader := bufio.NewReader(conn)
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			if strings.HasPrefix(strings.TrimSpace(line), "M115") {
				_, _ = conn.Write([]byte("FIRMWARE_NAME:Robin Marlin\nok\n"))
			} else {
				_, _ = conn.Write([]byte("ok\n"))
			}
		}
	})
	defer stop()

	core := NewCNCCore()
	core.SetDTO(CNCService.CNC_DTO{CNCName: "SilentRobin", ConnectionString: addr})
	drainCoreLogs(core)

	start := time.Now()
	if err := core.Connect(); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := core.InitDevice(); err != nil {
		t.Fatalf("InitDevice failed on silent device: %v", err)
	}
	elapsed := time.Since(start)
	defer core.CloseConnection("test done")

	if elapsed > 1500*time.Millisecond {
		t.Fatalf("expected probe-based init (<1.5s), took %v", elapsed)
	}
}

func TestInitDeviceFailsFastOnEOFAndCanReconnect(t *testing.T) {
	var attempt atomic.Int32
	addr, stop := startMockTCPDevice(t, func(conn net.Conn) {
		if attempt.Add(1) == 1 {
			_ = conn.Close()
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("start\n"))
		reader := bufio.NewReader(conn)
		for {
			if _, err := reader.ReadString('\n'); err != nil {
				return
			}
			_, _ = conn.Write([]byte("ok\n"))
		}
	})
	defer stop()

	core := NewCNCCore()
	core.SetDTO(CNCService.CNC_DTO{CNCName: "FlakyMarlin", ConnectionString: addr})
	drainCoreLogs(core)

	// 1st attempt: server closes immediately -> should fail fast
	start := time.Now()
	if err := core.Connect(); err != nil {
		t.Fatalf("connect 1: %v", err)
	}
	if err := core.InitDevice(); err == nil {
		t.Fatalf("expected InitDevice 1 to fail on EOF")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("expected fast EOF failure (<500ms), took %v", elapsed)
	}

	// 2nd attempt: reconnect should succeed and CloseConnection should work again
	if err := core.Connect(); err != nil {
		t.Fatalf("connect 2: %v", err)
	}
	drainCoreLogs(core)
	if err := core.InitDevice(); err != nil {
		t.Fatalf("InitDevice 2 failed: %v", err)
	}
	core.CloseConnection("reconnect test done")

	select {
	case <-core.IsClose:
	default:
		t.Fatalf("expected IsClose to be closed after second CloseConnection")
	}
}
