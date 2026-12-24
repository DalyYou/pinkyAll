package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/agents"
	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

func TestShellWord(t *testing.T) {
	plain := "/Applications/Pinky.app/Contents/MacOS/Pinky"
	if got := shellWord(plain); got != plain {
		t.Errorf("shellWord(%q) = %q, want it as it is", plain, got)
	}
	cases := map[string]string{
		"/Users/me/My Apps/Pinky.app/Contents/MacOS/Pinky": `'/Users/me/My Apps/Pinky.app/Contents/MacOS/Pinky'`,
		"/tmp/it's/pinky": `'/tmp/it'\''s/pinky'`,
	}
	if runtime.GOOS == "windows" {
		cases = map[string]string{
			`C:\Users\Jane Doe\AppData\Local\Programs\Pinky\Pinky.exe`: `"C:\Users\Jane Doe\AppData\Local\Programs\Pinky\Pinky.exe"`,
		}
	}
	for in, want := range cases {
		if got := shellWord(in); got != want {
			t.Errorf("shellWord(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAgentCommand(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	cmd := agentCommand()
	if !strings.HasSuffix(cmd, " mcp") || !strings.Contains(cmd, filepath.Base(exe)) {
		t.Errorf("agentCommand() = %q, want this executable (%s) and mcp", cmd, exe)
	}
	if strings.Contains(agentProgram(), "pinky ") || agentProgram() == "pinky" {
		t.Errorf("agentProgram() = %q: a name on the PATH, which another program can take", agentProgram())
	}
}

func TestConnectAgents(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	ta.page, ta.set.sec = pageSettings, secAgents
	tt := mg.NewTester(ta.view, 1280, 820)
	claude := "claude mcp add --scope user pinky -- " + agentCommand()
	// Without a way to change agents' settings, the commands show under
	// their labels; copying them gives their text.
	for _, want := range []string{"Connect an agent", "Command to add Pinky to Claude Code", "Command that starts Pinky for an agent"} {
		if !hasText(tt, want) {
			t.Fatalf("Settings › Agents lacks %q: %q", want, tt.Texts())
		}
	}
	for label, want := range map[string]string{
		"Copy the command for Claude Code":  claude,
		"Copy the command for other agents": agentCommand(),
	} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if tt.Clipboard() != want {
			t.Errorf("%s copied %q, want %q", label, tt.Clipboard(), want)
		}
	}
}

// fakeSetup is the agents on a computer that is not this one.
type fakeSetup struct {
	mu      sync.Mutex
	list    []agents.Status
	calls   []string
	err     error
	restart agents.RestartKind
	opens   map[string]bool // agents whose Connect opens Pinky's extension in their app
	byHand  map[string]bool // agents whose Connect leaves Pinky's extension to drag into their app
}

// fakeBundle is where fakeSetup's Connect puts Pinky's extension.
const fakeBundle = "/data/agents/Pinky.mcpb"

func (f *fakeSetup) Find(context.Context) []agents.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]agents.Status(nil), f.list...)
}

func (f *fakeSetup) change(id string, state agents.State, what string) (agents.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, what+" "+id)
	if f.err != nil {
		return agents.Result{}, f.err
	}
	if what == "connect" && f.opens[id] {
		return agents.Result{Opened: fakeBundle}, nil
	}
	if what == "connect" && f.byHand[id] {
		return agents.Result{ByHand: fakeBundle}, nil
	}
	for i := range f.list {
		if f.list[i].ID == id {
			f.list[i].State, f.list[i].Why = state, agents.WhyNone
		}
	}
	return agents.Result{Backups: []string{"/backups/" + id}, Restart: f.restart}, nil
}

func (f *fakeSetup) Connect(_ context.Context, id string) (agents.Result, error) {
	return f.change(id, agents.Connected, "connect")
}

func (f *fakeSetup) Remove(_ context.Context, id string) (agents.Result, error) {
	return f.change(id, agents.NotConnected, "remove")
}

func (f *fakeSetup) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func someAgents() []agents.Status {
	return []agents.Status{
		{ID: "claude-code", Name: "Claude Code", Found: true, Settings: "/home/.claude.json", Restart: agents.RestartSession},
		{ID: "codex", Name: "Codex", Found: true, State: agents.Outdated, Why: agents.WhyMissing, Settings: "/home/.codex/config.toml"},
		{ID: "cursor", Name: "Cursor", Found: true, State: agents.Connected, Settings: "/home/.cursor/mcp.json"},
		{ID: "vscode", Name: "VS Code"},
		{ID: "gemini", Name: "Gemini CLI"},
	}
}

