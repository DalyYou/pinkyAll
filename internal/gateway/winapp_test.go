package gateway

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/policy"
)

// winappDev is a demo Windows PC that runs winapp ui commands in a test:
// RunWinApp records each command and returns the result the test set.
type winappDev struct {
	*demo.Device
	mu     sync.Mutex
	calls  [][]string
	launch []string
	res    driver.WinAppResult
	err    error
}

func (d *winappDev) RunWinApp(_ context.Context, args []string) (driver.WinAppResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, append([]string(nil), args...))
	return d.res, d.err
}

func (d *winappDev) set(res driver.WinAppResult, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.res, d.err = res, err
}

func (d *winappDev) got() [][]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([][]string, len(d.calls))
	for i, c := range d.calls {
		out[i] = append([]string(nil), c...)
	}
	return out
}

func (d *winappDev) Launch(_ context.Context, app string) error {
	d.mu.Lock()
	d.launch = append(d.launch, app)
	d.mu.Unlock()
	d.Device.Show("calc")
	return nil
}

// Apps matches winremote.Device: Windows PCs have no installed-app list, so
// resolveLaunch lets a full .exe path through as given.
func (d *winappDev) Apps(context.Context) ([]driver.App, error) {
	return nil, driver.ErrUnsupported
}

func (d *winappDev) ScreenOnly() bool { return true }

type winappProvider struct {
	dev  *winappDev
	info driver.Info
}

func (p winappProvider) Platform() driver.Platform { return p.info.Platform }
func (p winappProvider) List(context.Context) ([]driver.Info, error) {
	return []driver.Info{p.info}, nil
}
func (p winappProvider) Open(context.Context, string) (driver.Device, error) { return p.dev, nil }

func winappTestPolicy(t testing.TB) *policy.Engine {
	t.Helper()
	pol := policy.Default()
	for cat, e := range demo.PolicyApps() {
		pol.AddApps(cat, e)
	}
	return pol
}

func newWinAppGateway(t *testing.T, pol *policy.Engine, opts ...func(*Options)) (*Gateway, *winappDev) {
	t.Helper()
	base := demo.NewDevice("win", "DESKTOP-8TPN5UM", driver.Windows)
	dev := &winappDev{Device: base}
	o := Options{
		Providers: []driver.Provider{winappProvider{dev: dev, info: base.Info()}}, Policy: pol, TrustNewAgents: true,
		ApprovalTimeout: 3 * time.Second, MaxBlock: 2 * time.Second, SettleMax: 200 * time.Millisecond,
		PollInterval: 5 * time.Millisecond, DiscoverEvery: 20 * time.Millisecond, NoScreenshots: true,
	}
	for _, f := range opts {
		f(&o)
	}
	g, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	return g, dev
}

