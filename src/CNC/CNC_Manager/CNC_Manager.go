package cncmanager

import (
	"CNCManager/src/CNC"
	CNCService "CNCManager/src/CNC/CNCService"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotFound  = errors.New("device not found")
	ErrEmptyName = errors.New("device name is empty")
)

type CNCManager struct {
	IsChangeTable    chan []byte
	TimeIsChanged    chan []byte
	NewDataCncBuffer chan []byte
	IsStatusChanged  chan []byte
	Logs             chan CNCService.Log

	online  int
	offline int
	working int
	total   int

	Machines sync.Map
	db       Database
}

func (m *CNCManager) InitManager(sqlPath string) {
	m.IsChangeTable = make(chan []byte)
	m.TimeIsChanged = make(chan []byte)
	m.NewDataCncBuffer = make(chan []byte, 100)
	m.IsStatusChanged = make(chan []byte)
	m.Logs = make(chan CNCService.Log, 128)

	go func() {
		seconds := 0
		trig := make(chan struct{}, 1)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()

		go func() {
			for range ticker.C {
				trig <- struct{}{}
			}
		}()
		for range trig {
			seconds += 60
			curTime := seconds
			days := curTime / 86400
			curTime %= 86400
			hours := curTime / 3600
			curTime %= 3600
			minutes := curTime / 60
			m.TimeIsChanged <- []byte(fmt.Sprintf("%dd %dh %dm", days, hours, minutes))
		}
	}()

	m.db.InitDb()
	devices := m.db.RestoreSettings()

	go func() {
		for _, device := range devices {
			core := CNC.NewCNCCore()
			core.SetDTO(device)
			m.Machines.Store(device.UniqueKey, core)
			if err := m.fullConnectDevice(core); err != nil {
				continue
			}
		}
	}()
}

func (m *CNCManager) getMachine(key string) (*CNC.CNCCore, bool) {
	val, ok := m.Machines.Load(key)
	if !ok {
		return nil, false
	}
	cnc, ok := val.(*CNC.CNCCore)
	return cnc, ok
}

func (m *CNCManager) saveDevices() error {
	devicesDto := make([]CNCService.CNC_DTO, 0)
	m.Machines.Range(func(_, value any) bool {
		if device, ok := value.(*CNC.CNCCore); ok {
			devicesDto = append(devicesDto, device.GetDTO())
		}
		return true
	})
	return m.db.SaveSetting(devicesDto)
}

func (m *CNCManager) AddDevice(name, connectionStr string) error {
	if strings.TrimSpace(name) == "" {
		return ErrEmptyName
	}

	key := m.GenerateUniqueKey()
	dto := CNCService.CNC_DTO{
		CNCName:          name,
		ConnectionString: connectionStr,
		UniqueKey:        key,
	}
	core := CNC.NewCNCCore()
	core.SetDTO(dto)
	m.Machines.Store(key, core)

	go m.saveDevices()
	return nil
}

func (m *CNCManager) UpdateDevice(key, connectionStr, name string) error {
	device, found := m.getMachine(key)
	if !found {
		return ErrNotFound
	}

	dto := device.GetDTO()
	dto.CNCName = name
	dto.ConnectionString = connectionStr
	device.SetDTO(dto)

	if err := m.saveDevices(); err != nil {
		return err

	}
	return nil
}

func (m *CNCManager) DeleteDevice(key string) error {
	val, loaded := m.Machines.LoadAndDelete(key)
	if !loaded {
		return ErrNotFound
	}

	if device, ok := val.(*CNC.CNCCore); ok && device != nil {
		device.CloseConnection("Device deleted")
	}

	return m.saveDevices()
}

func (m *CNCManager) Connect(key string) error {
	device, ok := m.getMachine(key)
	if !ok {
		return ErrNotFound
	}
	return m.fullConnectDevice(device)
}

func (m *CNCManager) fullConnectDevice(cnc *CNC.CNCCore) error {
	if err := cnc.Connect(); err != nil {
		return err
	}
	if err := cnc.InitDevice(); err != nil {
		return err
	}
	m.StartCNC(cnc)
	return nil
}

func (m *CNCManager) Disconnect(key string) error {
	cnc, found := m.getMachine(key)
	if !found {
		return ErrNotFound
	}
	cnc.CloseConnection("User interrupt")
	return nil
}