func setupApp(t *testing.T, s fakeapi.Scenario, list []agents.Status) (*testApp, *fakeSetup) {
	ta := newTestApp(t, s)
	f := &fakeSetup{list: list, restart: agents.RestartSession}
	ta.opt.AgentSetup = f
	ta.sync()
	return ta, f
}

// noAgents is a fake gateway that no agent has connected to yet.
type noAgents struct{ *fakeapi.API }

func (noAgents) Agents(context.Context) ([]gateway.AgentView, error) { return nil, nil }

// firstRun is setupApp on a gateway that no agent has connected to.
func firstRun(t *testing.T, s fakeapi.Scenario, list []agents.Status) (*testApp, *fakeSetup) {
	ta, f := setupApp(t, s, list)
	ta.app.api = noAgents{ta.api}
	return ta, f
}

func TestConnectAgentsFound(t *testing.T) {
	ta, f := setupApp(t, fakeapi.OnePhone, someAgents())
	ta.page, ta.set.sec = pageSettings, secAgents
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.setup.loaded && ta.agents.loaded })
	tt.Frame()
	for _, want := range []string{"Claude Code", "Not connected", "Codex", "Starts a Pinky that is no longer there", "Cursor", "Connected",
		"Not on this computer: VS Code and Gemini CLI.", "Add an agent by hand"} {
		if !hasText(tt, want) {
			t.Fatalf("lacks %q: %q", want, tt.Texts())
		}
	}
	if hasText(tt, "Command that starts Pinky for an agent") {
		t.Error("the commands show before Add an agent by hand")
	}
	// Connect: the setup connects it, and the row says what to do next.
	if err := tt.Click("Connect Claude Code"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the connection", func() bool { tt.Frame(); return hasText(tt, "Start a new Claude Code session") })
	if got := f.called(); len(got) != 1 || got[0] != "connect claude-code" {
		t.Errorf("calls %q", got)
	}
	if !hasText(tt, "Pinky kept a copy of the settings as they were.") {
		t.Errorf("no word of the copy: %q", tt.Texts())
	}
	var revealed string
	ta.reveal = func(p string) { revealed = p }
	if err := tt.Click("Show the copy of Claude Code's settings"); err != nil {
		t.Fatal(err)
	}
	if revealed != "/backups/claude-code" {
		t.Errorf("showed %q", revealed)
	}
	// Update sets an outdated entry right; Remove takes Pinky out.
	if err := tt.Click("Update Pinky in Codex"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the update", func() bool { tt.Frame(); return len(f.called()) == 2 })
	if err := tt.Click("Remove Pinky from Cursor"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the removal", func() bool { tt.Frame(); return hasText(tt, "Removed.") })
	if got := f.called(); strings.Join(got, ", ") != "connect claude-code, connect codex, remove cursor" {
		t.Errorf("calls %q", got)
	}
	// A failure says why.
	f.mu.Lock()
	f.err = errors.New("Pinky left /home/.cursor/mcp.json as it is: not valid JSON at byte 3")
	f.mu.Unlock()
	if err := tt.Click("Connect Cursor"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the failure", func() bool {
		tt.Frame()
		return hasText(tt, "That didn't work: Pinky left /home/.cursor/mcp.json as it is")
	})
	// The commands still show, on asking.
	if err := tt.Click("Add an agent by hand"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hasText(tt, "Command that starts Pinky for an agent") {
		t.Error("no commands")
	}
}

func TestConnectAgentsNoneFound(t *testing.T) {
	ta, _ := setupApp(t, fakeapi.OnePhone, []agents.Status{
		{ID: "claude-code", Name: "Claude Code"}, {ID: "claude-desktop", Name: "Claude Desktop"}, {ID: "codex", Name: "Codex"},
	})
	ta.page, ta.set.sec = pageSettings, secAgents
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.setup.loaded && ta.agents.loaded })
	tt.Frame()
	for _, want := range []string{"Pinky found no agent on this computer.", "Get Claude Code", "Get Claude Desktop", "Pinky also works with Codex."} {
		if !hasText(tt, want) {
			t.Fatalf("lacks %q: %q", want, tt.Texts())
		}
	}
	var opened string
	saved := openURL
	openURL = func(_ *mg.Context, u string, done func(error)) { opened = u; done(nil) }
	t.Cleanup(func() { openURL = saved })
	if err := tt.Click("Get Claude Code"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(opened, "https://claude.com/") {
		t.Errorf("opened %q", opened)
	}
}

// TestConnectAgentsInView: while no agent has connected, Settings › Agents
// says to connect one below, and Connect an agent comes right under that,
// before Ask Pinky, so that the way to connect one shows without scrolling
// in the default window and the smallest, in each language, whether Pinky
// found agents on this computer or not. Once one has connected, Ask Pinky
// comes first again.
func TestConnectAgentsInView(t *testing.T) {
	sizes := [][2]int{{1280, 820}, {960, 620}}
	for _, f := range []struct {
		what  string
		list  []agents.Status
		first func() string // the label of the first way to connect
	}{
		{"agents found", []agents.Status{{ID: "claude-code", Name: "Claude Code", Found: true}, {ID: "claude-desktop", Name: "Claude Desktop", Found: true}, {ID: "codex", Name: "Codex"}},
			func() string { return locales.ConnectConnectLabel("Claude Code") }},
		{"none found", []agents.Status{{ID: "claude-code", Name: "Claude Code"}, {ID: "claude-desktop", Name: "Claude Desktop"}, {ID: "codex", Name: "Codex"}},
			func() string { return locales.ConnectGet("Claude Code") }},
	} {
		ta, _ := firstRun(t, fakeapi.OnePhone, f.list)
		ta.app.opt.Pilot = newFakePilot()
		ta.page, ta.set.sec = pageSettings, secAgents
		for _, lang := range testLanguages() {
			inLanguage(t, lang)
			for _, size := range sizes {
				// The window, and one as wide that is tall enough to
				// show everything, to tell what a whole element measures.
				tt, tall := mg.NewTester(ta.view, size[0], size[1]), mg.NewTester(ta.view, size[0], 4000)
				tt.SetLocale(lang)
				tall.SetLocale(lang)
				ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.setup.loaded && ta.agents.loaded })
				tt.Frame()
				tall.Frame()
				what := fmt.Sprintf("%s, %s, %dx%d", f.what, lang, size[0], size[1])
				if !hasText(tt, locales.SettingsAgentsNone()) {
					t.Errorf("%s: no word that no agent has connected: %q", what, tt.Texts())
				}
				for _, s := range []string{locales.ConnectIntro(), f.first()} {
					if box, ok := wholeInView(tt, tall, s, float32(size[1])); !ok {
						t.Errorf("%s: %q %v does not show whole without scrolling", what, s, box)
					}
				}
				connect, _ := tall.Find(locales.ConnectIntro())
				if ask, ok := tall.Find(locales.SettingsAskIntro()); !ok || ask.Y < connect.Y {
					t.Errorf("%s: Connect an agent %v comes after Ask Pinky %v (%v)", what, connect, ask, ok)
				}
			}
		}
	}

	ta, _ := setupApp(t, fakeapi.OnePhone, someAgents())
	ta.app.opt.Pilot = newFakePilot()
	ta.page, ta.set.sec = pageSettings, secAgents
	tall := mg.NewTester(ta.view, 1280, 4000)
	ta.waitFor(t, "the agents", func() bool { tall.Frame(); return ta.setup.loaded && ta.agents.loaded && len(ta.agents.list) > 0 })
	tall.Frame()
	connect, okConnect := tall.Find(locales.ConnectIntro())
	ask, okAsk := tall.Find(locales.SettingsAskIntro())
	if !okConnect || !okAsk || connect.Y < ask.Y {
		t.Errorf("with an agent connected, Connect an agent %v (%v) comes before Ask Pinky %v (%v)", connect, okConnect, ask, okAsk)
	}
}

