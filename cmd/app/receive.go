package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"mirrorcroc/internal/engine"
	"mirrorcroc/internal/transport"
)

type receiverRuntime struct {
	name         string
	engine       *engine.Engine
	cancel       context.CancelFunc
	eventsCancel context.CancelFunc
}

type receiveTab struct {
	ctx          context.Context
	window       fyne.Window
	peersPath    string
	peers        []peer
	relay        string
	postEvent    func(engine.Event)
	newTransport func(peer) (transport.Transport, error)

	activeMu sync.Mutex
	active   map[string]*receiverRuntime
	ops      sync.WaitGroup

	selected     int
	busyPeers    map[string]bool
	dryRun       bool
	shuttingDown bool

	list         *widget.List
	dryRunCheck  *widget.Check
	addButton    *widget.Button
	editButton   *widget.Button
	deleteButton *widget.Button
	status       *widget.Label
	relayLabel   *widget.Label
}

func newReceiveTab(
	ctx context.Context,
	window fyne.Window,
	peersPath string,
	peers []peer,
	relay string,
	postEvent func(engine.Event),
	newTransport func(peer) (transport.Transport, error),
) *receiveTab {
	return &receiveTab{
		ctx:          ctx,
		window:       window,
		peersPath:    peersPath,
		peers:        peers,
		relay:        relay,
		postEvent:    postEvent,
		newTransport: newTransport,
		active:       make(map[string]*receiverRuntime),
		busyPeers:    make(map[string]bool),
		selected:     -1,
		dryRun:       true,
	}
}

func (r *receiveTab) content() fyne.CanvasObject {
	r.list = widget.NewList(
		func() int { return len(r.peers) },
		func() fyne.CanvasObject {
			return container.NewHBox(
				container.NewVBox(widget.NewLabel(""), widget.NewLabel(""), widget.NewLabel("")),
				widget.NewCheck("Nhận", nil),
			)
		},
		func(id widget.ListItemID, item fyne.CanvasObject) {
			if int(id) >= len(r.peers) {
				return
			}
			current := r.peers[id]
			row := item.(*fyne.Container)
			labels := row.Objects[0].(*fyne.Container).Objects
			labels[0].(*widget.Label).SetText(current.Name + " — " + current.NodeKey)
			labels[1].(*widget.Label).SetText(current.Destination)
			labels[2].(*widget.Label).SetText("Relay: " + r.peerRelay(current))
			toggle := row.Objects[1].(*widget.Check)
			r.activeMu.Lock()
			_, running := r.active[current.NodeKey]
			busy := r.busyPeers[current.NodeKey]
			r.activeMu.Unlock()
			toggle.OnChanged = nil
			toggle.SetChecked(running)
			toggle.OnChanged = func(enabled bool) {
				r.onPeerToggle(current.NodeKey, enabled)
			}
			if busy || r.shuttingDown {
				toggle.Disable()
			} else {
				toggle.Enable()
			}
		},
	)
	r.list.OnSelected = func(id widget.ListItemID) {
		r.selected = int(id)
		r.updateControls()
	}
	r.list.OnUnselected = func(widget.ListItemID) {
		r.selected = -1
		r.updateControls()
	}

	r.dryRunCheck = widget.NewCheck("Dry-run (không xóa file thừa; bật mặc định)", func(checked bool) {
		r.dryRun = checked
	})
	r.dryRunCheck.SetChecked(true)
	r.addButton = widget.NewButton("Thêm", r.showAddDialog)
	r.editButton = widget.NewButton("Sửa", r.showEditDialog)
	r.deleteButton = widget.NewButton("Xóa", r.showDeleteDialog)
	r.status = widget.NewLabel("Chọn riêng từng peer để bật hoặc tắt nhận.")
	r.relayLabel = widget.NewLabel(relayDisplay(r.relay))

	header := widget.NewCard("Receiver", "Thêm cấu hình các máy gửi trước khi bật nhận.", container.NewVBox(
		r.relayLabel,
		r.dryRunCheck,
		container.NewHBox(r.addButton, r.editButton, r.deleteButton),
		r.status,
	))
	r.updateControls()
	return container.NewPadded(container.NewBorder(header, nil, nil, nil, r.list))
}

