package Service

import (
	"CNCManager/CNC"
	CNCService "CNCManager/CNC/CNCService"
	"CNCManager/Service/DataBase"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
)

type ConnectionData struct {
	TypeOfConnection string
	ConnectionData   string
	UniqueKey        string
}

type UniqueKey struct {
	Key string `json:"UniqueKey"`
}
type CNCManager struct {
	IsChargeTable    chan []byte
	TimeIsCharged    chan []byte
	NewDataCncBuffer chan []byte
	IsStatusCharge   chan []byte
	Logs             chan CNCService.Log

	online  int
	ofline  int
	working int
	total   int

	CNC_Machines []*CNC.CNCCore
	DataBase     DataBase.CNCRepository
}

func (CNC_M *CNCManager) InitManager(sqlPath string) {
	CNC_M.IsChargeTable = make(chan []byte)
	CNC_M.TimeIsCharged = make(chan []byte)
	CNC_M.NewDataCncBuffer = make(chan []byte, 100)
	CNC_M.IsStatusCharge = make(chan []byte)
	CNC_M.Logs = make(chan CNCService.Log, 128)

	//TimerUpgrade
	go func() {
		seconds := 0

		Trig := make(chan struct{}, 1)
		ticker := time.NewTicker(time.Second * 60)
		defer ticker.Stop()

		go func() {
			for range ticker.C {
				Trig <- struct{}{}
			}
		}()
		for range Trig {
			seconds += 60
			curTime := seconds
			days := curTime / 86400
			curTime %= 86400
			hours := curTime / 3600
			curTime %= 3600
			minutes := curTime / 60
			curTime %= 60
			CNC_M.TimeIsCharged <- []byte(fmt.Sprintf("%dd %dh %dm", days, hours, minutes))
		}
	}()

	CNC_M.DataBase.InitRepository(sqlPath)
	// machines := CNC_M.DataBase.GetAllMachines()
	// for _, machine := range machines {
	// 	machine := machine
	// 	machine.Connection = CNC.GetConnector(machine.DTO.ConnectionData, machine.DTO.ConnectionString)
	// 	if machine.Connection != nil {
	// 		go func() {
	// 			err := machine.Reconnect()
	// 			if err != nil {
	// 				log.Println(err)
	// 				return
	// 			}
	// 			err = machine.InitDevice()
	// 			if err != nil {
	// 				log.Println(err)
	// 				return
	// 			}
	// 			machine.CNCStart()
	// 		}()

	// 	} else {
	// 		machine.WriteLog(CNCService.LogLevelWarning, "Failed to connect to the machine")
	// 	}
	// 	CNC_M.CNC_Machines = append(CNC_M.CNC_Machines, machine)
	// }
}

func (CNC_M *CNCManager) Connect(conData ConnectionData) error {
	if index, find := CNC_M.findByConnectionData(conData); find {
		select {
		case <-CNC_M.CNC_Machines[index].IsClose:
			return CNC_M.reconect(index)
		case <-CNC_M.CNC_Machines[index].IsConnecting:
			return errors.New("CNC connecting now. Wait.")
		default:
			return errors.New("CNC is already connected")
		}
	}

	newCNC, ex := CNC.Connect(conData.TypeOfConnection, conData.ConnectionData)
	if ex != nil {
		return ex
	}
	err := newCNC.InitDevice()

	if err != nil {
		newCNC.CloseConnection(err.Error())
		return err
	}
	dto := newCNC.GetDTO()
	if conData.UniqueKey == "" {
		dto.UniqueKey = CNC_M.GenerateUniqueKey()
	} else {
		dto.UniqueKey = conData.UniqueKey
	}
	newCNC.SetDTO(dto)
	CNC_M.CNC_Machines = append(CNC_M.CNC_Machines, newCNC)

	CNC_M.StartCNC(newCNC)
	newCNC.WriteLog(CNCService.LogLevelSuccess, "Successfully connected")

	return nil
}

func (CNC_M *CNCManager) Disconnect(Key string) error {
	DeviceId, find := CNC_M.findByKey(Key)

	fmt.Printf("Key: %v\n", Key)

	if !find {
		return errors.New("The device is not find!")
	}

	Machine := CNC_M.CNC_Machines[DeviceId]
	Machine.CloseConnection("User interrupt")

	return nil
}

func (CNC_M *CNCManager) StartCNC(cnc *CNC.CNCCore) {
	CNC_M.IsChargeTable <- []byte(CNC_M.GetJson())
	go CNC_M.DataBase.AddMachine(cnc)
	go CNC_M.UpdateMachineData(cnc)
	go cnc.CNCStart()
}
func (CNC_M *CNCManager) UpdateLogs() {

}

func (CNC_M *CNCManager) GetTimeCharge() []byte {
	return <-CNC_M.TimeIsCharged
}

func (CNC_M *CNCManager) UpdateMachineData(Machine *CNC.CNCCore) {
	CNC_M.online++
	defer func() { CNC_M.online-- }()
	CNC_M.chargeStatus()
	for {
		select {
		case <-Machine.IsCharge:
			json, err := Machine.GetJson()
			if err != nil {
				log.Println(err)
				continue
			}
			CNC_M.NewDataCncBuffer <- json

		case log := <-Machine.Logs:
			CNC_M.Logs <- log
		case <-Machine.IsClose:
			CNC_M.chargeStatus()
			return
		}
	}
}