// TestWinAppReadAndWrite: phone_winapp runs a winapp ui command on the
// connected Windows PC, returns its stdout and still attaches the picture
// of a screen-only desktop; history keeps what ran and its args.
func TestWinAppReadAndWrite(t *testing.T) {
	g, dev := newWinAppGateway(t, winappTestPolicy(t))
	const listOut = `[{"hwnd":"0x1A2B","title":"Smart Connect","process":"SmartConnect.exe"}]`
	dev.set(driver.WinAppResult{Stdout: listOut}, nil)
	s, _ := connect(t, g, "Click in Smart Connect")
	ctx := context.Background()

	res := s.Act(ctx, Call{}, Action{Tool: "winapp", WinApp: []string{"list-windows", "--json"}})
	mustStatus(t, res, StatusSettled)
	if res.Output != listOut {
		t.Fatalf("output = %q, want %q", res.Output, listOut)
	}
	if res.Screenshot == nil {
		t.Fatalf("a winapp command on a screen-only PC returned no picture: %+v", res)
	}
	if strings.Contains(res.Message, "winapp ui exited") || strings.Contains(res.Message, "timed out") ||
		strings.Contains(res.Message, "stderr:") || strings.Contains(res.Message, "No picture of the result") {
		t.Fatalf("a clean command added an error note: %q", res.Message)
	}

	write := []string{"click", "Name", "-a", "Smart Connect"}
	dev.set(driver.WinAppResult{Stdout: "clicked"}, nil)
	res = s.Act(ctx, Call{}, Action{Tool: "winapp", WinApp: write})
	mustStatus(t, res, StatusSettled)
	if res.Output != "clicked" {
		t.Fatalf("output = %q, want clicked", res.Output)
	}
	if res.Screenshot == nil {
		t.Fatal("the write command returned no picture")
	}

	got := dev.got()
	if len(got) != 2 || !slices.Equal(got[0], []string{"list-windows", "--json"}) || !slices.Equal(got[1], write) {
		t.Fatalf("commands = %v", got)
	}
	if n := len(dev.Inputs()); n != 0 {
		t.Fatalf("winapp ui also sent phone input: %v", dev.Inputs())
	}

	s.Release(ctx, ReleaseRequest{})
	g.Flush()
	tasks, err := g.History(ctx, HistoryQuery{})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("history: %v %v", tasks, err)
	}
	var steps []StepView
	for _, st := range tasks[0].Steps {
		if st.Tool == "phone_winapp" {
			steps = append(steps, st)
		}
	}
	if len(steps) != 2 {
		t.Fatalf("winapp steps in history: %+v", tasks[0].Steps)
	}
	if steps[0].Text != "Ran winapp ui list-windows --json" || steps[0].Status != "settled" {
		t.Fatalf("read step: %+v", steps[0])
	}
	if !strings.Contains(steps[0].Args, `"args":["list-windows","--json"]`) {
		t.Fatalf("read step args: %s", steps[0].Args)
	}
	if steps[1].Text != `Ran winapp ui click Name -a "Smart Connect"` || steps[1].Status != "settled" {
		t.Fatalf("write step: %+v", steps[1])
	}
	if !strings.Contains(steps[1].Args, `"args":["click","Name","-a","Smart Connect"]`) {
		t.Fatalf("write step args: %s", steps[1].Args)
	}
}

// TestWinAppOutputNotes: a non-zero exit is a result with its stdout and a
// note; a timeout keeps the partial stdout and says what to do; a
// transport failure is uncertain.
func TestWinAppOutputNotes(t *testing.T) {
	g, dev := newWinAppGateway(t, winappTestPolicy(t))
	s, _ := connect(t, g, "Run winapp ui")
	ctx := context.Background()

	dev.set(driver.WinAppResult{Stdout: "no such element", Stderr: "Error: selector not found", ExitCode: 1}, nil)
	res := s.Act(ctx, Call{}, Action{Tool: "winapp", WinApp: []string{"click", "Save", "-a", "Smart Connect"}})
	mustStatus(t, res, StatusSettled)
	if res.Output != "no such element" || res.Error != "" {
		t.Fatalf("non-zero exit: %+v", res)
	}
	if !strings.Contains(res.Message, "winapp ui exited with code 1") ||
		!strings.Contains(res.Message, "stderr: Error: selector not found") {
		t.Fatalf("non-zero exit message: %q", res.Message)
	}

	dev.set(driver.WinAppResult{Stdout: "partial", TimedOut: true}, nil)
	res = s.Act(ctx, Call{}, Action{Tool: "winapp", WinApp: []string{"wait-for", "Saved", "-a", "Smart Connect"}})
	mustStatus(t, res, StatusSettled)
	if res.Output != "partial" {
		t.Fatalf("timed out output: %q", res.Output)
	}
	if !strings.Contains(res.Message, "timed out") || !strings.Contains(res.Message, "30 s") ||
		!strings.Contains(res.Message, "--duration-sec") {
		t.Fatalf("timed out message: %q", res.Message)
	}
	if strings.Contains(res.Message, "exited with code") {
		t.Fatalf("a timeout should not also say exited with code: %q", res.Message)
	}

	dev.set(driver.WinAppResult{}, errors.New("connection refused"))
	res = s.Act(ctx, Call{}, Action{Tool: "winapp", WinApp: []string{"status", "-a", "Smart Connect"}})
	mustStatus(t, res, StatusUncertain)
	if res.Output != "" {
		t.Fatalf("output from a failed command: %q", res.Output)
	}
	if len(dev.got()) != 3 {
		t.Fatalf("commands = %v", dev.got())
	}
}

