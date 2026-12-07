package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
)

func showFyneFolderPicker(parent fyne.Window, callback func(string, error)) {
	dialog.ShowFolderOpen(func(uri fyne.ListableURI, err error) {
		if err != nil || uri == nil {
			callback("", err)
			return
		}
		callback(uri.Path(), nil)
	}, parent)
}
