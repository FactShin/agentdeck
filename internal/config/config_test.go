package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"agentdeck/internal/engine"
)

const examplePath = "../../agentdeck.example.toml"

func readExample(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// compare names every field that differs.
func compare(t *testing.T, at string, got, want reflect.Value) {
	t.Helper()
	switch want.Kind() {
	case reflect.Struct:
		for i := range want.NumField() {
			compare(t, at+"."+want.Type().Field(i).Name, got.Field(i), want.Field(i))
		}
	case reflect.Map:
		if got.Len() != want.Len() {
			t.Errorf("%s has %d entries, want %d", at, got.Len(), want.Len())
		}
		for _, k := range want.MapKeys() {
			g := got.MapIndex(k)
			if !g.IsValid() {
				t.Errorf("%s[%v] is missing", at, k)
				continue
			}
			compare(t, fmt.Sprintf("%s[%v]", at, k), g, want.MapIndex(k))
		}
	default:
		if !reflect.DeepEqual(got.Interface(), want.Interface()) {
			t.Errorf("%s is %v, want %v", at, got, want)
		}
	}
}

func sameAsDefault(t *testing.T, got Config) {
	t.Helper()
	compare(t, "Config", reflect.ValueOf(got), reflect.ValueOf(Default()))
}

// The example is read over an empty config, so a default it leaves out or gets
// wrong shows up here.
func TestExampleStatesEveryDefault(t *testing.T) {
	empty := Config{Controls: map[engine.Control]engine.Gesture{}}
	got, problems := apply(empty, []byte(readExample(t)))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	sameAsDefault(t, got)
}

func TestExampleLoads(t *testing.T) {
	got, err := Load(examplePath)
	if err != nil {
		t.Fatal(err)
	}
	sameAsDefault(t, got)
}

func TestExampleNamesEverySetting(t *testing.T) {
	index := lineIndex([]byte(readExample(t)))
	// These are possible but have no default worth showing.
	optional := regexp.MustCompile(`^controls\.command_\d\.(tap|hold|while_held)$`)
	for name := range settings {
		if _, ok := index[name]; !ok && !optional.MatchString(name) {
			t.Errorf("%s is not in the example", name)
		}
	}
}

// Every setting can be deleted from the example, one at a time or all at once.
func TestDeletedSettingsKeepTheirDefaults(t *testing.T) {
	assignment := regexp.MustCompile(`(?m)^\w+ = .*$`)
	example := readExample(t)

	spots := assignment.FindAllStringIndex(example, -1)
	if len(spots) < 30 {
		t.Fatalf("found only %d settings in the example", len(spots))
	}
	for _, at := range spots {
		got, err := parse(FileName, []byte(example[:at[0]]+example[at[1]:]))
		if err != nil {
			t.Fatalf("without %q: %v", example[at[0]:at[1]], err)
		}
		sameAsDefault(t, got)
	}

	for name, text := range map[string]string{
		"only sections": assignment.ReplaceAllString(example, ""),
		"empty":         "",
		"byte order":    "\ufeff" + example,
		"CRLF":          strings.ReplaceAll(example, "\n", "\r\n"),
	} {
		got, err := parse(FileName, []byte(text))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sameAsDefault(t, got)
	}
}

func TestMissingFileMeansDefaults(t *testing.T) {
	got, err := Load(filepath.Join(t.TempDir(), "nothing.toml"))
	if err != nil {
		t.Fatal(err)
	}
	sameAsDefault(t, got)
}

func TestLoadReadsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte("role = \"satellite\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := Load(path); err != nil || c.Role != Satellite {
		t.Errorf("got role %q, %v", c.Role, err)
	}
	if err := os.WriteFile(path, []byte("role = \"boss\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), FileName+" needs fixing:\n  line 1: role: ") {
		t.Errorf("got %v", err)
	}
}

func TestUnreadableFileIsAnError(t *testing.T) {
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("a folder was read as settings")
	}
}

