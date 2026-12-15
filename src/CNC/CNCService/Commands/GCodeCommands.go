package gcode

// ============================================================
// COMMON COMMANDS
// Совместимые по основному назначению команды Marlin, RRF, Klipper.
// ============================================================

const (
	// Movement
	Move        = "G0"
	LinearMove  = "G1"
	Dwell       = "G4"
	Home        = "G28"
	SetPosition = "G92"

	// Coordinate modes
	AbsolutePosition = "G90"
	RelativePosition = "G91"

	// Extrusion modes
	AbsoluteExtrusion = "M82"
	RelativeExtrusion = "M83"

	// Temperature
	SetHotendTemperature  = "M104"
	GetTemperature        = "M105"
	WaitHotendTemperature = "M109"

	SetBedTemperature  = "M140"
	WaitBedTemperature = "M190"

	// Fans
	SetFanSpeed = "M106"
	FanOff      = "M107"

	// Motion
	DisableSteppers = "M84"
	FinishMoves     = "M400"

	// Overrides
	SetFeedratePercentage = "M220"
	SetFlowPercentage     = "M221"

	// Information
	GetCurrentPosition = "M114"
	Identification     = "M115"

	// Emergency
	EmergencyStop = "M112"
)

// ============================================================
// MARLIN COMMANDS
// Команды, специфичные для Marlin или его экосистемы.
// ============================================================

const (
	// EEPROM
	MarlinSaveSettings   = "M500"
	MarlinLoadSettings   = "M501"
	MarlinResetSettings  = "M502"
	MarlinReportSettings = "M503"

	// Bed leveling
	MarlinBedLeveling      = "G29"
	MarlinBedLevelingState = "M420"
	MarlinSetMeshValue     = "M421"

	// Calibration
	MarlinProbeRepeatability = "M48"
	MarlinSetProbeOffset     = "M851"
	MarlinBabyStep           = "M290"

	// PID
	MarlinSetHotendPID = "M301"
	MarlinSetBedPID    = "M304"
	MarlinPIDAutotune  = "M303"

	// Filament
	MarlinFilamentChange = "M600"
	MarlinLoadFilament   = "M701"
	MarlinUnloadFilament = "M702"
	MarlinFilamentRunout = "M412"

	// Firmware retraction
	MarlinRetract = "G10"
	MarlinRecover = "G11"

	// Diagnostics
	MarlinReportEndstops = "M119"
	MarlinDebugLevel     = "M111"
	MarlinQuickStop      = "M410"

	// Host communication
	MarlinSetLCDMessage     = "M117"
	MarlinSerialPrint       = "M118"
	MarlinTemperatureReport = "M155"

	// Power
	MarlinPowerOn  = "M80"
	MarlinPowerOff = "M81"

	// Firmware
	MarlinFirmwareUpdate = "M997"
	MarlinRestart        = "M999"
)

// ============================================================
// REP RAP FIRMWARE COMMANDS
// Команды RepRapFirmware.
// ============================================================

const (
	// Object model
	RRFQueryObjectModel = "M409"
	RRFLegacyStatus     = "M408"

	// Configuration
	RRFCreateDevice  = "M950"
	RRFConfigureAxes = "M584"
	RRFConfigureTool = "M563"
	RRFCompatibility = "M555"

	// Motion
	RRFSavePosition    = "G60"
	RRFRestorePosition = "G61"
	RRFBedProbe        = "G30"

	// Heater and probe configuration
	RRFSetHeaterModel = "M307"
	RRFConfigureProbe = "M558"
	RRFSetProbeStatus = "G31"

	// Diagnostics
	RRFDiagnostics = "M122"
)

// ============================================================
// KLIPPER COMMANDS
// Именованные команды Klipper.
// Не являются стандартными числовыми G-code-командами.
// ============================================================

const (
	// Firmware
	KlipperFirmwareRestart = "FIRMWARE_RESTART"
	KlipperRestart         = "RESTART"
	KlipperSaveConfig      = "SAVE_CONFIG"

	// Temperature
	KlipperSetHeaterTemperature = "SET_HEATER_TEMPERATURE"
	KlipperTurnOffHeaters       = "TURN_OFF_HEATERS"

	// Motion
	KlipperSetVelocityLimit   = "SET_VELOCITY_LIMIT"
	KlipperSetPressureAdvance = "SET_PRESSURE_ADVANCE"

	// Bed leveling
	KlipperBedMeshCalibrate = "BED_MESH_CALIBRATE"
	KlipperBedMeshProfile   = "BED_MESH_PROFILE"

	// Diagnostics
	KlipperQueryEndstops = "QUERY_ENDSTOPS"
	KlipperGetPosition   = "GET_POSITION"

	// Fans
	KlipperSetFanSpeed = "SET_FAN_SPEED"

	// Extruder
	KlipperSyncExtruderMotion          = "SYNC_EXTRUDER_MOTION"
	KlipperSetExtruderRotationDistance = "SET_EXTRUDER_ROTATION_DISTANCE"
)

// ============================================================
// COMMANDS WITH DIFFERENT IMPLEMENTATIONS
//
// Эти команды намеренно НЕ вынесены в общие константы.
// Их семантика, параметры или результат выполнения
// отличаются между прошивками.
//
// MARLIN:
// RRF:
// KLIPPER:
// ============================================================

