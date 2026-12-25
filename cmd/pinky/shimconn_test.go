package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/api"
)

// The shim reads the agent token again each time it connects, so after the
// person made a new one in Settings it comes back, after an update or once
// Pinky is open again, with the new token rather than the one it started
// with.
func TestShimConnectsWithANewToken(t *testing.T) {
	base := "/tmp" // Unix socket paths must stay short
	if runtime.GOOS == "windows" {
		base = ""
	}
	home, err := os.MkdirTemp(base, "pinky-shim-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv(api.HomeEnv, home)
	d, err := api.DefaultDirs()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := api.Listen(d)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	tok, err := api.NewToken(d.TokenFile())
	if err != nil {
		t.Fatal(err)
	}
	hello := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		br := bufio.NewReader(c)
		line, err := br.ReadBytes('\n')
		var h api.Hello
		if err != nil || json.Unmarshal(line, &h) != nil {
			hello <- ""
			return
		}
		hello <- h.Token
		io.WriteString(c, `{"ok":true}`+"\n")
		io.Copy(io.Discard, br)
	}()
	s := newShimSession(d, "the-token-it-started-with", io.Discard)
	conn, _, ok := s.connectOnce()
	if !ok {
		t.Fatal("the shim did not connect")
	}
	defer conn.Close()
	if got := <-hello; got != tok {
		t.Fatalf("hello with %q, want the new token %q", got, tok)
	}
}

// A call that the shim's own server had not answered yet when the person
// opened Pinky never reached a phone: the agent must not hear that Pinky
// quit during it, which only a call on a gateway can.
func TestCallAsPinkyOpens(t *testing.T) {
	for name, c := range map[string]struct {
		wrap func(shim, server net.Conn) net.Conn
		want string
	}{
		"own server": {func(shim, server net.Conn) net.Conn { return quitConn{shim, server} }, notRunning},
		"gateway":    {func(shim, _ net.Conn) net.Conn { return shim }, quitDuring},
	} {
		t.Run(name, func(t *testing.T) {
			d := quitDirs(t) // no gateway there
			agentIn, shimIn := io.Pipe()
			shimOut, agentOut := io.Pipe()
			s := newShimSession(d, "token", agentOut)
			s.poll = 20 * time.Millisecond
			shim, server := net.Pipe()
			conn := c.wrap(shim, server)
			done := make(chan error, 1)
			go func() { done <- s.run(conn, bufio.NewReader(conn), agentIn) }()

			go func() {
				bufio.NewReader(server).ReadBytes('\n')
				server.Close() // before it answers
			}()
			io.WriteString(shimIn, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"phone_connect"}}`+"\n")
			got, err := bufio.NewReader(shimOut).ReadString('\n')
			if want := string(awayAnswer("7", "tools/call", c.want)); err != nil || got != want {
				t.Errorf("answer %q, %v, want %q", got, err, want)
			}

			shimIn.Close()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("the shim did not end with the session")
			}
		})
	}
}

// The shim's own answers while Pinky is closed are well-formed JSON-RPC:
// an empty result to a ping, a tool error the model reads to a tool call,
// an error to anything else.
func TestAwayAnswer(t *testing.T) {
	type answer struct {
		ID     json.RawMessage `json:"id"`
		Result *struct {
			Content []struct {
				Type, Text string
			} `json:"content"`
			IsError bool `json:"isError"`
			// The protocol of 2026-07-28 demands it, and clients on it
			// refuse a result without; older ones don't know it.
			ResultType string `json:"resultType"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	parse := func(line []byte) answer {
		t.Helper()
		if !strings.HasSuffix(string(line), "\n") || strings.Count(string(line), "\n") != 1 {
			t.Fatalf("not one line: %q", line)
		}
		var a answer
		if err := json.Unmarshal(line, &a); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		return a
	}
	if a := parse(awayAnswer(`"p1"`, "ping", notRunning)); string(a.ID) != `"p1"` || a.Result == nil || a.Error != nil {
		t.Errorf("ping: %+v", a)
	}
	a := parse(awayAnswer("7", "tools/call", quitDuring))
	if string(a.ID) != "7" || a.Result == nil || !a.Result.IsError || len(a.Result.Content) != 1 || a.Result.Content[0].Text != quitDuring ||
		a.Result.ResultType != "complete" {
		t.Errorf("tools/call: %+v", a)
	}
	a = parse(awayAnswer("8", "tools/list", notRunning))
	if string(a.ID) != "8" || a.Error == nil || a.Error.Message != notRunning || a.Result != nil {
		t.Errorf("tools/list: %+v", a)
	}
}