// TestWinAppReadOnly: in read-only mode winapp ui commands that read the
// PC run, and ones that change it are refused before reaching it.
func TestWinAppReadOnly(t *testing.T) {
	g, dev := newWinAppGateway(t, testPolicy(t))
	g.SetReadOnly("win", true)
	s, _ := connect(t, g, "Look at Smart Connect")
	ctx := context.Background()

	dev.set(driver.WinAppResult{Stdout: `[{"title":"Smart Connect","hwnd":"0x1A2B"}]`}, nil)
	res := s.Act(ctx, Call{}, Action{Tool: "winapp", WinApp: []string{"list-windows", "--json"}})
	mustStatus(t, res, StatusSettled)
	if res.Output != `[{"title":"Smart Connect","hwnd":"0x1A2B"}]` {
		t.Fatalf("read output: %q", res.Output)
	}
	before := len(dev.got())

	for _, args := range [][]string{
		{"click", "Name", "-a", "Smart Connect"},
		{"send-keys", "ctrl+s", "-a", "Smart Connect", "--via", "send-input"},
		{"record", "-a", "Smart Connect", "--duration-sec", "5"},
	} {
		res = s.Act(ctx, Call{}, Action{Tool: "winapp", WinApp: args})
		mustStatus(t, res, StatusBlocked)
		if res.Rule != policy.RuleReadOnly {
			t.Fatalf("%v: rule %q, want %q", args, res.Rule, policy.RuleReadOnly)
		}
	}
	if len(dev.got()) != before {
		t.Fatalf("a write command ran in read-only mode: %v", dev.got())
	}
}

// TestWinAppApproval: under "every action asks" a winapp ui command asks
// first, the approval binds the exact command, and the approved command
// runs and returns its output.
func TestWinAppApproval(t *testing.T) {
	pol := testPolicy(t)
	if err := pol.SetPreset(policy.PresetEvery); err != nil {
		t.Fatal(err)
	}
	g, dev := newWinAppGateway(t, pol, func(o *Options) { o.MaxBlock = 40 * time.Millisecond })
	s, _ := connect(t, g, "Click in Smart Connect")
	ctx := context.Background()
	write := Action{Tool: "winapp", WinApp: []string{"click", "Name", "-a", "Smart Connect"}}
	dev.set(driver.WinAppResult{Stdout: "clicked"}, nil)

	res := s.Act(ctx, Call{}, write)
	mustStatus(t, res, StatusPending)
	id := res.ApprovalID
	if id == "" || res.Rule != policy.RuleEvery {
		t.Fatalf("pending: %+v", res)
	}
	if len(dev.got()) != 0 {
		t.Fatalf("ran before approval: %v", dev.got())
	}
	n := waitNeed(t, g)
	if n.Kind != NeedApproval || n.Rule != policy.RuleEvery || n.Title != `Run winapp ui click Name -a "Smart Connect"?` {
		t.Fatalf("need: %+v", n)
	}

	// Another winapp ui command does not match the approval.
	other := Action{Tool: "winapp", WinApp: []string{"click", "Save", "-a", "Smart Connect"}}
	if bad := s.Act(ctx, Call{ApprovalID: id}, other); bad.Error != ErrInvalidArgument {
		t.Fatalf("approval matched other args: %+v", bad)
	}
	if err := g.Decide(n.ID, AllowOnce, "go ahead"); err != nil {
		t.Fatal(err)
	}
	res = s.Act(ctx, Call{ApprovalID: id}, write)
	mustStatus(t, res, StatusSettled)
	if res.Output != "clicked" || res.Note != "go ahead" || !strings.Contains(res.Message, "allowed this once") {
		t.Fatalf("approved result: %+v", res)
	}
	if got := dev.got(); len(got) != 1 || !slices.Equal(got[0], write.WinApp) {
		t.Fatalf("commands = %v", got)
	}
	if again := s.Act(ctx, Call{ApprovalID: id}, write); again.Error != ErrInvalidArgument {
		t.Fatalf("reused approval id: %+v", again)
	}
}