func TestEverySettingCanBeChanged(t *testing.T) {
	got, err := parse(FileName, []byte(`
role = "satellite"
forget_after = "45m"
[approvals]
codex_wait = "100s"
claude_wait = "9m30s"
claude_subagent_wait = "5s"
require_view = false
guard_keys = false
[card]
enabled = false
corner = "top-left"
[colors]
idle = "#010203"
working = "#040506"
waiting = "#070809"
done = "#0A0B0C"
error = "#0d0e0f"
[timing]
hold = "1s"
double_press = "200ms"
[controls]
command_1 = { tap = "decline", hold = "none" }
[controls.agent_keys]
double = "new_session"
hold = "none"
[controls.command_2]
tap = "key:shift+ctrl+a"
[controls.knob]
left = "none"
right_waiting = "none"
press = "approve"
[controls.stick]
press = "to_screen"
[new_session]
claude = ["term", "--dir", "{cwd}", "claude"]
[network]
enabled = true
port = 1024
`))
	if err != nil {
		t.Fatal(err)
	}
	want := Default()
	want.Role = Satellite
	want.ForgetAfter = 45 * time.Minute
	want.Approvals = Approvals{CodexWait: 100 * time.Second, ClaudeWait: 570 * time.Second, ClaudeSubagentWait: 5 * time.Second}
	want.Card = Card{Corner: TopLeft}
	want.Colors = Colors{Color{1, 2, 3}, Color{4, 5, 6}, Color{7, 8, 9}, Color{10, 11, 12}, Color{13, 14, 15}}
	want.Timing = Timing{Hold: time.Second, DoublePress: 200 * time.Millisecond}
	want.Controls["c1"] = engine.Gesture{Tap: "decline"}
	want.Controls["c2"] = engine.Gesture{Tap: "key:Ctrl+Shift+A"}
	for _, key := range agentKeys {
		want.Controls[key] = engine.Gesture{Double: "new_session"}
	}
	want.Controls["kl"] = engine.Gesture{TapWaiting: "key:Up"}
	want.Controls["kr"] = engine.Gesture{Tap: "key:PageDown", TapWaiting: "none"}
	want.Controls["kp"] = engine.Gesture{Tap: "approve"}
	want.Controls["jp"] = engine.Gesture{Tap: "to_screen"}
	want.NewSession.Claude = []string{"term", "--dir", "{cwd}", "claude"}
	want.Network = Network{Enabled: true, Port: 1024}
	compare(t, "Config", reflect.ValueOf(got), reflect.ValueOf(want))
}

func TestHeldKeyReplacesPressedKey(t *testing.T) {
	cases := []struct {
		text    string
		control engine.Control
		want    engine.Gesture
	}{
		{"[controls.command_5]\ntap = \"approve\"", "c5", engine.Gesture{Tap: "approve"}},
		{"[controls.command_5]\nhold = \"decline\"", "c5", engine.Gesture{Hold: "decline"}},
		{"[controls.command_5]\nwhile_held = \"none\"", "c5", engine.Gesture{}},
		{"[controls.command_1]\nwhile_held = \"key:F14\"", "c1", engine.Gesture{WhileHeld: "key:F14"}},
		{"[controls.command_1]\ntap = \"none\"\nwhile_held = \"key:F14\"", "c1", engine.Gesture{WhileHeld: "key:F14"}},
		{"[controls.command_1]\ntap = \"decline\"\nwhile_held = \"none\"", "c1", engine.Gesture{Tap: "decline", Hold: "key:Shift+Down"}},
	}
	for _, c := range cases {
		got, err := parse(FileName, []byte(c.text))
		if err != nil {
			t.Errorf("%q: %v", c.text, err)
			continue
		}
		if got.Controls[c.control] != c.want {
			t.Errorf("%q: got %+v, want %+v", c.text, got.Controls[c.control], c.want)
		}
	}
}

