package threedprinters

import (
	"CNCManager/src/CNC/CNCService"
	AliPri "CNCManager/src/CNC/ThreeDPrinters/TypeOfPrinters/FMD/Alipri"
	klipper "CNCManager/src/CNC/ThreeDPrinters/TypeOfPrinters/FMD/Klipper"
	"CNCManager/src/CNC/ThreeDPrinters/TypeOfPrinters/FMD/Marlin"
)

func InitDeviceByCommand(command []byte) (CNCService.Heandles, bool) {
	if AliPri.IsAlipriPackage(command) {
		device := AliPri.AliPriDevice{}
		return device.GetHeandles(), true
	}
	if Marlin.IsMarlinPackage(command) {
		device := Marlin.MarlinDevice{}
		return device.GetHeandles(), true
	}
	if klipper.IsKlipperPackage(command) {
		device := klipper.KlipperDevice{}
		return device.GetHeandles(), true
	}

	return CNCService.Heandles{}, false
}
