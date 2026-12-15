# Klipper Go API (`package klipper`)

Переносимая библиотека на Go для подключения, определения и полноценного управления микроконтроллерами **Klipper** (STM32, RP2040, AVR, LPC176x, Linux host MCU и др.).

Не имеет зависимостей на внутренние пакеты проекта — использует только стандартную библиотеку Go и `go.bug.st/serial`.

---

## Архитектура

1. **Протокол и транспорт** (`protocol.go`, `transport.go`, `dictionary.go`, `clock.go`, `mcu.go`):
   - Бинарный фрейминг Klipper (CRC16-CCITT, VLQ, multi-message frames, ACK/NAK, ретрансмиссия).
   - Подключение через Serial (`OpenSerial`), Unix-сокет (`ConnectUnix`), TCP (`ConnectTCP`) или любой `Transport` (`io.ReadWriteCloser`).
   - Автопоиск микроконтроллеров: `DiscoverMCUs`, `ProbeSerial`, `ListSerialPorts`.
   - Динамическая загрузка zlib-словаря через `identify`: автоматическое определение чипа (`MCUInfo`), частот (`CLOCK_FREQ`), пинов (`PA0..`, `ADC_TEMPERATURE`), шин (`spi1`, `i2c1`) и причин `shutdown` (`static_string_id`).
   - Синхронизация часов `Clock` (`get_uptime`/`get_clock`, оценка дрейфа, 32→64 unwrap).
2. **Аппаратные примитивы MCU** (`config.go`, `digital_out.go`, `pwm.go`, `stepper.go`, `endstop.go`, `analog_in.go`, `buses.go`, `peripherals.go`):
   - `ConfigBuilder` (автовыделение OID `0..N-1`, расчёт CRC32, `allocate_oids` → `config_*` → `finalize_config`).
   - `DigitalOut`, `PWMOut`, `Stepper`, `Endstop`, `TRSync`, `AnalogIn`, `SPI`, `I2C`, `TMCUART`, `Buttons`, `Counter`, `Neopixel`, `Thermocouple`, `ADXL345`, `MPU9250`.
3. **Высокоуровневое API взаимодействия и управления** (`motion.go`, `actuators.go`, `controller.go`):
   - `Controller` — единый фасад управления станком/принтером.
   - `Axis` — управление осями в миллиметрах, мягкие концевики, трапецеидальный планировщик разгона/торможения (`PlanTrapezoid` + `CompressStepTimes`), координированное многоосевое движение (`MoveTo`, `MoveBy`, `WaitIdle`), аппаратный `Home` (Endstop + TRSync + ретракт и повторное касание).
   - `Switch` (`On`, `Off`, `Toggle`, аппаратный `Pulse`).
   - `PWMOutput` (универсальное управление 0..100% / RPM поверх аппаратного или soft PWM).
   - `TemperatureSensor` (термисторы NTC по модели Beta) и `Heater` (замкнутый PID-регулятор с защитой по `MinTempC`/`MaxTempC`).
   - Телеметрия `Status()` (JSON) + `SubscribeStatus(...)`.
   - Текстовый командный интерфейс `ExecuteCommand(ctx, "MOVE X=10 Y=20 F=50")` для CLI / HTTP / WebSocket.

---

## Быстрый старт

### 1. Поиск и подключение к MCU

```go
ctx := context.Background()

// Автопоиск всех Klipper MCU на последовательных портах
found, err := klipper.DiscoverMCUs(ctx, 250000)

// Прямое подключение
mcu, err := klipper.OpenSerial(ctx, "/dev/ttyACM0", 250000,
    klipper.WithAutoClockSync(time.Second),
    klipper.WithOnShutdown(func(ev klipper.ShutdownEvent) {
        log.Printf("SHUTDOWN: %s (clock=%d)", ev.Reason, ev.Clock)
    }),
)
if err != nil {
    log.Fatal(err)
}
defer mcu.Close()

info := mcu.Info()
fmt.Printf("MCU=%s FW=%s Clock=%dHz\n", info.MCU, info.Version, info.ClockFreq)
```

### 2. Высокоуровневое управление станком через `Controller`

