package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/gateway"
)

// mcpWinAppDev is a demo Windows PC: it runs winapp ui commands in the
// test, starts programs by the path phone_launch gives (a path is not an
// app name), and lists no apps, as winremote does.
type mcpWinAppDev struct {
	*demo.Device
	mu     sync.Mutex
	calls  [][]string
	launch []string
	res    driver.WinAppResult
}

func (d *mcpWinAppDev) RunWinApp(_ context.Context, args []string) (driver.WinAppResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, append([]string(nil), args...))
	return d.res, nil
}

func (d *mcpWinAppDev) set(res driver.WinAppResult) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.res = res
}

func (d *mcpWinAppDev) Launch(_ context.Context, app string) error {
	d.mu.Lock()
	d.launch = append(d.launch, app)
	d.mu.Unlock()
	d.Device.Show("calc")
	return nil
}

func (d *mcpWinAppDev) Apps(context.Context) ([]driver.App, error) {
	return nil, driver.ErrUnsupported
}

func (d *mcpWinAppDev) ScreenOnly() bool { return true }

type mcpWinAppProvider struct {
	dev  *mcpWinAppDev
	info driver.Info
}

func (p mcpWinAppProvider) Platform() driver.Platform { return p.info.Platform }
func (p mcpWinAppProvider) List(context.Context) ([]driver.Info, error) {
	return []driver.Info{p.info}, nil
}
func (p mcpWinAppProvider) Open(context.Context, string) (driver.Device, error) { return p.dev, nil }

// TestPhoneWinApp: phone_winapp runs winapp ui commands on a Windows PC
// through MCP, renders the output after the status line and notes a
// non-zero exit or a timeout; phone_launch opens a full exe path as given;
// bad args are refused before reaching the PC.
func TestPhoneWinApp(t *testing.T) {
	base := demo.NewDevice("win", "DESKTOP-8TPN5UM", driver.Windows)
	dev := &mcpWinAppDev{Device: base}
	const listOut = `[{"hwnd":"0x1A2B","title":"Smart Connect","process":"SmartConnect.exe"}]`
	dev.set(driver.WinAppResult{Stdout: listOut})
	h := newHarness(t, func(o *gateway.Options) {
		o.Providers = []driver.Provider{mcpWinAppProvider{dev: dev, info: base.Info()}}
	})
	c := h.connect(t, "claude-code")

	tools, err := c.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var tool *sdk.Tool
	for _, tl := range tools.Tools {
		if tl.Name == "phone_winapp" {
			tool = tl
		}
	}
	if tool == nil || tool.Description == "" {
		t.Fatal("phone_winapp is not registered")
	}
	if tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint ||
		tool.Annotations.OpenWorldHint == nil || !*tool.Annotations.OpenWorldHint {
		t.Fatalf("phone_winapp annotations: %+v", tool.Annotations)
	}
	if !strings.Contains(tool.Description, "list-windows") || !strings.Contains(tool.Description, "phone_launch") {
		t.Fatalf("phone_winapp description: %q", tool.Description)
	}
	schema, _ := json.Marshal(tool.InputSchema)
	if !strings.Contains(string(schema), `"required":["args"]`) ||
		!strings.Contains(string(schema), `"items":{"type":"string"}`) {
		t.Fatalf("phone_winapp schema: %s", schema)
	}

	text, isErr := c.call(t, "phone_connect", map[string]any{"task": "Click in Smart Connect"})
	if isErr || !strings.HasPrefix(text, "settled") {
		t.Fatalf("connect:\n%s", text)
	}
	const exe = `C:\Program Files\Lenovo\Ready For Assistant\SmartConnect.exe`
	text, isErr = c.call(t, "phone_launch", map[string]any{"app": exe})
	if isErr || !strings.HasPrefix(text, "settled") {
		t.Fatalf("launch:\n%s", text)
	}
	if len(dev.launch) != 1 || dev.launch[0] != exe {
		t.Fatalf("launched %v, want the full path %q", dev.launch, exe)
	}

	text, isErr = c.call(t, "phone_winapp", map[string]any{"args": []string{"list-windows", "--json"}})
	if isErr || !strings.HasPrefix(text, "settled") || !strings.Contains(text, listOut) {
		t.Fatalf("list-windows:\n%s", text)
	}
	lines := strings.Split(text, "\n")
	found := -1
	for i, l := range lines[1:] {
		if l == listOut {
			found = i + 1
			break
		}
	}
	// Only an optional note or message may sit between the status line and the output.
	if found < 1 || found > 3 {
		t.Fatalf("output is not right after the status line:\n%s", text)
	}

	dev.set(driver.WinAppResult{Stdout: "clicked Name"})
	text, isErr = c.call(t, "phone_winapp", map[string]any{"args": []string{"click", "Name", "-a", "Smart Connect"}})
	if isErr || !strings.HasPrefix(text, "settled") || !strings.Contains(text, "clicked Name") {
		t.Fatalf("click:\n%s", text)
	}
	dev.mu.Lock()
	calls := append([][]string(nil), dev.calls...)
	dev.mu.Unlock()
	if len(calls) != 2 || strings.Join(calls[1], " ") != "click Name -a Smart Connect" {
		t.Fatalf("commands: %v", calls)
	}

	dev.set(driver.WinAppResult{Stdout: "no such element", Stderr: "Error: selector not found", ExitCode: 1})
	text, isErr = c.call(t, "phone_winapp", map[string]any{"args": []string{"click", "Save", "-a", "Smart Connect"}})
	if isErr || !strings.Contains(text, "no such element") || !strings.Contains(text, "winapp ui exited with code 1") ||
		!strings.Contains(text, "stderr: Error: selector not found") {
		t.Fatalf("non-zero exit:\n%s", text)
	}
	dev.set(driver.WinAppResult{Stdout: "partial", TimedOut: true})
	text, isErr = c.call(t, "phone_winapp", map[string]any{"args": []string{"wait-for", "Saved", "-a", "Smart Connect"}})
	if isErr || !strings.Contains(text, "partial") || !strings.Contains(text, "timed out") {
		t.Fatalf("timeout:\n%s", text)
	}

	dev.mu.Lock()
	before := len(dev.calls)
	dev.mu.Unlock()
	for _, args := range [][]string{
		{},
		{"--help"},
		{"launch", `C:\Windows\notepad.exe`},
		{"click", "Name", "-a", `"Smart Connect"`},
		{"send-keys", "win+r", "-a", "Smart Connect", "--allow-system-keys"},
	} {
		text, isErr = c.call(t, "phone_winapp", map[string]any{"args": args})
		if !isErr || !strings.HasPrefix(text, "error: invalid_argument") {
			t.Fatalf("%v was accepted:\n%s", args, text)
		}
	}
	dev.mu.Lock()
	after := len(dev.calls)
	dev.mu.Unlock()
	if after != before {
		t.Fatalf("%d commands reached the PC, want %d", after, before)
	}
}

// TestPhoneWinAppUnsupportedOnPhone: Android and iOS devices have no
// winapp ui commands.
func TestPhoneWinAppUnsupportedOnPhone(t *testing.T) {
	h := newHarness(t)
	c := h.connect(t, "claude-code")
	c.call(t, "phone_connect", map[string]any{"task": "Status"})
	text, isErr := c.call(t, "phone_winapp", map[string]any{"args": []string{"status", "-a", "Notepad"}})
	if !isErr || !strings.HasPrefix(text, "error: unsupported") {
		t.Fatalf("phone winapp:\n%s", text)
	}
}
