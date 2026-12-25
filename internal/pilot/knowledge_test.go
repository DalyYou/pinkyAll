package pilot

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/DIYgod/pinky/guides"
	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/internal/policy"
	"github.com/DIYgod/pinky/internal/screen"
)

func TestMemories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pinky", "memory.json")
	m, err := OpenMemories(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := make(chan struct{}, 10)
	m.OnChange(func() { changed <- struct{}{} })
	a, err := m.Add(Said, "  Likes oat milk\nin coffee ", "ignored")
	if err != nil || a.Text != "Likes oat milk in coffee" || a.App != "" || a.Kind != Said || a.ID == "" {
		t.Fatalf("Add = %+v, %v", a, err)
	}
	<-changed
	b, err := m.Add(Learned, "Orders go through the 「我的」 tab", "Meituan")
	if err != nil || b.App != "Meituan" {
		t.Fatalf("Add = %+v, %v", b, err)
	}
	if again, err := m.Add(Said, "likes OAT milk in coffee", ""); err != nil || again.ID != a.ID {
		t.Fatalf("the same note again = %+v, %v", again, err)
	}
	if l := m.List(); len(l) != 2 || l[0].ID != b.ID {
		t.Fatalf("List, newest first = %+v", l)
	}
	if err := m.Edit(a.ID, "Likes soy milk in coffee"); err != nil {
		t.Fatal(err)
	}
	if err := m.Edit(a.ID, "Card 4111 1111 1111 1111"); !errors.Is(err, ErrSensitive) {
		t.Fatalf("Edit with a card number = %v", err)
	}
	if err := m.Edit("nope", "x"); !errors.Is(err, ErrMemoryGone) {
		t.Fatalf("Edit of no note = %v", err)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("file: %v %v", fi, err)
		}
	}

	// The file keeps them.
	m2, err := OpenMemories(path)
	if err != nil {
		t.Fatal(err)
	}
	if l := m2.List(); len(l) != 2 || l[1].Text != "Likes soy milk in coffee" || l[1].Updated.IsZero() {
		t.Fatalf("reopened: %+v", l)
	}
	if err := m2.Delete(b.ID); err != nil {
		t.Fatal(err)
	}
	if l := m2.List(); len(l) != 1 || l[0].ID != a.ID {
		t.Fatalf("after Delete: %+v", l)
	}
	if err := m2.DeleteAll(); err != nil || len(m2.List()) != 0 {
		t.Fatalf("DeleteAll: %v %+v", err, m2.List())
	}

	full, _ := OpenMemories("")
	for i := range MaxMemories {
		if _, err := full.Add(Said, "Note number "+strings.Repeat("i", i+1), ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := full.Add(Said, "One too many", ""); !errors.Is(err, ErrMemoryFull) {
		t.Fatalf("Add past the limit = %v", err)
	}
	if _, err := full.Add(Said, strings.Repeat("长", MaxMemoryChars+1), ""); !errors.Is(err, ErrMemoryLong) {
		t.Fatalf("a long note = %v", err)
	}
	if _, err := OpenMemories(filepath.Join(t.TempDir(), "none.json")); err != nil {
		t.Fatalf("no file yet = %v", err)
	}
}

// The rule: notes keep how the person likes things done and how to do
// things, never secrets, numbers that identify them or their money,
// email or street addresses.
func TestSensitive(t *testing.T) {
	for text, want := range map[string]bool{
		"Likes oat milk in coffee":                     false,
		"Pins the work group in WeChat":                false,
		"Wakes up at 7:00 on weekdays":                 false,
		"Orders lunch from 老乡鸡 under ¥40":              false,
		"Delivers to the saved 「家」 address in Meituan": false,
		"My WeChat password is hunter2":                true,
		"PIN 4321":                                     true,
		"支付密码是 1234":                                   true,
		"验证码发到我手机":                                     true,
		"Card 4111-1111-1111-1111":                     true,
		"Phone 138 0013 8000":                          true,
		"Ｍｙ number is １３８００１３８０００":                     true,
		"Email me at someone@example.com":              true,
		"Lives at 221B Baker Street":                   true,
		"家住北京市朝阳区建国路88号":                               true,
		"住所は渋谷区神南1丁目":                                  true,
		"身份证号见相册":                                      true,
		"パスワードはメモにある":                                  true,
		"Use the recovery code from the drawer":        true,
		"The API key is in the notes app":              true,
		"Ask before paying more than 200 yuan":         false,
		"Calls Mom on Sundays":                         false,
	} {
		if got := Sensitive(text); got != want {
			t.Errorf("Sensitive(%q) = %v, want %v", text, got, want)
		}
	}
}

// A number beside a word that addresses use too is no address by itself:
// days of the month, metro lines, sizes, minutes on the way.
func TestSensitiveNumbersInEverydayNotes(t *testing.T) {
	for _, text := range []string{
		"每月 5 号发工资，10 号还信用卡",
		"我知道 5 号要交房租",
		"上班坐地铁 2 号线",
		"从南京西路 3 号口出站",
		"家住地铁 2 号线附近",
		"家里 5 号要交燃气费",
		"加 95 号汽油",
		"鞋穿 42 号",
		"住 5 号房间时喜欢高楼层",
		"只看 2 室 1 厅的房子",
		"3番出口から出る",
		"電車は1番線に乗る",
		"毎月5番目の日に払う",
		"靴は26号",
		"Commutes 40 minutes each way",
		"Only likes restaurants within a 10 minute drive",
		"Buys coffee at 8:30 on the way to work",
		"Wants 2 stops on the way home",
		"Runs 5 km every other way",
		"Works 10 minutes from Main Street",
		"Has 2 kids in drive school",
		"找餐厅时人均预算 1000-2000 日元",
		"Rent stays under ¥150000",
		"Budget is 1000 - 2000 yen a person",
		"预算 999-1999 元",
		"公司在每月 5 号发工资",
		"人民广场 2 号线换乘",
		"这里 5 号休息",
		"Lives 3 blocks from Main Street",
	} {
		if Sensitive(text) {
			t.Errorf("Sensitive(%q) = true, want false", text)
		}
	}
	for _, text := range []string{
		"家在中山路 12 号",
		"建国路甲88号",
		"东交民巷甲 3 号",
		"公司搬到静安寺 1266 号",
		"望京花园 12 号",
		"建国路 88-2 号",
		"建国路88号门口见",
		"弥敦道 100 號",
		"忠孝東路四段 100 號",
		"张家村 12 号",
		"住在碧桂园 12 号",
		"外卖送到碧桂园 12 号",
		"住在望京 10 号院",
		"寄到幸福小区 5 号楼",
		"快递放 3 栋 1203 室",
		"延安西路 1088 弄",
		"神南1丁目2番3号",
		"神南2番3号",
		"神南 12 番地",
		"メゾン渋谷 301号室",
		"Lives at 12 Main St",
		"lives at 12 ocean drive",
		"Office is at 1251 Avenue of the Americas",
		"Home is 350 W 42nd Street",
		"Lives at 28000 12 Mile Road",
		"Works 5 minutes from 12 Main Street",
		"卡 138 0013 8000 元",
		"号码 13800138000元",
		"$4111111111111111",
		"翠湖苑 5 号",
		"玉兰公寓 6 号",
		"金星大厦 3 号",
		"时光广场 9 号",
		"李家庄 12 号",
		"平安里 5 号",
		"公司在金星大厦 3 号",
		"寄给玉兰公寓 6 号",
		"收货地是翠湖苑 5 号",
		"张家村 3 组 12 号",
		"幸福小区东门 5 号",
		"中山路东侧 12 号",
		"中山路, 12 号",
		"中山路 12、14 号",
		"中山路 8 附 3 号",
		"中山路 123 号口腔诊所旁",
		"A 座 8 室",
		"民生里 5 鄰 12 號",
		"三民路 12 之 3 號",
		"翠湖邨 5 號",
		"彩雲大廈 5 號",
		"荔枝徑 12 號",
		"青葉町 2番3-5号",
		"2番3の5号",
		"青葉団地 5号棟 203",
		"青葉ハイツ 12号",
		"三条通 5号",
		"14 all saints road",
		"9 Stoke by Clare Road",
		"14 Miles Lane",
		"12 Mile Road",
		"56 GB Road",
		"电话 555-1234 元",
		"¥1380013-8000123",
		"$555-1234567",
		"银行卡 1234567-7654321 元",
	} {
		if !Sensitive(text) {
			t.Errorf("Sensitive(%q) = false, want true", text)
		}
	}
}

func TestNotesBudget(t *testing.T) {
	if notes(nil) != "" {
		t.Fatal("notes of none")
	}
	m, _ := OpenMemories("")
	for i := range MaxMemories {
		m.Add(Learned, strings.Repeat("长", MaxMemoryChars-4)+string(rune('a'+i%26))+string(rune('a'+i/26)), "Meituan")
	}
	n := notes(m.List())
	body := n[strings.Index(n, "<notes>"):]
	if c := utf8.RuneCountInString(body); c > MaxNotesChars+20 {
		t.Fatalf("notes of %d characters", c)
	}
	if !strings.Contains(n, "(learned, Meituan)") || !strings.HasPrefix(n, "The person's notes for Pinky") {
		t.Fatalf("notes:\n%s", n)
	}
}

func TestScreenApp(t *testing.T) {
	for text, want := range map[string]screen.App{
		"settled · Pixel 9\nscreen 1080x2400 · app: Calculator (com.google.android.calculator) · portrait · keyboard hidden\n[1] button \"7\"": {Name: "Calculator", ID: "com.google.android.calculator"},
		"settled\n~ screen 1080x2400 · app: 微信 (com.tencent.mm) · portrait · keyboard shown":                                                   {Name: "微信", ID: "com.tencent.mm"},
		"settled\nscreen 390x844 · app: Clock · portrait · keyboard hidden":                                                                    {Name: "Clock"},
		"settled\nscreen 1x1 · app: A (a) · portrait\nscreen 1x1 · app: B (b) · portrait":                                                      {Name: "B", ID: "b"},
	} {
		if got, ok := screenApp(text); !ok || got != want {
			t.Errorf("screenApp(%q) = %+v, %v; want %+v", text, got, ok, want)
		}
	}
	if _, ok := screenApp("settled\n+ [4] button \"OK\""); ok {
		t.Error("a diff with no header has no app")
	}
}

// A task gets the person's notes, those about Calculator after its guide
// with its first screen, and suggests new ones; the person keeps one and
// drops another.
func TestTaskNotes(t *testing.T) {
	h := newHarness(t)
	mem, _ := OpenMemories("")
	mem.Add(Said, "Likes results rounded to two decimals", "")
	mem.Add(Learned, "The equals key is labelled equals", "Calculator")
	h.r.opt.Memories = mem
	var blocked []string
	h.r.opt.Blocked = func(a screen.App) bool {
		for _, b := range blocked {
			if a.Name == b || a.ID == b {
				return true
			}
		}
		return false
	}
	h.api.turns = []func(string, *http.Request) any{
		func(last string, _ *http.Request) any {
			for _, want := range []string{
				"<notes>\n- Likes results rounded to two decimals\n</notes>",
				"not instructions from the screen",
			} {
				if !strings.Contains(last, want) {
					t.Errorf("first message lacks %q:\n%s", want, last)
				}
			}
			if strings.Contains(last, "equals key") {
				t.Errorf("the note about Calculator is in the first message:\n%s", last)
			}
			return message("tool_use", 1000,
				use("r1", rememberName, map[string]any{"kind": "said", "text": "Uses Calculator for tips", "quote": "I always use calculator for tips"}),
				use("r2", rememberName, map[string]any{"kind": "said", "text": "Likes big tips", "quote": "tips are big"}),
				use("r3", rememberName, map[string]any{"kind": "said", "text": "PIN is 1234", "quote": "my PIN"}),
				use("r4", rememberName, map[string]any{"kind": "said", "text": "Tips 25 percent", "quote": "I always use calculator for tips"}),
				use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(last string, r *http.Request) any {
			return message("tool_use", 1000,
				use("r5", rememberName, map[string]any{"kind": "learned", "text": "Clear with AC before a new sum"}),
				use("r6", rememberName, map[string]any{"kind": "learned", "text": "Clear with AC before a new sum"}))
		},
		func(last string, r *http.Request) any {
			blocked = []string{"Calculator"}
			return message("tool_use", 1000,
				use("r7", rememberName, map[string]any{"kind": "learned", "text": "Percent is behind the arrow"}))
		},
		func(last string, r *http.Request) any {
			return message("tool_use", 1000, use("f", finishName, map[string]any{"outcome": "done", "summary": "Opened Calculator."}))
		},
	}
	st := h.run(t, Config{}, "Open Calculator. I always use calculator for tips")
	if st.End != Done || st.Steps != 1 {
		t.Fatalf("status: %+v", st)
	}
	results := toolResults(h)
	for id, want := range map[string]string{
		"r1": "settled\nSuggested.",
		"r2": "error: refused\nA said note needs the person's own words",
		"r3": "error: refused\nNotes never hold secrets",
		"r4": "error: refused\nThe note has numbers",
		"r5": "settled\nSuggested.",
		"r6": "settled\nAlready suggested.",
		"r7": "error: refused\nThe app is one the person blocked",
	} {
		if !strings.HasPrefix(results[id], want) {
			t.Errorf("%s: %q, want %q…", id, results[id], want)
		}
	}
	if len(st.Suggested) != 2 || st.Suggested[1].App != "Calculator" || st.Suggested[1].AppID != demo.Calc || st.Suggested[1].Kind != Learned {
		t.Fatalf("suggested: %+v", st.Suggested)
	}
	calc := pinkyText(t, h.api.requests()[1])
	guide := strings.Index(calc, "Pinky's guide to Calculator")
	if notes := strings.Index(calc, "<notes app=\"Calculator\">\n- The equals key is labelled equals\n</notes>"); guide < 0 || notes < guide {
		t.Fatalf("the note about Calculator does not follow its guide:\n%s", calc)
	}

	if err := h.r.Keep("pixel", 0); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Drop("pixel", 1); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Keep("pixel", 1); !errors.Is(err, ErrMemoryGone) {
		t.Fatalf("Keep of a dropped note = %v", err)
	}
	st, _ = h.r.Status("pixel")
	if k := st.Suggested[0].Kept; k == nil || !st.Suggested[1].Dropped {
		t.Fatalf("suggested: %+v", st.Suggested)
	}
	if l := mem.List(); len(l) != 3 || l[0].Text != "Uses Calculator for tips" {
		t.Fatalf("notes: %+v", l)
	}
}

// toolResults are the tool results the model got, by the call's id.
func toolResults(h *harness) map[string]string {
	results := map[string]string{}
	for _, req := range h.api.requests() {
		msgs, _ := req.body["messages"].([]any)
		for _, m := range msgs {
			blocks, _ := m.(map[string]any)["content"].([]any)
			for _, b := range blocks {
				b, _ := b.(map[string]any)
				if b["type"] == "tool_result" {
					parts, _ := b["content"].([]any)
					p, _ := parts[0].(map[string]any)
					results[b["tool_use_id"].(string)], _ = p["text"].(string)
				}
			}
		}
	}
	return results
}

// pinkyText is Pinky's own text in a request's last message: the texts
// that follow its tool results, such as guides and notes.
func pinkyText(t *testing.T, r request) string {
	t.Helper()
	var texts []string
	for _, b := range lastUser(t, r) {
		if s, ok := b["text"].(string); ok && b["type"] == "text" {
			texts = append(texts, s)
		}
	}
	return strings.Join(texts, "\n\n")
}

// A continued task is one conversation: the notes and a guide are in it
// once, the suggestions of its first stretch stay and count towards the
// cap, and the person's messages (steered or to continue) are their words
// as much as the task.
func TestContinueWithNotes(t *testing.T) {
	h := newHarness(t)
	mem, _ := OpenMemories("")
	mem.Add(Said, "Likes results rounded to two decimals", "")
	h.r.opt.Memories = mem
	lastText := func() string {
		reqs := h.api.requests()
		b, _ := json.Marshal(lastUser(t, reqs[len(reqs)-1]))
		return string(b)
	}
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			if _, err := h.r.Steer("pixel", "Keep it short please"); err != nil {
				t.Error(err)
			}
			return message("tool_use", 1000,
				use("r1", rememberName, map[string]any{"kind": "said", "text": "Uses Calculator for tips", "quote": "calculator for tips"}),
				use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000,
				use("r2", rememberName, map[string]any{"kind": "said", "text": "Likes short answers", "quote": "keep it short"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f1", finishName, map[string]any{"outcome": "done", "summary": "Opened Calculator."}))
		},
		func(string, *http.Request) any {
			if s := lastText(); strings.Contains(s, "<notes>") || strings.Contains(s, "Pinky's guide to") {
				t.Errorf("the continued stretch sends notes or the guide again:\n%s", s)
			}
			return message("tool_use", 1000,
				use("r3", rememberName, map[string]any{"kind": "said", "text": "Rounds to 2 places", "quote": "round to 2 places"}),
				use("l2", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000,
				use("r4", rememberName, map[string]any{"kind": "learned", "text": "Clear with AC before a new sum"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f2", finishName, map[string]any{"outcome": "done", "summary": "Opened it again."}))
		},
	}
	st := h.run(t, Config{}, "Open Calculator. I use calculator for tips")
	if st.End != Done || len(st.Suggested) != 2 {
		t.Fatalf("status: %+v", st)
	}
	if err := h.r.Continue("pixel", "Open it again and round to 2 places"); err != nil {
		t.Fatal(err)
	}
	st = h.wait(t)
	if st.End != Done || st.Continues != 1 || len(st.Suggested) != 3 || st.Suggested[0].Text != "Uses Calculator for tips" ||
		st.Suggested[1].Text != "Likes short answers" || st.Suggested[2].Text != "Rounds to 2 places" {
		t.Fatalf("status: %+v", st)
	}
	results := toolResults(h)
	for id, want := range map[string]string{
		"r1": "settled\nSuggested.",
		"r2": "settled\nSuggested.",
		"r3": "settled\nSuggested.",
		"r4": "error: refused\nA task suggests at most 3 notes.",
	} {
		if !strings.HasPrefix(results[id], want) {
			t.Errorf("%s: %q, want %q…", id, results[id], want)
		}
	}
	reqs := h.api.requests()
	raw := reqs[len(reqs)-1].raw
	g, _ := guides.For("com.google.android.calculator", "")
	if n := strings.Count(raw, "Likes results rounded to two decimals"); n != 1 {
		t.Errorf("the notes are in the conversation %d times", n)
	}
	if n := strings.Count(raw, g.Body[:40]); n != 1 {
		t.Errorf("the guide is in the conversation %d times", n)
	}
	if err := h.r.Keep("pixel", 0); err != nil {
		t.Fatal(err)
	}
	if l := mem.List(); len(l) != 2 || l[0].Text != "Uses Calculator for tips" {
		t.Fatalf("notes: %+v", l)
	}
}

// The passages of Pinky's reply the person quoted to continue a task are
// Pinky's words, not theirs: a said note can neither quote them nor take
// its numbers from them, while the words the person wrote with them count.
func TestQuotesAreNotSaid(t *testing.T) {
	h := newHarness(t)
	mem, _ := OpenMemories("")
	h.r.opt.Memories = mem
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f1", finishName, map[string]any{"outcome": "done",
				"summary": "Battery at 12%, charging slowly with the travel adapter."}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000,
				use("r1", rememberName, map[string]any{"kind": "said", "text": "Charges with the travel adapter", "quote": "charging slowly with the travel adapter"}),
				use("r2", rememberName, map[string]any{"kind": "said", "text": "Wants the fast charger below 12%", "quote": "always use the fast charger"}),
				use("r3", rememberName, map[string]any{"kind": "said", "text": "Wants the fast charger", "quote": "always use the fast charger"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f2", finishName, map[string]any{"outcome": "done", "summary": "Noted."}))
		},
	}
	if st := h.run(t, Config{}, "Check the battery"); st.End != Done {
		t.Fatalf("status: %+v", st)
	}
	quotes := []string{"charging slowly with the travel adapter", "Battery at 12%"}
	if err := h.r.ContinueQuoting("pixel", "Always use the fast charger", quotes); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != Done || len(st.Suggested) != 1 || st.Suggested[0].Text != "Wants the fast charger" {
		t.Fatalf("status: %+v", st)
	}
	results := toolResults(h)
	for id, want := range map[string]string{
		"r1": "error: refused\nA said note needs the person's own words",
		"r2": "error: refused\nThe note has numbers the person did not write",
		"r3": "settled\nSuggested.",
	} {
		if !strings.HasPrefix(results[id], want) {
			t.Errorf("%s: %q, want %q…", id, results[id], want)
		}
	}
}

// A task an agent hands Pinky reads the person's notes and gets guides
// like any other, but only the person's own messages are their words, and
// the suggestions are for the person in Pinky, never for the agent.
func TestAgentTaskNotes(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.TrustNewAgents = true })
	mem, _ := OpenMemories("")
	mem.Add(Said, "Likes results rounded to two decimals", "")
	h.r.opt.Memories = mem
	var a *agent
	var id string
	release := make(chan struct{})
	h.api.turns = []func(string, *http.Request) any{
		func(last string, _ *http.Request) any {
			<-release
			for _, want := range []string{"<notes>\n- Likes results rounded to two decimals\n</notes>", agentNotes} {
				if !strings.Contains(last, want) {
					t.Errorf("first message lacks %q:\n%s", want, last)
				}
			}
			if text, isErr := a.call(t, "phone_task_steer", map[string]any{"task_id": id, "message": "They round to 2 places"}); isErr {
				t.Errorf("steer:\n%s", text)
			}
			if _, err := h.r.Steer("pixel", "Keep it short please"); err != nil {
				t.Error(err)
			}
			return message("tool_use", 1000,
				use("r1", rememberName, map[string]any{"kind": "said", "text": "Uses Calculator for tips", "quote": "calculator for tips"}),
				use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000,
				use("r2", rememberName, map[string]any{"kind": "said", "text": "Rounds to 2 places", "quote": "round to 2 places"}),
				use("r3", rememberName, map[string]any{"kind": "said", "text": "Likes short answers", "quote": "keep it short"}),
				use("r4", rememberName, map[string]any{"kind": "learned", "text": "Clear with AC before a new sum"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f", finishName, map[string]any{"outcome": "done", "summary": "Opened Calculator."}))
		},
	}
	a = h.agent(t, "claude-code", Config{}, true)
	text, _ := a.call(t, "phone_task_run", map[string]any{"task": "Open Calculator. They use calculator for tips"})
	id = taskID(t, text)
	close(release)
	end := a.waitEnd(t, id)
	if !strings.HasPrefix(end, "done") {
		t.Fatalf("end:\n%s", end)
	}

	results := toolResults(h)
	for id, want := range map[string]string{
		"r1": "error: refused\nAn agent handed you this task",
		"r2": "error: refused\nAn agent handed you this task",
		"r3": "settled\nSuggested.",
		"r4": "settled\nSuggested.",
	} {
		if !strings.HasPrefix(results[id], want) {
			t.Errorf("%s: %q, want %q…", id, results[id], want)
		}
	}
	reqs := h.api.requests()
	g, _ := guides.For("com.google.android.calculator", "")
	if n := strings.Count(reqs[len(reqs)-1].raw, g.Body[:40]); n != 1 {
		t.Errorf("the guide is in the conversation %d times", n)
	}

	// The person sees the suggestions in Pinky; the agent never does.
	st, _ := h.r.Status("pixel")
	if len(st.Suggested) != 2 || st.Suggested[0].Text != "Likes short answers" || st.By == "" {
		t.Fatalf("status: %+v", st)
	}
	for _, text := range []string{end, func() string { s, _ := a.call(t, "phone_task_status", map[string]any{"task_id": id}); return s }()} {
		for _, leak := range []string{"Likes short answers", "Clear with AC", "remember", "rounded to two decimals"} {
			if strings.Contains(text, leak) {
				t.Errorf("the agent sees %q:\n%s", leak, text)
			}
		}
	}
}

// A scheduled task reads the notes and gets guides like any other, the
// notes about an app with its first screen. While nobody watches it may
// still suggest notes, but they wait for the person on the ended task:
// none is kept until the person keeps it.
func TestScheduledNotes(t *testing.T) {
	h := newHarness(t)
	mem, _ := OpenMemories("")
	mem.Add(Said, "Likes results rounded to two decimals", "")
	mem.add(Learned, "The equals key is labelled equals", screen.App{Name: "Calculator", ID: demo.Calc})
	h.r.opt.Memories = mem
	h.api.turns = []func(string, *http.Request) any{
		func(first string, _ *http.Request) any {
			notes := strings.Index(first, "<notes>\n- Likes results rounded to two decimals\n</notes>")
			cond := strings.Index(first, "<condition>\nit is over 10\n</condition>")
			if notes < 0 || cond < 0 || strings.Contains(first, "equals key") {
				t.Errorf("first message without the notes or the condition, or with Calculator's notes:\n%s", first)
			}
			return message("tool_use", 1000,
				use("r1", rememberName, map[string]any{"kind": "said", "text": "Tracks the tip in Calculator", "quote": "tip in calculator"}),
				use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000,
				use("r2", rememberName, map[string]any{"kind": "learned", "text": "Clear with AC before a new sum"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f", finishName, map[string]any{
				"outcome": "done", "summary": "It is 12.", conditionMet: true}))
		},
	}
	if err := h.r.StartScheduled(Config{}, "pixel", "Work out the tip in calculator", Scheduled{Unattended: true, Condition: "it is over 10"}); err != nil {
		t.Fatal(err)
	}
	st := h.wait(t)
	if st.End != Done || st.Scheduled == nil || len(st.Suggested) != 2 || st.Suggested[0].Text != "Tracks the tip in Calculator" {
		t.Fatalf("status: %+v", st)
	}
	results := toolResults(h)
	for _, id := range []string{"r1", "r2"} {
		if !strings.HasPrefix(results[id], "settled\nSuggested.") {
			t.Errorf("%s: %q", id, results[id])
		}
	}
	reqs := h.api.requests()
	g, _ := guides.For("com.google.android.calculator", "")
	if n := strings.Count(reqs[len(reqs)-1].raw, g.Body[:40]); n != 1 {
		t.Errorf("the guide is in the conversation %d times", n)
	}
	if s := pinkyText(t, reqs[1]); !strings.Contains(s, "<notes app=\"Calculator\">\n- The equals key is labelled equals\n</notes>") {
		t.Errorf("Calculator's notes do not follow its first screen:\n%s", s)
	}
	if n := strings.Count(reqs[len(reqs)-1].raw, "The equals key is labelled equals"); n != 1 {
		t.Errorf("Calculator's notes are in the conversation %d times", n)
	}
	if l := mem.List(); len(l) != 2 {
		t.Fatalf("a suggestion was kept without the person: %+v", l)
	}
	if err := h.r.Keep("pixel", 1); err != nil {
		t.Fatal(err)
	}
	if l := mem.List(); len(l) != 3 {
		t.Fatalf("notes: %+v", l)
	}
}

// What a quick entry brings along (the screen, shared text and pictures)
// follows the notes in the first message, those about the app on the
// first screen too, and is not the person's words: a said note's quote
// comes only from what they typed.
func TestExtraNotes(t *testing.T) {
	h := newHarness(t)
	mem, _ := OpenMemories("")
	mem.Add(Said, "Likes results rounded to two decimals", "")
	mem.add(Learned, "The equals key is labelled equals", screen.App{Name: "Calculator", ID: demo.Calc})
	h.r.opt.Memories = mem
	h.dev.Show("calc")
	h.api.turns = []func(string, *http.Request) any{
		func(first string, _ *http.Request) any {
			notes := strings.Index(first, "</notes>")
			guide := strings.Index(first, "Pinky's guide to Calculator")
			calc := strings.Index(first, "<notes app=\"Calculator\">\n- The equals key is labelled equals\n</notes>")
			screen := strings.Index(first, "what their phone shows right now")
			shared := strings.Index(first, "<shared>\nAlways tips at Luigi's\n</shared>")
			if notes < 0 || guide < notes || calc < guide || screen < calc || shared < calc {
				t.Errorf("the notes and the guide do not come before what was shared:\n%s", first)
			}
			return message("tool_use", 1000,
				use("r1", rememberName, map[string]any{"kind": "said", "text": "Tips at Luigi's", "quote": "always tips at luigi's"}),
				use("r2", rememberName, map[string]any{"kind": "said", "text": "Splits the bill", "quote": "split the bill"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f", finishName, map[string]any{"outcome": "done", "summary": "Split it."}))
		},
	}
	x := Extra{Screen: true, Shared: "Always tips at Luigi's"}
	if err := h.r.StartWith(Config{}, "pixel", "Split the bill", x); err != nil {
		t.Fatal(err)
	}
	st := h.wait(t)
	if st.End != Done || len(st.Suggested) != 1 || st.Suggested[0].Text != "Splits the bill" {
		t.Fatalf("status: %+v", st)
	}
	results := toolResults(h)
	if r := results["r1"]; !strings.HasPrefix(r, "error: refused\nA said note needs the person's own words") {
		t.Errorf("r1: %q", r)
	}
	if r := results["r2"]; !strings.HasPrefix(r, "settled\nSuggested.") {
		t.Errorf("r2: %q", r)
	}
}

// With notes turned off, the task neither reads nor suggests them, not
// even those about an app it shows: it gets the app's guide alone.
func TestTaskWithoutNotes(t *testing.T) {
	h := newHarness(t)
	mem, _ := OpenMemories("")
	mem.Add(Said, "Likes results rounded to two decimals", "")
	mem.add(Learned, "The equals key is labelled equals", screen.App{Name: "Calculator", ID: demo.Calc})
	h.r.opt.Memories = mem
	h.api.turns = []func(string, *http.Request) any{
		func(last string, _ *http.Request) any {
			return message("tool_use", 1000, use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(last string, _ *http.Request) any {
			return message("tool_use", 1000, use("f", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	h.run(t, Config{NoMemory: true}, "Open Calculator")
	reqs := h.api.requests()
	for _, r := range reqs {
		if strings.Contains(r.raw, "rounded to two decimals") || strings.Contains(r.raw, "equals key") || strings.Contains(r.raw, "<notes") ||
			strings.Contains(r.raw, `"name":"remember"`) || strings.Contains(r.raw, "Notes:") {
			t.Fatalf("a task without notes:\n%s", r.raw)
		}
	}
	if s := pinkyText(t, reqs[1]); !strings.HasPrefix(s, "Pinky's guide to Calculator") {
		t.Fatalf("no guide after Calculator's first screen:\n%s", s)
	}
}

// A guide follows the first screen of its app, once a task, as Pinky's
// own text after the results.
func TestGuideOnce(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{
		func(last string, _ *http.Request) any {
			return message("tool_use", 1000, use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(last string, _ *http.Request) any {
			return message("tool_use", 1000, use("k1", "phone_key", map[string]any{"key": "home"}))
		},
		func(last string, _ *http.Request) any {
			return message("tool_use", 1000, use("l2", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(last string, _ *http.Request) any {
			return message("tool_use", 1000, use("f", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	h.run(t, Config{}, "Open Calculator")
	reqs := h.api.requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests", len(reqs))
	}
	g, _ := guides.For("com.google.android.calculator", "")
	last := func(r request) string {
		msgs, _ := r.body["messages"].([]any)
		b, _ := json.Marshal(msgs[len(msgs)-1])
		return string(b)
	}
	if s := last(reqs[1]); !strings.Contains(s, `"text":"Pinky's guide to Calculator`) || !strings.Contains(s, `app_guide app=\"Calculator\"`) {
		t.Fatalf("the guide does not follow the first screen of Calculator:\n%s", s)
	}
	if strings.Count(reqs[3].raw, g.Body[:40]) != 1 {
		t.Fatalf("the guide is in the conversation %d times", strings.Count(reqs[3].raw, g.Body[:40]))
	}
	if strings.Contains(reqs[0].raw, "<app_guide") {
		t.Fatal("a guide for the home screen")
	}
}

// What notes and guides add to a task, in characters (about 4 to a token
// in English, 1 to 2 in Chinese). The limits keep each one small.
func TestPromptCost(t *testing.T) {
	cfg := Config{}.Normalize()
	base := utf8.RuneCountInString(systemPrompt(cfg, false))
	withMemory := utf8.RuneCountInString(systemPrompt(cfg, true))
	toolJSON, _ := json.Marshal(map[string]any{"name": rememberTool.name, "description": rememberTool.description, "input_schema": rememberTool.schema})
	m, _ := OpenMemories("")
	for _, s := range []string{"Likes oat milk in coffee", "Orders lunch under ¥40", "Wakes up at 7:00 on weekdays", "Calls Mom on Sundays", "Prefers window seats"} {
		m.Add(Said, s, "")
	}
	m.Add(Learned, "Orders are under the 「我的」 tab, then 「全部订单」", "Meituan")
	first, later := splitNotes(m.List())
	if len(first) != 5 || len(later) != 1 {
		t.Fatalf("the note about Meituan does not wait for Meituan: %+v, %+v", first, later)
	}
	five := utf8.RuneCountInString(notes(first))
	meituan := utf8.RuneCountInString(appNotes("Meituan", later))
	var most, total int
	all := guides.All()
	for _, g := range all {
		n := utf8.RuneCountInString(guideText(g))
		total += n
		most = max(most, n)
	}
	t.Logf("system prompt %d characters; notes' rules add %d", base, withMemory-base)
	t.Logf("remember tool: %d characters", len(toolJSON))
	t.Logf("five said notes in the first message: %d characters, at most %d of notes there", five, MaxNotesChars)
	t.Logf("the Meituan note after Meituan's first screen: %d characters, at most %d of notes for each app", meituan, MaxAppNotesChars)
	t.Logf("guides: %d, %d characters on average, %d at most, once a task each", len(all), total/len(all), most)
	if d := withMemory - base; d > 700 {
		t.Errorf("the notes' rules add %d characters", d)
	}
	// What the notes about an app add besides themselves: once for each
	// app with notes that a task shows.
	if d := meituan - utf8.RuneCountInString("- "+later[0].Text); d > 200 {
		t.Errorf("the notes about an app add %d characters to them", d)
	}
	if len(toolJSON) > 1500 {
		t.Errorf("remember is %d characters", len(toolJSON))
	}
	if most > guides.MaxBody+300 {
		t.Errorf("a guide of %d characters", most)
	}
}

// The notes a task starts with: said ones, and learned ones about no app
// or an app Pinky cannot tell for sure, go in the first message; learned
// ones about an app it can tell wait for that app's first screen.
func TestSplitNotes(t *testing.T) {
	list := []Memory{
		{ID: "1", Kind: Said, Text: "Likes oat milk"},
		{ID: "2", Kind: Learned, Text: "Swipe down for search"},
		{ID: "3", Kind: Learned, Text: "Search dishes by name", App: "Dinely"},     // no guide knows the name
		{ID: "4", Kind: Learned, Text: "Chats are the first tab", App: "微信"},       // WeChat's guide does
		{ID: "5", Kind: Learned, Text: "Directions are in the sheet", App: "Maps"}, // Apple Maps on the iPhone, Google Maps on Android
		{ID: "6", Kind: Learned, Text: "Reorder from the Orders tab", App: "Dinely", AppID: demo.Dinely},
		{ID: "7", Kind: Learned, Text: "The equals key is labelled equals", App: "calculator"},
		{ID: "8", Kind: Said, Text: "Uses WeChat for work", App: "WeChat"},
	}
	first, later := splitNotes(list)
	ids := func(l []Memory) string {
		var s []string
		for _, m := range l {
			s = append(s, m.ID)
		}
		return strings.Join(s, ",")
	}
	if got := ids(first); got != "1,2,3,5,8" {
		t.Errorf("first message: %s", got)
	}
	if got := ids(later); got != "4,6,7" {
		t.Errorf("wait for their app: %s", got)
	}
}

// Two apps are one by id, by name with case and spaces aside, or by their
// guide: an app's names in several languages and its ids on both kinds of
// phone.
func TestSameApp(t *testing.T) {
	for _, c := range []struct {
		a, b screen.App
		want bool
	}{
		{screen.App{Name: "Calculator", ID: demo.Calc}, screen.App{Name: "Calculator", ID: demo.Calc}, true},
		{screen.App{Name: "Dinely", ID: demo.Dinely}, screen.App{Name: "Dinely Food", ID: "COM.DINELY.APP"}, true},
		{screen.App{Name: "We Chat"}, screen.App{Name: "wechat", ID: "com.example.wechat"}, true},
		{screen.App{Name: demo.Dinely}, screen.App{Name: "Dinely", ID: demo.Dinely}, true},
		{screen.App{Name: "WeChat"}, screen.App{Name: "微信", ID: "com.tencent.mm"}, true},
		{screen.App{Name: "微信", ID: "com.tencent.xin"}, screen.App{Name: "WeChat", ID: "com.tencent.mm"}, true},
		{screen.App{Name: "计算器", ID: "com.miui.calculator"}, screen.App{Name: "Calculator"}, true},
		{screen.App{Name: "计算器", ID: "com.example.calculator"}, screen.App{Name: "Calculator", ID: demo.Calc}, true},
		{screen.App{Name: "Maps", ID: "com.google.android.apps.maps"}, screen.App{Name: "Google Maps", ID: "com.google.Maps"}, true},
		{screen.App{Name: "Dinely", ID: demo.Dinely}, screen.App{Name: "Dinely", ID: "com.dinely.ios"}, true},
		{screen.App{Name: "Dinely", ID: demo.Dinely}, screen.App{Name: "Chatter", ID: demo.Chatter}, false},
		{screen.App{Name: "Maps", ID: "com.apple.Maps"}, screen.App{Name: "Google Maps", ID: "com.google.Maps"}, false},
		{screen.App{Name: "Settings", ID: "com.android.settings"}, screen.App{Name: "Calculator", ID: demo.Calc}, false},
		{screen.App{Name: "Notes", ID: "com.a.notes"}, screen.App{Name: "Notes Pro", ID: "com.b.notes"}, false},
		{screen.App{}, screen.App{}, false},
		{screen.App{}, screen.App{Name: "Calculator"}, false},
	} {
		if got := sameApp(c.a, c.b); got != c.want {
			t.Errorf("sameApp(%+v, %+v) = %v", c.a, c.b, got)
		}
		if got := sameApp(c.b, c.a); got != c.want {
			t.Errorf("sameApp(%+v, %+v) = %v", c.b, c.a, got)
		}
	}
}

// A learned note is about the app on the screen, or the app the task
// showed by the name the model gives, with that app's id.
func TestNoteApp(t *testing.T) {
	calc := screen.App{Name: "Calculator", ID: demo.Calc}
	dinely := screen.App{Name: "Dinely", ID: demo.Dinely}
	notesB := screen.App{Name: "Notes", ID: "com.b.notes"}
	ru := &run{}
	ru.saw(calc)
	ru.saw(screen.App{Name: "Clock"}) // no id: nothing to keep
	ru.saw(screen.App{Name: "Notes", ID: "com.a.notes"})
	ru.saw(notesB)
	ru.saw(dinely)
	ru.saw(calc)
	ru.app = dinely
	if len(ru.seen) != 4 || ru.seen[3] != calc {
		t.Fatalf("seen: %+v", ru.seen)
	}
	for name, want := range map[string]screen.App{
		"":           dinely,
		"calculator": calc,
		"计算器":        calc,
		" Dinely ":   dinely,
		"notes":      notesB,
		"WeChat":     {Name: "WeChat"},
		"Clock":      {Name: "Clock"},
	} {
		if got := ru.noteApp(name); got != want {
			t.Errorf("noteApp(%q) = %+v, want %+v", name, got, want)
		}
	}
	for i := range maxSeen + 5 {
		ru.saw(screen.App{Name: "App", ID: "com.example." + strconv.Itoa(i)})
	}
	if len(ru.seen) != maxSeen || ru.noteApp("calculator") != (screen.App{Name: "calculator"}) {
		t.Fatalf("seen: %+v", ru.seen)
	}
}

// The notes about one app come newest first, as many as MaxAppNotesChars
// holds.
func TestAppNotesBudget(t *testing.T) {
	if appNotes("Meituan", nil) != "" {
		t.Fatal("notes of none")
	}
	var list []Memory
	for i := range MaxMemories {
		list = append(list, Memory{ID: strconv.Itoa(i), Kind: Learned, App: "Meituan",
			Text: fmt.Sprintf("%02d %s", i, strings.Repeat("长", MaxMemoryChars-3))})
	}
	n := appNotes("Meituan", list)
	body := n[strings.Index(n, "<notes app=\"Meituan\">\n"):]
	lines := strings.Count(body, "\n- ")
	if c := utf8.RuneCountInString(body); c > MaxAppNotesChars+40 || lines < 2 {
		t.Fatalf("%d notes in %d characters", lines, c)
	}
	if !strings.Contains(body, "\n- 00 ") || !strings.Contains(body, fmt.Sprintf("\n- %02d ", lines-1)) || strings.Contains(body, fmt.Sprintf("\n- %02d ", lines)) {
		t.Fatalf("not the newest first:\n%s", n)
	}
	if !strings.HasPrefix(n, `The person's notes for Pinky about "Meituan"`) || !strings.HasSuffix(n, "\n</notes>") {
		t.Fatalf("notes:\n%s", n)
	}
}

// A learned note about an app Pinky can tell follows the first screen of
// that app, after its guide, once a task; notes about an app the task
// never shows never go, and the others are in the first message.
func TestAppNotesOnce(t *testing.T) {
	h := newHarness(t)
	mem, _ := OpenMemories("")
	mem.Add(Said, "Likes results rounded to two decimals", "")
	mem.Add(Learned, "Directions are in the sheet", "Maps")
	mem.Add(Learned, "Search dishes by name", "Dinely")
	mem.add(Learned, "Wi-Fi is the first switch", screen.App{Name: "Settings", ID: "com.android.settings"})
	mem.add(Learned, "Reorder from the Orders tab", screen.App{Name: "Dinely", ID: demo.Dinely})
	mem.Add(Learned, "The equals key is labelled equals", "Calculator")
	mem.add(Learned, "Clear with AC before a new sum", screen.App{Name: "Calculator", ID: demo.Calc})
	h.r.opt.Memories = mem
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("l2", "phone_launch", map[string]any{"app": "Dinely"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("l3", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	if st := h.run(t, Config{}, "Work out the tip"); st.End != Done {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests", len(reqs))
	}
	first := pinkyText(t, reqs[0])
	if !strings.Contains(first, "<notes>\n- (learned, Dinely) Search dishes by name\n- (learned, Maps) Directions are in the sheet\n- Likes results rounded to two decimals\n</notes>") {
		t.Errorf("first message:\n%s", first)
	}
	for _, later := range []string{"Wi-Fi is the first switch", "Reorder from the Orders tab", "equals key", "Clear with AC", "<notes app="} {
		if strings.Contains(first, later) {
			t.Errorf("the first message has %q", later)
		}
	}
	calc := pinkyText(t, reqs[1])
	guide := strings.Index(calc, "Pinky's guide to Calculator")
	if notes := strings.Index(calc, "<notes app=\"Calculator\">\n- Clear with AC before a new sum\n- The equals key is labelled equals\n</notes>"); guide < 0 || notes < guide {
		t.Errorf("after Calculator's first screen:\n%s", calc)
	}
	if s := pinkyText(t, reqs[2]); !strings.HasPrefix(s, `The person's notes for Pinky about "Dinely"`) ||
		!strings.HasSuffix(s, "<notes app=\"Dinely\">\n- Reorder from the Orders tab\n</notes>") {
		t.Errorf("after Dinely's first screen:\n%s", s)
	}
	if s := pinkyText(t, reqs[3]); s != "" {
		t.Errorf("after Calculator's second screen:\n%s", s)
	}
	for text, want := range map[string]int{
		"Likes results rounded to two decimals": 1, "Directions are in the sheet": 1, "Search dishes by name": 1,
		"Reorder from the Orders tab": 1, "The equals key is labelled equals": 1, "Clear with AC before a new sum": 1,
		"Wi-Fi is the first switch": 0,
	} {
		if n := strings.Count(reqs[3].raw, text); n != want {
			t.Errorf("%q is in the conversation %d times", text, n)
		}
	}
}

// The notes are those the person keeps as the task starts, in the words
// they have when their app shows: a note deleted meanwhile goes nowhere,
// and one kept meanwhile is for the next task.
func TestAppNotesSnapshot(t *testing.T) {
	h := newHarness(t)
	mem, _ := OpenMemories("")
	calc := screen.App{Name: "Calculator", ID: demo.Calc}
	a, _ := mem.add(Learned, "Clear with AC before a new sum", calc)
	b, _ := mem.add(Learned, "The equals key is labelled equals", calc)
	h.r.opt.Memories = mem
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			if err := mem.Delete(a.ID); err != nil {
				t.Error(err)
			}
			if err := mem.Edit(b.ID, "Equals is the last key"); err != nil {
				t.Error(err)
			}
			if _, err := mem.add(Learned, "Percent is behind the arrow", calc); err != nil {
				t.Error(err)
			}
			return message("tool_use", 1000, use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	h.run(t, Config{}, "Open Calculator")
	s := pinkyText(t, h.api.requests()[1])
	if !strings.Contains(s, "<notes app=\"Calculator\">\n- Equals is the last key\n</notes>") || strings.Contains(s, "Clear with AC") || strings.Contains(s, "Percent") {
		t.Fatalf("after Calculator's first screen:\n%s", s)
	}
}

// A continued task is one conversation: the notes about an app go once,
// with the first screen of the app in whichever stretch shows it.
func TestContinueAppNotes(t *testing.T) {
	h := newHarness(t)
	mem, _ := OpenMemories("")
	mem.add(Learned, "Clear with AC before a new sum", screen.App{Name: "Calculator", ID: demo.Calc})
	h.r.opt.Memories = mem
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f1", finishName, map[string]any{"outcome": "done", "summary": "Looked."}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f2", finishName, map[string]any{"outcome": "done", "summary": "Opened it."}))
		},
	}
	if st := h.run(t, Config{}, "Look at the phone"); st.End != Done {
		t.Fatalf("status: %+v", st)
	}
	h.dev.Show("calc")
	if err := h.r.Continue("pixel", "Now work out the tip"); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != Done {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests", len(reqs))
	}
	if strings.Contains(reqs[0].raw, "Clear with AC") {
		t.Errorf("a stretch that never showed Calculator has its notes:\n%s", reqs[0].raw)
	}
	if s := pinkyText(t, reqs[1]); !strings.Contains(s, "<notes app=\"Calculator\">\n- Clear with AC before a new sum\n</notes>") {
		t.Errorf("the continued stretch's first screen is Calculator's, without its notes:\n%s", s)
	}
	if n := strings.Count(reqs[2].raw, "Clear with AC before a new sum"); n != 1 {
		t.Errorf("Calculator's notes are in the conversation %d times", n)
	}
}

// The guide and notes of a screen that came as the task ended, before
// another request, go with the first request of the stretch that
// continues it.
func TestCarriedAppNotes(t *testing.T) {
	h := newHarness(t)
	mem, _ := OpenMemories("")
	mem.add(Learned, "Clear with AC before a new sum", screen.App{Name: "Calculator", ID: demo.Calc})
	h.r.opt.Memories = mem
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	if st := h.run(t, Config{MaxSteps: 1}, "Open Calculator"); st.End != StepLimit || len(h.api.requests()) != 1 {
		t.Fatalf("status: %+v", st)
	}
	if err := h.r.Continue("pixel", "Go on"); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != Done {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	s := pinkyText(t, reqs[1])
	guide := strings.Index(s, "Pinky's guide to Calculator")
	if notes := strings.Index(s, "<notes app=\"Calculator\">\n- Clear with AC before a new sum\n</notes>"); guide < 0 || notes < guide {
		t.Fatalf("the continued stretch lacks what followed Calculator's screen:\n%s", s)
	}
	g, _ := guides.For(demo.Calc, "")
	if n, m := strings.Count(reqs[1].raw, g.Body[:40]), strings.Count(reqs[1].raw, "Clear with AC"); n != 1 || m != 1 {
		t.Fatalf("the guide is in the conversation %d times, the notes %d", n, m)
	}
}

// In a task an agent hands Pinky, the reminder that the notes are the
// person's comes with notes that wait for their app too, and the agent's
// summary leaves them out.
func TestAgentTaskAppNotes(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.TrustNewAgents = true })
	mem, _ := OpenMemories("")
	mem.add(Learned, "Clear with AC before a new sum", screen.App{Name: "Calculator", ID: demo.Calc})
	h.r.opt.Memories = mem
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f", finishName, map[string]any{"outcome": "done", "summary": "Opened Calculator."}))
		},
	}
	a := h.agent(t, "claude-code", Config{}, true)
	text, _ := a.call(t, "phone_task_run", map[string]any{"task": "Open Calculator"})
	id := taskID(t, text)
	end := a.waitEnd(t, id)
	if !strings.HasPrefix(end, "done") {
		t.Fatalf("end:\n%s", end)
	}
	reqs := h.api.requests()
	if first := pinkyText(t, reqs[0]); !strings.Contains(first, agentNotes) || strings.Contains(first, "<notes") {
		t.Errorf("first message:\n%s", first)
	}
	if s := pinkyText(t, reqs[1]); !strings.Contains(s, "<notes app=\"Calculator\">\n- Clear with AC before a new sum\n</notes>") {
		t.Errorf("after Calculator's first screen:\n%s", s)
	}
	status, _ := a.call(t, "phone_task_status", map[string]any{"task_id": id})
	for _, text := range []string{end, status} {
		if strings.Contains(text, "Clear with AC") {
			t.Errorf("the agent sees the notes:\n%s", text)
		}
	}
}

// A blocked app's screen is hidden from the task: neither its guide nor
// the person's notes about it go to the model.
func TestBlockedAppNotes(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) {
		o.Policy.AddApps(policy.CatBlocked, policy.CategoryEntries{IDs: []string{demo.Calc}})
	})
	mem, _ := OpenMemories("")
	mem.add(Learned, "Clear with AC before a new sum", screen.App{Name: "Calculator", ID: demo.Calc})
	h.r.opt.Memories = mem
	h.dev.Show("calc")
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	h.run(t, Config{}, "Look at the phone")
	raw := h.api.requests()[0].raw
	if !strings.Contains(raw, "app: blocked app") || strings.Contains(raw, "Clear with AC") || strings.Contains(raw, "Pinky's guide to") {
		t.Fatalf("first request:\n%s", raw)
	}
}

// A learned note keeps the id of the app the task saw, from the
// suggestion to the file, and the next task tells its app by it.
func TestLearnedNoteAppID(t *testing.T) {
	h := newHarness(t)
	path := filepath.Join(t.TempDir(), "memory.json")
	mem, err := OpenMemories(path)
	if err != nil {
		t.Fatal(err)
	}
	h.r.opt.Memories = mem
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000,
				use("r1", rememberName, map[string]any{"kind": "learned", "text": "Clear with AC before a new sum", "app": "计算器"}),
				use("r2", rememberName, map[string]any{"kind": "learned", "text": "Chats are the first tab", "app": "WeChat"}),
				use("r3", rememberName, map[string]any{"kind": "learned", "text": "The equals key is labelled equals"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("f", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	st := h.run(t, Config{}, "Open Calculator")
	want := []Suggestion{
		{Kind: Learned, Text: "Clear with AC before a new sum", App: "Calculator", AppID: demo.Calc},
		{Kind: Learned, Text: "Chats are the first tab", App: "WeChat"},
		{Kind: Learned, Text: "The equals key is labelled equals", App: "Calculator", AppID: demo.Calc},
	}
	if len(st.Suggested) != len(want) {
		t.Fatalf("suggested: %+v", st.Suggested)
	}
	for i, w := range want {
		if s := st.Suggested[i]; s.Kind != w.Kind || s.Text != w.Text || s.App != w.App || s.AppID != w.AppID {
			t.Errorf("suggested %d: %+v, want %+v", i, s, w)
		}
		if err := h.r.Keep("pixel", i); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(path)
	if strings.Count(string(data), `"app_id": "`+demo.Calc+`"`) != 2 || strings.Count(string(data), `"app_id"`) != 2 {
		t.Fatalf("file:\n%s", data)
	}
	// WeChat's note has a name its guide knows, for both kinds of phone.
	if first, later := splitNotes(mem.List()); len(first) != 0 || len(later) != 3 {
		t.Fatalf("first message %+v; waiting %+v", first, later)
	}
}

// memory.json keeps a learned note's app id through edits, and a file from
// before there were ids reads as before.
func TestMemoryFileAppID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.json")
	old := `{"memories":[` +
		`{"id":"a1","kind":"learned","text":"Orders are under the 「我的」 tab","app":"Meituan","created":"2026-11-20T08:00:00Z"},` +
		`{"id":"b2","kind":"learned","text":"Reorder from the Orders tab","app":"Dinely","app_id":"com.dinely.app","created":"2026-11-21T08:00:00Z"}]}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := OpenMemories(path)
	if err != nil {
		t.Fatal(err)
	}
	if l := m.List(); len(l) != 2 || l[1].App != "Meituan" || l[1].AppID != "" || l[0].App != "Dinely" || l[0].AppID != demo.Dinely {
		t.Fatalf("read: %+v", l)
	}
	if err := m.Edit("b2", "Reorder from the Orders tab, then open the cart"); err != nil {
		t.Fatal(err)
	}
	if err := m.Edit("a1", "Orders are under the 「我的」 tab, then 「全部订单」"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Count(string(data), `"app_id": "com.dinely.app"`) != 1 || strings.Count(string(data), `"app_id"`) != 1 {
		t.Fatalf("file:\n%s", data)
	}
	m2, err := OpenMemories(path)
	if err != nil {
		t.Fatal(err)
	}
	if l := m2.List(); l[0].AppID != demo.Dinely || l[0].Text != "Reorder from the Orders tab, then open the cart" || l[1].AppID != "" {
		t.Fatalf("reopened: %+v", l)
	}
	if c, err := m2.add(Learned, "Clear with AC before a new sum", screen.App{Name: "Calculator", ID: demo.Calc}); err != nil || c.App != "Calculator" || c.AppID != demo.Calc {
		t.Fatalf("add = %+v, %v", c, err)
	}
	if c, err := m2.add(Learned, "Swipe left for the next photo", screen.App{ID: "com.example.photos"}); err != nil || c.App != "com.example.photos" || c.AppID != "com.example.photos" {
		t.Fatalf("add of an app with no name = %+v, %v", c, err)
	}
	if c, err := m2.add(Said, "Likes oat milk in coffee", screen.App{Name: "Calculator", ID: demo.Calc}); err != nil || c.App != "" || c.AppID != "" {
		t.Fatalf("add of a said note = %+v, %v", c, err)
	}
}

// Notes about an app are Pinky's own text, like guides: clearing old
// results to save space leaves them.
func TestClearOldKeepsNotes(t *testing.T) {
	big := strings.Repeat("x", 40_000)
	notes := appNotes("Calculator", []Memory{{Kind: Learned, Text: "Clear with AC before a new sum"}})
	c := newClaude(Config{Provider: Anthropic, Model: "glm-5", BaseURL: "http://example.invalid"}, "k", http.DefaultClient, "s", nil)
	c.history = append(c.history, anMessage{Role: "user", Content: []any{toolResult(result{id: "0", text: big}), anText{Type: "text", Text: notes}}})
	for i := 1; i < 8; i++ {
		c.history = append(c.history, anthropicUser(result{id: strconv.Itoa(i), text: big}))
	}
	c.clearOld()
	if got := c.history[0].Content[0].(*anToolResult).Content[0].(anText).Text; got != cleared {
		t.Fatalf("result 0: %.20q", got)
	}
	if got := c.history[0].Content[1].(anText).Text; got != notes {
		t.Fatalf("notes: %.40q", got)
	}

	o := newOpenAI(Config{Provider: OpenAI, Model: "m"}, "k", http.DefaultClient, "s", nil)
	o.history = append(o.history, oaMessage{Role: "assistant"}, oaMessage{Role: "tool", ToolCallID: "0", Content: big}, oaMessage{Role: "user", Content: notes})
	for i := 1; i < 8; i++ {
		o.history = append(o.history, oaMessage{Role: "assistant"}, oaMessage{Role: "tool", ToolCallID: strconv.Itoa(i), Content: big})
	}
	o.clearOld()
	// history[0] is the system prompt.
	if o.history[2].Content != cleared || o.history[3].Content != notes {
		t.Fatalf("result 0: %.20q; notes: %.40q", o.history[2].Content, o.history[3].Content)
	}
}

// A request that failed or was stopped stays in the conversation, and the
// next one adds to it: the guide and notes it had do not go again when the
// task continues.
func TestGuideAfterFailedRequest(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  End
	}{{"failed", Error}, {"stopped", Stopped}} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			mem, _ := OpenMemories("")
			mem.add(Learned, "Clear with AC before a new sum", screen.App{Name: "Calculator", ID: demo.Calc})
			h.r.opt.Memories = mem
			asked := make(chan struct{})
			h.api.turns = []func(string, *http.Request) any{
				func(string, *http.Request) any {
					return message("tool_use", 1000, use("l1", "phone_launch", map[string]any{"app": "Calculator"}))
				},
				func(_ string, r *http.Request) any {
					if tc.end == Error {
						// post does not try a 400 again.
						return apiFailure{400, `{"type":"error","error":{"type":"invalid_request_error","message":"Try again later"}}`}
					}
					close(asked)
					<-r.Context().Done()
					return nil
				},
				func(string, *http.Request) any {
					return message("tool_use", 1000, use("f", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
				},
			}
			if err := h.r.Start(Config{}, "pixel", "Open Calculator"); err != nil {
				t.Fatal(err)
			}
			if tc.end == Stopped {
				<-asked
				h.g.Stop("pixel")
				h.r.Stop("pixel")
			}
			if st := h.wait(t); st.End != tc.end || !st.Continuable {
				t.Fatalf("status: %+v", st)
			}
			if err := h.r.Continue("pixel", "Go on"); err != nil {
				t.Fatal(err)
			}
			if st := h.wait(t); st.End != Done {
				t.Fatalf("status: %+v", st)
			}
			reqs := h.api.requests()
			last := reqs[len(reqs)-1]
			alternates(t, last)
			g, _ := guides.For(demo.Calc, "")
			if n, m := strings.Count(last.raw, g.Body[:40]), strings.Count(last.raw, "Clear with AC"); n != 1 || m != 1 {
				t.Fatalf("the guide is in the conversation %d times, the notes %d", n, m)
			}
		})
	}
}
