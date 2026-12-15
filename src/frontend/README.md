# CNC Manager Frontend

Веб-интерфейс для мониторинга и управления CNC-станками (FDM/SLS 3D-принтеры, лазеры и др.) через WebSocket API Go-бэкенда.

## Скрипты

```bash
npm install
npm run dev      # локальная разработка (WS по умолчанию -> ws://<host>:8080/ws)
npm run lint     # проверка ESLint
npm run build    # сборка single-file бандла в dist/index.html
```

Для деплоя собранного файла на Go-сервер используйте `./buildAndMove.sh`.

## Структура `src/`

- `api/wsClient.js` — WebSocket-клиент с автопереподключением, `request/ack/error` и обработкой сырых массивов `GetRegistry`.
- `api/cncApi.js` — функции взаимодействия с Go-бэкендом (`connect`, `disconnect`, `reconnect`, `GetMachines`, `GetRegistry`, `command`, `executeTask`).
- `api/normalizers.js` — парсинг и нормализация `CNC_DTO` (включая массив JSON-строк от `GetMachines`), `Extras` (FDM температуры и вентиляторы), логов и реестра.
- `context/CncContext.jsx` — единое состояние приложения и подписки WebSocket.
- `context/LocalizationContext.jsx` + `locales/` — локализация (`ru` / `en`).
- `components/` — модульные UI-компоненты (`Header`, `MachinesTable`, `DevicePanel`, `LogsPanel`, `MachinesRegistry`, `ConnectionModal`).

## WebSocket API (`/ws`)

| Направление | Тип | Формат |
|---|---|---|
| Client → Server | `connect` | `{ TypeOfConnection: "COM" \| "IP" \| "WIFI", ConnectionData, UniqueKey? }` |
| Client → Server | `disconnect` | `{ UniqueKey }` |
| Client → Server | `reconnect` | `{ uniqueKey }` |
| Client → Server | `GetMachines` | `{}` |
| Client → Server | `GetRegistry` | `{}` |
| Client → Server | `command` | `{ uniqueKey, gcode }` |
| Client → Server | `executeTask` | `{ uniqueKey, fileName, fileData /* base64 */ }` |
| Server → Client | `printers` | `CNC_DTO` или `string[]` (JSON-строки `CNC_DTO`) |
| Server → Client | `status` | `{ online, printing, offline, total }` |
| Server → Client | `systemInfo` | `{ uptime, activeConnections }` |
| Server → Client | `log` | `{ id, timestamp /* unix sec */, level, message }` |
| Server → Client | raw `CNC_DTO[]` | ответ на `GetRegistry` |