```go
ctrl := klipper.NewController(mcu)

_, _ = ctrl.AddAxis(klipper.AxisConfig{
    Name:              "X",
    StepPin:           "PE9",
    DirPin:            "!PF1",
    EnablePin:         "!PF2",
    RotationDistance:  40,
    Microsteps:        16,
    MaxVelocity:       150,
    MaxAccel:          1500,
    EnableSoftLimits:  true,
    MinPos:            0,
    MaxPos:            250,
    EndstopPin:        "^PA1",
    HomingSpeed:       40,
    HomingRetract:     5,
    HomingSecondSpeed: 10,
})

spindle, _ := ctrl.AddPWMOutput("spindle", klipper.PWMOutputConfig{
    Pin: "PB0", HardwarePWM: true, MaxRPM: 12000,
})
coolant, _ := ctrl.AddSwitch("coolant", klipper.DigitalOutConfig{Pin: "PD12"})
bedTemp, _ := ctrl.AddThermistor("bed_temp", klipper.ThermistorConfig{Pin: "PC1"})
bedPWM, _ := ctrl.AddPWMOutput("bed_pwm", klipper.PWMOutputConfig{Pin: "PD13"})
bedHeater, _ := ctrl.AddHeater("bed", klipper.HeaterConfig{Sensor: bedTemp, Output: bedPWM, MaxTempC: 110})

// Применяет конфигурацию на MCU, синхронизирует часы и запускает датчики/PID
if err := ctrl.Init(ctx); err != nil {
    log.Fatal(err)
}
defer ctrl.Shutdown(context.Background())

// Парковка, шпиндель, СОЖ и плавное координированное перемещение
_ = ctrl.Home(ctx, "X")
_ = spindle.SetRPM(ctx, 6000)
_ = coolant.On(ctx)
_ = ctrl.MoveTo(ctx, klipper.MoveTarget{"X": 50}, 80)
_ = ctrl.WaitIdle(ctx)

// Нагрев и телеметрия
_ = bedHeater.SetTarget(60)
status := ctrl.Status() // Готовая JSON-структура MachineStatus
```

### 3. Текстовый командный API (CLI / REST / WebSocket)

```go
res, err := ctrl.ExecuteCommand(ctx, "MOVE X=25 Y=10 F=60")
res, err = ctrl.ExecuteCommand(ctx, "PWM spindle 50%")
res, err = ctrl.ExecuteCommand(ctx, "SWITCH coolant ON")
res, err = ctrl.ExecuteCommand(ctx, "HEATER bed 60")
res, err = ctrl.ExecuteCommand(ctx, "STATUS")
res, err = ctrl.ExecuteCommand(ctx, "ESTOP")
res, err = ctrl.ExecuteCommand(ctx, "RECOVER")
res, err = ctrl.ExecuteCommand(ctx, "RAW set_digital_out pin=PA5 value=1")
```

### 4. Низкоуровневый доступ к любым командам словаря

```go
// Динамический вызов любой команды из словаря MCU по имени
msg, err := mcu.Call(ctx, "get_config", "config", nil)
fmt.Println(msg.Bool("is_config"), msg.Uint32("crc"))

// Подписка на произвольные асинхронные ответы MCU
unsub := mcu.OnResponse("stats", func(m klipper.Message) {
    fmt.Println("stats count:", m.Uint32("count"))
})
defer unsub()
```

---

## Готовые примеры

Все примеры можно запускать как с реальным железом (`-port /dev/ttyACM0`), так и без железа с встроенным виртуальным симулятором (`-sim`):

```bash
# Диагностика и автопоиск MCU
go run ./cmd/test/Kllipper/example -port /dev/ttyACM0

# Полный сценарий управления ЧПУ/принтером (оси, homing, трапеция, шпиндель, СОЖ, PID, JSON-статус, E-Stop)
go run ./cmd/test/Kllipper/examples/cnc_control -sim

# Интерактивная консоль управления (HELP, STATUS, HOME, MOVE, PWM, SWITCH, HEATER, ESTOP, RAW...)
go run ./cmd/test/Kllipper/examples/interactive_cli -sim
```

## Тесты

```bash
go test -v -race ./cmd/test/Kllipper/...
```
