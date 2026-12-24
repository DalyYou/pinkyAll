// Command wrtcprobe is the P0 VP8 gate probe for the WebRTC viewer:
//
//	go run ./cmd/wrtcprobe -signal http://<ip>:8080 -token <token> [-device <name>] [-session <id>] [-probe-input]
//
// It joins signaling_server.py as a viewer offering only VP8, waits for the
// first VP8 key frame, then reports frame/byte counts for 5 seconds. If the
// agent answered H.264 instead of VP8, Open fails and the error is printed.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"time"

	"github.com/DIYgod/pinky/internal/webrtcscreen"
)

func main() {
	sig := flag.String("signal", "", "signaling_server base URL, e.g. http://192.168.2.101:8080")
	token := flag.String("token", "", "shared token")
	device := flag.String("device", "", "screen_agent device_name (default: first online agent)")
	session := flag.String("session", "", "session_id (skips /api/agents/list lookup)")
	probeInput := flag.Bool("probe-input", false, "send a test mouse move over the input DataChannel")
	resolution := flag.String("resolution", "", "initial output resolution preset sent on DataChannel open")
	flag.Parse()
	if *sig == "" || *token == "" {
		fmt.Fprintln(os.Stderr, "usage: wrtcprobe -signal http://ip:port -token TOKEN [-device NAME] [-probe-input]")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	openCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	v, err := webrtcscreen.Open(openCtx, *sig, *token, *device, *session, *resolution, log)
	if err != nil {
		fmt.Fprintf(os.Stderr, "GATE FAIL: %v\n", err)
		os.Exit(1)
	}
	defer v.Close()
	w, h := v.Size()
	fmt.Printf("GATE PASS: first VP8 key frame received; codec = %v; size = %dx%d\n", v.Codec(), w, h)

	if *probeInput && v.InputOpen() {
		if err := v.SendInput(map[string]any{"type": "mouse_move", "x_ratio": 0.5, "y_ratio": 0.5}); err != nil {
			fmt.Fprintf(os.Stderr, "input probe failed: %v\n", err)
		} else {
			fmt.Println("input DataChannel: mouse_move sent")
		}
	}

	var frames, bytesCount, keys int
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case p := <-v.Packets():
			frames++
			bytesCount += len(p.Data)
			if p.KeyFrame {
				keys++
			}
		case <-timer.C:
			fmt.Printf("5s: %d packets, %d bytes, %d key frames, input channel open = %v\n",
				frames, bytesCount, keys, v.InputOpen())
			return
		case <-ctx.Done():
			return
		}
	}
}
