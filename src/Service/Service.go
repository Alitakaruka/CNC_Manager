package Service

import (
	"errors"
	"log"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v2"
)

const version = "1.1.0"

type Config struct {
	Server struct {
		Addr    string `yaml:"addr"`
		Port    string `yaml:"port"`
		MaxLogs int    `yaml:"maxLogs"`
	} `yaml:"server"`

	Database struct {
		Path string `yaml:"path"`
	} `yaml:"database"`
	Logs struct {
		Path string `yaml:"path"`
	} `yaml:"logs"`
}

func GetConfig(path string) *Config {
	file, err := os.ReadFile(path)
	if err != nil {
		log.Printf("Error loading config file: %v", err)
		return nil
	}
	var config Config
	if err = yaml.Unmarshal(file, &config); err != nil {
		log.Printf("Error unmarshaling config: %v", err)
		return nil
	}
	return &config
}

func ValidVersion(firmwareVersion string) error {
	split := strings.Split(firmwareVersion, ".")
	if len(split) != 3 {
		return errors.New("strange version:" + firmwareVersion)
	}
	pMajor, _ := strconv.Atoi(split[0])
	pMinor, _ := strconv.Atoi(split[1])

	appArr := strings.Split(version, ".")
	if len(appArr) != 3 {
		return errors.New("strange version:" + firmwareVersion)
	}
	aMajor, _ := strconv.Atoi(appArr[0])
	aMinor, _ := strconv.Atoi(appArr[1])

	if pMajor > aMajor {
		return errors.New("major is must")
	}
	if pMinor > aMinor {
		return errors.New("minor is must")
	}
	return nil
}

func CRC16(data []byte) uint16 {
	var crc uint16 = 0xFFFF
	for _, b := range data {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			if crc&1 != 0 {
				crc = (crc >> 1) ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}