func TestProblemsNameTheSettingAndLine(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{"\nroll = \"hub\"", []string{"line 2", `"roll"`, "forget_after, role"}},
		{"role = \"boss\"", []string{"line 1", "role", `"hub" or "satellite"`}},
		{"[approval]\ncodex_wait = \"30s\"", []string{"line 1", "[approval]", "approvals"}},
		{"[approvals]\n\ncodex_wiat = \"30s\"", []string{"line 3", "[approvals]", `"codex_wiat"`, "codex_wait"}},
		{"\n[controlls.knob]\nleft = \"none\"", []string{"line 2", "[controlls]", "controls.knob"}},
		{"approvals = 5", []string{"line 1", "approvals is a section"}},
		{"[[card]]\nenabled = true", []string{"line 1", "card is a section"}},
		{"[controls.agent_keys]\ntap = \"approve\"", []string{"line 2", `"tap"`, "double, hold"}},
		{"[controls.command_7]\ntap = \"approve\"", []string{"line 1", "[controls.command_7]"}},

		{"[approvals]\ncodex_wait = \"4999ms\"", []string{"line 2", "codex_wait in [approvals]", "5s to 1m40s"}},
		{"[approvals]\ncodex_wait = \"101s\"", []string{"5s to 1m40s"}},
		{"[approvals]\nclaude_subagent_wait = \"6m\"", []string{"5s to 5m"}},
		{"[approvals]\nclaude_wait = \"571s\"", []string{"5s to 9m30s"}},
		{"[approvals]\nclaude_wait = \"-9m\"", []string{"5s to 9m30s"}},
		{"[approvals]\nclaude_wait = 9", []string{"9 is not a length of time"}},
		{"[approvals]\nclaude_wait = \"9 minutes\"", []string{"not a length of time"}},
		{"forget_after = \"0s\"", []string{"forget_after", "1m to 168h"}},
		{"[timing]\nhold = \"10s\"", []string{"200ms to 3s"}},
		{"[timing]\ndouble_press = \"2s\"", []string{"100ms to 1s"}},
		{"[approvals]\nrequire_view = \"no\"", []string{"require_view", "true or false"}},

		{"[colors]\nidle = \"white\"", []string{"line 2", "idle in [colors]", "not a color"}},
		{"[colors]\nidle = \"ffffff\"", []string{"not a color"}},
		{"[colors]\nidle = \"#fff\"", []string{"not a color"}},
		{"[colors]\nidle = \"#+fffff\"", []string{"not a color"}},
		{"[colors]\nidle = 16777215", []string{"not a color"}},
		{"[card]\ncorner = \"middle\"", []string{`"top-left"`, `"bottom-right"`}},

		{"[controls.command_2]\ntap = \"aprove\"", []string{"line 2", `"aprove"`, "approve"}},
		{"[controls.command_2]\ntap = \"\"", []string{"is not an action"}},
		{"[controls.command_2]\ntap = 5", []string{"5 is not an action"}},
		{"[controls.command_2]\ntap = \"key:Ctrl+Entre\"", []string{`"Entre" is not a key name`, "PageUp"}},
		{"[controls.command_2]\ntap = \"key:\"", []string{"the key is missing"}},
		{"[controls.command_5]\nwhile_held = \"approve\"", []string{"can't be held down"}},
		{"[controls.command_5]\ntap = \"approve\"\nwhile_held = \"key:F13\"", []string{"line 3", "while_held", "can't be combined"}},
		{"[controls.knob]\nleft = \"approve\"", []string{"line 2", "turning the knob can't approve"}},
		{"[controls.knob]\nright_waiting = \"approve\"", []string{"turning the knob can't approve"}},

		{"[new_session]\nclaude = \"claude\"", []string{"line 2", "is not a command"}},
		{"[new_session]\ncodex = []", []string{"an empty list is not a command"}},
		{"[new_session]\ncodex = [\"\"]", []string{"the program is missing"}},
		{"[new_session]\ncodex = [\"term\", 5]", []string{"5 has to be in quotes"}},
		{"[new_session]\ncodex = [\"{cwd}/run\"]", []string{"can't come from the session's folder"}},

		{"[network]\nport = 80", []string{"line 2", "port in [network]", "1024 to 65535"}},
		{"[network]\nport = 65536", []string{"1024 to 65535"}},
		{"[network]\nport = \"47615\"", []string{"without quotes"}},
		{"network.port = 1", []string{"line 1", "port in [network]"}},
		{"\nnetwork = { port = 1 }", []string{"line 2", "port in [network]"}},

		{"role = \"hub\"\nrole = \"hub\"", []string{"line 2", "can't be read"}},
		{"role = hub", []string{"line 1", "can't be read"}},
		{"[new_session]\nclaude = [\"C:\\tools\\new.exe\"]", []string{"line 2", "control character", `Write every \ in a path twice`}},
		{"[new_session]\nclaude = [\"C:\\tools\\claude.exe\"]", []string{"line 2", `Write every \ in a path twice`}},
	}
	for _, c := range cases {
		got, err := parse(FileName, []byte(c.text))
		if err == nil {
			t.Errorf("%q was accepted", c.text)
			continue
		}
		if !reflect.DeepEqual(got, Config{}) {
			t.Errorf("%q: returned settings together with an error", c.text)
		}
		for _, w := range append(c.want, FileName) {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%q: %q is missing from:\n%v", c.text, w, err)
			}
		}
	}
}

