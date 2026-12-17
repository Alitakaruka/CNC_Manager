package main

import (
	"CNCManager/src/Service"
	server "CNCManager/src/backend"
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

	srv := server.CNCServer{}
	srv.InitServer(port, addr, sqlPath, maxLogs)
	srv.Serve()
}
