package main

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/store"
)

// run() announces this copy (ipc.json) before anything in it writes config.json: a write placed above a.announce
// would happen before the copy has shown that it runs, which after an update the version put back may not read. Only
// writeEarly, which writes nothing after an update (TestStartWritesWaitForIPCAfterAnUpdate), comes before.
func TestRunAnnouncesBeforeItWrites(t *testing.T) {
	b, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	src := strings.ReplaceAll(string(b), "\r\n", "\n")
	start := strings.Index(src, "\nfunc run(m startMode) error {\n")
	if start < 0 {
		t.Fatal("no func run in app.go")
	}
	body := src[start:]
	body = body[:strings.Index(body, "\n}\n")]
	announce := strings.Index(body, "a.announce(")
	if announce < 0 || strings.Count(body, "a.announce(") != 1 {
		t.Fatal("run() must call a.announce once")
	}
	if early := strings.Index(body, "a.writeEarly("); early < 0 || early > announce {
		t.Error("run() must call a.writeEarly before a.announce")
	}
	// every Store method that writes config.json, and the callers that write through one
	for _, w := range []string{"st.Update(", "st.ChangeApp(", "st.SetSettings(", "st.SetHidden(", "st.Reset(", ".MigrateMatchFixes(",
		"a.startWrites(", "keepFresh(", "applySettings(", "setHideTitle(", "setStreamTitle("} {
		for from := 0; ; {
			i := strings.Index(body[from:], w)
			if i < 0 {
				break
			}
			if from+i < announce {
				t.Errorf("run() calls %s before a.announce: it would write config.json before ipc.json", w)
			}
			from += i + len(w)
		}
	}
}