// TestWinAppUnsupportedOnPhone: a phone cannot run winapp ui commands and
// nothing is sent to it.
func TestWinAppUnsupportedOnPhone(t *testing.T) {
	g, dev := newTestGateway(t)
	s, _ := connect(t, g, "Tap around")
	res := s.Act(context.Background(), Call{}, Action{Tool: "winapp", WinApp: []string{"status", "-a", "Notepad"}})
	if res.Error != ErrUnsupported || !strings.Contains(res.Message, "cannot do that") {
		t.Fatalf("phone winapp: %+v", res)
	}
	if len(dev.Inputs()) != 0 {
		t.Fatalf("phone received input: %v", dev.Inputs())
	}
}

// TestWinAppInvalidArgs: bad commands are refused before reaching the PC.
func TestWinAppInvalidArgs(t *testing.T) {
	g, dev := newWinAppGateway(t, winappTestPolicy(t))
	s, _ := connect(t, g, "Run a winapp ui command")
	ctx := context.Background()
	cases := []struct {
		name   string
		action Action
	}{
		{"no args", Action{Tool: "winapp"}},
		{"help", Action{Tool: "winapp", WinApp: []string{"--help"}}},
		{"prefix in args", Action{Tool: "winapp", WinApp: []string{"winapp", "ui", "status"}}},
		{"unknown command", Action{Tool: "winapp", WinApp: []string{"launch", "notepad.exe"}}},
		{"quoted title", Action{Tool: "winapp", WinApp: []string{"click", "Name", "-a", `"Smart Connect"`}}},
		{"percent", Action{Tool: "winapp", WinApp: []string{"set-value", "Search", "%USERPROFILE%", "-a", "Smart Connect"}}},
		{"newline", Action{Tool: "winapp", WinApp: []string{"send-keys", "a\nb", "-a", "Smart Connect"}}},
		{"system keys", Action{Tool: "winapp", WinApp: []string{"send-keys", "win+r", "-a", "Smart Connect", "--allow-system-keys"}}},
		{"system keys value", Action{Tool: "winapp", WinApp: []string{"send-keys", "win+r", "--via", "send-input", "--allow-system-keys=true", "-a", "Smart Connect"}}},
		{"other fields", Action{Tool: "winapp", WinApp: []string{"status"}, Text: "hi"}},
		{"args on another tool", Action{Tool: "launch", App: "Dinely", WinApp: []string{"status"}}},
	}
	for _, tc := range cases {
		res := s.Act(ctx, Call{}, tc.action)
		if res.Error != ErrInvalidArgument || res.Message == "" {
			t.Errorf("%s: got %+v, want invalid_argument", tc.name, res)
		}
	}
	if len(dev.got()) != 0 {
		t.Fatalf("invalid commands reached the PC: %v", dev.got())
	}
}

