package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
)

func showRollbackError(path, detail string) {
	language, _, _ := kernel32.NewProc("GetUserDefaultUILanguage").Call()
	text := "Poros could not restore all files after a failed update. The previous files were kept. Recover the installation before launching Poros.\n\nReport: %s\n\n%s"
	if language&0x3ff == 0x19 {
		text = "Poros не смог восстановить все файлы после сбоя обновления. Предыдущие файлы сохранены. Восстановите установку перед запуском Poros.\n\nОтчёт: %s\n\n%s"
	}
	message, err := windows.UTF16PtrFromString(fmt.Sprintf(text, path, detail))
	if err != nil {
		return
	}
	title, _ := windows.UTF16PtrFromString("Poros")
	const errorIcon = 0x10
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(title)), errorIcon)
}
