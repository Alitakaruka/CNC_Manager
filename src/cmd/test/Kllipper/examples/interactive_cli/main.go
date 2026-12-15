package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	klipper "CNCManager/src/cmd/test/Kllipper"
	"CNCManager/src/cmd/test/Kllipper/sim"
)

func main() {
	port := flag.String("port", "/dev/ttyACM0", "Serial port path")
	baud := flag.Int("baud", klipper.DefaultBaudRate, "Serial baud rate")
	useSim := flag.Bool("sim", false, "Run against built-in virtual Klipper MCU")
	flag.Parse()

	ctx := context.Background()

	var (
		mcu *klipper.MCU
		err error
	)
	if *useSim {
		vmcu, verr := sim.New()
		if verr != nil {
			log.Fatalf("sim: %v", verr)
		}
		defer vmcu.Close()
		mcu, err = klipper.Connect(ctx, vmcu.Transport())
	} else {
		mcu, err = klipper.OpenSerial(ctx, *port, *baud)
	}
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer mcu.Close()

	ctrl := klipper.NewController(mcu)
	_, _ = ctrl.AddAxis(klipper.AxisConfig{
		Name: "X", StepPin: "PE9", DirPin: "PF1", EnablePin: "!PF2",
		StepsPerMM: 80, MaxVelocity: 120, MaxAccel: 1000, EndstopPin: "^PA1",
	})
	_, _ = ctrl.AddAxis(klipper.AxisConfig{
		Name: "Y", StepPin: "PE11", DirPin: "PE8", EnablePin: "!PD7",
		StepsPerMM: 80, MaxVelocity: 120, MaxAccel: 1000, EndstopPin: "^PA2",
	})
	_, _ = ctrl.AddAxis(klipper.AxisConfig{
		Name: "Z", StepPin: "PE13", DirPin: "PC2", EnablePin: "!PC0",
		StepsPerMM: 400, MaxVelocity: 20, MaxAccel: 200, EndstopPin: "^PA3",
	})
	_, _ = ctrl.AddPWMOutput("spindle", klipper.PWMOutputConfig{
		Pin: "PB0", HardwarePWM: true, MaxRPM: 12000,
	})
	_, _ = ctrl.AddSwitch("coolant", klipper.DigitalOutConfig{Pin: "PD12"})
	bedTemp, _ := ctrl.AddThermistor("bed_temp", klipper.ThermistorConfig{Pin: "PC1"})
	bedPWM, _ := ctrl.AddPWMOutput("bed_pwm", klipper.PWMOutputConfig{Pin: "PD13"})
	_, _ = ctrl.AddHeater("bed", klipper.HeaterConfig{Sensor: bedTemp, Output: bedPWM})

	initCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = ctrl.Init(initCtx)
	cancel()
	if err != nil {
		log.Fatalf("init controller: %v", err)
	}
	defer ctrl.Shutdown(context.Background())

	info := mcu.Info()
	fmt.Printf("Klipper Interactive CLI | MCU=%s (%s)\n", info.MCU, info.Version)
	fmt.Println("Type HELP for commands, QUIT to exit.")

	sc := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("klipper> ")
		if !sc.Scan() {
			break
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if strings.EqualFold(line, "quit") || strings.EqualFold(line, "exit") {
			break
		}
		cmdCtx, cmdCancel := context.WithTimeout(ctx, 10*time.Second)
		res, err := ctrl.ExecuteCommand(cmdCtx, line)
		cmdCancel()
		if err != nil {
			fmt.Printf("ERROR: %v\n", err)
			continue
		}
		if res.Command == "STATUS" || res.Command == "INFO" {
			b, _ := json.MarshalIndent(res.Data, "", "  ")
			fmt.Println(string(b))
		} else {
			fmt.Printf("OK: %s\n", res.Message)
		}
	}
}
