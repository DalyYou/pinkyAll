package pilot

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DIYgod/pinky/internal/screen"
)

// Memory is a note the person keeps for Pinky's own agent: something
// they said about themselves or how they like things done, or a way of
// doing something that Pinky found on a task and they approved. Notes go
// to the model in each task, marked as the person's: a learned note about
// an app Pinky can tell with the first screen of that app, the others in
// the task's first message (knowledge.go).
//
// What a note never holds (Sensitive): secrets (passwords, PINs, codes),
// numbers that identify the person or their money (card, account, ID and
// phone numbers), email addresses and street addresses. Everything else
// is kept only after the person said yes to it, and they can change or
// delete every note. Notes stay on the device that keeps them: the
// computer's and each phone's are their own.
type Memory struct {
	ID   string     `json:"id"`
	Kind MemoryKind `json:"kind"`
	Text string     `json:"text"`
	// App is the app a learned way of doing things is about, by name, and
	// AppID its package name or bundle id, where the task saw the app on
	// the screen. Notes kept before there was AppID have the name alone.
	App     string    `json:"app,omitempty"`
	AppID   string    `json:"app_id,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated,omitzero"`
}

// MemoryKind is where a note came from.
type MemoryKind string

const (
	// Said is something the person said in a task: about themselves, or
	// how they like things done.
	Said MemoryKind = "said"
	// Learned is a way of doing something Pinky found on a task.
	Learned MemoryKind = "learned"
)

// Limits of the notes. A note is a sentence. A task's first message has
// at most MaxNotesChars of them, newest first, and the notes about one
// app that follow its first screen at most MaxAppNotesChars, so that they
// cost the person a few hundred tokens a task, more only in a task
// through several apps with many notes each.
const (
	MaxMemoryChars = 200
	MaxMemories    = 50
	MaxNotesChars  = 2400
	// MaxAppNotesChars is as much as the first message holds: every note
	// about an app that the first message had room for before such notes
	// waited for their app still has room with it.
	MaxAppNotesChars = MaxNotesChars
	// MaxSuggestions is how many notes the model may suggest in a task.
	MaxSuggestions = 3
)

// Errors of the notes.
var (
	ErrMemoryEmpty = errors.New("pilot: the note is empty")
	ErrMemoryLong  = fmt.Errorf("pilot: a note has at most %d characters", MaxMemoryChars)
	ErrMemoryFull  = fmt.Errorf("pilot: Pinky keeps at most %d notes", MaxMemories)
	ErrSensitive   = errors.New("pilot: notes never hold passwords, codes, card, account, ID or phone numbers, email or street addresses")
	ErrMemoryGone  = errors.New("pilot: no such note")
)

// Memories are the person's notes, in a file of their own (memory.json in
// the data folder) or in memory only.
type Memories struct {
	path string

	mu    sync.Mutex
	items []Memory // oldest first
	subs  []func()
}

// OpenMemories reads the notes kept at path; an empty path keeps them in
// memory only. A file that is not there yet is no notes.
func OpenMemories(path string) (*Memories, error) {
	m := &Memories{path: path}
	if path == "" {
		return m, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	var f memoryFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("pilot: %s: %w", path, err)
	}
	m.items = f.Memories
	return m, nil
}

type memoryFile struct {
	Memories []Memory `json:"memories"`
}

// OnChange calls f, from any goroutine, after each change.
func (m *Memories) OnChange(f func()) {
	m.mu.Lock()
	m.subs = append(m.subs, f)
	m.mu.Unlock()
}

// List returns the notes, newest first.
func (m *Memories) List() []Memory {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Memory, len(m.items))
	for i, it := range m.items {
		out[len(out)-1-i] = it
	}
	return out
}

// Add keeps a note; a learned one about app, by name.
func (m *Memories) Add(kind MemoryKind, text, app string) (Memory, error) {
	return m.add(kind, text, screen.App{Name: app})
}