func (r *receiveTab) updateControls() {
	r.dryRunCheck.Enable()
	if r.shuttingDown {
		r.addButton.Disable()
		r.editButton.Disable()
		r.deleteButton.Disable()
		r.list.Refresh()
		return
	}
	r.addButton.Enable()
	canEditSelected := r.selected >= 0 && r.selected < len(r.peers) &&
		!r.peerIsActive(r.peers[r.selected].NodeKey) &&
		!r.peerIsBusy(r.peers[r.selected].NodeKey)
	if canEditSelected {
		r.editButton.Enable()
		r.deleteButton.Enable()
	} else {
		r.editButton.Disable()
		r.deleteButton.Disable()
	}
	r.status.SetText(r.receiverSummary())
}

func (r *receiveTab) setRelayAddress(address string) {
	r.relay = address
	if r.relayLabel != nil {
		r.relayLabel.SetText(relayDisplay(address))
	}
	if r.list != nil {
		r.list.Refresh()
	}
}

func (r *receiveTab) peerRelay(item peer) string {
	if item.Relay != "" {
		return item.Relay
	}
	return r.relay
}

func (r *receiveTab) onPeerToggle(key string, enabled bool) {
	if r.shuttingDown || r.peerIsBusy(key) {
		return
	}
	r.setPeerBusy(key, true)
	r.updateControls()
	r.list.Refresh()
	if enabled {
		r.startReceiver(key)
	} else {
		r.stopReceiver(key)
	}
}

func (r *receiveTab) startReceiver(key string) {
	item, ok := r.findPeer(key)
	if !ok {
		r.setPeerBusy(key, false)
		r.list.Refresh()
		return
	}
	dryRun := r.dryRun
	r.ops.Add(1)
	go func() {
		defer r.ops.Done()
		receiverCtx, cancel := context.WithCancel(r.ctx)
		eventsCtx, eventsCancel := context.WithCancel(context.Background())
		var instance *engine.Engine
		var startErr error
		if r.newTransport == nil {
			startErr = fmt.Errorf("không có cấu hình transport cho peer %s", item.Name)
		} else {
			receiverTransport, err := r.newTransport(item)
			startErr = err
			if startErr == nil {
				instance = engine.New(receiverTransport)
				startErr = instance.StartReceiver(receiverCtx, item.Destination, item.NodeKey, dryRun)
			}
		}
		if startErr == nil {
			runtime := &receiverRuntime{
				name:         item.Name,
				engine:       instance,
				cancel:       cancel,
				eventsCancel: eventsCancel,
			}
			r.activeMu.Lock()
			r.active[key] = runtime
			r.activeMu.Unlock()
			go r.forwardEvents(item.Name, runtime, eventsCtx)
			if !instance.Status().ReceiverRunning {
				startErr = fmt.Errorf("receiver của peer %s đã dừng khi khởi động", item.Name)
				_ = instance.StopReceiver()
			}
		} else {
			cancel()
			eventsCancel()
		}
		if r.ctx.Err() == nil {
			fyne.Do(func() {
				r.setPeerBusy(key, false)
				if startErr != nil {
					r.removeActive(key)
					r.status.SetText("Lỗi khi bật " + item.Name + ": " + startErr.Error())
					r.postEvent(engine.Event{Level: engine.LevelError, Message: startErr.Error()})
					dialog.ShowError(startErr, r.window)
				} else {
					r.status.SetText("Đang nhận từ " + item.Name)
				}
				r.updateControls()
				r.list.Refresh()
			})
		}
	}()
}

func (r *receiveTab) stopReceiver(key string) {
	runtime, ok := r.getActive(key)
	if !ok {
		r.setPeerBusy(key, false)
		r.updateControls()
		r.list.Refresh()
		return
	}
	r.ops.Add(1)
	go func() {
		defer r.ops.Done()
		stopErr := runtime.engine.StopReceiver()
		runtime.cancel()
		runtime.eventsCancel()
		r.removeActive(key)
		if r.ctx.Err() == nil {
			fyne.Do(func() {
				r.setPeerBusy(key, false)
				if stopErr != nil {
					r.status.SetText("Lỗi khi dừng " + runtime.name + ": " + stopErr.Error())
					r.postEvent(engine.Event{Level: engine.LevelError, Message: stopErr.Error()})
					dialog.ShowError(stopErr, r.window)
				} else {
					r.status.SetText("Đã dừng nhận từ " + runtime.name)
				}
				r.updateControls()
				r.list.Refresh()
			})
		}
	}()
}

func (r *receiveTab) activeSnapshot() map[string]*receiverRuntime {
	r.activeMu.Lock()
	defer r.activeMu.Unlock()
	snapshot := make(map[string]*receiverRuntime, len(r.active))
	for key, runtime := range r.active {
		snapshot[key] = runtime
	}
	return snapshot
}