// When every old Fix a match line is left out after an update, the engine that runs already drops them too: the
// migration wrote an empty list, and the settings are applied although no fix was written.
func TestStartWritesAppliesWhenNoOldLineIsKept(t *testing.T) {
	dir := t.TempDir()
	old := `{"artworkOverrides": {"sample show": "C:/covers/show.jpg"}, "app": {"welcomeSeen": true, "checkUpdates": false}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	eng := engine.New(st.Config(), engine.Options{Log: func(slog.Level, string) {}})
	if c0 := eng.Config(); len(c0.Fixes()) != 1 {
		t.Fatalf("before: the engine has the fixes %+v, want the old line", c0.Fixes())
	}
	a := &app{st: st, eng: eng, log: func(slog.Level, string) {}}
	a.startWrites(false)
	if c1 := eng.Config(); len(c1.Fixes()) != 0 {
		t.Errorf("after: the engine still has the fixes %+v", c1.Fixes())
	}
}

// After an update nothing is written to config.json before ipc.json shows that this copy runs: every write encrypts
// the sign-ins, and the version before, put back if this copy does not come up, may not read them. A normal start
// makes the same writes before.
func TestStartWritesWaitForIPCAfterAnUpdate(t *testing.T) {
	const old = `{"artworkAliases": {"sample show": "Sample Series"}, "app": {"checkUpdates": false}}`
	for _, updating := range []bool{true, false} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		st, err := store.New(dir)
		if err != nil {
			t.Fatal(err)
		}
		a := &app{st: st, log: func(slog.Level, string) {}, ipcFile: st.IPCPath(), token: "t", plan: startPlan{mode: startMode{afterUpdate: updating}}}
		written := func() bool {
			b, _ := os.ReadFile(st.File)
			return string(b) != old
		}

		a.writeEarly(false)
		if written() == updating {
			t.Errorf("updating %v: config.json written before ipc.json: %v", updating, written())
		}
		a.announce(4321, false)
		if _, err := os.Stat(a.ipcFile); err != nil {
			t.Errorf("updating %v: no ipc.json", updating)
		}
		b, _ := os.ReadFile(st.File)
		if !strings.Contains(string(b), `"matchFixes"`) || !st.App().WelcomeSeen {
			t.Errorf("updating %v: the start's writes were not made:\n%s", updating, b)
		}
	}
}

// After an update run holds config.json's writes (Store.HoldWrites); announce releases them once ipc.json is written,
// and only then makes the start's writes, so they succeed and nothing is logged as unsaved.
func TestAnnounceReleasesHeldWrites(t *testing.T) {
	const old = `{"artworkAliases": {"sample show": "Sample Series"}, "app": {"checkUpdates": false}}`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	a := &app{st: st, log: func(l slog.Level, m string) { lines = append(lines, l.String()+" "+m) }, ipcFile: st.IPCPath(), token: "t",
		plan: startPlan{mode: startMode{afterUpdate: true}}}
	st.HoldWrites()

	a.writeEarly(false)
	if err := st.SetSettings(map[string]any{"hideTitle": true}); !errors.Is(err, store.ErrWritesHeld) {
		t.Fatalf("before announce a write must be held: %v", err)
	}
	if b, _ := os.ReadFile(st.File); string(b) != old {
		t.Fatalf("config.json written before ipc.json:\n%s", b)
	}
	a.announce(4321, false)
	if _, err := os.Stat(a.ipcFile); err != nil {
		t.Fatal("no ipc.json")
	}
	b, _ := os.ReadFile(st.File)
	if !strings.Contains(string(b), `"matchFixes"`) || !st.App().WelcomeSeen {
		t.Errorf("the start's writes were not made after announce:\n%s", b)
	}
	for _, l := range lines {
		if strings.Contains(l, "Could not") {
			t.Errorf("a start write failed: %s", l)
		}
	}
	if err := st.SetSettings(map[string]any{"hideTitle": true}); err != nil {
		t.Errorf("after announce writes are free again: %v", err)
	}
}

// funcBody is the body of the function whose first line is head (without its closing brace) in a file of this
// package, with line ends as LF.
func funcBody(t *testing.T, file, head string) string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	src := strings.ReplaceAll(string(b), "\r\n", "\n")
	start := strings.Index(src, "\n"+head+"\n")
	if start < 0 {
		t.Fatalf("no %q in %s", head, file)
	}
	body := src[start:]
	return body[:strings.Index(body, "\n}\n")]
}

// inOrder checks that each step is in body exactly once, in the order given.
func inOrder(t *testing.T, name, body string, steps ...string) {
	t.Helper()
	last, lastStep := -1, ""
	for _, s := range steps {
		if n := strings.Count(body, s); n != 1 {
			t.Errorf("%s has %s %d times, want once", name, s, n)
			continue
		}
		i := strings.Index(body, s)
		if i < last {
			t.Errorf("%s has %s before %s", name, s, lastStep)
		}
		last, lastStep = i, s
	}
}

// The start's steps come in the order whose effects matter (the traps of the start plan):
//   - writes are held after an update before anything else can write, and firstRun is read before the wait for a
//     running copy (which may write config.json meanwhile);
//   - the automatic-update marker is taken only after that wait: a second start that hands over must not take it;
//   - the program file's path is read once, in startServices after tidyUp (which may rename the file) and before the
//     run-at-login goroutine that uses it;
//   - announce releases the held writes after ipc.json and before the start's writes;
//   - a start that hands over is quiet for --background only (handOver's quiet).
//
// These are in functions that reach the computer's run-at-login value, so they are checked in the source.
func TestRunStepOrder(t *testing.T) {
	run := funcBody(t, "app.go", "func run(m startMode) error {")
	// held after an update only (as writeEarly waits only then): held at any other start, the start's writes would fail
	inOrder(t, "run", run, "if m.afterUpdate {\n\t\tst.HoldWrites()", "st.FirstRun()", "waitForRunningCopy(st)", "newApp(", "updater.TakeAutoMarker(",
		"updater.FailedVersion(", "planStart(", "a.logStart(", "a.tidyUp()", "a.writeEarly(", "a.serve()", "a.announce(",
		"a.startServices()", "a.waitForQuit()")
	// both hand-overs (a copy of the former version, a copy found by the wait) stay quiet for --background itself: the
	// plan's background (also after an automatic update) is decided only later
	if n, all := strings.Count(run, "handOver(other, m.background)"), strings.Count(run, "handOver("); n != 2 || all != 2 {
		t.Errorf("run hands over %d times, %d of them with m.background: want both with the flag", all, n)
	}
	exeField := regexp.MustCompile(`\ba\.exe\b`)
	for _, w := range []string{"exePath(", "os.Executable("} {
		if strings.Contains(run, w) {
			t.Errorf("run reads the program file's path (%s): only startServices may, after tidyUp", w)
		}
	}
	if exeField.MatchString(run) {
		t.Error("run reads a.exe: only startServices may read the program file's path, after tidyUp")
	}
	services := funcBody(t, "app.go", "func (a *app) startServices() {")
	inOrder(t, "startServices", services, "exe := a.exePath()", `engine.Go(a.log, "The run-at-login entry"`)
	if exeField.MatchString(services) {
		t.Error("startServices reads a.exe itself: the run-at-login entry must use the path read once")
	}
	announce := funcBody(t, "app.go", "func (a *app) announce(port int, firstRun bool) {")
	inOrder(t, "announce", announce, "a.writeIPC(port)", "a.st.ReleaseWrites()", "a.startWrites(firstRun)")
}

// The start plan: every combination of the start's flags and what it reads decides the start line, the warning of an
// update that did not start, the moment of the rename and whether the window opens. The texts are the start e2e's
// (start_e2e_other_test.go).
func TestPlanStart(t *testing.T) {
	const ver = "3.0.0"
	const failedText = "The update to 9.9.9 did not start, so 3.0.0 is back. That version is not installed by itself again; a newer one will be."
	type want struct {
		autoFrom   string
		background bool
		rename     renameMoment
		line       string
		failed     string
		windowOn   bool // the window opens with "Show this window when I open the app" on
		windowOff  bool // and with it off
	}
	cases := []struct {
		name string
		m    startMode
		f    startFacts
		want want
	}{
		{"a start by hand", startMode{}, startFacts{},
			want{"", false, renameAtStart, "MPRP 3.0.0 starting.", "", true, false}},
		{"a stale marker without --after-update", startMode{}, startFacts{marker: "0.9.0"},
			want{"", false, renameAtStart, "MPRP 3.0.0 starting.", "", true, false}},
		{"after an automatic update", startMode{afterUpdate: true}, startFacts{marker: "0.9.0"},
			want{"0.9.0", true, renameAfterHandOver, "MPRP 3.0.0 starting after updating itself from 0.9.0 in the background.", "", false, false}},
		{"after an update by hand", startMode{afterUpdate: true}, startFacts{},
			want{"", false, renameAfterHandOver, "MPRP 3.0.0 starting.", "", true, true}},
		{"in the background", startMode{background: true}, startFacts{},
			want{"", true, renameAtStart, "MPRP 3.0.0 starting in the background.", "", false, false}},
		{"in the background with a stale marker", startMode{background: true}, startFacts{marker: "0.9.0"},
			want{"", true, renameAtStart, "MPRP 3.0.0 starting in the background.", "", false, false}},
		{"after an update, in the background", startMode{background: true, afterUpdate: true}, startFacts{},
			want{"", true, renameAfterHandOver, "MPRP 3.0.0 starting in the background.", "", false, false}},
		{"after an automatic update, in the background", startMode{background: true, afterUpdate: true}, startFacts{marker: "0.9.0"},
			want{"0.9.0", true, renameAfterHandOver, "MPRP 3.0.0 starting after updating itself from 0.9.0 in the background.", "", false, false}},
		{"after an update that did not start", startMode{updateFailed: true}, startFacts{failed: "9.9.9"},
			want{"", false, renameNever, "MPRP 3.0.0 starting.", failedText, true, false}},
		{"after an automatic update that did not start", startMode{updateFailed: true, background: true}, startFacts{failed: "9.9.9", marker: "0.9.0"},
			want{"", true, renameNever, "MPRP 3.0.0 starting in the background.", failedText, false, false}},
		{"--update-failed without a version", startMode{updateFailed: true}, startFacts{},
			want{"", false, renameNever, "MPRP 3.0.0 starting.", "", true, false}},
		{"a failed version without --update-failed", startMode{}, startFacts{failed: "9.9.9"},
			want{"", false, renameAtStart, "MPRP 3.0.0 starting.", "", true, false}},
		{"both update flags", startMode{afterUpdate: true, updateFailed: true}, startFacts{failed: "9.9.9"},
			want{"", false, renameNever, "MPRP 3.0.0 starting.", failedText, true, true}},
		{"the first start", startMode{}, startFacts{firstRun: true},
			want{"", false, renameAtStart, "MPRP 3.0.0 starting.", "", true, true}},
		{"the first start, in the background", startMode{background: true}, startFacts{firstRun: true},
			want{"", true, renameAtStart, "MPRP 3.0.0 starting in the background.", "", true, true}},
		{"the first start after an automatic update", startMode{afterUpdate: true}, startFacts{marker: "0.9.0", firstRun: true},
			want{"0.9.0", true, renameAfterHandOver, "MPRP 3.0.0 starting after updating itself from 0.9.0 in the background.", "", true, true}},
	}
	for _, c := range cases {
		p := planStart(c.m, c.f)
		got := want{p.autoFrom, p.background, p.rename, p.startLine(ver), p.failedLine(ver), p.opensWindow(true), p.opensWindow(false)}
		if got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
		if p.mode != c.m || p.firstRun != c.f.firstRun {
			t.Errorf("%s: the plan keeps the mode %+v and firstRun %v, has %+v and %v", c.name, c.m, c.f.firstRun, p.mode, p.firstRun)
		}
		if p.writesWait() != c.m.afterUpdate {
			t.Errorf("%s: writesWait %v, want it only after an update (%v)", c.name, p.writesWait(), c.m.afterUpdate)
		}
	}
}

// The command line as main reads it: --home takes the next argument whatever it is (the last one counts; at the end
// it is ignored), unknown arguments are skipped, and --version ends the reading.
func TestParseArgs(t *testing.T) {
	cases := []struct {
		args        []string
		m           startMode
		home        string
		setHome     bool
		showVersion bool
	}{
		{nil, startMode{}, "", false, false},
		{[]string{"--background"}, startMode{background: true}, "", false, false},
		{[]string{"--after-update"}, startMode{afterUpdate: true}, "", false, false},
		{[]string{"--update-failed", "--background"}, startMode{updateFailed: true, background: true}, "", false, false},
		{[]string{"--serve", "--after-update"}, startMode{serve: true, afterUpdate: true}, "", false, false},
		{[]string{"--home", "sample-folder"}, startMode{}, "sample-folder", true, false},
		{[]string{"--home", "--background"}, startMode{}, "--background", true, false},
		{[]string{"--background", "--home"}, startMode{background: true}, "", false, false},
		{[]string{"--home", "first", "--home", "second"}, startMode{}, "second", true, false},
		{[]string{"--home", ""}, startMode{}, "", true, false},
		{[]string{"--unknown", "--background", "sample"}, startMode{background: true}, "", false, false},
		{[]string{"--home", "sample-folder", "--version"}, startMode{}, "sample-folder", true, true},
		{[]string{"--background", "--version", "--after-update", "--home", "later"}, startMode{background: true}, "", false, true},
	}
	for _, c := range cases {
		m, home, setHome, showVersion := parseArgs(c.args)
		if m != c.m || home != c.home || setHome != c.setHome || showVersion != c.showVersion {
			t.Errorf("%q: got %+v home %q (%v) version %v, want %+v home %q (%v) version %v",
				c.args, m, home, setHome, showVersion, c.m, c.home, c.setHome, c.showVersion)
		}
		if m.updating() != (c.m.afterUpdate || c.m.updateFailed) {
			t.Errorf("%q: updating %v", c.args, m.updating())
		}
	}
}

// An install from before the welcome card has it marked as seen at start, and config.json is written byte for byte
// as it always was (recorded before Store.ChangeApp): the key order, the numbers' form and the keys the program does
// not know are kept.
func TestStartWritesMarkTheWelcomeSeen(t *testing.T) {
	dir := t.TempDir()
	old := `{"port":13579,"small":0.1,"app":{"sampleOther":1e21,"checkUpdates":false},"tail":"z"}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{st: st, log: func(slog.Level, string) {}}
	a.startWrites(false)
	b, err := os.ReadFile(st.File)
	if err != nil {
		t.Fatal(err)
	}
	const want = "{\n  \"port\": 13579,\n  \"small\": 0.1,\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": false,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": true,\n    \"sampleOther\": 1e+21\n  },\n  \"tail\": \"z\"\n}"
	if string(b) != want {
		t.Errorf("config.json is\n%s\nwant\n%s", b, want)
	}
}
