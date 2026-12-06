package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"mirrorcroc/internal/engine"
	"mirrorcroc/internal/transport"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return usage()
	}
	switch args[0] {
	case "send-manual":
		return runSendManual(args[1:])
	case "send-auto":
		return runSendAuto(args[1:])
	case "receive":
		return runReceive(args[1:])
	default:
		return runLegacy(args)
	}
}

func runSendManual(args []string) error {
	flags := flag.NewFlagSet("send-manual", flag.ContinueOnError)
	dir := flags.String("dir", "", "thư mục cần gửi")
	key := flags.String("key", "", "NodeKey")
	full := flags.Bool("full", false, "gửi lại toàn bộ file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *dir == "" || *key == "" {
		return fmt.Errorf("cách dùng: send-manual --dir <thư_mục> --key <NodeKey> [--full]")
	}

	e := engine.New(&transport.CrocTransport{})
	err := e.SyncOnce(context.Background(), *dir, *key, *full)
	drainEvents(e.Events(), true)
	return err
}

func runSendAuto(args []string) error {
	flags := flag.NewFlagSet("send-auto", flag.ContinueOnError)
	dir := flags.String("dir", "", "thư mục cần theo dõi")
	key := flags.String("key", "", "NodeKey")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *dir == "" || *key == "" {
		return fmt.Errorf("cách dùng: send-auto --dir <thư_mục> --key <NodeKey>")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	e := engine.New(&transport.CrocTransport{})
	if err := e.StartSender(ctx, *dir, *key); err != nil {
		return err
	}
	return streamEventsUntilStopped(ctx, e, e.StopSender)
}

func runReceive(args []string) error {
	flags := flag.NewFlagSet("receive", flag.ContinueOnError)
	dir := flags.String("dir", "", "thư mục đích")
	key := flags.String("key", "", "NodeKey")
	dryRun := flags.Bool("dry-run", false, "chỉ mô phỏng việc xóa file thừa")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *dir == "" || *key == "" {
		return fmt.Errorf("cách dùng: receive --dir <thư_mục_đích> --key <NodeKey> [--dry-run]")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	e := engine.New(&transport.CrocTransport{})
	if err := e.StartReceiver(ctx, *dir, *key, *dryRun); err != nil {
		return err
	}
	return streamEventsUntilStopped(ctx, e, e.StopReceiver)
}

func streamEventsUntilStopped(ctx context.Context, e *engine.Engine, stop func() error) error {
	for {
		select {
		case event := <-e.Events():
			printEvent(event)
		case <-ctx.Done():
			if err := stop(); err != nil {
				return err
			}
			drainEvents(e.Events(), false)
			return nil
		}
	}
}

func drainEvents(events <-chan engine.Event, skipErrors bool) {
	for {
		select {
		case event := <-events:
			if skipErrors && event.Level == engine.LevelError {
				continue
			}
			printEvent(event)
		default:
			return
		}
	}
}

func printEvent(event engine.Event) {
	if event.Level == engine.LevelError || event.Level == engine.LevelWarning {
		fmt.Fprintln(os.Stderr, event.Message)
		return
	}
	fmt.Println(event.Message)
}

func usage() error {
	return errors.New("cách dùng:\n  go run ./cmd test-send <file> <code>\n  go run ./cmd test-recv <code> <thư_mục>\n  go run ./cmd diff <thư_mục>\n  go run ./cmd test-pack <thư_mục> <out.zip> <file-tương-đối> [file-tương-đối...]\n  go run ./cmd test-apply <thư_mục_đích> <manifest.json> [--dry-run]\n  go run ./cmd send-manual --dir <thư_mục> --key <NodeKey> [--full]\n  go run ./cmd send-auto --dir <thư_mục> --key <NodeKey>\n  go run ./cmd receive --dir <thư_mục_đích> --key <NodeKey> [--dry-run]")
}
