package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	count := flag.Int("count", 10, "Number of virtual printers to spawn")
	host := flag.String("host", "127.0.0.1", "Bind host for virtual printer TCP listeners")
	basePort := flag.Int("base-port", 9100, "Starting TCP port (printers use base-port .. base-port+count-1)")
	profile := flag.String("profile", "mixed", "Firmware profile: mixed, marlin, alipri, klipper")
	interval := flag.Duration("interval", time.Second, "Telemetry push interval per virtual printer")
	simulateJobs := flag.Bool("simulate-jobs", true, "Simulate active printing jobs (temps, motion, progress)")
	emitLogs := flag.Bool("emit-logs", true, "Emit periodic printer log messages")
	churn := flag.Duration("churn", 0, "Optional random disconnect interval per printer (e.g. 45s; 0 = disabled)")
	cmdDelay := flag.Duration("cmd-delay", 0, "Simulated per-command processing delay (e.g. 5ms)")

	managerWS := flag.String("manager-ws", "", "Optional CNC_Manager WebSocket URL to auto-register & connect printers (e.g. ws://127.0.0.1:8080/ws)")
	concurrency := flag.Int("concurrency", 10, "Max concurrent connect requests when using -manager-ws")
	gcodeInterval := flag.Duration("gcode-interval", 0, "Optional interval to send random G-code commands through CNC_Manager (e.g. 200ms)")
	cleanup := flag.Bool("cleanup", true, "Delete registered mock devices and local mock artifacts from CNC_Manager on exit")
	managerDir := flag.String("manager-dir", ".", "Path to CNC_Manager working directory for cleaning mock *.log and Data artifacts on exit (empty to skip)")

	statsAddr := flag.String("stats-addr", ":9099", "HTTP address for live stats dashboard & /stats JSON (empty to disable)")
	statsInterval := flag.Duration("stats-interval", 5*time.Second, "Console statistics print interval")
	duration := flag.Duration("duration", 0, "Optional test duration before automatic exit (e.g. 60s; 0 = run until Ctrl+C)")
	reportPath := flag.String("report", "", "Optional file path to save final JSON statistics report on exit")
	flag.Parse()

	if *count <= 0 {
		fmt.Fprintln(os.Stderr, "count must be > 0")
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *duration)
		defer cancel()
	}

	metrics := NewMetrics()
	printers, firstPort, lastPort, skippedPorts, err := startPrinters(
		ctx, *count, *host, *basePort, *profile,
		*interval, *simulateJobs, *emitLogs, *churn, *cmdDelay,
		metrics,
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}

	if len(skippedPorts) > 0 {
		fmt.Printf("Skipped %d busy port(s): %v\n", len(skippedPorts), skippedPorts)
	}
	if *basePort == 0 {
		fmt.Printf(
			"Started %d virtual printers (%s) on %s (ephemeral ports, telemetry=%s, simulate-jobs=%v)\n",
			len(printers), *profile, *host, *interval, *simulateJobs,
		)
	} else {
		fmt.Printf(
			"Started %d virtual printers (%s) on %s:%d..%d (telemetry=%s, simulate-jobs=%v)\n",
			len(printers), *profile, *host, firstPort, lastPort, *interval, *simulateJobs,
		)
	}

	var statsSrvClose func()
	if strings.TrimSpace(*statsAddr) != "" {
		srv := startStatsHTTPServer(*statsAddr, metrics, func() []*VirtualPrinter { return printers })
		statsSrvClose = func() {
			shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutCtx)
		}
		displayAddr := *statsAddr
		if strings.HasPrefix(displayAddr, ":") {
			displayAddr = "localhost" + displayAddr
		}
		fmt.Printf("Live stats UI: http://%s  |  JSON: http://%s/stats\n", displayAddr, displayAddr)
	}

	var driver *ManagerDriver
	if strings.TrimSpace(*managerWS) != "" {
		driver = NewManagerDriver(*managerWS, metrics)
		if err := driver.Connect(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "[driver] failed to connect to CNC_Manager: %v\n", err)
			os.Exit(1)
		}
		go func() {
			if err := driver.ProvisionAndConnect(ctx, printers, *concurrency); err != nil && ctx.Err() == nil {
				fmt.Fprintf(os.Stderr, "[driver] provision error: %v\n", err)
			}
			if *gcodeInterval > 0 {
				driver.StartGcodeLoad(ctx, *gcodeInterval)
			}
		}()
	}

	// Periodic console stats output
	if *statsInterval > 0 {
		go func() {
			ticker := time.NewTicker(*statsInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					snap := metrics.Snapshot(printers, false)
					metrics.PrintConsoleLine(snap)
				}
			}
		}()
	}

	<-ctx.Done()
	fmt.Println("\nShutting down mock farm...")

	if driver != nil {
		if *cleanup {
			driver.Cleanup(printers, strings.TrimSpace(*managerDir))
		}
		driver.Close()
	} else if *cleanup && strings.TrimSpace(*managerDir) != "" {
		removed := cleanupLocalManagerArtifacts(strings.TrimSpace(*managerDir), printers, nil)
		if removed > 0 {
			fmt.Printf("Removed %d local mock log artifacts in %s\n", removed, strings.TrimSpace(*managerDir))
		}
	}
	if statsSrvClose != nil {
		statsSrvClose()
	}

	finalSnap := metrics.Snapshot(printers, true)
	printFinalSummary(finalSnap)

	if strings.TrimSpace(*reportPath) != "" {
		if err := metrics.WriteJSONReport(*reportPath, finalSnap); err != nil {
			fmt.Fprintf(os.Stderr, "failed to write JSON report to %s: %v\n", *reportPath, err)
			os.Exit(1)
		}
		fmt.Printf("Saved JSON report to %s\n", *reportPath)
	}
}