// wholeInView returns the box of the element labelled s in tt's window of
// height h, and whether it shows whole there without scrolling: in the
// window, and as big as in tall, the same view in a window tall enough to
// show everything.
func wholeInView(tt, tall *mg.Tester, s string, h float32) (mg.Rect, bool) {
	const eps = 0.5
	box, ok := tt.Find(s)
	full, okFull := tall.Find(s)
	return box, ok && okFull && full.H > 0 && box.W >= full.W-eps && box.H >= full.H-eps && box.Y+box.H <= h+eps
}

func TestAgentCard(t *testing.T) {
	one := []agents.Status{{ID: "claude-code", Name: "Claude Code", Found: true}, {ID: "codex", Name: "Codex"}}
	ta, f := firstRun(t, fakeapi.NoPhones, one)
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.setup.loaded && ta.agents.loaded })
	tt.Frame()
	if !hasText(tt, "Pinky found Claude Code on this computer.") {
		t.Fatalf("no card: %q", tt.Texts())
	}
	// One found: the card connects it.
	if err := tt.Click("Connect Claude Code"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the connection", func() bool { tt.Frame(); return !hasText(tt, "Pinky found Claude Code") })
	if got := f.called(); len(got) != 1 || got[0] != "connect claude-code" {
		t.Errorf("calls %q", got)
	}

	// Several found: Choose… opens Settings › Agents.
	ta, _ = firstRun(t, fakeapi.NoPhones, []agents.Status{
		{ID: "claude-code", Name: "Claude Code", Found: true}, {ID: "codex", Name: "Codex", Found: true}, {ID: "cursor", Name: "Cursor", Found: true},
	})
	tt = mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.setup.loaded && ta.agents.loaded })
	tt.Frame()
	if !hasText(tt, "Pinky found Claude Code, Codex and Cursor on this computer.") {
		t.Fatalf("no card: %q", tt.Texts())
	}
	if err := tt.Click("Choose…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ta.page != pageSettings || ta.set.sec != secAgents || hasText(tt, "Pinky found Claude Code, Codex") {
		t.Errorf("Choose… went to page %v, section %v", ta.page, ta.set.sec)
	}

	// None found: where to get one; Not now hides the card.
	ta, _ = firstRun(t, fakeapi.NoPhones, []agents.Status{{ID: "claude-code", Name: "Claude Code"}})
	tt = mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.setup.loaded && ta.agents.loaded })
	tt.Frame()
	if !hasText(tt, "Pinky lets an AI agent use your device.") {
		t.Fatalf("no card: %q", tt.Texts())
	}
	if err := tt.Click("Not now"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if hasText(tt, "Pinky lets an AI agent use your device.") {
		t.Error("Not now kept the card")
	}

	// An agent that can't start Pinky: Fix.
	ta, f = firstRun(t, fakeapi.NoPhones, []agents.Status{
		{ID: "claude-code", Name: "Claude Code", Found: true, State: agents.Outdated, Why: agents.WhyCoreutils},
	})
	tt = mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.setup.loaded && ta.agents.loaded })
	tt.Frame()
	if !hasText(tt, "Claude Code can't start Pinky") {
		t.Fatalf("no card: %q", tt.Texts())
	}
	if err := tt.Click("Fix Pinky in Claude Code"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the fix", func() bool { tt.Frame(); return !hasText(tt, "can't start Pinky") })
	if got := f.called(); len(got) != 1 || got[0] != "connect claude-code" {
		t.Errorf("calls %q", got)
	}
}

