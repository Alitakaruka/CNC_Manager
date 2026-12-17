package Server

import (
	cncmanager "CNCManager/src/CNC/CNC_Manager"
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	_ "modernc.org/sqlite"
)

// go:embed files/index.html
var ServerFile embed.FS

type CNCServer struct {
	Hub     *Hub
	Manager cncmanager.CNCManager
	mux     *http.ServeMux
	port    string
	Adrr    string
}

func (PS *CNCServer) InitServer(port, addr, sqlPath string, maxlogs int) {

	PS.port = port
	PS.Adrr = addr

	PS.Hub = NewHub(maxlogs)
	go PS.Hub.Run()

	// Service.InitPrinters()
	PS.Manager.InitManager(sqlPath)
	PS.mux = http.NewServeMux()
	// fs := http.FS(ServerFile)
	// PS.mux.Handle("/", http.FileServer(fs))
	PS.mux.HandleFunc("/", mainHandled)
	PS.mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		ServeWs(PS.Hub, PS.WsCallBack, w, r)
	})
}

func CatchPanic(context string) {
	if r := recover(); r != nil {
		log.Printf("[PANIC in %s] %v", context, r)
	}
}

func (PS *CNCServer) Serve() {
	defer CatchPanic("main")

	go PS.UpdateLogs()
	go PS.UpdateTable()
	go PS.UpdateCNCData()
	go PS.UpdateStatus()
	go PS.UpdateTimer()

	log.Printf("Server started: %s\n", PS.Adrr+":"+PS.port)
	err := http.ListenAndServe(PS.Adrr+":"+PS.port, PS.mux)
	if err != nil {
		log.Println(err)
		panic(err)
	}

}

func mainHandled(w http.ResponseWriter, r *http.Request) {
	http.ServeFile(w, r, "src/backend/files/index.html")
}

func (PS *CNCServer) WsCallBack(client *Client, message []byte) {
	Responce := PS.ExecuteWSMessage(message)
	client.WriteMessage(Responce)
}

func (PS *CNCServer) ExecuteWSMessage(msg []byte) []byte {
	var WSmsg WSMessage
	err := json.Unmarshal([]byte(msg), &WSmsg)
	if err != nil {
		log.Println(err)
	}

	fmt.Printf("WSmsg.Type: %v\n", WSmsg.Type)
	fmt.Printf("msg: %v\n", string(msg))
	switch WSmsg.Type {
	case "connect":
		return PS.connect(WSmsg)
	case "addDevice":
		return PS.AddDevice(WSmsg)
	case "updateDevice":
		return PS.UpgradeDevice(WSmsg)
	case "deleteDevice":
		return PS.DeleteDevice(WSmsg)
	case "disconnect":
		return PS.disconnect(WSmsg)
	case "reconnect":
		return PS.reconnect(WSmsg)
	case "GetMachines":
		return PS.getMachines(WSmsg)
	case "GetRegistry":
		return PS.getRegistry(WSmsg)
	case "command":
		return PS.commandGcode(WSmsg)
	case "executeTask":
		return PS.executeTask(WSmsg)
	case "pauseTask", "resumeTask", "stopTask":
		PS.chargeTaskState(WSmsg, WSmsg.Type)
	}

	return WEB_Socket_ERROR(WSmsg.ReqId, "Undefinde command")
}

func (PS *CNCServer) UpdateCNCData() {
	for {
		// Send CNC machines data
		Data := PS.Manager.GetNewCncData()
		if len(Data) != 0 && string(Data) != "[]" {
			cncsMsg := fmt.Sprintf(`{"type":"printers","data":%s}`, Data)
			PS.Hub.Send([]byte(cncsMsg), false)
		}
	}
}

func (PS *CNCServer) UpdateTable() {
	for {
		// Send CNC machines data
		Data := PS.Manager.GetTable()
		if len(Data) != 0 && string(Data) != "[]" {
			cncsMsg := fmt.Sprintf(`{"type":"printers","data":%s}`, Data)
			PS.Hub.Send([]byte(cncsMsg), false)
		}
	}
}

func (PS *CNCServer) UpdateTimer() {
	for {
		JsonData := PS.Manager.GetTimeChange()
		dataSec := struct {
			Uptime            string `json:"uptime"`
			ActiveConnections int    `json:"activeConnections"`
		}{Uptime: string(JsonData),
			ActiveConnections: int(PS.Hub.ActiveUsers)}
		jsonData, _ := json.Marshal(dataSec)

		// fmt.Printf("PS.Hub.ActiveUsers: %v\n", PS.Hub.ActiveUsers)
		resp := WSMessage{
			Type: "systemInfo",
			Data: jsonData,
		}
		res, _ := json.Marshal(resp)
		// fmt.Printf("res: %v\n", string(res))
		PS.Hub.Send(res, false)
	}
}

func (PS *CNCServer) UpdateStatus() {
	for {
		status := PS.Manager.GetStatus()
		// fmt.Printf("status: %v\n", string(status))
		PS.Hub.Send(status, false)
	}
}

func (PS *CNCServer) UpdateLogs() {
	id := uint32(1)
	for {
		Log := PS.Manager.GetLog()
		js := WEB_Socket_LOG(id, uint32(time.Now().Unix()), Log.Level, Log.Message)
		id++
		PS.Hub.Send(js, true)
	}
}

func (PS *CNCServer) connect(msg WSMessage) []byte {
	key := cncmanager.UniqueKey{}
	json.Unmarshal(msg.Data, &key)
	err := PS.Manager.Connect(key.Key)
	if err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}
	return WEB_Socket_ACK(msg.ReqId, true)
}