func (m *CNCManager) StartCNC(cnc *CNC.CNCCore) {
	m.IsChangeTable <- []byte(m.GetJson())
	go m.UpdateMachineData(cnc)
	go cnc.CNCStart()
}

func (m *CNCManager) GetTimeChange() []byte {
	return <-m.TimeIsChanged
}

func (m *CNCManager) UpdateMachineData(machine *CNC.CNCCore) {
	m.online++
	defer func() { m.online-- }()
	m.notifyStatusChange()

	for {
		select {
		case <-machine.IsChange:
			data, err := machine.GetJson()
			if err != nil {
				log.Println(err)
				continue
			}
			m.NewDataCncBuffer <- data
		case entry := <-machine.Logs:
			m.Logs <- entry
		case <-machine.IsClose:
			m.notifyStatusChange()
			return
		}
	}
}

func (m *CNCManager) notifyStatusChange() {
	m.IsStatusChanged <- []byte(
		fmt.Sprintf(
			`{"type":"status","data":{"online":%d,"printing":%d,"offline":%d,"total":%d}}`,
			m.online, m.working, m.offline, m.total,
		),
	)
}

func (m *CNCManager) GetStatus() []byte {
	return <-m.IsStatusChanged
}

func (m *CNCManager) GetTable() []byte {
	return <-m.IsChangeTable
}

func (m *CNCManager) GetNewCncData() []byte {
	return <-m.NewDataCncBuffer
}

func (m *CNCManager) ExecuteTask(key, filename string, fileData []byte) error {
	cnc, found := m.getMachine(key)
	if !found {
		return ErrNotFound
	}
	if err := cnc.StartTask(fileData); err != nil {
		return err
	}
	go m.db.CncReportToTask(key, filename, fileData)
	return m.db.SaveDeviceFile(key, filename, fileData)
}

func (m *CNCManager) Reconnect(key string) error {
	cnc, found := m.getMachine(key)
	if !found {
		return ErrNotFound
	}

	select {
	case <-cnc.IsClose:
		return m.fullConnectDevice(cnc)
	default:
		return errors.New("device is already connected")
	}
}

func (m *CNCManager) GetJson() string {
	cncs := make([]string, 0)
	var rangeErr error

	m.Machines.Range(func(_, value any) bool {
		machine, ok := value.(*CNC.CNCCore)
		if !ok {
			return true
		}
		js, err := machine.GetJson()
		if err != nil {
			log.Println(err)
			rangeErr = err
			return false
		}
		cncs = append(cncs, string(js))
		return true
	})
	if rangeErr != nil {
		return ""
	}

	jsonData, err := json.Marshal(cncs)
	if err != nil {
		log.Printf("Error marshaling CNCs to JSON: %v", err)
		return "[]"
	}
	return string(jsonData)
}

func (m *CNCManager) GetLog() CNCService.Log {
	return <-m.Logs
}

func (m *CNCManager) SendGCode(gcode, key string) error {
	cnc, found := m.getMachine(key)
	if !found {
		return ErrNotFound
	}

	commands := strings.Split(gcode, "\n")
	go func() {
		for _, val := range commands {
			val = strings.TrimSpace(val)
			if val == "" {
				continue
			}
			if err := cnc.SendGCode([]byte(val)); err != nil {
				log.Println(err)
			}
		}
	}()

	return nil
}

func (m *CNCManager) GenerateUniqueKey() string {
	for {
		key := GenerateRandomKey()
		if m.isUnique(key) {
			return key
		}
	}
}

func (m *CNCManager) isUnique(key string) bool {
	_, found := m.Machines.Load(key)
	return !found
}

func (m *CNCManager) ResumeTask(key string) error {
	cnc, ok := m.getMachine(key)
	if !ok {
		return ErrNotFound
	}
	cnc.ResumeTask()
	return nil
}

func (m *CNCManager) StopTask(key string) error {
	cnc, ok := m.getMachine(key)
	if !ok {
		return ErrNotFound
	}
	cnc.StopTask()
	return nil
}

func (m *CNCManager) PauseTask(key string) error {
	cnc, ok := m.getMachine(key)
	if !ok {
		return ErrNotFound
	}
	cnc.PauseTask()
	return nil
}

func GenerateRandomKey() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buf)
}

func (m *CNCManager) GetFilesList(key string) []string {
	return m.db.GetDeviceFileList(key)
}
func (m *CNCManager) GetFileData(key, filename string) []byte {
	return m.db.GetDeviceFile(key, filename)
}