func TestAgentCardWaitsForAnAgent(t *testing.T) {
	// An agent that ran a task can reach Pinky: no card.
	ta, _ := setupApp(t, fakeapi.OnePhone, []agents.Status{{ID: "claude-code", Name: "Claude Code", Found: true}})
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "a task", func() bool { tt.Frame(); return ta.setup.loaded && len(ta.tasks) > 0 })
	tt.Frame()
	if hasText(tt, "Pinky found Claude Code") {
		t.Error("a card while an agent works")
	}
}

func TestTasksSayNoAgent(t *testing.T) {
	ta, _ := firstRun(t, fakeapi.Companion, []agents.Status{{ID: "codex", Name: "Codex"}})
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.setup.loaded && ta.agents.loaded })
	tt.Frame()
	if len(ta.tasks) > 0 {
		t.Skip("the scenario runs a task")
	}
	if !hasText(tt, "No agent is connected to Pinky yet.") {
		t.Fatalf("lacks the hint: %q", tt.Texts())
	}
}

// TestAgentSetupScreenshots draws Settings › Agents › Connect an agent,
// before and after an agent has connected, and the sidebar's card, in each
// of the client's languages, into $PINKY_SCREENSHOTS, to look for text
// that is cut or overflows.
func TestAgentSetupScreenshots(t *testing.T) {
	dir := os.Getenv("PINKY_SCREENSHOTS")
	if dir == "" {
		t.Skip("set PINKY_SCREENSHOTS to a folder to write the screenshots")
	}
	loaded := func(ta *testApp) {
		tt := mg.NewTester(ta.view, 1280, 820)
		ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.setup.loaded && ta.agents.loaded })
	}
	saveAt := func(ta *testApp, name string, w, h int) {
		tt := mg.NewTester(ta.view, w, h)
		tt.Frame()
		tt.Frame()
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	save := func(ta *testApp, name string) { saveAt(ta, name, 1280, 820) }
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		// Settings › Agents before an agent has connected, with Ask
		// Pinky, in the default window and the smallest.
		ta, _ := firstRun(t, fakeapi.NoPhones, []agents.Status{{ID: "claude-code", Name: "Claude Code", Found: true},
			{ID: "claude-desktop", Name: "Claude Desktop", Found: true}, {ID: "codex", Name: "Codex"}})
		ta.app.opt.Pilot = newFakePilot()
		ta.page, ta.set.sec = pageSettings, secAgents
		loaded(ta)
		save(ta, "agents-first-"+lang)
		saveAt(ta, "agents-first-small-"+lang, 960, 620)

		list := someAgents()
		list = append(list[:3:3], agents.Status{ID: "windsurf", Name: "Windsurf", Found: true,
			Problem: "Pinky can't read ~/.codeium/windsurf/mcp_config.json: not valid JSON at byte 12: expected a colon"}, list[3], list[4])
		ta, _ = setupApp(t, fakeapi.OnePhone, list)
		ta.page, ta.set.sec = pageSettings, secAgents
		loaded(ta)
		ta.changeAgent("claude-code", false)
		ta.waitFor(t, "the connection", func() bool { return len(ta.setup.done) == 1 })
		ta.setup.list[2].State = agents.Connected
		save(ta, "agents-settings-"+lang)
		ta.setup.byHand = true
		save(ta, "agents-settings-by-hand-"+lang)

		// Claude Desktop, whose extension Windows would not open in it: in
		// Settings › Agents, and on the card.
		desktop := []agents.Status{{ID: "claude-desktop", Name: "Claude Desktop", Found: true, Opens: true}}
		for name, start := range map[string]func(*testing.T, fakeapi.Scenario, []agents.Status) (*testApp, *fakeSetup){
			"agents-settings-drag-": setupApp, "agents-card-drag-": firstRun,
		} {
			ta, f := start(t, fakeapi.NoPhones, desktop)
			f.byHand = map[string]bool{"claude-desktop": true}
			if name == "agents-settings-drag-" {
				ta.page, ta.set.sec = pageSettings, secAgents
			}
			loaded(ta)
			ta.changeAgent("claude-desktop", false)
			ta.waitFor(t, "the extension", func() bool { return len(ta.setup.done) == 1 })
			save(ta, name+lang)
		}

		ta, _ = setupApp(t, fakeapi.OnePhone, []agents.Status{{ID: "claude-code", Name: "Claude Code"}, {ID: "claude-desktop", Name: "Claude Desktop"},
			{ID: "codex", Name: "Codex"}, {ID: "cursor", Name: "Cursor"}, {ID: "vscode", Name: "VS Code"}})
		ta.page, ta.set.sec = pageSettings, secAgents
		loaded(ta)
		save(ta, "agents-none-"+lang)

		for name, list := range map[string][]agents.Status{
			"one":    {{ID: "claude-code", Name: "Claude Code", Found: true}},
			"many":   {{ID: "claude-code", Name: "Claude Code", Found: true}, {ID: "codex", Name: "Codex", Found: true}, {ID: "cursor", Name: "Cursor", Found: true}},
			"none":   {{ID: "claude-code", Name: "Claude Code"}},
			"broken": {{ID: "claude-code", Name: "Claude Code", Found: true, State: agents.Outdated, Why: agents.WhyMissing}},
		} {
			ta, _ := firstRun(t, fakeapi.NoPhones, list)
			loaded(ta)
			save(ta, "agents-card-"+name+"-"+lang)
		}
	}
}

