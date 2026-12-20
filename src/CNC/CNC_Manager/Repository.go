package cncmanager

import (
	"CNCManager/src/CNC/CNCService"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"
)

const (
	TaskStatusAbort     = "Abort"
	TaskStatusCancel    = "Cancel"
	TaskStatusSuccess   = "Success"
	TaskStatusUndefined = "Undefined"
	TaskStatusRunning   = "Running"
)

type jobHistoryEntry struct {
	StartTime string
	EndTime   string
	FileName  string
	Time      string
	Status    string
}

type cncReport struct {
	TotalJobTime       string
	TotalWorkTime      string
	JobHistory         []jobHistoryEntry
	TotalFilesExecuted uint
}

const (
	DefaultDataDir    = "./Data"
	DefaultReportsDir = "Reports"
	DefaultFilesDir   = "Files"
	LogFiles          = "Logs"
)

type Database struct {
	workDir    string
	fileDir    string
	reportsDir string
}

func (d *Database) InitDb() error {
	d.workDir = DefaultDataDir
	d.reportsDir = filepath.Join(DefaultDataDir, DefaultReportsDir)
	d.fileDir = filepath.Join(DefaultDataDir, DefaultFilesDir)

	for _, dir := range []string{d.workDir, d.reportsDir, d.fileDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}

	startLogger(filepath.Join(d.workDir, "Logs.log"))
	return nil
}

func startLogger(filePath string) error {
	dir := filepath.Dir(filePath)
	if dir != "." && dir != string(os.PathSeparator) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	file, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	multiWriter := io.MultiWriter(os.Stdout, file)
	log.SetFlags(log.Ltime | log.Ldate | log.Llongfile)
	log.SetOutput(multiWriter)
	return nil
}

func (d *Database) RestoreSettings() []CNCService.CNC_DTO {
	file, err := os.ReadFile(filepath.Join(d.workDir, "devices.json"))
	if err != nil {
		log.Println(err)
		return []CNCService.CNC_DTO{}
	}

	settings := make([]CNCService.CNC_DTO, 0)
	if err := json.Unmarshal(file, &settings); err != nil {
		log.Println(err)
		return []CNCService.CNC_DTO{}
	}

	return settings
}

func (d *Database) SaveSetting(data []CNCService.CNC_DTO) error {
	filePath := filepath.Join(d.workDir, "devices.json")
	js, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return os.WriteFile(filePath, js, 0644)
}

func (d *Database) SaveDeviceFile(uniqueKey, filename string, fileData []byte) error {
	dir := filepath.Join(d.fileDir, uniqueKey)
	fmt.Printf("dir: %v\n", dir)
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Println(err)
		return err
	}
	return os.WriteFile(filepath.Join(dir, filename), fileData, 0644)
}

func (d *Database) GetDeviceFileList(uniqueKey string) []string {
	result := make([]string, 0)
	if uniqueKey == "" {
		return result
	}
	dir := filepath.Join(d.fileDir, uniqueKey)
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Println(err)
		return result
	}

	files, err := os.ReadDir(dir)
	if err != nil {
		log.Println(err)
	}
	for _, file := range files {
		result = append(result, file.Name())
	}
	return result
}

func (d *Database) GetDeviceFile(uniqueKey, filename string) []byte {
	result, err := os.ReadFile(filepath.Join(d.fileDir, uniqueKey, filename))
	if err != nil {
		return []byte{}
	}
	return result
}

func (d *Database) DeleteFile(uniqueKey, filename string) error {
	return os.Remove(filepath.Join(d.fileDir, uniqueKey, filename))
}

func (d *Database) createReport(uniqueKey string) error {
	_, err := os.Create(filepath.Join(d.reportsDir, uniqueKey))
	return err
}

func (d *Database) CncReportToTask(uniqueKey, filename string, file []byte) {
	if err := d.createReport(uniqueKey); err != nil {
		return
	}

	reportPath := filepath.Join(d.reportsDir, uniqueKey)
	fileData, err := os.ReadFile(reportPath)
	if err != nil {
		return
	}

	var rep cncReport
	if err := json.Unmarshal(fileData, &rep); err != nil {
		return
	}

	rep.JobHistory = append(rep.JobHistory, jobHistoryEntry{
		StartTime: time.Now().GoString(),
		FileName:  filename,
		Status:    TaskStatusRunning,
	})
	d.SaveDeviceFile(uniqueKey, filename, file)
}
