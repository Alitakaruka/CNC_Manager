package DataBase

import (
	"CNCManager/CNC"
	"CNCManager/CNC/CNCService"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"
)

type CNCRepository struct {
	Db *sql.DB
}

func (PR *CNCRepository) InitRepository(sqlPath string) error {
	db, err := sql.Open("sqlite", "file:"+sqlPath)
	if err != nil {
		PR.Db = nil
		return err
	}
	if err = db.Ping(); err != nil {
		PR.Db = nil
		return err
	}
	log.Println("Connection to database successful")

	_, err = db.Exec(`CREATE TABLE IF NOT errISTS Machines(
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	unique_key TEXT NOT NULL UNIQUE,
	machineType 	 INTEGER NOT NULL,
	chip  TEXT,
	connectionType   TEXT,
	connectionData TEXT,
	firmwate INTEGER)`)

	if err != nil {
		return err
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS Files (
    id SERIAL PRIMARY KEY,
	cnc_machine INTEGER REFERENCES Machines(id) 
    filename VARCHAR(255),
    content_type VARCHAR(100),
    file_data BYTEA,
    created_at TIMESTAMP DEFAULT NOW()
	);`)
	if err != nil {
		return err
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS Settings(
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	deviceId INTEGER NOT NULL,
	x_step_mm INTEGER,
	y_step_mm INTEGER,
	z_step_mm INTEGER,
	e_step_mm INTEGER,
	z_offset  INTEGER
	)`)

	if err != nil {
		return err
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS Logs(
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	cnc_machine INTEGER REFERENCES Machines(id)
	log_level text,
	log_text text
	)`)
	PR.Db = db
	return nil
}

func (PR *CNCRepository) AddMachine(cnc *CNC.CNCCore) error {
	if PR.Db == nil {
		return errors.New("null database")
	}

	statement, err := PR.Db.Prepare(`INSERT OR IGNORE INTO Machines(
		uniqueKey,
		machineType,
		chip,
		customName,
		connectionType,)
		VALUES(?,?,?,?,?)`)

	if err != nil {
		fmt.Printf("err: %v\n", err)
		return err
	}
	dto := cnc.GetDTO()
	_, err = statement.Exec(
		dto.UniqueKey,
		dto.CncType,
		dto.Device_Chip_Name,
		"",
		dto.TypeOfConnection)
	if err != nil {
		// fmt.Printf("ex: %v\n", err)
		log.Println(err)
		return err
	}
	return nil
}

func (PR *CNCRepository) GetLogs(uniqueKey string) ([]CNCService.Log, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rows, err := PR.Db.QueryContext(ctx,
		`SELECT 
	Logs.log_level,
	Logs.log_text
	FROM Machines
	WHERE unique_key = (?)
	LEFT JOIN Logs ON
	Logs.cnc_machine = Machines.id`, uniqueKey)

	result := make([]CNCService.Log, 0, 128)

	if err != nil {
		return result, err
	}
	defer rows.Close()

	for rows.Next() {
		log := CNCService.Log{}
		err := rows.Scan(&log.Level, &log.Message)
		if err != nil {
			return result, err
		}
		result = append(result, log)
	}
	return result, nil
}

func (PR *CNCRepository) WriteLog(log CNCService.Log) error {
	_, err := PR.Db.Exec(`INSERT OR IGNORE INTO Logs(
		log_level,
		log_text,
		cnc_machine)
		VALUES(?,?,?)`, log.Level, log.Message, log.MachineCode)
	return err
}

// func (PR *CNCRepository) FindMachine(cnc *CNC.CNCCore) *CNC.CNC_DTO {
// 	if PR.Db == nil {
// 		return nil
// 	}

// 	query := `SELECT
// 	machineType,
// 	chip,
// 	customName,
// 	connectionType,
// 	connectionData,
// 	firmwate
// 	from Machines
// 	where machineType = (?)
// 	and customName = (?)
// 	and connectionType = (?)
// 	and connectionData = (?)`

// 	dto := cnc.GetDTO()
// 	row := PR.Db.QueryRow(query,
// 		dto.CncType,
// 		dto.CNCName,
// 		CNC.DTO.ConnectionType,
// 		CNC.DTO.ConnectionData,
// 	)
// 	dto := CNC.DTO
// 	err := row.Scan(&dto.MACHINE_TYPE,
// 		&dto.Device_Chip_Name,
// 		&dto.TARGET_MACHINE_NAME,
// 		&dto.ConnectionType,
// 		&dto.ConnectionData,
// 		&dto.FIRMWARE)
// 	if err != nil {
// 		if err == sql.ErrNoRows {
// 			return nil
// 		}
// 		log.Println(err)
// 		return nil
// 	}
// 	return &dto
// }

// func (PR *CNCRepository) FindByKey(Key string) *CNC.CNC_DTO {
// 	row := PR.Db.QueryRow(`SELECT
// 	machineType,
// 	chip,
// 	customName,
// 	connectionType,
// 	connectionData
// 	from Machines
// 	where uniqueKey = (?)`, Key)

// 	DTO := CNC.CNC_DTO{}
// 	err := row.Scan(&DTO.MACHINE_TYPE,
// 		&DTO.Device_Chip_Name,
// 		&DTO.TARGET_MACHINE_NAME,
// 		&DTO.ConnectionType,
// 		&DTO.ConnectionData)

// 	if err != nil {
// 		log.Println(err)
// 		return nil
// 	}
// 	return &DTO
// }

func (PR *CNCRepository) GetAllMachines() []CNCService.CNC_DTO {

	var result = make([]CNCService.CNC_DTO, 0)

	if PR.Db == nil {
		return result
	}

	query := `SELECT 
        UniqueKey,
        machineType,
        chip,
        customName,
		connectionType,
		connectionData
    FROM Machines`

	rows, err := PR.Db.Query(query)

	if err != nil {
		if err != sql.ErrNoRows {
			log.Println(err)
		}
		log.Println(err) //TODO
		return result
	}

	// var Scan struct {
	// 	UniqueKey      string
	// 	machineType    int
	// 	chip           string
	// 	customName     string
	// 	connectionType string
	// 	connectionData string
	// }

	dto := CNCService.CNC_DTO{}

	for rows.Next() {
		err := rows.Scan(
			&dto.UniqueKey,
			&dto.CncType,
			&dto.Device_Chip_Name,
			&dto.CNCName)

		if err != nil {
			log.Println(err)
			return result
		}

		result = append(result, dto)
	}
	// fmt.Printf("result: %v\n", result)
	return result
}

// // TODO
// func (PR *CNCRepository) DeletePrinter(CNC *CNC.CNCCore) error {
// 	if PR.Db == nil {
// 		return errors.New("")
// 	}

// 	printerData := CNC.GetDTO()
// 	query := `DELETE INTO Printers (
// 		PrinterName,
// 		UserNamePrinter,
// 		TypeOfConnection,
// 		ConnectionData,
// 		Version
// 		) VALUES(?,?,?,?,?)`
// 	statement, ex := PR.Db.Prepare(query)
// 	if ex != nil {
// 		return ex
// 	}
// 	_, ex = statement.Exec(printerData.TARGET_MACHINE_NAME,
// 		printerData.ConnectionData,
// 		printerData.FIRMWARE)
// 	if ex != nil {
// 		return ex
// 	}
// 	return nil
// }