func (r *receiveTab) getActive(key string) (*receiverRuntime, bool) {
	r.activeMu.Lock()
	defer r.activeMu.Unlock()
	runtime, ok := r.active[key]
	return runtime, ok
}

func (r *receiveTab) removeActive(key string) {
	r.activeMu.Lock()
	delete(r.active, key)
	r.activeMu.Unlock()
}

func (r *receiveTab) peerIsActive(key string) bool {
	_, ok := r.getActive(key)
	return ok
}

func (r *receiveTab) peerIsBusy(key string) bool {
	r.activeMu.Lock()
	defer r.activeMu.Unlock()
	return r.busyPeers[key]
}

func (r *receiveTab) setPeerBusy(key string, busy bool) {
	r.activeMu.Lock()
	if busy {
		r.busyPeers[key] = true
	} else {
		delete(r.busyPeers, key)
	}
	r.activeMu.Unlock()
}

func (r *receiveTab) findPeer(key string) (peer, bool) {
	for _, item := range r.peers {
		if item.NodeKey == key {
			return item, true
		}
	}
	return peer{}, false
}

func (r *receiveTab) receiverSummary() string {
	active := r.activeSnapshot()
	if len(active) == 0 {
		return "Chưa bật nhận ở peer nào."
	}
	return fmt.Sprintf("Đang nhận độc lập từ %d peer.", len(active))
}

func (r *receiveTab) forwardEvents(name string, runtime *receiverRuntime, ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			for {
				select {
				case event := <-runtime.engine.Events():
					event.Message = "[" + name + "] " + event.Message
					r.postEvent(event)
				default:
					return
				}
			}
		case event := <-runtime.engine.Events():
			event.Message = "[" + name + "] " + event.Message
			r.postEvent(event)
			if !runtime.engine.Status().ReceiverRunning {
				r.runtimeStopped(runtime)
			}
		}
	}
}

func (r *receiveTab) runtimeStopped(runtime *receiverRuntime) {
	runtime.cancel()
	runtime.eventsCancel()
	r.activeMu.Lock()
	for key, active := range r.active {
		if active == runtime {
			delete(r.active, key)
		}
	}
	r.activeMu.Unlock()
	if r.ctx.Err() != nil {
		return
	}
	fyne.Do(func() {
		if r.ctx.Err() == nil {
			r.list.Refresh()
			r.status.SetText(r.receiverSummary())
			r.updateControls()
		}
	})
}

func (r *receiveTab) showAddDialog() {
	r.showPeerDialog(-1)
}

func (r *receiveTab) showEditDialog() {
	if r.shuttingDown || r.selected < 0 || r.selected >= len(r.peers) {
		return
	}
	index := r.selected
	current := r.peers[index]
	if r.peerIsActive(current.NodeKey) || r.peerIsBusy(current.NodeKey) {
		dialog.ShowInformation("Peer đang nhận", "Hãy tắt receiver của peer này trước khi sửa.", r.window)
		return
	}
	r.showPeerDialog(index)
}

