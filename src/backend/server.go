package Server

import (
	cncmanager "CNCManager/src/CNC/CNC_Manager"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"
)

type CNCServer struct {
	Hub     *Hub
	Manager cncmanager.CNCManager
	mux     *http.ServeMux
	port    string
	Addr    string
}

type uniqueKeyPayload struct {
	UniqueKey string `json:"uniqueKey"`
}

type devicePayload struct {
	UniqueKey        string `json:"uniqueKey"`
	CNCName          string `json:"CNCName"`
	CncType          string `json:"CncType"`
	ConnectionString string `json:"connectionString"`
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
}

func (s *CNCServer) InitServer(port, addr, sqlPath string, maxLogs int) {
	s.port = port
	s.Addr = addr

	s.Hub = NewHub(maxLogs)
	go s.Hub.Run()

	s.Manager.InitManager(sqlPath)
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("/", mainHandler)
	s.mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		ServeWs(s.Hub, s.wsCallback, w, r)
	})
}

func CatchPanic(context string) {
	if r := recover(); r != nil {
		log.Printf("[PANIC in %s] %v", context, r)
	}
}

func (s *CNCServer) Serve() {
	defer CatchPanic("main")

	go s.UpdateLogs()
	go s.UpdateTable()
	go s.UpdateCNCData()
	go s.UpdateStatus()
	go s.UpdateTimer()

	log.Printf("Server started: %s\n", s.Addr+":"+s.port)
	if err := http.ListenAndServe(s.Addr+":"+s.port, s.mux); err != nil {
		log.Println(err)
		panic(err)
	}
}

func mainHandler(w http.ResponseWriter, r *http.Request) {
	http.ServeFile(w, r, "src/backend/files/index.html")
}

func (s *CNCServer) wsCallback(client *Client, message []byte) {
	go func() {
		response := s.ExecuteWSMessage(message)
		client.WriteMessage(response)
	}()
}

func (s *CNCServer) ExecuteWSMessage(msg []byte) []byte {
	var wsMsg WSMessage
	if err := json.Unmarshal(msg, &wsMsg); err != nil {
		log.Println(err)
	}

	fmt.Printf("wsMsg: %v\n", string(msg))
	switch wsMsg.Type {
	case "connect":
		return s.connect(wsMsg)
	case "addDevice":
		return s.addDevice(wsMsg)
	case "updateDevice":
		return s.updateDevice(wsMsg)
	case "getDeviceFiles":
		return s.getDeviceFiles(wsMsg)
	case "getReport":
		return s.getDeviceReport(wsMsg)
	case "deleteDevice":
		return s.deleteDevice(wsMsg)
	case "disconnect":
		return s.disconnect(wsMsg)
	case "reconnect":
		return s.reconnect(wsMsg)
	case "GetMachines":
		return s.getMachines(wsMsg)
	case "command":
		return s.commandGcode(wsMsg)
	case "executeTask", "executeStoredFile":
		return s.executeTask(wsMsg)
	case "pauseTask", "resumeTask", "stopTask":
		return s.changeTaskState(wsMsg, wsMsg.Type)
	}

	return wsError(wsMsg.ReqId, "Undefined command")
}

func (s *CNCServer) broadcastMachines(data []byte) {
	if len(data) != 0 && string(data) != "[]" {
		msg := fmt.Sprintf(`{"type":"printers","data":%s}`, data)
		s.Hub.Send([]byte(msg), false)
	}
}

func (s *CNCServer) UpdateCNCData() {
	for {
		s.broadcastMachines(s.Manager.GetNewCncData())
	}
}

func (s *CNCServer) UpdateTable() {
	for {
		s.broadcastMachines(s.Manager.GetTable())
	}
}

func (s *CNCServer) UpdateTimer() {
	for {
		uptime := s.Manager.GetTimeChange()
		payload := struct {
			Uptime            string `json:"uptime"`
			ActiveConnections int    `json:"activeConnections"`
		}{
			Uptime:            string(uptime),
			ActiveConnections: s.Hub.ActiveUsers,
		}
		jsonData, _ := json.Marshal(payload)

		resp := WSMessage{
			Type: "systemInfo",
			Data: jsonData,
		}
		res, _ := json.Marshal(resp)
		s.Hub.Send(res, false)
	}
}

func (s *CNCServer) UpdateStatus() {
	for {
		status := s.Manager.GetStatus()
		s.Hub.Send(status, false)
	}
}

func (s *CNCServer) UpdateLogs() {
	id := uint32(1)
	for {
		entry := s.Manager.GetLog()
		js := wsLog(id, uint32(time.Now().Unix()), entry.Level, entry.Message)
		id++
		s.Hub.Send(js, true)
	}
}

