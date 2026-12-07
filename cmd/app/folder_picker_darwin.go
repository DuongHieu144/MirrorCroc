//go:build darwin && !ios && cgo && !ci

package main

/*
#cgo LDFLAGS: -framework AppKit
#include <stdint.h>

void mirrorcrocChooseFolder(uintptr_t window, uintptr_t callback);
*/
import "C"

import (
	"errors"
	"runtime/cgo"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"
)

func showFolderPicker(parent fyne.Window, callback func(string, error)) {
	native, ok := parent.(driver.NativeWindow)
	if !ok {
		showFyneFolderPicker(parent, callback)
		return
	}
	opened := false
	native.RunNative(func(context any) {
		window, ok := context.(driver.MacWindowContext)
		if !ok || window.NSWindow == 0 {
			return
		}
		opened = true
		handle := cgo.NewHandle(callback)
		C.mirrorcrocChooseFolder(C.uintptr_t(window.NSWindow), C.uintptr_t(handle))
	})
	if !opened {
		showFyneFolderPicker(parent, callback)
	}
}

//export mirrorcrocFolderChosen
func mirrorcrocFolderChosen(token C.uintptr_t, path *C.char, message *C.char) {
	var err error
	if message != nil {
		err = errors.New(C.GoString(message))
	}
	finishFolderSelection(uintptr(token), C.GoString(path), err)
}

func finishFolderSelection(token uintptr, path string, err error) {
	handle := cgo.Handle(token)
	callback := handle.Value().(func(string, error))
	handle.Delete()
	// Cocoa's completion runs on its main thread; Fyne owns the UI callbacks.
	fyne.Do(func() { callback(path, err) })
}