func startPrinters(
	ctx context.Context,
	count int,
	host string,
	basePort int,
	profile string,
	interval time.Duration,
	simulateJobs bool,
	emitLogs bool,
	churn time.Duration,
	cmdDelay time.Duration,
	metrics *Metrics,
) ([]*VirtualPrinter, int, int, []int, error) {
	if basePort < 0 || basePort > 65535 {
		return nil, 0, 0, nil, fmt.Errorf("invalid base-port: %d", basePort)
	}

	printers := make([]*VirtualPrinter, 0, count)
	var skippedPorts []int
	nextPort := basePort
	firstPort := 0
	lastPort := 0

	for i := 0; i < count; i++ {
		fw := pickFirmware(profile, i)
		for {
			if basePort > 0 && nextPort > 65535 {
				return nil, 0, 0, skippedPorts, fmt.Errorf("failed to start virtual printer %d: no free TCP ports left above %d", i+1, basePort)
			}

			port := 0
			if basePort > 0 {
				port = nextPort
				nextPort++
			}

			cfg := PrinterConfig{
				ID:              fmt.Sprintf("mock-%04d", i+1),
				Name:            fmt.Sprintf("Mock-%s-%03d", fw, i+1),
				Host:            host,
				Port:            port,
				Profile:         fw,
				TelemetryPeriod: interval,
				SimulateJobs:    simulateJobs,
				EmitLogs:        emitLogs,
				ChurnInterval:   churn,
				CommandDelay:    cmdDelay,
			}
			printer := NewVirtualPrinter(cfg, metrics)
			err := printer.Start(ctx)
			if err != nil {
				if basePort > 0 && errors.Is(err, syscall.EADDRINUSE) {
					skippedPorts = append(skippedPorts, port)
					continue
				}
				return nil, 0, 0, skippedPorts, fmt.Errorf("failed to start virtual printer %d: %w", i+1, err)
			}

			if firstPort == 0 {
				firstPort = port
			}
			lastPort = port
			printers = append(printers, printer)
			break
		}
	}

	return printers, firstPort, lastPort, skippedPorts, nil
}

func pickFirmware(profile string, idx int) FirmwareProfile {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "marlin":
		return FirmwareMarlin
	case "alipri":
		return FirmwareAliPri
	case "klipper":
		return FirmwareKlipper
	default:
		// Mixed default: alternates Marlin & AliPri (plus Klipper every 5th)
		switch idx % 5 {
		case 0, 2:
			return FirmwareMarlin
		case 1, 3:
			return FirmwareAliPri
		default:
			return FirmwareKlipper
		}
	}
}

func printFinalSummary(snap StatsSnapshot) {
	fmt.Println("==================== LOAD TEST SUMMARY ====================")
	fmt.Printf("Uptime:          %.1fs\n", snap.UptimeSec)
	fmt.Printf("Printers:        %d (firmware: %v)\n", snap.TotalPrinters, snap.FirmwareCounts)
	fmt.Printf("TCP Accepts:     %d (disconnects: %d, errors: %d)\n", snap.TotalAccepts, snap.Disconnects, snap.TCPErrors)
	fmt.Printf("TX Total:        %d msgs (%.2f MB)\n", snap.TxMessages, float64(snap.TxBytes)/(1024*1024))
	fmt.Printf("RX Total:        %d msgs (%.2f MB)\n", snap.RxMessages, float64(snap.RxBytes)/(1024*1024))
	fmt.Printf("Cmd Latency:     avg=%.2fms p50=%.2fms p95=%.2fms p99=%.2fms max=%.2fms\n",
		snap.CmdLatency.AvgMs, snap.CmdLatency.P50Ms, snap.CmdLatency.P95Ms, snap.CmdLatency.P99Ms, snap.CmdLatency.MaxMs)
	if snap.WSRequestsSent > 0 || snap.WSBroadcasts > 0 {
		fmt.Printf("WS RPC:          sent=%d errors=%d avg=%.2fms p95=%.2fms p99=%.2fms max=%.2fms\n",
			snap.WSRequestsSent, snap.WSRequestErrors,
			snap.WSRPCLatency.AvgMs, snap.WSRPCLatency.P95Ms, snap.WSRPCLatency.P99Ms, snap.WSRPCLatency.MaxMs)
		fmt.Printf("WS Broadcasts:   total=%d (printers=%d, logs=%d)\n",
			snap.WSBroadcasts, snap.WSPrintersMsg, snap.WSLogMsg)
	}
	fmt.Printf("Mock Resources:  goroutines=%d heap=%.2f MB\n", snap.Goroutines, snap.HeapAllocMB)
	fmt.Println("===========================================================")
}
