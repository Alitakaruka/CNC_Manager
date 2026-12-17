package threedprinters

import (
	"CNCManager/src/CNC/CNCService"
	AliPri "CNCManager/src/CNC/ThreeDPrinters/TypeOfPrinters/FMD/Alipri"
	klipper "CNCManager/src/CNC/ThreeDPrinters/TypeOfPrinters/FMD/Klipper"
	"CNCManager/src/CNC/ThreeDPrinters/TypeOfPrinters/FMD/Marlin"
)

func InitDeviceByCommand(command []byte) (CNCService.Handles, bool) {
	if AliPri.IsAlipriPackage(command) {
		device := AliPri.AliPriDevice{}
		return device.GetHandles(), true
	}
	if Marlin.IsMarlinPackage(command) {
		device := Marlin.MarlinDevice{}
		return device.GetHandles(), true
	}
	if klipper.IsKlipperPackage(command) {
		device := klipper.KlipperDevice{}
		return device.GetHandles(), true
	}

	return CNCService.Handles{}, false
}
