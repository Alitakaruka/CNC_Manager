# CNC Manager

**Language:** [Русский](#русский) | [English](#english)

---

## Русский

Система централизованного мониторинга и управления парком ЧПУ-станков и 3D-принтеров в реальном времени. Состоит из высокопроизводительного бэкенда на **Go** и встроенного веб-интерфейса на **React**, взаимодействующих по **WebSocket**.

### Основные возможности

- **Управление парком устройств** — добавление, редактирование, удаление, подключение, отключение и переподключение станков с сохранением конфигурации в `Data/devices.json` и автоматическим восстановлением при запуске.
- **Автоопределение прошивки и протокола** — автоматическое распознавание подключённого устройства при инициализации:
  - **Marlin** — парсинг телеметрии (температуры сопла/стола, координаты, вентиляторы, концевики, возможности прошивки), загрузка G-code на SD-карту (`M28`/`M29`), запуск (`M23`/`M24`), пауза/возобновление/остановка и опрос прогресса (`M27`/`M997`). Поддерживается ускоренная загрузка файлов по HTTP (`POST /upload` на порт 80) для принтеров на базе **MKS Robin WiFi** с автоматическим откатом на `M28`/`M29`.
  - **AliPri** — потоковая передача G-code с контролем свободного места буфера, периодический keepalive, watchdog-таймаут, телеметрия температур, координат, вентиляторов и габаритов.
  - **Klipper** — приём JSON-RPC телеметрии (Moonraker / WebSocket). В репозитории также присутствует самостоятельная Go-библиотека низкоуровневого управления микроконтроллерами Klipper ([`src/cmd/test/Kllipper`](src/cmd/test/Kllipper/README.md)).
- **Гибкие интерфейсы подключения** — поддержка **Serial / COM**, **TCP / IP (Ethernet / Wi-Fi)** и **WebSocket (`ws://`, `wss://`)**.
- **Выполнение задач и ручное управление** — загрузка G-code файлов, управление циклом задачи (запуск, пауза, возобновление, остановка), ручное перемещение по осям (Jog / Home) и отправка произвольных G-code команд.
- **Веб-интерфейс в одном файле** — UI собирается в единый `index.html` (`vite-plugin-singlefile`) и раздаётся самим Go-сервером:
  - мониторинг состояния, координат и температур в реальном времени;
  - потоковые логи с фильтрацией по уровню и устройству, поиском и экспортом;
  - разделы «Мониторинг», «Отчёты» и «Настройки»;
  - локализация **RU / EN** и светлая / тёмная тема.
- **Нагрузочное тестирование** — встроенный эмулятор фермы виртуальных принтеров ([`tools/mock_farm`](tools/mock_farm/README.md)) с веб-дашбордом метрик и автоматическим подключением к `CNC_Manager`.

### Технологический стек

| Слой | Технологии |
| --- | --- |
| **Backend** | Go 1.25, `gorilla/websocket`, `go.bug.st/serial`, `gopkg.in/yaml.v2` |
| **Frontend** | React 19, Vite 6 (`vite-plugin-singlefile`), Tailwind CSS 3, Framer Motion, Lucide React, React Hot Toast |

### Структура проекта

```text
CNC_Manager/
├── src/
│   ├── cmd/
│   │   ├── main.go                     # Точка входа сервера
│   │   └── test/Kllipper/              # Автономная Go-библиотека протокола Klipper MCU
│   ├── backend/
│   │   ├── server.go                   # HTTP-сервер и обработчик WebSocket RPC
│   │   ├── CNCSocket.go                # WebSocket Hub, буфер логов, клиентские соединения
│   │   └── files/index.html            # Собранный single-file фронтенд
│   ├── CNC/
│   │   ├── CNC_Core.go                 # Ядро устройства (подключение, handshake, чтение, задачи)
│   │   ├── CNC_Manager/                # Менеджер парка устройств и файловый репозиторий (Data/)
│   │   ├── CNCService/                 # DTO, Transmitter (синхронизация буфера), WatchDog, Task, Connectors (IP/WS/Serial)
│   │   ├── ThreeDPrinters/             # Драйверы прошивок: Marlin (+ MKS Robin HTTP), AliPri, Klipper, заготовка SLS
│   │   └── LASERS/                     # Заготовка модуля лазерных станков
│   ├── Service/
│   │   └── Service.go                  # Загрузка config.yaml, проверка версий, CRC16
│   └── frontend/                       # Исходный код React-интерфейса
├── tools/
│   ├── mock_farm/                      # Эмулятор фермы принтеров для стресс-тестов
│   └── utils/telnet.go                 # TCP-консоль для отладки протоколов
├── GCodeTest/                          # Тестовые G-code файлы
├── Data/                               # Рабочие данные (devices.json, Files/, Reports/, Logs.log)
└── go.mod
```

### Быстрый старт

#### Требования

- **Go** 1.25 или выше
- **Node.js** 18+ и **npm** (требуются только для разработки и пересборки фронтенда)

#### Запуск сервера

```bash
git clone <url-репозитория>
cd CNC_Manager

go run ./src/cmd
```

После запуска сервер доступен по адресу `http://localhost:8080` (WebSocket — `ws://localhost:8080/ws`).

> Сервер раздаёт веб-интерфейс из файла `src/backend/files/index.html` относительно текущей рабочей директории. Запускайте приложение из корня проекта или разместите `src/backend/files/index.html` рядом с бинарником.

#### Разработка и сборка фронтенда

```bash
cd src/frontend
npm install

# Режим разработки (по умолчанию подключается к ws://<host>:8080/ws)
npm run dev

# Проверка линтером
npm run lint

# Сборка single-file бандла и копирование в бэкенд
npm run build
cp dist/index.html ../backend/files/index.html
```

Подробнее о структуре UI см. в [`src/frontend/README.md`](src/frontend/README.md).

### Конфигурация

При старте сервер ищет файл `config.yaml` в рабочей директории:

```yaml
server:
  addr: "0.0.0.0"
  port: "8080"
  maxLogs: 500

database:
  path: "data/CNCManagerDB.db"

logs:
  path: "data/Logs.log"
```

Если `config.yaml` отсутствует, используются значения по умолчанию: `addr = "0.0.0.0"`, `port = "8080"`, `maxLogs = 100`.

Рабочие данные менеджера сохраняются в директории `./Data`:
- `Data/devices.json` — список настроенных станков;
- `Data/Files/<uniqueKey>/` — загруженные файлы задач;
- `Data/Reports/<uniqueKey>` — отчёты по задачам;
- `Data/Logs.log` — журнал работы сервера.

### Форматы строк подключения

| Интерфейс | Формат | Примеры | Примечание |
| --- | --- | --- | --- |
| **Serial / COM** | `<порт>[:<скорость>]` | `COM3:115200`, `/dev/ttyUSB0:115200`, `/dev/ttyACM0:250000` | Скорость по умолчанию — `9600` бод |
| **TCP / IP / Wi-Fi** | `<хост>[:<порт>]` | `192.168.0.105:8080`, `192.168.0.105` | Порт по умолчанию — `8080` |
| **WebSocket** | `ws(s)://<хост>[:<порт>][/<путь>]` | `ws://192.168.0.105:7125/websocket` | Используется, например, для Klipper / Moonraker |

### WebSocket API (`/ws`)

Сообщения имеют формат JSON: `{"type": "...", "reqId": "...", "data": {...}}`.

#### Команды клиента (Client → Server)

| `type` | `data` | Описание |
| --- | --- | --- |
| `addDevice` | `{ CNCName, connectionString, ... }` | Добавить устройство в список и сохранить в `devices.json` |
| `updateDevice` | `{ uniqueKey, connectionString, ... }` | Обновить параметры подключения устройства |
| `deleteDevice` | `{ uniqueKey }` | Отключить и удалить устройство |
| `connect` | `{ uniqueKey }` | Установить соединение и инициализировать устройство |
| `disconnect` | `{ uniqueKey }` | Разорвать соединение с устройством |
| `reconnect` | `{ uniqueKey }` | Переподключить отключённое устройство |
| `GetMachines` | `{}` | Запросить рассылку актуального списка станков |
| `command` | `{ uniqueKey, gcode }` | Отправить одну или несколько строк G-code (`\n`-разделитель) |
| `executeTask` | `{ uniqueKey, fileName, fileData /* base64 */ }` | Запустить выполнение файла задачи на устройстве |
| `pauseTask` | `{ uniqueKey }` | Поставить текущую задачу на паузу |
| `resumeTask` | `{ uniqueKey }` | Возобновить приостановленную задачу |
| `stopTask` | `{ uniqueKey }` | Остановить текущую задачу |

#### События сервера (Server → Client)

| `type` | Формат | Описание |
| --- | --- | --- |
| `ack` | `{ type: "ack", reqId, data: { ok: true } }` | Подтверждение выполнения запроса |
| `error` | `{ type: "error", reqId, message }` | Ошибка выполнения запроса |
| `printers` | `{ type: "printers", data: CNC_DTO \| string[] }` | Обновление состояния одного станка или всего списка |
| `status` | `{ type: "status", data: { online, printing, offline, total } }` | Сводка по статусам устройств |
| `systemInfo` | `{ type: "systemInfo", data: { uptime, activeConnections } }` | Аптайм сервера и число активных WS-клиентов |
| `log` | `{ type: "log", data: { id, timestamp, level, message } }` | Запись системного или приборного лога |

### Сборка

```bash
# Linux (текущая платформа)
go build -trimpath -ldflags="-s -w" -o build/CNC_Manager ./src/cmd

# Windows (amd64)
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" -o build/windows/CNC_Manager.exe ./src/cmd

# macOS (Apple Silicon)
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 \
  go build -trimpath -ldflags="-s -w" -o build/macos-arm64/CNC_Manager ./src/cmd

# macOS (Intel)
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" -o build/macos-amd64/CNC_Manager ./src/cmd
```

Для распространения собранного бинарника скопируйте рядом с ним `src/backend/files/index.html` и (при необходимости) `config.yaml`.

### Тестирование и нагрузочное тестирование

#### Юнит-тесты

```bash
go test -v ./src/CNC/... ./tools/mock_farm/...
```

#### Нагрузочное тестирование (`tools/mock_farm`)

В проекте есть генератор виртуальной фермы принтеров (Marlin, AliPri, Klipper) со сбором статистики, веб-дашбордом (`http://localhost:9099`) и автоматическим подключением к `CNC_Manager`:

```bash
go run ./tools/mock_farm \
  -count 50 \
  -profile mixed \
  -interval 500ms \
  -manager-ws ws://127.0.0.1:8080/ws \
  -concurrency 15 \
  -gcode-interval 100ms \
  -duration 60s \
  -cleanup \
  -report load_report.json
```

Полное описание флагов и сценариев запуска см. в [`tools/mock_farm/README.md`](tools/mock_farm/README.md).

---

## English

A real-time centralized monitoring and control system for fleets of CNC machines and 3D printers. It consists of a high-performance **Go** backend and an embedded **React** web interface communicating over **WebSocket**.

### Key Features

- **Fleet management** — add, edit, delete, connect, disconnect, and reconnect machines with persistent configuration stored in `Data/devices.json` and automatic restoration on startup.
- **Automatic firmware & protocol detection** — identifies connected machines automatically during handshake:
  - **Marlin** — telemetry parsing (nozzle/bed temperatures, coordinates, fans, endstops, firmware capabilities), G-code upload to SD card (`M28`/`M29`), print start (`M23`/`M24`), pause/resume/stop, and progress polling (`M27`/`M997`). Supports high-speed HTTP upload (`POST /upload` on port 80) for **MKS Robin WiFi** printers with automatic fallback to `M28`/`M29`.
  - **AliPri** — streaming G-code transmission with buffer flow control, periodic keepalive, watchdog timeout, and telemetry for temperatures, coordinates, fans, and build volume.
  - **Klipper** — JSON-RPC telemetry ingestion (Moonraker / WebSocket). The repository also includes a standalone Go library for low-level Klipper MCU control ([`src/cmd/test/Kllipper`](src/cmd/test/Kllipper/README.md)).
- **Flexible connection interfaces** — supports **Serial / COM**, **TCP / IP (Ethernet / Wi-Fi)**, and **WebSocket (`ws://`, `wss://`)**.
- **Job execution & manual control** — upload and run G-code files, manage job lifecycle (start, pause, resume, stop), manual axis jogging / homing, and custom G-code execution.
- **Single-file web UI** — bundled into a single `index.html` (`vite-plugin-singlefile`) and served directly by the Go backend:
  - real-time status, coordinate, and thermal monitoring;
  - live log streaming with level/device filtering, search, and export;
  - Dashboard, Reports, and Settings views;
  - **EN / RU** localization and light / dark theme toggle.
- **Load & stress testing** — built-in virtual printer farm simulator ([`tools/mock_farm`](tools/mock_farm/README.md)) with a live metrics dashboard and automatic `CNC_Manager` WebSocket integration.

### Tech Stack

| Layer | Technologies |
| --- | --- |
| **Backend** | Go 1.25, `gorilla/websocket`, `go.bug.st/serial`, `gopkg.in/yaml.v2` |
| **Frontend** | React 19, Vite 6 (`vite-plugin-singlefile`), Tailwind CSS 3, Framer Motion, Lucide React, React Hot Toast |

### Project Structure

```text
CNC_Manager/
├── src/
│   ├── cmd/
│   │   ├── main.go                     # Server entry point
│   │   └── test/Kllipper/              # Standalone Go library for Klipper MCU protocol
│   ├── backend/
│   │   ├── server.go                   # HTTP server and WebSocket RPC router
│   │   ├── CNCSocket.go                # WebSocket Hub, log ring buffer, client pumps
│   │   └── files/index.html            # Built single-file frontend bundle
│   ├── CNC/
│   │   ├── CNC_Core.go                 # Device core (connection, handshake, I/O loops, tasks)
│   │   ├── CNC_Manager/                # Fleet manager and file repository (Data/)
│   │   ├── CNCService/                 # DTO, Transmitter (buffer flow control), WatchDog, Task, Connectors (IP/WS/Serial)
│   │   ├── ThreeDPrinters/             # Firmware drivers: Marlin (+ MKS Robin HTTP), AliPri, Klipper, SLS stub
│   │   └── LASERS/                     # Laser machine module stub
│   ├── Service/
│   │   └── Service.go                  # config.yaml loader, version validation, CRC16
│   └── frontend/                       # React frontend source code
├── tools/
│   ├── mock_farm/                      # Virtual printer farm for load testing
│   └── utils/telnet.go                 # Interactive TCP console for protocol debugging
├── GCodeTest/                          # Sample G-code files
├── Data/                               # Runtime data (devices.json, Files/, Reports/, Logs.log)
└── go.mod
```

### Quick Start

#### Prerequisites

- **Go** 1.25 or higher
- **Node.js** 18+ and **npm** (only required for frontend development and rebuilding)

#### Run the server

```bash
git clone <repository-url>
cd CNC_Manager

go run ./src/cmd
```

Once running, open `http://localhost:8080` in your browser (WebSocket endpoint: `ws://localhost:8080/ws`).

> The server serves the web UI from `src/backend/files/index.html` relative to the current working directory. Run the binary from the project root or keep `src/backend/files/index.html` alongside the executable.

#### Frontend development & build

```bash
cd src/frontend
npm install

# Development server (connects to ws://<host>:8080/ws by default)
npm run dev

# Lint check
npm run lint

# Build single-file bundle and copy it to the backend
npm run build
cp dist/index.html ../backend/files/index.html
```

See [`src/frontend/README.md`](src/frontend/README.md) for frontend details.

### Configuration

On startup, the server looks for `config.yaml` in the working directory:

```yaml
server:
  addr: "0.0.0.0"
  port: "8080"
  maxLogs: 500

database:
  path: "data/CNCManagerDB.db"

logs:
  path: "data/Logs.log"
```

If `config.yaml` is missing, defaults are used: `addr = "0.0.0.0"`, `port = "8080"`, `maxLogs = 100`.

Manager runtime data is stored under `./Data`:
- `Data/devices.json` — configured devices;
- `Data/Files/<uniqueKey>/` — uploaded task files;
- `Data/Reports/<uniqueKey>` — job execution reports;
- `Data/Logs.log` — server log file.

### Connection String Formats

| Interface | Format | Examples | Notes |
| --- | --- | --- | --- |
| **Serial / COM** | `<port>[:<baudrate>]` | `COM3:115200`, `/dev/ttyUSB0:115200`, `/dev/ttyACM0:250000` | Default baud rate is `9600` |
| **TCP / IP / Wi-Fi** | `<host>[:<port>]` | `192.168.0.105:8080`, `192.168.0.105` | Default port is `8080` |
| **WebSocket** | `ws(s)://<host>[:<port>][/<path>]` | `ws://192.168.0.105:7125/websocket` | Used e.g. for Klipper / Moonraker |

### WebSocket API (`/ws`)

All messages use JSON: `{"type": "...", "reqId": "...", "data": {...}}`.

#### Client Commands (Client → Server)

| `type` | `data` | Description |
| --- | --- | --- |
| `addDevice` | `{ CNCName, connectionString, ... }` | Add a device and persist it to `devices.json` |
| `updateDevice` | `{ uniqueKey, connectionString, ... }` | Update a device's connection settings |
| `deleteDevice` | `{ uniqueKey }` | Disconnect and remove a device |
| `connect` | `{ uniqueKey }` | Open connection and initialize the device |
| `disconnect` | `{ uniqueKey }` | Close the device connection |
| `reconnect` | `{ uniqueKey }` | Reconnect a disconnected device |
| `GetMachines` | `{}` | Request broadcast of the full machine list |
| `command` | `{ uniqueKey, gcode }` | Send one or more G-code lines (`\n`-separated) |
| `executeTask` | `{ uniqueKey, fileName, fileData /* base64 */ }` | Upload and start a job file on the device |
| `pauseTask` | `{ uniqueKey }` | Pause the active job |
| `resumeTask` | `{ uniqueKey }` | Resume a paused job |
| `stopTask` | `{ uniqueKey }` | Stop/cancel the active job |

#### Server Events (Server → Client)

| `type` | Format | Description |
| --- | --- | --- |
| `ack` | `{ type: "ack", reqId, data: { ok: true } }` | Request acknowledgement |
| `error` | `{ type: "error", reqId, message }` | Request error response |
| `printers` | `{ type: "printers", data: CNC_DTO \| string[] }` | Single machine state update or full machine list |
| `status` | `{ type: "status", data: { online, printing, offline, total } }` | Fleet status summary |
| `systemInfo` | `{ type: "systemInfo", data: { uptime, activeConnections } }` | Server uptime and active WS client count |
| `log` | `{ type: "log", data: { id, timestamp, level, message } }` | System or device log entry |

### Building Binaries

```bash
# Linux (current host)
go build -trimpath -ldflags="-s -w" -o build/CNC_Manager ./src/cmd

# Windows (amd64)
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" -o build/windows/CNC_Manager.exe ./src/cmd

# macOS (Apple Silicon)
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 \
  go build -trimpath -ldflags="-s -w" -o build/macos-arm64/CNC_Manager ./src/cmd

# macOS (Intel)
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" -o build/macos-amd64/CNC_Manager ./src/cmd
```

When distributing a compiled binary, place `src/backend/files/index.html` (and optionally `config.yaml`) next to it.

### Testing & Load Testing

#### Unit tests

```bash
go test -v ./src/CNC/... ./tools/mock_farm/...
```

#### Load testing (`tools/mock_farm`)

The project includes a virtual printer farm simulator (Marlin, AliPri, Klipper) with metrics collection, a live web dashboard (`http://localhost:9099`), and automatic `CNC_Manager` WebSocket integration:

```bash
go run ./tools/mock_farm \
  -count 50 \
  -profile mixed \
  -interval 500ms \
  -manager-ws ws://127.0.0.1:8080/ws \
  -concurrency 15 \
  -gcode-interval 100ms \
  -duration 60s \
  -cleanup \
  -report load_report.json
```

See [`tools/mock_farm/README.md`](tools/mock_farm/README.md) for the complete list of flags and usage examples.
