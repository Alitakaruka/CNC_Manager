package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"time"

	klipper "CNCManager/src/cmd/test/Kllipper"
	"CNCManager/src/cmd/test/Kllipper/sim"
)

func main() {
	port := flag.String("port", "/dev/ttyACM0", "Serial port path")
	baud := flag.Int("baud", klipper.DefaultBaudRate, "Serial baud rate")
	useSim := flag.Bool("sim", false, "Run against built-in virtual Klipper MCU (no hardware needed)")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 1. Подключение к реальному MCU или виртуальному симулятору.
	var (
		mcu *klipper.MCU
		err error
	)
	if *useSim {
		vmcu, verr := sim.New()
		if verr != nil {
			log.Fatalf("create virtual MCU: %v", verr)
		}
		defer vmcu.Close()
		mcu, err = klipper.Connect(ctx, vmcu.Transport(),
			klipper.WithAutoClockSync(time.Second),
			klipper.WithOnShutdown(func(ev klipper.ShutdownEvent) {
				log.Printf("[EVENT] MCU Shutdown: clock=%d reason=%q", ev.Clock, ev.Reason)
			}),
		)
	} else {
		mcu, err = klipper.OpenSerial(ctx, *port, *baud,
			klipper.WithAutoClockSync(time.Second),
			klipper.WithOnShutdown(func(ev klipper.ShutdownEvent) {
				log.Printf("[EVENT] MCU Shutdown: clock=%d reason=%q", ev.Clock, ev.Reason)
			}),
		)
	}
	if err != nil {
		log.Fatalf("connect MCU: %v", err)
	}
	defer mcu.Close()

	info := mcu.Info()
	fmt.Printf("=== Connected to %s (Klipper %s, clock=%d Hz) ===\n", info.MCU, info.Version, info.ClockFreq)

	// 2. Декларативное описание станка / принтера через Controller.
	ctrl := klipper.NewController(mcu)

	_, err = ctrl.AddAxis(klipper.AxisConfig{
		Name:              "X",
		StepPin:           "PE9",
		DirPin:            "!PF1",
		EnablePin:         "!PF2",
		RotationDistance:  40, // 40 мм/оборот (GT2 20T)
		Microsteps:        16, // 200*16 / 40 = 80 шагов/мм
		MaxVelocity:       150,
		MaxAccel:          1500,
		EnableSoftLimits:  true,
		MinPos:            0,
		MaxPos:            250,
		EndstopPin:        "^PA1",
		HomingSpeed:       40,
		HomingRetract:     5,
		HomingSecondSpeed: 10,
		HomePosition:      0,
	})
	must(err)

	_, err = ctrl.AddAxis(klipper.AxisConfig{
		Name:             "Y",
		StepPin:          "PE11",
		DirPin:           "PE8",
		EnablePin:        "!PD7",
		StepsPerMM:       80,
		MaxVelocity:      150,
		MaxAccel:         1500,
		EnableSoftLimits: true,
		MinPos:           0,
		MaxPos:           250,
		EndstopPin:       "^PA2",
		HomingSpeed:      40,
		HomePosition:     0,
	})
	must(err)

	_, err = ctrl.AddAxis(klipper.AxisConfig{
		Name:             "Z",
		StepPin:          "PE13",
		DirPin:           "PC2",
		EnablePin:        "!PC0",
		StepsPerMM:       400, // Трапецеидальный винт T8x8
		MaxVelocity:      20,
		MaxAccel:         200,
		EnableSoftLimits: true,
		MinPos:           0,
		MaxPos:           120,
		EndstopPin:       "^PA3",
		HomingSpeed:      10,
		HomePosition:     0,
	})
	must(err)

	// Шпиндель (PWM с пересчётом в RPM).
	spindle, err := ctrl.AddPWMOutput("spindle", klipper.PWMOutputConfig{
		Pin:         "PB0",
		HardwarePWM: true,
		CycleTime:   time.Millisecond,
		MaxRPM:      12000,
	})
	must(err)

	// СОЖ / реле (дискретный выход).
	coolant, err := ctrl.AddSwitch("coolant", klipper.DigitalOutConfig{
		Pin:          "PD12",
		DefaultValue: false,
	})
	must(err)

	// Датчик температуры стола (NTC 100k) + PID-нагреватель стола.
	bedSensor, err := ctrl.AddThermistor("bed_temp", klipper.ThermistorConfig{
		Pin:            "PC1",
		PullupResistor: 4700,
		Beta:           3950,
	})
	must(err)

	bedPWM, err := ctrl.AddPWMOutput("bed_pwm", klipper.PWMOutputConfig{
		Pin:       "PD13",
		CycleTime: 100 * time.Millisecond, // Soft PWM
	})
	must(err)

	bedHeater, err := ctrl.AddHeater("bed", klipper.HeaterConfig{
		Sensor:   bedSensor,
		Output:   bedPWM,
		MaxTempC: 110,
	})
	must(err)

	// 3. Применение всей конфигурации одной транзакцией (allocate_oids -> config_* -> finalize_config).
	must(ctrl.Init(ctx))
	defer ctrl.Shutdown(context.Background())
	fmt.Println("Controller initialized and MCU finalized.")

	// 4. Парковка осей (аппаратный homing через Endstop + TRSync).
	fmt.Println("\n--- Homing X, Y, Z ---")
	must(ctrl.Home(ctx, "X", "Y", "Z"))
	fmt.Printf("Homed positions: %v\n", ctrl.Position())

	// 5. Включение шпинделя и СОЖ.
	fmt.Println("\n--- Spindle & Coolant ---")
	must(spindle.SetRPM(ctx, 6000)) // 50% от 12000 RPM
	must(coolant.On(ctx))
	fmt.Printf("Spindle: %.0f RPM (%.0f%%), Coolant: %v\n",
		spindle.Status().RPM, spindle.Status().Percent, coolant.State())

	// 6. Координированное плавное перемещение с трапецеидальным разгоном/торможением.
	fmt.Println("\n--- Coordinated Trapezoidal Moves ---")
	must(ctrl.MoveTo(ctx, klipper.MoveTarget{"X": 20, "Y": 15, "Z": 5}, 60))
	must(ctrl.MoveBy(ctx, klipper.MoveTarget{"X": -5, "Y": 10}, 50))
	fmt.Printf("Scheduled target positions: %v\n", ctrl.Position())
	must(ctrl.WaitIdle(ctx))
	fmt.Println("Motion complete.")

	// 7. Установка целевой температуры PID-нагревателя.
	fmt.Println("\n--- Heater Control ---")
	must(bedHeater.SetTarget(60.0))
	time.Sleep(100 * time.Millisecond)

	// 8. Выполнение текстовых команд через ExecuteCommand (удобно для REST/WebSocket/CLI).
	fmt.Println("\n--- Text Command API ---")
	for _, cmd := range []string{"PWM spindle 25%", "SWITCH coolant OFF", "MOVE_REL Z=2 F=15"} {
		res, err := ctrl.ExecuteCommand(ctx, cmd)
		must(err)
		fmt.Printf("  > %-22s => %s\n", cmd, res.Message)
	}
	must(ctrl.WaitIdle(ctx))

	// 9. Снимок телеметрии в JSON (готов для отдачи на фронтенд).
	fmt.Println("\n--- MachineStatus JSON Snapshot ---")
	statusJSON, _ := json.MarshalIndent(ctrl.Status(), "", "  ")
	fmt.Println(string(statusJSON))

	// 10. Проверка аварийной остановки и восстановления.
	fmt.Println("\n--- Emergency Stop & Recover ---")
	must(ctrl.EmergencyStop(ctx))
	time.Sleep(30 * time.Millisecond)
	fmt.Printf("IsShutdown=%v, Reason=%v\n", mcu.IsShutdown(), mcu.ShutdownError())
	must(ctrl.Recover(ctx))
	fmt.Printf("After Recover: IsShutdown=%v\n", mcu.IsShutdown())
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