func (s *CNCServer) handleKeyAction(msg WSMessage, action func(key string) error) []byte {
	var payload uniqueKeyPayload
	if err := json.Unmarshal(msg.Data, &payload); err != nil {
		return wsError(msg.ReqId, err.Error())
	}
	if err := action(payload.UniqueKey); err != nil {
		return wsError(msg.ReqId, err.Error())
	}
	return wsAck(msg.ReqId, true)
}

func (s *CNCServer) connect(msg WSMessage) []byte {
	return s.handleKeyAction(msg, s.Manager.Connect)
}

func (s *CNCServer) disconnect(msg WSMessage) []byte {
	return s.handleKeyAction(msg, s.Manager.Disconnect)
}

func (s *CNCServer) reconnect(msg WSMessage) []byte {
	return s.handleKeyAction(msg, s.Manager.Reconnect)
}

func (s *CNCServer) deleteDevice(msg WSMessage) []byte {
	return s.handleKeyAction(msg, s.Manager.DeleteDevice)
}

func (s *CNCServer) getMachines(msg WSMessage) []byte {
	s.broadcastMachines([]byte(s.Manager.GetJson()))
	return wsAck(msg.ReqId, true)
}

func (s *CNCServer) commandGcode(msg WSMessage) []byte {
	var cmd struct {
		Gcode     string `json:"gcode"`
		UniqueKey string `json:"uniqueKey"`
	}
	if err := json.Unmarshal(msg.Data, &cmd); err != nil {
		return wsError(msg.ReqId, err.Error())
	}
	if err := s.Manager.SendGCode(cmd.Gcode, cmd.UniqueKey); err != nil {
		return wsError(msg.ReqId, err.Error())
	}
	return wsAck(msg.ReqId, true)
}

func (s *CNCServer) executeTask(msg WSMessage) []byte {
	var task struct {
		UniqueKey string `json:"uniqueKey"`
		FileName  string `json:"fileName"`
		FileData  []byte `json:"fileData"`
	}
	if err := json.Unmarshal(msg.Data, &task); err != nil {
		return wsError(msg.ReqId, err.Error())
	}

	if len(task.FileData) == 0 {
		task.FileData = s.Manager.GetFileData(task.UniqueKey, task.FileName)
	}
	if err := s.Manager.ExecuteTask(task.UniqueKey, task.FileName, task.FileData); err != nil {
		return wsError(msg.ReqId, err.Error())
	}
	return wsAck(msg.ReqId, true)
}

func (s *CNCServer) changeTaskState(msg WSMessage, action string) []byte {
	switch action {
	case "pauseTask":
		return s.handleKeyAction(msg, s.Manager.PauseTask)
	case "resumeTask":
		return s.handleKeyAction(msg, s.Manager.ResumeTask)
	case "stopTask":
		return s.handleKeyAction(msg, s.Manager.StopTask)
	default:
		return wsError(msg.ReqId, "Undefined task action")
	}
}

func (s *CNCServer) addDevice(msg WSMessage) []byte {
	var data devicePayload
	if err := json.Unmarshal(msg.Data, &data); err != nil {
		return wsError(msg.ReqId, err.Error())
	}
	if err := s.Manager.AddDevice(data.CNCName, data.ConnectionString); err != nil {
		return wsError(msg.ReqId, err.Error())
	}
	return wsAck(msg.ReqId, true)
}

func (s *CNCServer) updateDevice(msg WSMessage) []byte {
	var data devicePayload
	if err := json.Unmarshal(msg.Data, &data); err != nil {
		return wsError(msg.ReqId, err.Error())
	}
	if err := s.Manager.UpdateDevice(data.UniqueKey, data.ConnectionString, data.CNCName); err != nil {
		return wsError(msg.ReqId, err.Error())
	}
	return wsAck(msg.ReqId, true)
}

func (s *CNCServer) getDeviceFiles(msg WSMessage) []byte {
	key := uniqueKeyPayload{}
	err := json.Unmarshal(msg.Data, &key)
	if err != nil {
		wsError(msg.ReqId, err.Error())
	}

	fileList := s.Manager.GetFilesList(key.UniqueKey)

	fmt.Printf("fileList: %v\n", fileList)
	responce := struct {
		Type  string `json:"type"`
		ReqId string `json:"reqId"`
		Data  struct {
			Files []string `json:"files"`
		} `json:"data"`
	}{Type: "ack", ReqId: msg.ReqId, Data: struct {
		Files []string "json:\"files\""
	}{Files: fileList}}

	js, err := json.Marshal(responce)
	if err != nil {
		return wsError(msg.ReqId, err.Error())
	}

	// fmt.Printf("responce: %v\n", string(js))
	// s.Hub.Send(js, false)
	return js
}

func (s *CNCServer) getDeviceReport(msg WSMessage) []byte {
	// key := uniqueKeyPayload{}
	// s.Manager.GetFilesList(key.UniqueKey)
	return wsAck(msg.ReqId, true)
}
