package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"mirrorcroc/internal/engine"
	"mirrorcroc/internal/transport"
)

func main() {
	gui := app.NewWithID("com.mirrorcroc.app")
	window := gui.NewWindow("MirrorCroc")
	window.Resize(fyne.NewSize(860, 560))

	configPath, err := settingsFilePath()
	if err != nil {
		showStartupError(window, err)
		return
	}
	peersPath := filepath.Join(filepath.Dir(configPath), "peers.json")
	settings, err := loadSettings(configPath)
	if err != nil {
		showStartupError(window, err)
		return
	}
	crocTransport, err := transport.NewCrocTransport(settings.Relay, settings.RelayPassword)
	if err != nil {
		showStartupError(window, err)
		return
	}
	peers, err := loadPeers(peersPath)
	if err != nil {
		showStartupError(window, err)
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	syncEngine := engine.New(crocTransport)
	selectedDir := settings.Directory
	autoEnabled := false
	busy := false
	syncActive := false

	nodeKeyLabel := widget.NewLabel(settings.NodeKey)
	directoryLabel := widget.NewLabel(directoryText(selectedDir))
	statusLabel := widget.NewLabel("Sẵn sàng")
	autoCheck := widget.NewCheck("Tự động theo dõi", nil)
	changingCheck := false

	setAutoChecked := func(checked bool) {
		if autoCheck.Checked == checked {
			return
		}
		changingCheck = true
		autoCheck.SetChecked(checked)
		changingCheck = false
	}

	copyButton := widget.NewButton("Copy", func() {
		window.Clipboard().SetContent(settings.NodeKey)
		statusLabel.SetText("Đã sao chép NodeKey")
	})
	rotateButton := widget.NewButton("Đổi mã mới", nil)
	importKeyButton := widget.NewButton("Nhập key", nil)
	folderButton := widget.NewButton("Chọn thư mục", nil)
	syncButton := widget.NewButton("Đồng bộ ngay", nil)
	fullSyncButton := widget.NewButton("Gửi lại toàn bộ", nil)
	relayMode := widget.NewSelect([]string{"Relay công cộng", "Relay tùy chỉnh"}, nil)
	relayAddress := widget.NewEntry()
	relayAddress.SetPlaceHolder("relay.example.com:9009")
	relayPassword := widget.NewPasswordEntry()
	relayPassword.SetPlaceHolder("Mật khẩu relay (nếu được cấu hình)")
	saveRelayButton := widget.NewButton("Lưu relay", nil)
	currentRelayLabel := widget.NewLabel(relayDisplay(settings.Relay))
	relayStatus := widget.NewLabel("")
	if settings.Relay == transport.DefaultRelay {
		relayMode.SetSelected("Relay công cộng")
	} else {
		relayMode.SetSelected("Relay tùy chỉnh")
		relayAddress.SetText(settings.Relay)
		relayPassword.SetText(settings.RelayPassword)
	}
	relayMode.OnChanged = func(mode string) {
		if mode == "Relay tùy chỉnh" {
			relayAddress.Show()
			relayPassword.Show()
			relayAddress.Enable()
			relayPassword.Enable()
			return
		}
		relayAddress.Hide()
		relayPassword.Hide()
		relayAddress.Disable()
		relayPassword.Disable()
	}
	relayMode.OnChanged(relayMode.Selected)
	var updateControls func()
	var receivingTab *receiveTab
	cancelSyncButton := widget.NewButton("Hủy lần gửi", func() {
		if !syncEngine.CancelSync() {
			syncActive = false
			statusLabel.SetText("Hiện không có lần gửi nào đang chạy")
			updateControls()
		}
	})
	cancelSyncButton.Hide()
	logLines := make([]string, 0, 100)
	logList := widget.NewList(
		func() int { return len(logLines) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.ListItemID, item fyne.CanvasObject) {
			if int(id) < len(logLines) {
				item.(*widget.Label).SetText(logLines[id])
			}
		},
	)

	updateControls = func() {
		if syncActive {
			cancelSyncButton.Show()
			cancelSyncButton.Enable()
		} else {
			cancelSyncButton.Hide()
			cancelSyncButton.Disable()
		}
		if busy {
			copyButton.Disable()
			rotateButton.Disable()
			importKeyButton.Disable()
			folderButton.Disable()
			autoCheck.Disable()
			syncButton.Disable()
			fullSyncButton.Disable()
			return
		}
		copyButton.Enable()
		rotateButton.Enable()
		importKeyButton.Enable()
		if autoEnabled {
			folderButton.Disable()
		} else {
			folderButton.Enable()
		}
		if selectedDir == "" {
			autoCheck.Disable()
			syncButton.Disable()
			fullSyncButton.Disable()
		} else {
			autoCheck.Enable()
			syncButton.Enable()
			fullSyncButton.Enable()
		}
	}
	postEvent := func(event engine.Event, sender bool) {
		if ctx.Err() != nil {
			return
		}
		fyne.Do(func() {
			logLines = append(logLines, fmt.Sprintf("%s [%s] %s",
				event.Time.Format("15:04:05"), event.Level, event.Message))
			if len(logLines) > 500 {
				logLines = logLines[len(logLines)-500:]
			}
			logList.Refresh()
			logList.ScrollToBottom()
			if sender {
				switch event.Level {
				case engine.LevelProgress:
					syncActive = true
				case engine.LevelInfo, engine.LevelError:
					syncActive = false
				}
				updateControls()
				if autoEnabled && !busy && !syncEngine.Status().SenderRunning {
					autoEnabled = false
					setAutoChecked(false)
					updateControls()
				}
				statusLabel.SetText(event.Message)
			}
		})
	}
	changeNodeKey := func(candidate string, generate bool) {
		candidate = strings.TrimSpace(candidate)
		if !generate && candidate == "" {
			dialog.ShowError(fmt.Errorf("NodeKey không được để trống"), window)
			return
		}
		if !generate && candidate == settings.NodeKey {
			dialog.ShowInformation("Không thay đổi", "NodeKey này đang được sử dụng.", window)
			return
		}
		if busy {
			return
		}
		busy = true
		updateControls()
		oldSettings, wasAuto := settings, autoEnabled
		go func() {
			newKey := candidate
			var err error
			if generate {
				newKey, err = newNodeKey()
			}
			updated := oldSettings
			if err == nil {
				updated.NodeKey = newKey
				err = saveSettings(configPath, updated)
			}
			saved := err == nil
			if err == nil && wasAuto {
				err = syncEngine.RotateKey(newKey)
			}
			fyne.Do(func() {
				busy = false
				if saved {
					settings = updated
					nodeKeyLabel.SetText(updated.NodeKey)
				}
				if wasAuto {
					autoEnabled = syncEngine.Status().SenderRunning
					setAutoChecked(autoEnabled)
				}
				if err != nil {
					statusLabel.SetText("Lỗi: " + err.Error())
					dialog.ShowError(err, window)
				} else {
					statusLabel.SetText("Đã lưu NodeKey mới")
				}
				updateControls()
			})
		}()
	}
	saveRelayButton.OnTapped = func() {
		updated := settings
		if relayMode.Selected == "Relay tùy chỉnh" {
			updated.Relay = strings.TrimSpace(relayAddress.Text)
			updated.RelayPassword = relayPassword.Text
		} else {
			updated.Relay = transport.DefaultRelay
			updated.RelayPassword = ""
		}
		if err := transport.ValidateRelay(updated.Relay); err != nil {
			dialog.ShowError(err, window)
			return
		}
		if err := saveSettings(configPath, updated); err != nil {
			dialog.ShowError(err, window)
			return
		}
		if err := crocTransport.ConfigureRelay(updated.Relay, updated.RelayPassword); err != nil {
			dialog.ShowError(err, window)
			return
		}
		settings = updated
		currentRelayLabel.SetText(relayDisplay(updated.Relay))
		if receivingTab != nil {
			receivingTab.setRelayAddress(updated.Relay)
		}
		relayStatus.SetText("Đã lưu. Receiver đang chạy cần tắt/bật lại để dùng relay mới.")
		statusLabel.SetText("Đã cập nhật relay")
	}

	folderButton.OnTapped = func() {
		if busy || autoEnabled {
			return
		}
		showFolderPicker(window, func(path string, err error) {
			if err != nil {
				dialog.ShowError(err, window)
				return
			}
			if path == "" {
				return
			}
			updated := settings
			updated.Directory = path
			if err := saveSettings(configPath, updated); err != nil {
				dialog.ShowError(err, window)
				return
			}
			settings = updated
			selectedDir = updated.Directory
			directoryLabel.SetText(directoryText(selectedDir))
			statusLabel.SetText("Đã lưu thư mục gửi")
			updateControls()
		})
	}

	runSync := func(full bool) {
		if busy {
			return
		}
		if selectedDir == "" {
			dialog.ShowInformation("Chưa chọn thư mục", "Hãy chọn thư mục cần gửi trước.", window)
			return
		}
		busy = true
		updateControls()
		dir, key, wasAuto := selectedDir, settings.NodeKey, autoEnabled
		go func() {
			var syncErr error
			cancelled := false
			if wasAuto {
				syncErr = syncEngine.StopSender()
			}
			if syncErr == nil {
				syncErr = syncEngine.SyncOnce(ctx, dir, key, full)
			}
			if errors.Is(syncErr, context.Canceled) {
				cancelled = true
				syncErr = nil
			}
			if wasAuto && !syncEngine.Status().SenderRunning {
				if err := syncEngine.StartSender(ctx, dir, key); err != nil {
					syncErr = errors.Join(syncErr, err)
				}
			}
			fyne.Do(func() {
				busy = false
				if wasAuto {
					autoEnabled = syncEngine.Status().SenderRunning
					setAutoChecked(autoEnabled)
				}
				if syncErr != nil {
					statusLabel.SetText("Lỗi: " + syncErr.Error())
					dialog.ShowError(syncErr, window)
				} else if cancelled {
					statusLabel.SetText("Đã hủy lần gửi")
				}
				updateControls()
			})
		}()
	}
	syncButton.OnTapped = func() { runSync(false) }
	fullSyncButton.OnTapped = func() { runSync(true) }

	autoCheck.OnChanged = func(checked bool) {
		if changingCheck || busy {
			return
		}
		if checked && selectedDir == "" {
			setAutoChecked(false)
			dialog.ShowInformation("Chưa chọn thư mục", "Hãy chọn thư mục cần theo dõi trước.", window)
			return
		}
		busy = true
		updateControls()
		dir, key := selectedDir, settings.NodeKey
		go func() {
			var err error
			if checked {
				err = syncEngine.StartSender(ctx, dir, key)
			} else {
				err = syncEngine.StopSender()
			}
			fyne.Do(func() {
				busy = false
				if err == nil {
					autoEnabled = checked
					setAutoChecked(checked)
					if checked {
						statusLabel.SetText("Đang theo dõi thư mục")
					} else {
						statusLabel.SetText("Đã dừng theo dõi")
					}
				} else {
					autoEnabled = syncEngine.Status().SenderRunning
					setAutoChecked(autoEnabled)
					statusLabel.SetText("Lỗi: " + err.Error())
					dialog.ShowError(err, window)
				}
				updateControls()
			})
		}()
	}

	importKeyButton.OnTapped = func() {
		if busy {
			return
		}
		keyEntry := widget.NewEntry()
		keyEntry.SetPlaceHolder("Nhập NodeKey đã có ở máy nhận")
		form := dialog.NewForm("Nhập NodeKey", "Dùng key này", "Hủy", []*widget.FormItem{
			widget.NewFormItem("NodeKey", keyEntry),
		}, func(confirmed bool) {
			if confirmed {
				changeNodeKey(keyEntry.Text, false)
			}
		}, window)
		form.Resize(fyne.NewSize(480, 180))
		form.Show()
	}

	rotateButton.OnTapped = func() {
		if busy {
			return
		}
		dialog.ShowConfirm(
			"Đổi NodeKey?",
			"Mã mới cần được nhập ở máy nhận. Tiếp tục đổi mã?",
			func(confirm bool) {
				if confirm {
					changeNodeKey("", true)
				}
			},
			window,
		)
	}

	keyCard := widget.NewCard("NodeKey", "Dùng cùng mã này ở máy gửi và máy nhận.", container.NewVBox(
		nodeKeyLabel,
		container.NewHBox(copyButton, importKeyButton, rotateButton),
	))
	folderCard := widget.NewCard("Thư mục gửi", "Chọn thư mục nguồn cần mirror.", container.NewVBox(
		folderButton,
		directoryLabel,
	))
	syncCard := widget.NewCard("Đồng bộ", "", container.NewVBox(
		autoCheck,
		container.NewHBox(syncButton, fullSyncButton, cancelSyncButton),
		statusLabel,
	))
	relayCard := widget.NewCard("Relay", "Cả hai máy phải dùng cùng relay. Địa chỉ dạng host:port.", container.NewVBox(
		currentRelayLabel,
		relayMode,
		relayAddress,
		relayPassword,
		saveRelayButton,
		relayStatus,
	))
	sendTab := container.NewPadded(container.NewGridWithColumns(2,
		keyCard,
		folderCard,
		syncCard,
		relayCard,
	))
	newPeerTransport := func(item peer) (transport.Transport, error) {
		relay, password := peerRelaySettings(settings.Relay, settings.RelayPassword, item)
		return transport.NewCrocTransport(relay, password)
	}
	receivingTab = newReceiveTab(ctx, window, peersPath, peers, settings.Relay, func(event engine.Event) {
		postEvent(event, false)
	}, newPeerTransport)
	tabs := container.NewAppTabs(
		container.NewTabItem("Gửi", sendTab),
		container.NewTabItem("Nhận", receivingTab.content()),
	)
	tabs.Append(container.NewTabItem("Hướng dẫn", newHelpTab(
		func() { tabs.SelectIndex(0) },
		func() { tabs.SelectIndex(1) },
	)))
	logPanel := widget.NewCard("Nhật ký", "Thông báo từ các phiên gửi và nhận.", container.NewGridWrap(fyne.NewSize(820, 100), logList))
	window.SetContent(container.NewBorder(nil, container.NewPadded(logPanel), nil, nil, container.NewPadded(tabs)))
	updateControls()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case event := <-syncEngine.Events():
				postEvent(event, true)
			}
		}
	}()

	window.SetOnClosed(cancel)
	window.ShowAndRun()
	cancel()
	if err := receivingTab.shutdown(); err != nil {
		log.Printf("dừng receiver khi thoát: %v", err)
	}
	if err := syncEngine.StopSender(); err != nil {
		log.Printf("dừng sender khi thoát: %v", err)
	}
}

func directoryText(dir string) string {
	if dir == "" {
		return "Chưa chọn thư mục"
	}
	return dir
}

func relayDisplay(address string) string {
	return "Relay đang cấu hình: " + address
}

func showStartupError(window fyne.Window, err error) {
	window.SetContent(widget.NewLabel(fmt.Sprintf("Không thể khởi động ứng dụng: %v", err)))
	dialog.ShowError(err, window)
	window.ShowAndRun()
}

func newNodeKey() (string, error) {
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", fmt.Errorf("tạo NodeKey: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(random[:]), nil
}