// G29 - Bed leveling
//
// Marlin:
//   Запускает процедуру автоматического выравнивания стола.
//   Поведение зависит от выбранного алгоритма leveling.
//
// RepRapFirmware:
//   Выполняет probing и построение сетки стола.
//   Режим зависит от конфигурации и параметров команды.
//
// Klipper:
//   Обычно реализуется через BED_MESH_CALIBRATE.
//   G29 может быть реализован пользовательским макросом.
//
// ------------------------------------------------------------

// M500 - Save settings
//
// Marlin:
//   Сохраняет настройки в EEPROM.
//
// RepRapFirmware:
//   Сохраняет параметры в config-override.g.
//
// Klipper:
//   Использует SAVE_CONFIG для сохранения конфигурации.
//   M500 не является стандартной командой Klipper.
//
// ------------------------------------------------------------

// M501 - Load settings
//
// Marlin:
//   Загружает настройки из EEPROM.
//
// RepRapFirmware:
//   Не имеет полностью эквивалентного поведения
//   в стандартном виде.
//
// Klipper:
//   Использует механизм конфигурации и RESTART.
//   M501 не является стандартной командой Klipper.
//
// ------------------------------------------------------------

// M502 - Reset settings
//
// Marlin:
//   Восстанавливает заводские настройки.
//
// RepRapFirmware:
//   Использует собственные механизмы конфигурации.
//
// Klipper:
//   Использует конфигурационные файлы.
//   M502 не является стандартной командой Klipper.
//
// ------------------------------------------------------------

// M303 - PID autotune
//
// Marlin:
//   Запускает PID autotune для нагревателей.
//
// RepRapFirmware:
//   Использует собственные механизмы настройки нагревателей.
//
// Klipper:
//   Использует PID_CALIBRATE.
//
// ------------------------------------------------------------

// M420 - Bed leveling state
//
// Marlin:
//   Включает, отключает и сообщает состояние leveling.
//
// RepRapFirmware:
//   Использует собственные механизмы компенсации стола.
//
// Klipper:
//   Использует BED_MESH_PROFILE и BED_MESH_CLEAR.
//
// ------------------------------------------------------------

// M851 - Probe offset
//
// Marlin:
//   Устанавливает смещение Z-пробы.
//
// RepRapFirmware:
//   Настройка через параметры probing и конфигурацию.
//
// Klipper:
//   Настраивается через конфигурацию probe и связанные
//   команды калибровки.
//
// ------------------------------------------------------------

// G10 / G11 - Firmware retract / recover
//
// Marlin:
//   Firmware retraction и восстановление.
//
// RepRapFirmware:
//   G10 также используется для определения инструмента,
//   поэтому семантика зависит от параметров команды.
//
// Klipper:
//   Поддерживается retract/recover в соответствующей
//   конфигурации.
//
// ------------------------------------------------------------

// M408 - Machine status
//
// Marlin:
//   Не является стандартной командой.
//
// RepRapFirmware:
//   Возвращает информацию о состоянии машины
//   в JSON-подобном формате.
//
// Klipper:
//   Для получения состояния используется STATUS
//   или Moonraker API.
//
// ------------------------------------------------------------

// M409 - Object model
//
// Marlin:
//   Не поддерживается как стандартная команда.
//
// RepRapFirmware:
//   Запрашивает данные Object Model.
//
// Klipper:
//   Используется STATUS и API Server.
//
// ------------------------------------------------------------

// M117 - LCD message
//
// Marlin:
//   Выводит сообщение на LCD.
//
// RepRapFirmware:
//   Выводит сообщение на поддерживаемый дисплей.
//
// Klipper:
//   Обычно реализуется через SET_DISPLAY_TEXT
//   или пользовательские макросы.
//
// ------------------------------------------------------------

// M155 - Automatic temperature reporting
//
// Marlin:
//   Включает автоматическую отправку температуры.
//
// RepRapFirmware:
//   Использует собственные механизмы периодической
//   передачи информации.
//
// Klipper:
//   Температурная информация доступна через API Server
//   и механизмы подписки.
//
// ------------------------------------------------------------

// M600 - Filament change
//
// Marlin:
//   Запускает процедуру смены филамента.
//
// RepRapFirmware:
//   Обычно реализуется макросами.
//
// Klipper:
//   Обычно реализуется макросами PAUSE / RESUME
//   и пользовательской логикой.
//
// ------------------------------------------------------------

// M80 / M81 - Power control
//
// Marlin:
//   Включение и отключение питания.
//
// RepRapFirmware:
//   Управление питанием через соответствующую
//   конфигурацию и механизмы.
//
// Klipper:
//   Обычно реализуется через output_pin,
//   power и пользовательские макросы.
//
// ------------------------------------------------------------

// M122 - Diagnostics
//
// Marlin:
//   Диагностика драйверов и другой аппаратуры
//   в зависимости от сборки.
//
// RepRapFirmware:
//   Диагностическая информация.
//
// Klipper:
//   M122 используется для диагностики драйверов
//   в поддерживаемых конфигурациях.
//
// ------------------------------------------------------------

// M112 - Emergency stop
//
// Marlin:
//   Аварийная остановка.
//
// RepRapFirmware:
//   Аварийное прекращение работы.
//
// Klipper:
//   Останавливает обработку команд и переводит
//   прошивку в shutdown-состояние.
//
// ------------------------------------------------------------

// M109 / M190 - Temperature wait
//
// Marlin:
//   S обычно ожидает нагрева, R ожидает нагрева
//   и охлаждения.
//
// RepRapFirmware:
//   Ожидание достижения целевой температуры.
//
// Klipper:
//   Ожидание стабилизации температуры.
//   Команда всегда ожидает достижения заданной температуры.