func (r *receiveTab) showPeerDialog(index int) {
	if r.shuttingDown {
		return
	}
	var current peer
	isEditing := index >= 0
	if isEditing {
		if index >= len(r.peers) {
			return
		}
		current = r.peers[index]
	}
	nameEntry := widget.NewEntry()
	nameEntry.SetPlaceHolder("Tên peer")
	nameEntry.SetText(current.Name)
	keyEntry := widget.NewEntry()
	keyEntry.SetPlaceHolder("NodeKey")
	keyEntry.SetText(current.NodeKey)
	destination := current.Destination
	destinationLabel := widget.NewLabel(destination)
	chooseDestination := widget.NewButton("Chọn thư mục nhận...", func() {
		showFolderPicker(r.window, func(path string, err error) {
			if err != nil {
				dialog.ShowError(err, r.window)
				return
			}
			if path == "" {
				return
			}
			destination = path
			destinationLabel.SetText(destination)
		})
	})
	relayMode := widget.NewSelect([]string{"Dùng relay chung", "Relay công cộng", "Relay tùy chỉnh"}, nil)
	relayAddress := widget.NewEntry()
	relayAddress.SetPlaceHolder("relay.example.com:9009")
	relayPassword := widget.NewPasswordEntry()
	relayPassword.SetPlaceHolder("Mật khẩu relay (nếu được cấu hình)")
	switch {
	case current.Relay == "":
		relayMode.SetSelected("Dùng relay chung")
	case current.Relay == transport.DefaultRelay:
		relayMode.SetSelected("Relay công cộng")
	default:
		relayMode.SetSelected("Relay tùy chỉnh")
		relayAddress.SetText(current.Relay)
		relayPassword.SetText(current.RelayPassword)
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
	relayForm := container.NewVBox(relayMode, relayAddress, relayPassword)

	title := "Thêm peer"
	if isEditing {
		title = "Sửa peer"
	}
	form := dialog.NewForm(title, "Lưu", "Hủy", []*widget.FormItem{
		widget.NewFormItem("Tên", nameEntry),
		widget.NewFormItem("NodeKey", keyEntry),
		widget.NewFormItem("Thư mục nhận", container.NewVBox(chooseDestination, destinationLabel)),
		widget.NewFormItem("Relay", relayForm),
	}, func(confirmed bool) {
		if !confirmed {
			return
		}
		updated := peer{
			Name:        strings.TrimSpace(nameEntry.Text),
			NodeKey:     strings.TrimSpace(keyEntry.Text),
			Destination: destination,
		}
		switch relayMode.Selected {
		case "Dùng relay chung":
		case "Relay công cộng":
			updated.Relay = transport.DefaultRelay
		case "Relay tùy chỉnh":
			updated.Relay = strings.TrimSpace(relayAddress.Text)
			if err := transport.ValidateRelay(updated.Relay); err != nil {
				dialog.ShowError(err, r.window)
				return
			}
			updated.RelayPassword = relayPassword.Text
		}
		if isEditing {
			if err := r.replacePeer(index, current, updated); err != nil {
				dialog.ShowError(err, r.window)
				return
			}
		} else {
			peers := append(append([]peer(nil), r.peers...), updated)
			if err := savePeers(r.peersPath, peers); err != nil {
				dialog.ShowError(err, r.window)
				return
			}
			r.peers = peers
			r.selected = -1
		}
		r.list.Refresh()
		if isEditing {
			r.list.Select(widget.ListItemID(index))
		}
		r.updateControls()
	}, r.window)
	form.Resize(fyne.NewSize(520, 360))
	form.Show()
}

func (r *receiveTab) replacePeer(index int, expected, updated peer) error {
	if index < 0 || index >= len(r.peers) {
		return fmt.Errorf("peer được chọn không còn tồn tại")
	}
	current := r.peers[index]
	if current != expected {
		return fmt.Errorf("cấu hình peer đã thay đổi, hãy mở lại hộp thoại sửa")
	}
	if r.peerIsActive(current.NodeKey) || r.peerIsBusy(current.NodeKey) {
		return fmt.Errorf("hãy tắt receiver của peer này trước khi sửa")
	}
	peers := append([]peer(nil), r.peers...)
	peers[index] = updated
	if err := savePeers(r.peersPath, peers); err != nil {
		return err
	}
	r.peers = peers
	r.selected = index
	return nil
}

func (r *receiveTab) showDeleteDialog() {
	if r.shuttingDown || r.selected < 0 || r.selected >= len(r.peers) {
		return
	}
	item := r.peers[r.selected]
	if r.peerIsActive(item.NodeKey) || r.peerIsBusy(item.NodeKey) {
		dialog.ShowInformation("Peer đang nhận", "Hãy tắt receiver của peer này trước khi xóa.", r.window)
		return
	}
	dialog.ShowConfirm("Xóa peer?", "Xóa cấu hình peer “"+item.Name+"”?", func(confirmed bool) {
		if !confirmed {
			return
		}
		updated := append([]peer(nil), r.peers[:r.selected]...)
		updated = append(updated, r.peers[r.selected+1:]...)
		if err := savePeers(r.peersPath, updated); err != nil {
			dialog.ShowError(err, r.window)
			return
		}
		r.peers = updated
		r.selected = -1
		r.list.UnselectAll()
		r.list.Refresh()
		r.updateControls()
	}, r.window)
}

func (r *receiveTab) shutdown() error {
	r.shuttingDown = true
	r.ops.Wait()
	active := r.activeSnapshot()
	for _, runtime := range active {
		runtime.cancel()
	}
	var stopErr error
	for _, runtime := range active {
		if err := runtime.engine.StopReceiver(); err != nil {
			stopErr = errors.Join(stopErr, err)
		}
		runtime.eventsCancel()
	}
	r.activeMu.Lock()
	r.active = make(map[string]*receiverRuntime)
	r.activeMu.Unlock()
	return stopErr
}