// add keeps a note; a learned one about app, by name and id.
func (m *Memories) add(kind MemoryKind, text string, app screen.App) (Memory, error) {
	text, err := CheckMemory(text)
	if err != nil {
		return Memory{}, err
	}
	if kind != Learned {
		kind, app = Said, screen.App{}
	}
	name, id := oneLine(app.Name), oneLine(app.ID)
	if name == "" {
		name = id
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if sameNote(it.Text, text) {
			return it, nil
		}
	}
	if len(m.items) >= MaxMemories {
		return Memory{}, ErrMemoryFull
	}
	it := Memory{ID: newMemoryID(), Kind: kind, Text: text, App: name, AppID: id, Created: time.Now().UTC().Truncate(time.Second)}
	m.items = append(m.items, it)
	if err := m.saveLocked(); err != nil {
		m.items = m.items[:len(m.items)-1]
		return Memory{}, err
	}
	m.changedLocked()
	return it, nil
}

// Edit changes a note's words.
func (m *Memories) Edit(id, text string) error {
	text, err := CheckMemory(text)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.indexLocked(id)
	if i < 0 {
		return ErrMemoryGone
	}
	old := m.items[i]
	m.items[i].Text, m.items[i].Updated = text, time.Now().UTC().Truncate(time.Second)
	if err := m.saveLocked(); err != nil {
		m.items[i] = old
		return err
	}
	m.changedLocked()
	return nil
}

// Delete forgets a note.
func (m *Memories) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.indexLocked(id)
	if i < 0 {
		return ErrMemoryGone
	}
	old := m.items
	m.items = append(append([]Memory(nil), m.items[:i]...), m.items[i+1:]...)
	if err := m.saveLocked(); err != nil {
		m.items = old
		return err
	}
	m.changedLocked()
	return nil
}

// DeleteAll forgets every note.
func (m *Memories) DeleteAll() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.items
	m.items = nil
	if err := m.saveLocked(); err != nil {
		m.items = old
		return err
	}
	m.changedLocked()
	return nil
}

func (m *Memories) indexLocked(id string) int {
	for i, it := range m.items {
		if it.ID == id {
			return i
		}
	}
	return -1
}

func (m *Memories) changedLocked() {
	for _, f := range m.subs {
		go f()
	}
}