func TestConnectClaudeDesktop(t *testing.T) {
	ta, f := setupApp(t, fakeapi.OnePhone, []agents.Status{{ID: "claude-desktop", Name: "Claude Desktop", Found: true}})
	f.opens = map[string]bool{"claude-desktop": true}
	ta.page, ta.set.sec = pageSettings, secAgents
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.setup.loaded })
	if err := tt.Click("Connect Claude Desktop"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the extension", func() bool {
		tt.Frame()
		return hasText(tt, "Pinky's extension is open in Claude Desktop: click Install there.")
	})
	// Installed there: connected, and only Claude Desktop removes it.
	f.mu.Lock()
	f.list[0].State, f.list[0].Extension = agents.Connected, true
	f.mu.Unlock()
	ta.setup.lastLoad = time.Time{}
	ta.waitFor(t, "the installed extension", func() bool {
		tt.Frame()
		return hasText(tt, "Connected as an extension. Remove it in Claude Desktop's Settings › Extensions.")
	})
	if _, ok := tt.Find("Remove Pinky from Claude Desktop"); ok {
		t.Error("a Remove button for the extension")
	}
	if hasText(tt, "click Install there") {
		t.Error("still says to install it")
	}
}

// TestConnectClaudeDesktopByHand: on Windows, when Windows doesn't open
// Pinky's extension with Claude Desktop (as with its Microsoft Store
// version), Connect shows the file in File Explorer and says to drag it
// into Claude Desktop, never that it opened, until Claude Desktop has it.
func TestConnectClaudeDesktopByHand(t *testing.T) {
	ta, f := setupApp(t, fakeapi.OnePhone, []agents.Status{{ID: "claude-desktop", Name: "Claude Desktop", Found: true, Opens: true}})
	f.byHand = map[string]bool{"claude-desktop": true}
	var revealed []string
	ta.reveal = func(p string) { revealed = append(revealed, p) }
	ta.page, ta.set.sec = pageSettings, secAgents
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.setup.loaded })
	if err := tt.Click("Connect Claude Desktop"); err != nil {
		t.Fatal(err)
	}
	// Without frames, which show the toasts and let go of them.
	ta.waitFor(t, "the connection", func() bool { _, ok := ta.setup.done["claude-desktop"]; return ok })
	if !slices.Equal(revealed, []string{fakeBundle}) {
		t.Errorf("showed %q, want the extension", revealed)
	}
	if !slices.Contains(ta.toasts, locales.ConnectToastByHand("Claude Desktop")) ||
		slices.Contains(ta.toasts, locales.ConnectToastOpened("Claude Desktop")) {
		t.Errorf("toasts %q", ta.toasts)
	}
	tt.Frame()
	line := locales.ConnectDoneByHand("Claude Desktop", "Pinky.mcpb")
	if !hasText(tt, line) || hasText(tt, "click Install there") {
		t.Fatalf("lacks the line, or says the extension opened: %q", tt.Texts())
	}
	// The link shows it again.
	if err := tt.Click("Show Pinky.mcpb"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(revealed, []string{fakeBundle, fakeBundle}) {
		t.Errorf("showed %q", revealed)
	}
	// Installed there: the line and the link go, as for one that opened.
	f.mu.Lock()
	f.list[0].State, f.list[0].Extension = agents.Connected, true
	f.mu.Unlock()
	ta.setup.lastLoad = time.Time{}
	ta.waitFor(t, "the installed extension", func() bool {
		tt.Frame()
		return hasText(tt, "Connected as an extension. Remove it in Claude Desktop's Settings › Extensions.")
	})
	if hasText(tt, line) {
		t.Error("still says to drag it")
	}
	if _, ok := tt.Find("Show Pinky.mcpb"); ok {
		t.Error("still a link to the extension")
	}
}

