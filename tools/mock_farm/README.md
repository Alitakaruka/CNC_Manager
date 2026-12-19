# CNC Mock Farm — нагрузочное тестирование

Отдельный мок-сервер виртуальных принтеров (Marlin, AliPri, Klipper) со сбором статистики и опциональным автоподключением к `CNC_Manager` по WebSocket.

## Возможности

- Запускает произвольное количество виртуальных принтеров на портах `base-port .. base-port+count-1`.
- Имитирует протоколы:
  - **Marlin** (`LF`, баннер `start` / `FIRMWARE_NAME`, `M105`/`M114`/`M115`/`M27`/`M28`/`M29`/`M23`/`M24`/`M25`/`M524`/`G1`/`G28`, авто-репорт температур, координат и прогресса печати).
  - **AliPri** (`CRLF`, `Firmware:AliPri`, `M_Type`, габариты, `M_Buff_Len`, `N0:`, `B0:`, `FAN:`, `X/Y/Z`, `Information:`, `ok` на команды и keepalive).
  - **Klipper** (JSON-RPC `notify_status_update`).
- Имитирует нагрев, движение по X/Y/Z, скорость вентиляторов, прогресс печати и (опционально) периодические разрывы TCP (`-churn`).
- Собирает статистику:
  - вывод в консоль каждые `-stats-interval`;
  - живой веб-дашборд `http://localhost:9099` и JSON API `http://localhost:9099/stats`;
  - итоговый отчёт в консоль и опциональный JSON-файл (`-report report.json`).
- При указании `-manager-ws` сам регистрирует принтеры в `CNC_Manager` (`addDevice`), подключает их (`connect`), может слать поток G-code команд (`-gcode-interval`), замеряет задержки WS RPC (avg / p50 / p95 / p99 / max) и **по умолчанию полностью чистит за собой при выходе** (`-cleanup=true`): удаляет мок-устройства из `CNC_Manager` (`deleteDevice` → обновляет `devices.json`) и удаляет локальные `<MockName>.log`, `Data/Files/<key>`, `Data/Reports/<key>`.

## Примеры запуска

### 1. Только ферма из 20 виртуальных принтеров (Marlin + AliPri + Klipper)

```bash
go run ./tools/mock_farm -count 20 -base-port 9100 -profile mixed -interval 1s
```

### 2. Автоматическое нагрузочное тестирование `CNC_Manager` (50 принтеров, 60 секунд, с отчётом и очисткой)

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

### 3. Стресс-тест только AliPri или только Marlin с имитацией обрывов связи

```bash
go run ./tools/mock_farm \
  -count 100 \
  -profile marlin \
  -interval 250ms \
  -churn 30s \
  -manager-ws ws://127.0.0.1:8080/ws \
  -cleanup
```

## Флаги

| Флаг | По умолчанию | Описание |
| --- | --- | --- |
| `-count` | `10` | Количество виртуальных принтеров |
| `-host` | `127.0.0.1` | Адрес бинда TCP-слушателей |
| `-base-port` | `9100` | Начальный TCP-порт |
| `-profile` | `mixed` | Профиль прошивок: `mixed`, `marlin`, `alipri`, `klipper` |
| `-interval` | `1s` | Интервал отправки телеметрии с каждого принтера |
| `-simulate-jobs` | `true` | Имитировать активную печать (температура, движение, прогресс) |
| `-emit-logs` | `true` | Отправлять периодические логи принтеров |
| `-churn` | `0` | Имитация случайного обрыва соединения (например `45s`) |
| `-cmd-delay` | `0` | Искусственная задержка ответа на команду (например `5ms`) |
| `-manager-ws` | `""` | WebSocket URL `CNC_Manager` для авто-регистрации и подключения |
| `-concurrency` | `10` | Параллелизм при массовом подключении |
| `-gcode-interval` | `0` | Интервал отправки случайных G-code команд через `CNC_Manager` |
| `-cleanup` | `true` | Удалить созданные мок-устройства из `CNC_Manager` и локальные мок-артефакты (`*.log`, `Data/`) при завершении |
| `-manager-dir` | `.` | Рабочая директория `CNC_Manager` для очистки мок-логов и файлов (пусто — не трогать файлы) |
| `-stats-addr` | `:9099` | Адрес HTTP-дашборда статистики и `/stats` |
| `-stats-interval` | `5s` | Период вывода статистики в консоль |
| `-duration` | `0` | Автоматически остановить тест через указанное время (например `60s`) |
| `-report` | `""` | Путь к файлу для сохранения итогового JSON-отчёта |
