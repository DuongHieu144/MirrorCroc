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
	ctx       context.Context
	window    fyne.Window
	peersPath string
	peers     []peer
	postEvent func(engine.Event)

	activeMu sync.Mutex
	active   map[string]*receiverRuntime
	ops      sync.WaitGroup

	selected  int
	receiving bool
	busy      bool
	dryRun    bool
	changing  bool

	list         *widget.List
	enableCheck  *widget.Check
	dryRunCheck  *widget.Check
	addButton    *widget.Button
	deleteButton *widget.Button
	status       *widget.Label
}

func newReceiveTab(
	ctx context.Context,
	window fyne.Window,
	peersPath string,
	peers []peer,
	postEvent func(engine.Event),
) *receiveTab {
	return &receiveTab{
		ctx:       ctx,
		window:    window,
		peersPath: peersPath,
		peers:     peers,
		postEvent: postEvent,
		active:    make(map[string]*receiverRuntime),
		selected:  -1,
	}
}

func (r *receiveTab) content() fyne.CanvasObject {
	r.list = widget.NewList(
		func() int { return len(r.peers) },
		func() fyne.CanvasObject {
			return container.NewVBox(widget.NewLabel(""), widget.NewLabel(""))
		},
		func(id widget.ListItemID, item fyne.CanvasObject) {
			if int(id) >= len(r.peers) {
				return
			}
			labels := item.(*fyne.Container).Objects
			labels[0].(*widget.Label).SetText(r.peers[id].Name + " — " + r.peers[id].NodeKey)
			labels[1].(*widget.Label).SetText(r.peers[id].Destination)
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

	r.enableCheck = widget.NewCheck("Bật nhận", r.onToggle)
	r.dryRunCheck = widget.NewCheck("Dry-run (không xóa file thừa)", func(checked bool) {
		r.dryRun = checked
	})
	r.addButton = widget.NewButton("Thêm", r.showAddDialog)
	r.deleteButton = widget.NewButton("Xóa", r.showDeleteDialog)
	r.status = widget.NewLabel("Nhận đang tắt")

	header := container.NewVBox(
		container.NewHBox(r.enableCheck, r.dryRunCheck),
		container.NewHBox(r.addButton, r.deleteButton),
		r.status,
	)
	r.updateControls()
	return container.NewBorder(header, nil, nil, nil, r.list)
}

func (r *receiveTab) updateControls() {
	if r.busy {
		r.enableCheck.Disable()
		r.dryRunCheck.Disable()
		r.addButton.Disable()
		r.deleteButton.Disable()
		return
	}
	if len(r.peers) == 0 && !r.receiving {
		r.enableCheck.Disable()
	} else {
		r.enableCheck.Enable()
	}
	r.dryRunCheck.Enable()
	if r.receiving {
		r.dryRunCheck.Disable()
		r.addButton.Disable()
		r.deleteButton.Disable()
		return
	}
	r.addButton.Enable()
	if r.selected >= 0 && r.selected < len(r.peers) {
		r.deleteButton.Enable()
	} else {
		r.deleteButton.Disable()
	}
}

func (r *receiveTab) onToggle(enabled bool) {
	if r.changing || r.busy {
		return
	}
	if enabled && len(r.peers) == 0 {
		r.setChecked(false)
		dialog.ShowInformation("Chưa có peer", "Hãy thêm ít nhất một peer trước.", r.window)
		return
	}
	r.busy = true
	r.updateControls()
	if enabled {
		r.startReceivers()
	} else {
		r.stopReceivers()
	}
}

func (r *receiveTab) startReceivers() {
	peers := append([]peer(nil), r.peers...)
	dryRun := r.dryRun
	r.ops.Add(1)
	go func() {
		defer r.ops.Done()
		started := make(map[string]*receiverRuntime, len(peers))
		var startErr error
		for _, item := range peers {
			receiverCtx, cancel := context.WithCancel(r.ctx)
			eventsCtx, eventsCancel := context.WithCancel(context.Background())
			instance := engine.New(transport.CrocTransport{})
			if err := instance.StartReceiver(receiverCtx, item.Destination, item.NodeKey, dryRun); err != nil {
				cancel()
				eventsCancel()
				startErr = fmt.Errorf("khởi động nhận từ %s: %w", item.Name, err)
				break
			}
			runtime := &receiverRuntime{
				name:         item.Name,
				engine:       instance,
				cancel:       cancel,
				eventsCancel: eventsCancel,
			}
			started[item.NodeKey] = runtime
			go r.forwardEvents(item.Name, runtime, eventsCtx)
		}
		if startErr == nil {
			for _, runtime := range started {
				if !runtime.engine.Status().ReceiverRunning {
					startErr = fmt.Errorf("receiver của peer %s đã dừng khi khởi động", runtime.name)
					break
				}
			}
		}

		if startErr != nil {
			if err := stopReceiverRuntimes(started); err != nil {
				startErr = errors.Join(startErr, err)
			}
		} else {
			r.activeMu.Lock()
			r.active = started
			r.activeMu.Unlock()
		}

		if r.ctx.Err() == nil {
			fyne.Do(func() {
				r.busy = false
				if startErr != nil {
					r.receiving = false
					r.setChecked(false)
					r.status.SetText("Lỗi: " + startErr.Error())
					r.postEvent(engine.Event{Level: engine.LevelError, Message: startErr.Error()})
					dialog.ShowError(startErr, r.window)
				} else {
					r.refreshRunningState()
				}
				r.updateControls()
			})
		}
	}()
}

func (r *receiveTab) stopReceivers() {
	active := r.activeSnapshot()
	r.ops.Add(1)
	go func() {
		defer r.ops.Done()
		stopErr := stopReceiverRuntimes(active)
		remaining := make(map[string]*receiverRuntime)
		for key, runtime := range active {
			if runtime.engine.Status().ReceiverRunning {
				remaining[key] = runtime
			}
		}
		r.activeMu.Lock()
		r.active = remaining
		r.activeMu.Unlock()

		if r.ctx.Err() == nil {
			fyne.Do(func() {
				r.busy = false
				r.receiving = len(remaining) > 0
				r.setChecked(r.receiving)
				if stopErr != nil {
					r.status.SetText("Lỗi: " + stopErr.Error())
					r.postEvent(engine.Event{Level: engine.LevelError, Message: stopErr.Error()})
					dialog.ShowError(stopErr, r.window)
				} else {
					r.status.SetText("Đã dừng nhận")
				}
				r.updateControls()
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

func stopReceiverRuntimes(runtimes map[string]*receiverRuntime) error {
	var stopErr error
	for _, runtime := range runtimes {
		if err := runtime.engine.StopReceiver(); err != nil {
			stopErr = errors.Join(stopErr, err)
		}
		runtime.cancel()
		runtime.eventsCancel()
	}
	return stopErr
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
		if r.ctx.Err() == nil && !r.busy {
			r.refreshRunningState()
		}
	})
}

func (r *receiveTab) refreshRunningState() {
	r.activeMu.Lock()
	for key, runtime := range r.active {
		if !runtime.engine.Status().ReceiverRunning {
			delete(r.active, key)
		}
	}
	count := len(r.active)
	r.activeMu.Unlock()

	r.receiving = count > 0
	r.setChecked(r.receiving)
	if r.receiving {
		r.status.SetText(fmt.Sprintf("Đang nhận từ %d peer", count))
	} else {
		r.status.SetText("Không có receiver nào đang chạy")
	}
	r.updateControls()
}

func (r *receiveTab) setChecked(checked bool) {
	if r.enableCheck.Checked == checked {
		return
	}
	r.changing = true
	r.enableCheck.SetChecked(checked)
	r.changing = false
}

func (r *receiveTab) showAddDialog() {
	if r.busy || r.receiving {
		return
	}
	nameEntry := widget.NewEntry()
	nameEntry.SetPlaceHolder("Tên peer")
	keyEntry := widget.NewEntry()
	keyEntry.SetPlaceHolder("NodeKey")
	destinationEntry := widget.NewEntry()
	destinationEntry.SetPlaceHolder("Đường dẫn thư mục đích")
	form := dialog.NewForm("Thêm peer", "Lưu", "Hủy", []*widget.FormItem{
		widget.NewFormItem("Tên", nameEntry),
		widget.NewFormItem("NodeKey", keyEntry),
		widget.NewFormItem("Thư mục đích", destinationEntry),
	}, func(confirmed bool) {
		if !confirmed {
			return
		}
		item := peer{
			Name:        strings.TrimSpace(nameEntry.Text),
			NodeKey:     strings.TrimSpace(keyEntry.Text),
			Destination: strings.TrimSpace(destinationEntry.Text),
		}
		updated := append(append([]peer(nil), r.peers...), item)
		if err := savePeers(r.peersPath, updated); err != nil {
			dialog.ShowError(err, r.window)
			return
		}
		r.peers = updated
		r.selected = -1
		r.list.Refresh()
		r.updateControls()
	}, r.window)
	form.Resize(fyne.NewSize(480, 240))
	form.Show()
}

func (r *receiveTab) showDeleteDialog() {
	if r.busy || r.receiving || r.selected < 0 || r.selected >= len(r.peers) {
		return
	}
	item := r.peers[r.selected]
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
	r.ops.Wait()
	active := r.activeSnapshot()
	err := stopReceiverRuntimes(active)
	r.activeMu.Lock()
	r.active = make(map[string]*receiverRuntime)
	r.activeMu.Unlock()
	return err
}