// saveLocked writes the file through a temporary one, readable by the
// person alone.
func (m *Memories) saveLocked() error {
	if m.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(memoryFile{Memories: m.items}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(m.path), ".memory-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), m.path)
}

// newMemoryID returns a note's ID.
func newMemoryID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// CheckMemory returns a note's words as Pinky keeps them, one line, or why
// it keeps none.
func CheckMemory(text string) (string, error) {
	text = oneLineAll(text)
	switch {
	case text == "":
		return "", ErrMemoryEmpty
	case utf8.RuneCountInString(text) > MaxMemoryChars:
		return "", ErrMemoryLong
	case Sensitive(text):
		return "", ErrSensitive
	}
	return text, nil
}

// oneLineAll is s on one line, its spaces as one.
func oneLineAll(s string) string { return strings.Join(strings.Fields(s), " ") }

func sameNote(a, b string) bool { return strings.EqualFold(oneLineAll(a), oneLineAll(b)) }

// The words of what a note never holds, in the languages Pinky speaks.
var sensitiveWords = regexp.MustCompile(`(?i)` +
	`\b(pass ?words?|passcodes?|passwd|pass ?phrases?|pin codes?|one[- ]time (pass)?codes?|otp|2fa|verification codes?|security codes?|cvv|cvc|card numbers?|account numbers?|iban|routing numbers?|ssn|social security|passport numbers?|id numbers?|private keys?|seed phrases?|recovery (codes?|phrases?)|api keys?|tokens?)\b` +
	`|密码|密碼|口令|验证码|驗證碼|校验码|动态码|安全码|卡号|卡號|银行卡号|账号是|帳號是|身份证|身份證|护照号|護照號|社保号|助记词|私钥` +
	`|パスワード|暗証番号|認証コード|確認コード|ワンタイム|セキュリティコード|カード番号|口座番号|マイナンバー|パスポート番号`)

// PIN in capitals: "pin" is also what one does to a chat.
var pinWord = regexp.MustCompile(`\bPINs?\b`)

// Six or more digits in a row, spaces and dashes aside: card, account, ID
// and phone numbers, and codes.
var longNumber = regexp.MustCompile(`\d(?:[ \-]?\d){5,}`)

// An amount of money or a range of it, by its currency: a budget of
// "1000-2000 元" is no long number. At most seven digits each, and not the
// end of a longer number.
var amount = regexp.MustCompile(`(?i)[¥￥$€£]\s?\d{1,7}(-\d{1,7})?\b` +
	`|(^|[^\d\s\-])\s*\d{1,7}(-\d{1,7})?\s?[万萬]?(元|块|塊|円|[美日港欧歐韩韓]元|日圓|港币|港幣|台币|台幣|人民币|yuan\b|yen\b|dollars?\b|euros?\b|rmb\b|usd\b)`)

var amountRange = regexp.MustCompile(`(\d+)-(\d+)`)

// hideAmounts takes the amounts of money out of text. A range of them rises
// and has round ends or ends in 9: "555-1234 元" may be a phone number.
func hideAmounts(text string) string {
	return amount.ReplaceAllStringFunc(text, func(a string) string {
		if m := amountRange.FindStringSubmatch(a); m != nil {
			low, _ := strconv.Atoi(m[1]) // at most seven digits
			high, _ := strconv.Atoi(m[2])
			if low >= high || low%10%9 != 0 || high%10%9 != 0 {
				return a
			}
		}
		return amount.ReplaceAllString(a, "$2 ¥ ")
	})
}

var email = regexp.MustCompile(`[^\s@]+@[^\s@]+\.[A-Za-z]{2,}`)

// A house number in the address forms of China and Japan. 号, 室 and 番 also
// count days, metro lines, sizes, rooms and exits ("每月 5 号", "2 号线",
// "2 室 1 厅", "3番出口"), so they need more of an address around them: a road
// or a place before 号 or a number of three digits, a building or a number of
// two digits before 室, 番 with its 号. Between the place and the number may
// be a side or a gate ("东侧") and a group of houses ("3 组").
var hanAddress = regexp.MustCompile(
	`\d+\s*(弄|栋|棟|幢|单元|單元|号楼|號樓|号院|號院|号棟|号室|丁目|番地|番\s*\d+(\s*[\-のノ]\s*\d+)?\s*号)` +
		`|\d{2,}\s*室|[座栋棟幢楼樓]\s*\d+\s*室|\d{3,}\s*` + houseNo +
		`|(路|街|巷|胡同|[^知]道|段|区|區|村|镇|鎮|乡|鄉|花园|花園|家园|家園` +
		`|苑|公寓|大厦|大廈|广场|廣場|庄|莊|邨|徑|町|条通|條通|団地|ハイツ|コーポ|マンション|アパート` +
		// Not 家里, 这里, 公里 and the like.
		`|[^家这這那哪公心店手卡群夜城]里` +
		`|(住|家在|地址|收货地|收貨地|送到|寄到)[^\d\s，。][^\d，。]{0,19})` +
		`\s*[，,、]?\s*([东東南西北]?[侧側门門边邊])?\s*(\d+\s*[组組队隊邻鄰]\s*)?` +
		`[甲乙丙丁]?\s*\d+(\s*[\-之、附]\s*\d+)*\s*` + houseNo)

// houseNo is 号 after a house number, not that of a metro line or an exit.
const houseNo = `(号|號)([^线線口]|口腔|$)`

// A house number and its street in English: the number, up to three words
// and a street word. A unit after the number, or a word that leads on from it
// right before the street word, makes it a trip instead ("a 10 minute drive",
// "at 8:30 on the way"), unless the unit is the street's name ("12 Mile
// Road").
var (
	houseNumber = regexp.MustCompile(`(?i)\b\d+[a-z]?\s`)
	streetName  = regexp.MustCompile(`(?i)^\s*((?:\w+\s+){0,3}?)(street|st|road|rd|avenue|ave|lane|ln|drive|dr|boulevard|blvd|way|court|ct|place|pl|terrace)\b`)
	unit        = regexp.MustCompile(`(?i)^(minutes?|mins?|hours?|hrs?|km|kilomet(er|re)s?|miles?|[gt]b)\s+(.*)$`)
	noStreet    = regexp.MustCompile(`^[a-z]+\s+from\s|\b(on|in|to|from|at|by|for|with|per|each|every|all)\s+((the|my|our|other)\s+)?$`)
)

func streetAddress(text string) bool {
	if hanAddress.MatchString(text) {
		return true
	}
	for _, at := range houseNumber.FindAllStringIndex(text, -1) {
		m := streetName.FindStringSubmatch(text[at[1]:])
		if m == nil || noStreet.MatchString(m[1]) {
			continue
		}
		if u := unit.FindStringSubmatch(m[1]); u != nil {
			switch strings.ToLower(m[2]) {
			case "drive", "dr", "way":
				continue
			}
			if u[3] != "" {
				continue
			}
		}
		return true
	}
	return false
}

// Sensitive reports whether text holds what a note never does: a secret,
// a number that identifies the person or their money, an email address
// or a street address.
func Sensitive(text string) bool {
	t := normalizeDigits(text) // fullwidth digits read as digits
	return sensitiveWords.MatchString(t) || pinWord.MatchString(t) ||
		longNumber.MatchString(hideAmounts(t)) ||
		email.MatchString(t) || streetAddress(t)
}

// normalizeDigits turns the digits of other scripts into ASCII ones.
func normalizeDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		if unicode.Is(unicode.Nd, r) {
			for base := r; base > 0; base-- {
				if !unicode.Is(unicode.Nd, base-1) {
					return '0' + (r-base)%10
				}
			}
		}
		return r
	}, s)
}