func (PS *CNCServer) disconnect(msg WSMessage) []byte {
	fmt.Println(string(msg.Data))
	con := cncmanager.UniqueKey{}
	json.Unmarshal(msg.Data, &con)

	err := PS.Manager.Disconnect(con.Key)

	if err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}
	return WEB_Socket_ACK(msg.ReqId, true)
}

func (PS *CNCServer) reconnect(msg WSMessage) []byte {
	con := struct {
		UniqueKey string `json:"uniqueKey"`
	}{}
	json.Unmarshal(msg.Data, &con)
	err := PS.Manager.Reconnect(con.UniqueKey)
	if err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}
	return WEB_Socket_ACK(msg.ReqId, true)
}

func (PS *CNCServer) getMachines(msg WSMessage) []byte {
	cncsJson := PS.Manager.GetJson()
	if cncsJson != "" && cncsJson != "[]" {
		cncsMsg := fmt.Sprintf(`{"type":"printers","data":%s}`, cncsJson)
		PS.Hub.Send([]byte(cncsMsg), false)
	}
	return WEB_Socket_ACK(msg.ReqId, true)
}

func (PS *CNCServer) getRegistry(msg WSMessage) []byte {
	// reg := PS.Manager.GetRegistry()
	// PS.Hub.Send(reg, false)
	return WEB_Socket_ACK(msg.ReqId, true)
}

func (PS *CNCServer) commandGcode(msg WSMessage) []byte {
	Command := struct {
		Gcode     string `json:"gcode"`
		UniqueKey string `json:"uniqueKey"`
	}{}

	err := json.Unmarshal(msg.Data, &Command)
	if err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}
	err = PS.Manager.SendGCode(Command.Gcode, Command.UniqueKey)
	if err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}
	return WEB_Socket_ACK(msg.ReqId, true)
}

func (PS *CNCServer) executeTask(msg WSMessage) []byte {
	task := struct {
		UniqueKey string `json:"uniqueKey"`
		FileName  string `json:"fileName"`
		FileData  []byte `json:"fileData"`
	}{}
	err := json.Unmarshal(msg.Data, &task)
	if err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}

	err = PS.Manager.ExecuteTask(task.UniqueKey, task.FileName, (task.FileData))
	if err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}
	return WEB_Socket_ACK(msg.ReqId, true)
}

func (PS *CNCServer) chargeTaskState(msg WSMessage, charge string) []byte {
	dt := struct {
		UniqueKey string `json:"uniqueKey"`
	}{}
	err := json.Unmarshal(msg.Data, &dt)
	if err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}

	switch charge {
	case "pauseTask":
		err = PS.Manager.PauseTask(dt.UniqueKey)
	case "resumeTask":
		err = PS.Manager.ResumeTask(dt.UniqueKey)
	case "stopTask":
		err = PS.Manager.StopTask(dt.UniqueKey)
	}
	if err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}
	return WEB_Socket_ACK(msg.ReqId, true)
}

func (PS *CNCServer) AddDevice(msg WSMessage) []byte {
	data := struct {
		CNCName          string `json:"CNCName"`
		CncType          string `json:"CncType"`
		TypeOfConnection string `json:"typeOfConnection"`
		ConnectionMethod string `json:"connectionMethod"`
		Firmware         string `json:"firmware"`
		FileStorage      bool   `json:"fileStorage"`
		StorageFilesFMT  string `json:"storageFilesFMT"`
		Immutable        struct {
			Width  int `json:"width"`
			Length int `json:"length"`
			Height int `json:"height"`
		} `json:"immutable"`
		Light struct {
			HasLight bool `json:"hasLight"`
			RgbLight bool `json:"rgbLight"`
		} `json:"light"`
	}{}
	if err := json.Unmarshal(msg.Data, &data); err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}
	err := PS.Manager.AddDevice(data.CNCName, data.TypeOfConnection)
	if err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}

	return WEB_Socket_ACK(msg.ReqId, true)
}

func (PS *CNCServer) UpgradeDevice(msg WSMessage) []byte {
	data := struct {
		UniqueKey        string `json:"uniqueKey"`
		CNCName          string `json:"CNCName"`
		CncType          string `json:"CncType"`
		TypeOfConnection string `json:"typeOfConnection"`
		ConnectionMethod string `json:"connectionMethod"`
		Firmware         string `json:"firmware"`
		FileStorage      bool   `json:"fileStorage"`
		StorageFilesFMT  string `json:"storageFilesFMT"`
		Immutable        struct {
			Width  int `json:"width"`
			Length int `json:"length"`
			Height int `json:"height"`
		} `json:"immutable"`
		Light struct {
			HasLight bool `json:"hasLight"`
			RgbLight bool `json:"rgbLight"`
		} `json:"light"`
	}{}
	if err := json.Unmarshal(msg.Data, &data); err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}
	err := PS.Manager.UpgradeDevice(data.UniqueKey, data.TypeOfConnection)
	if err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}

	return WEB_Socket_ACK(msg.ReqId, true)
}

func (PS *CNCServer) DeleteDevice(msg WSMessage) []byte {
	data := struct {
		UniqueKey string `json:"uniqueKey"`
	}{}
	if err := json.Unmarshal(msg.Data, &data); err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}
	if err := PS.Manager.DeleteDevice(data.UniqueKey); err != nil {
		return WEB_Socket_ERROR(msg.ReqId, err.Error())
	}

	return WEB_Socket_ACK(msg.ReqId, true)
}
