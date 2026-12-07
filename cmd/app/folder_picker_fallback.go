//go:build !darwin || ios || !cgo || ci

package main

import "fyne.io/fyne/v2"

func showFolderPicker(parent fyne.Window, callback func(string, error)) {
	showFyneFolderPicker(parent, callback)
}