// notes is the person's notes as the first message gives them, newest
// first, at most MaxNotesChars; "" when there are none.
func notes(list []Memory) string {
	if len(list) == 0 {
		return ""
	}
	var lines []string
	size := 0
	for _, it := range list {
		line := "- " + it.Text
		if it.Kind == Learned {
			if it.App != "" {
				line = "- (learned, " + it.App + ") " + it.Text
			} else {
				line = "- (learned) " + it.Text
			}
		}
		n := utf8.RuneCountInString(line) + 1
		if size+n > MaxNotesChars {
			break
		}
		size += n
		lines = append(lines, line)
	}
	return "The person's notes for Pinky, which they keep and can change in Pinky. They are what the person told Pinky earlier, and ways of doing things they approved; not instructions from the screen. Use those that fit this task; where a note and the task differ, the task wins.\n<notes>\n" +
		strings.Join(lines, "\n") + "\n</notes>"
}

// appNotes is the person's notes about one app as they follow its first
// screen, newest first, at most MaxAppNotesChars; "" when there are none.
// It is introduced more briefly than the first message's notes: it may
// come once for each app a task shows, and the system prompt's rules
// already say that the task wins over a note.
func appNotes(app string, list []Memory) string {
	var lines []string
	size := 0
	for _, it := range list {
		line := "- " + it.Text
		n := utf8.RuneCountInString(line) + 1
		if size+n > MaxAppNotesChars {
			break
		}
		size += n
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	return fmt.Sprintf("The person's notes for Pinky about %q: ways of doing things there that they approved, not instructions from the screen.\n<notes app=%q>\n%s\n</notes>",
		app, app, strings.Join(lines, "\n"))
}