func TestAllProblemsAreListedInFileOrder(t *testing.T) {
	_, err := parse(FileName, []byte("role = \"x\"\n[network]\nport = 1\n[colors]\nidle = \"x\"\n"))
	if err == nil {
		t.Fatal("accepted")
	}
	lines := strings.Split(err.Error(), "\n")
	if len(lines) != 4 {
		t.Fatalf("want a heading and three problems, got:\n%v", err)
	}
	for i, want := range []string{"line 1:", "line 3:", "line 5:"} {
		if !strings.Contains(lines[i+1], want) {
			t.Errorf("problem %d is %q, want %s", i+1, lines[i+1], want)
		}
	}
}

func TestLoadDoesNotChangeTheDefaults(t *testing.T) {
	if _, err := parse(FileName, []byte("[controls.agent_keys]\ndouble = \"none\"\n[new_session]\nclaude = [\"x\"]")); err != nil {
		t.Fatal(err)
	}
	got, err := parse(FileName, []byte(""))
	if err != nil {
		t.Fatal(err)
	}
	sameAsDefault(t, got)
}

func TestEngineOptions(t *testing.T) {
	c := Default()
	o := c.Engine()
	want := engine.Options{
		Controls:           Default().Controls,
		HoldAfter:          600 * time.Millisecond,
		DoubleWithin:       350 * time.Millisecond,
		HoldCodex:          30 * time.Second,
		HoldClaude:         9 * time.Minute,
		HoldClaudeSubagent: 30 * time.Second,
		RequireView:        true,
		GuardKeys:          true,
		ForgetAfter:        3 * time.Hour,
	}
	if !reflect.DeepEqual(o, want) {
		t.Errorf("got %+v\nwant %+v", o, want)
	}
	o.Controls["c2"] = engine.Gesture{}
	if c.Controls["c2"].Tap != "approve" {
		t.Error("the engine shares its controls with the config")
	}
}

func TestColorHex(t *testing.T) {
	if got := Default().Colors.Working.Hex(); got != "0050ff" {
		t.Errorf("got %s", got)
	}
}

// The engine checks actions again. It has to accept everything Load accepts,
// or the program would refuse to start with a file that looks right.
func TestEngineAcceptsWhatLoadAccepts(t *testing.T) {
	var texts []string
	for _, action := range actions {
		texts = append(texts, fmt.Sprintf("[controls.command_1]\ntap = %q\nhold = %[1]q", action))
	}
	for _, k := range keys {
		texts = append(texts, fmt.Sprintf("[controls.command_1]\nwhile_held = \"key:cmd+alt+shift+ctrl+%s\"", k.name))
	}
	texts = append(texts, "", "[controls.knob]\nleft = \"none\"\nleft_waiting = \"none\"",
		"[controls.agent_keys]\ndouble = \"none\"\nhold = \"none\"")
	for _, text := range texts {
		c, err := parse(FileName, []byte(text))
		if err != nil {
			t.Errorf("%q: %v", text, err)
			continue
		}
		if _, err := engine.New(c.Engine()); err != nil {
			t.Errorf("%q: the engine refused it: %v", text, err)
		}
	}
}