// TestAgentCardByHand: the sidebar's card for the one agent found says the
// same, with the link, until Claude Desktop has Pinky's extension.
func TestAgentCardByHand(t *testing.T) {
	ta, f := firstRun(t, fakeapi.NoPhones, []agents.Status{{ID: "claude-desktop", Name: "Claude Desktop", Found: true, Opens: true}})
	f.byHand = map[string]bool{"claude-desktop": true}
	var revealed []string
	ta.reveal = func(p string) { revealed = append(revealed, p) }
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.setup.loaded && ta.agents.loaded })
	tt.Frame()
	if err := tt.Click("Connect Claude Desktop"); err != nil {
		t.Fatal(err)
	}
	line := locales.ConnectDoneByHand("Claude Desktop", "Pinky.mcpb")
	ta.waitFor(t, "the line", func() bool { tt.Frame(); return hasText(tt, line) })
	if hasText(tt, "click Install there") {
		t.Error("says the extension opened")
	}
	if err := tt.Click("Show Pinky.mcpb"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(revealed, []string{fakeBundle, fakeBundle}) {
		t.Errorf("showed %q", revealed)
	}
	// Installed there: an agent can reach Pinky, and the card goes.
	f.mu.Lock()
	f.list[0].State, f.list[0].Extension = agents.Connected, true
	f.mu.Unlock()
	ta.setup.lastLoad = time.Time{}
	ta.waitFor(t, "the installed extension", func() bool { tt.Frame(); return !hasText(tt, line) })
	if _, ok := tt.Find("Show Pinky.mcpb"); ok {
		t.Error("still a link to the extension")
	}
}