// TestWinAppLeaseAndOffline: another session cannot run a command without
// the lease, and an offline PC runs nothing.
func TestWinAppLeaseAndOffline(t *testing.T) {
	g, dev := newWinAppGateway(t, winappTestPolicy(t))
	s, _ := connect(t, g, "Check Smart Connect")
	ctx := context.Background()

	other := g.OpenSession(AgentInfo{Name: "Codex"})
	defer other.Close()
	res := other.Act(ctx, Call{Device: "win"}, Action{Tool: "winapp", WinApp: []string{"status", "-a", "Smart Connect"}})
	if res.Error != ErrInvalidArgument && res.Error != ErrLeaseHeld {
		t.Fatalf("other session: %+v", res)
	}
	if len(dev.got()) != 0 {
		t.Fatalf("a command ran without the lease: %v", dev.got())
	}

	dev.SetOffline(true)
	res = s.Act(ctx, Call{}, Action{Tool: "winapp", WinApp: []string{"status", "-a", "Smart Connect"}})
	if res.Error != ErrDeviceOffline && res.Status != StatusUncertain {
		t.Fatalf("offline: %+v", res)
	}
	if len(dev.got()) != 0 {
		t.Fatalf("a command ran while offline: %v", dev.got())
	}
}

// TestWinAppApprovalBinding: the approval digest and history args carry
// the whole command.
func TestWinAppApprovalBinding(t *testing.T) {
	a := Action{Tool: "winapp", WinApp: []string{"click", "Name", "-a", "Smart Connect"}}
	b := Action{Tool: "winapp", WinApp: []string{"click", "Name", "-a", "Smart Connect", "--right"}}
	same := Action{Tool: "winapp", WinApp: []string{"click", "Name", "-a", "Smart Connect"}}
	if a.digest() == b.digest() {
		t.Fatal("two different winapp ui commands share an approval digest")
	}
	if a.digest() != same.digest() {
		t.Fatal("the same winapp ui command has two approval digests")
	}
	got := a.args(Call{Intent: "Open Smart Connect"})
	if !strings.Contains(got, `"args":["click","Name","-a","Smart Connect"]`) ||
		!strings.Contains(got, `"intent":"Open Smart Connect"`) {
		t.Fatalf("history args: %s", got)
	}
}

// TestWinAppLaunchNeedsFullPath: a bare display name on Windows is refused
// before reaching the PC, while a full .exe path still launches as given.
func TestWinAppLaunchNeedsFullPath(t *testing.T) {
	g, dev := newWinAppGateway(t, winappTestPolicy(t))
	s, _ := connect(t, g, "Open Smart Connect")
	ctx := context.Background()

	res := s.Act(ctx, Call{}, Action{Tool: "launch", App: "SmartConnect"})
	if res.Error != ErrInvalidArgument || !strings.Contains(res.Message, "full path") {
		t.Fatalf("bare name: %+v", res)
	}
	dev.mu.Lock()
	got := append([]string(nil), dev.launch...)
	dev.mu.Unlock()
	if len(got) != 0 {
		t.Fatalf("bare name reached the PC: %v", got)
	}

	const exe = `C:\Program Files\Lenovo\Ready For Assistant\SmartConnect.exe`
	res = s.Act(ctx, Call{}, Action{Tool: "launch", App: exe})
	mustStatus(t, res, StatusSettled)
	dev.mu.Lock()
	got = append([]string(nil), dev.launch...)
	dev.mu.Unlock()
	if len(got) != 1 || got[0] != exe {
		t.Fatalf("launched %v, want %q", got, exe)
	}
}

// TestWinAppOutputTrimming: stdout over 64 KB is clipped on a character
// boundary and says so.
func TestWinAppOutputTrimming(t *testing.T) {
	if trimWinAppOutput("small") != "small" {
		t.Fatal("short output changed")
	}
	big := strings.Repeat("a", maxWinAppOutput+100)
	out := trimWinAppOutput(big)
	const suffix = "\n… (truncated)"
	if !strings.HasSuffix(out, suffix) || len(out) != maxWinAppOutput+len(suffix) {
		t.Fatalf("trim: len %d, suffix %q", len(out), out[len(out)-len(suffix):])
	}
	out = trimWinAppOutput(strings.Repeat("é", maxWinAppOutput))
	if !utf8.ValidString(out) {
		t.Fatal("trimmed output is not valid UTF-8")
	}
	if n := len(strings.TrimSuffix(out, suffix)); n > maxWinAppOutput {
		t.Fatalf("trimmed text is %d bytes, over %d", n, maxWinAppOutput)
	}
}
