package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	klipper "CNCManager/src/cmd/test/Kllipper"
)

func main() {
	port := flag.String("port", "/dev/ttyACM0", "Serial port path (or 'auto' to discover)")
	baud := flag.Int("baud", klipper.DefaultBaudRate, "Serial baud rate")
	dumpDict := flag.String("dump-dict", "", "Optional path to save pretty-printed MCU dictionary JSON")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	targetPort := *port
	targetBaud := *baud

	if targetPort == "auto" {
		found, err := klipper.DiscoverMCUs(ctx, *baud)
		if err != nil {
			log.Fatalf("discover MCUs: %v", err)
		}
		if len(found) == 0 {
			log.Fatal("no Klipper MCUs found")
		}
		for _, d := range found {
			fmt.Printf("Found MCU %s (%s) on %s @ %d (clock=%d Hz)\n",
				d.Info.MCU, d.Info.Version, d.Port, d.BaudRate, d.Info.ClockFreq)
		}
		targetPort = found[0].Port
		targetBaud = found[0].BaudRate
	}

	mcu, err := klipper.OpenSerial(ctx, targetPort, targetBaud,
		klipper.WithOnShutdown(func(ev klipper.ShutdownEvent) {
			log.Printf("[MCU SHUTDOWN] clock=%d id=%d reason=%q", ev.Clock, ev.StaticStringID, ev.Reason)
		}),
		klipper.WithOnStats(func(st klipper.Stats) {
			log.Printf("[MCU STATS] count=%d sum=%d sumsq=%d", st.Count, st.Sum, st.SumSQ)
		}),
	)
	if err != nil {
		log.Fatalf("connect %s @ %d: %v", targetPort, targetBaud, err)
	}
	defer mcu.Close()

	info := mcu.Info()
	dict := mcu.Dictionary()
	fmt.Printf("Connected: %s @ %d\n", targetPort, targetBaud)
	fmt.Printf("MCU: %s | Firmware: %s | Clock: %d Hz | ADC_MAX: %d | PWM_MAX: %d\n",
		info.MCU, info.Version, info.ClockFreq, info.ADCMax, info.PWMMax)
	fmt.Printf("Commands: %d | Responses: %d | Dict JSON: %d bytes\n",
		len(dict.CommandNames()), len(dict.ResponseNames()), len(dict.RawJSON))

	if *dumpDict != "" {
		var pretty []byte
		if raw := dict.RawJSON; len(raw) > 0 {
			var obj any
			if json.Unmarshal(raw, &obj) == nil {
				pretty, _ = json.MarshalIndent(obj, "", "  ")
			}
		}
		if len(pretty) > 0 {
			if err := os.WriteFile(*dumpDict, pretty, 0644); err != nil {
				log.Printf("save dictionary: %v", err)
			} else {
				fmt.Printf("Saved dictionary to %s\n", *dumpDict)
			}
		}
	}

	if cfg, err := mcu.GetConfig(ctx); err == nil {
		fmt.Printf("Config: configured=%v shutdown=%v crc=0x%08x move_count=%d\n",
			cfg.Configured, cfg.Shutdown, cfg.CRC, cfg.MoveCount)
	}
	if clk, err := mcu.GetClock(ctx); err == nil {
		fmt.Printf("Clock:  %d ticks (est64=%d, rtt=%v)\n",
			clk, mcu.Clock().EstimatedClock(), mcu.Clock().LastRTT())
	}
	if up, err := mcu.GetUptime(ctx); err == nil {
		fmt.Printf("Uptime: %d ticks (%v)\n", up.Ticks, up.Duration.Round(time.Millisecond))
	}
	if pong, err := mcu.Ping(ctx, []byte("hello-klipper")); err == nil {
		fmt.Printf("Ping:   %q\n", string(pong))
	}
}