func (CNC_M *CNCManager) chargeStatus() {
	CNC_M.IsStatusCharge <- []byte(
		fmt.Sprintf(
			`{"type":"status","data":{"online":%d,"printing":%d,"offline":%d,"total":%d}}`,
			CNC_M.online, CNC_M.working, CNC_M.ofline, CNC_M.total))
}

func (CNC_M *CNCManager) GetStatus() []byte {
	return <-CNC_M.IsStatusCharge
}

func (CNC_M *CNCManager) GetTable() []byte {
	return <-CNC_M.IsChargeTable
}

func (M *CNCManager) GetNewCncData() []byte {
	return <-M.NewDataCncBuffer
}

func (CNC_M *CNCManager) findByConnectionData(ConData ConnectionData) (int, bool) {
	for ind, CNC := range CNC_M.CNC_Machines {
		DTO := CNC.GetDTO()
		if DTO.TypeOfConnection == ConData.TypeOfConnection &&
			DTO.TypeOfConnection == ConData.ConnectionData {
			return ind, true
		}
	}
	return 0, false
}

func (CNC_M *CNCManager) findByKey(key string) (int, bool) {
	for ind, CNC := range CNC_M.CNC_Machines {
		DTO := CNC.GetDTO()
		if DTO.UniqueKey == key {
			return ind, true
		}
	}
	return 0, false
}

func (CNC_M *CNCManager) ExecuteTask(key string, byteFile []byte) error {
	if index, find := CNC_M.findByKey(key); find {
		cnc := CNC_M.CNC_Machines[index]
		err := cnc.StartTask(byteFile)
		if err != nil {
			return err
		}

	} else {
		return errors.New("cnc not found")
	}
	return nil
}

func (CNC_M *CNCManager) reconect(index int) error {
	cnc := CNC_M.CNC_Machines[index]
	err := cnc.Reconnect()
	if err != nil {
		return err
	}
	err = cnc.InitDevice()
	if err != nil {
		return err
	}
	CNC_M.StartCNC(cnc)

	return nil
}

func (CNC_M *CNCManager) Reconnect(uniqueKey string) error {

	if ind, ok := CNC_M.findByKey(uniqueKey); ok {
		select {
		case <-CNC_M.CNC_Machines[ind].IsClose:
			return CNC_M.reconect(ind)
		default:
			return errors.New("the device is already connect")
		}
	}

	// if DTO := CNC_M.DataBase.FindByKey(uniqueKey); DTO != nil {
	// 	Con := ConnectionData{}
	// 	Con.ConnectionData = DTO.ConnectionData
	// 	Con.TypeOfConnection = DTO.ConnectionType
	// 	Con.UniqueKey = uniqueKey
	// 	return CNC_M.Connect(Con)
	// }

	return errors.New("the device not found")
}

func (CNC_M *CNCManager) GetJson() string {
	CNCs := make([]string, 0, len(CNC_M.CNC_Machines))

	for _, machine := range CNC_M.CNC_Machines {
		js, err := machine.GetJson()
		if err != nil {
			log.Println(err)
			return ""
		}
		CNCs = append(CNCs, string(js))
	}

	jsonData, err := json.Marshal(CNCs)
	if err != nil {
		log.Printf("Error marshaling CNCs to JSON: %v", err)
		return "[]"
	}
	return string(jsonData)
}

func getMachineTypeName(machineType int) string {
	if name, ok := CNCService.MachinesTypes[machineType]; ok {
		return name
	}
	return "Unknown"
}

func (CNC_M *CNCManager) GetLog() CNCService.Log {
	return <-CNC_M.Logs
}

func (CNC_M *CNCManager) SendGCode(GCode, Key string) error {
	ind, find := CNC_M.findByKey(Key)
	if !find {
		return errors.New("the device not found")
	}

	cnc := CNC_M.CNC_Machines[ind]
	commands := strings.Split(GCode, "\n")
	go func() {
		for _, val := range commands {
			val = strings.TrimSpace(val)
			if val == "" {
				continue
			}
			err := cnc.SendMessage([]byte(val + CNCService.EndOfData))
			if err != nil {
				log.Println(err)
			}
		}
	}()

	return nil
}

func (CNC_M *CNCManager) GenerateUniqueKey() string {
	for {
		key := GenerateRandomKey()
		if CNC_M.isUnique(key) {
			return key
		}
	}
}

func (CNC_M *CNCManager) isUnique(key string) bool {
	for _, CNC := range CNC_M.CNC_Machines {
		DTO := CNC.GetDTO()
		if DTO.UniqueKey == key {
			return false
		}
	}
	return true
}

func GenerateRandomKey() string {
	bytes := make([]byte, 8)
	if _, err := rand.Read(bytes); err != nil {
		panic(err)
	}
	return hex.EncodeToString(bytes)
}

func (CNC_M *CNCManager) UploadFile(key, filename string, file []byte) error {
	index, ok := CNC_M.findByKey(key)
	if !ok {
		return errors.New("the device doesnt find")
	}
	CNC_M.CNC_Machines[index].UploadFile(filename, file)

	return nil
}

func (CNC_M *CNCManager) GetRegistry() []byte {
	DTOs := CNC_M.DataBase.GetAllMachines()
	res, err := json.Marshal(DTOs)

	if err != nil {
		log.Println(err)
		return make([]byte, 0)
	}
	return res
}
