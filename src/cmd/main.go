package main

import (
	// "CNCManager/src/Service"
	"CNCManager/src/Service"
	TDServer "CNCManager/src/backend"
)

func main() {
	config := Service.GetConfig("config.yaml")
	var port, addr, sqlPath string
	var maxLogs int
	if config == nil {
		maxLogs = 100
		port = "8080"
		addr = "0.0.0.0"
		sqlPath = "CNCManagerDB.db"
	} else {
		maxLogs = config.Server.MaxLogs
		port = config.Server.Port
		addr = config.Server.Addr
		sqlPath = config.Database.Path
	}

	server := TDServer.CNCServer{}
	server.InitServer(port, addr, sqlPath, maxLogs)
	server.Serve()
}
