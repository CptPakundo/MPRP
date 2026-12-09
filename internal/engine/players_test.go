package engine_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/pipe/pipetest"
)

// fakeMpv is an mpv-style IPC endpoint (named pipe on Windows, Unix socket elsewhere) answering get_property.
type fakeMpv struct {
	path   string
	mu     sync.Mutex
	values map[string]any
	subs   []io.Writer // connections that asked to observe a property (they get events)
	wmu    sync.Mutex  // one write at a time on a connection
}

// event sends an mpv event line (such as {"event":"seek"}) to every connection that observes a property.
func (f *fakeMpv) event(line string) {
	f.mu.Lock()
	subs := append([]io.Writer(nil), f.subs...)
	f.mu.Unlock()
	f.wmu.Lock()
	defer f.wmu.Unlock()
	for _, w := range subs {
		w.Write([]byte(line + "\n"))
	}
}

// watchers is how many connections observe a property.
func (f *fakeMpv) watchers() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.subs) }

func newFakeMpv(t *testing.T, values map[string]any) *fakeMpv {
	f := &fakeMpv{path: pipetest.Path(t), values: values}
	ln, err := pipetest.Listen(f.path)
	if err != nil {
		t.Skip("cannot listen for the fake mpv: " + err.Error())
	}
	var conns []io.ReadWriteCloser
	var cmu sync.Mutex
	t.Cleanup(func() {
		ln.Close()
		cmu.Lock()
		for _, c := range conns {
			c.Close()
		}
		cmu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			cmu.Lock()
			conns = append(conns, c)
			cmu.Unlock()
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeMpv) set(k string, v any) { f.mu.Lock(); f.values[k] = v; f.mu.Unlock() }

func (f *fakeMpv) serve(c io.ReadWriteCloser) {
	defer c.Close()
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var req struct {
			Command []any `json:"command"`
			ID      int   `json:"request_id"`
		}
		if json.Unmarshal(line, &req) != nil || len(req.Command) < 2 {
			continue
		}
		if req.Command[0] == "observe_property" { // mpv answers with the current value at once
			f.mu.Lock()
			f.subs = append(f.subs, c)
			v := f.values["pause"]
			f.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"event": "property-change", "id": 1, "name": "pause", "data": v})
			f.wmu.Lock()
			c.Write(append(b, '\n'))
			f.wmu.Unlock()
			continue
		}
		f.mu.Lock()
		v, ok := f.values[fmt.Sprint(req.Command[1])]
		f.mu.Unlock()
		out := map[string]any{"request_id": req.ID, "error": "success", "data": v}
		if !ok {
			out = map[string]any{"request_id": req.ID, "error": "property unavailable"}
		}
		b, _ := json.Marshal(out)
		f.wmu.Lock()
		_, err = c.Write(append(b, '\n'))
		f.wmu.Unlock()
		if err != nil {
			return
		}
	}
}

// deadPort is a port of the test's in-memory network (netFor) where no web interface answers, so it counts as off.
// The test holds the port for its whole run and hangs up on every connection, as a closed web interface would.
func deadPort(t *testing.T) int {
	ln := netFor(t).listen()
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	return ln.addr.Port
}

func pipeEngine(t *testing.T, port int, pipes []engine.PlayerPipe) (*engine.Engine, *disc, *logs) {
	return newTestEngine(t, withPort(port), withPipes(pipes), shortPause)
}

func lastDetails(d *disc) string {
	l := d.list()
	if len(l) == 0 {
		return ""
	}
	act, _ := l[len(l)-1]["activity"].(map[string]any)
	if act == nil {
		return ""
	}
	return fmt.Sprint(act["details"], " | ", act["state"])
}

func TestMpvOverItsPipe(t *testing.T) {
	t.Parallel()
	m := newFakeMpv(t, map[string]any{
		"path": `D:\Videos\Movies\Sample Movie (2001).mkv`, "filename": "Sample Movie (2001).mkv",
		"pause": false, "time-pos": 60.0, "duration": 1500.0, "speed": 1.0, "idle-active": false,
	})
	e, d, l := pipeEngine(t, deadPort(t), []engine.PlayerPipe{{ID: core.Mpv, Path: m.path, Events: true}})
	e.Start()
	eventually(t, "mpv shown", func() bool { s := e.Status(); return s.NowPlaying != nil && s.Player == "mpv" && s.PlayerAnswers })
	if !l.has("mpv detected.") {
		t.Error("the log should name mpv")
	}
	eventually(t, "activity sent", func() bool { return len(d.list()) > 0 && !isClear(d) })
	act := d.list()[len(d.list())-1]["activity"].(map[string]any)
	if assets, _ := act["assets"].(map[string]any); assets == nil || assets["large_text"] != "mpv" {
		t.Errorf("mpv should be named as such, not as Media Player Classic: %v", act["assets"])
	}

	m.set("pause", true)
	eventually(t, "paused", func() bool { return e.Status().Paused })

	m.set("idle-active", true)
	eventually(t, "cleared when mpv goes idle", func() bool { return isClear(d) && e.Status().NowPlaying == nil })
	if !e.Status().PlayerAnswers {
		t.Error("an idle mpv is still a reachable player")
	}
}

func TestWebInterfaceWinsOverPipes(t *testing.T) {
	t.Parallel()
	web := newMPC(t)
	m := newFakeMpv(t, map[string]any{"path": "/v/other.mkv", "pause": false, "idle-active": false})
	e, _, _ := pipeEngine(t, web.port, []engine.PlayerPipe{{ID: core.Mpv, Path: m.path, Events: true}})
	e.Start()
	eventually(t, "MPC-HC shown", func() bool { s := e.Status(); return s.NowPlaying != nil && s.Player == "MPC-HC" })

	web.set(func(m *mpc) { m.down = true }) // MPC-HC closes: mpv is picked up
	eventually(t, "switched to mpv", func() bool { return e.Status().Player == "mpv" })
}

// An idle player that is open must not hide another one that plays.
func TestPlayingPlayerWinsOverIdleOnes(t *testing.T) {
	t.Parallel()
	web := newMPC(t)
	web.set(func(m *mpc) { m.state = -1 }) // MPC-HC open, nothing playing
	qt := newFakeMpv(t, map[string]any{"idle-active": true})
	m := newFakeMpv(t, map[string]any{"path": `D:\Videos\Sample Movie (2001).mkv`, "pause": false, "time-pos": 5.0, "duration": 600.0, "speed": 1.0, "idle-active": false})
	e, _, _ := pipeEngine(t, web.port, []engine.PlayerPipe{{ID: core.MPCQT, Path: qt.path}, {ID: core.Mpv, Path: m.path, Events: true}})
	e.Start()
	eventually(t, "mpv shown", func() bool { s := e.Status(); return s.NowPlaying != nil && s.Player == "mpv" })

	m.set("idle-active", true) // mpv stops too: the first player that answers is reported, nothing shown
	eventually(t, "back to the idle MPC-HC", func() bool { s := e.Status(); return s.Player == "MPC-HC" && s.NowPlaying == nil })

	web.set(func(m *mpc) { m.state = 2 }) // MPC-HC plays again: it is asked first
	eventually(t, "MPC-HC shown", func() bool { s := e.Status(); return s.NowPlaying != nil && s.Player == "MPC-HC" })
}

// A paused player that is left open must not hide another one that plays; once nothing plays, the paused one is shown.
func TestPlayingPlayerWinsOverPausedOne(t *testing.T) {
	t.Parallel()
	web := newMPC(t)
	web.set(func(m *mpc) { m.state = 1 }) // MPC-HC open and paused
	m := newFakeMpv(t, map[string]any{"path": `D:\Videos\Sample Movie (2001).mkv`, "pause": false, "time-pos": 5.0, "duration": 600.0, "speed": 1.0, "idle-active": false})
	e, _, _ := pipeEngine(t, web.port, []engine.PlayerPipe{{ID: core.Mpv, Path: m.path, Events: true}})
	e.Start()
	eventually(t, "mpv shown", func() bool { s := e.Status(); return s.NowPlaying != nil && s.Player == "mpv" && !s.Paused })

	m.set("idle-active", true) // mpv stops: the paused MPC-HC is reported again
	eventually(t, "back to the paused MPC-HC", func() bool { s := e.Status(); return s.Player == "MPC-HC" && s.Paused })
}

// A song in one player does not hide a video in another; alone, it is shown as "Listening to" with its own name.
func TestMusicIsListening(t *testing.T) {
	t.Parallel()
	song := newFakeMpv(t, map[string]any{"path": `D:\Music\01 Sample Artist - Sample Song.flac`, "pause": false, "time-pos": 5.0, "duration": 200.0, "speed": 1.0, "idle-active": false})
	video := newFakeMpv(t, map[string]any{"path": `D:\Videos\Sample Movie (2001).mkv`, "pause": false, "time-pos": 5.0, "duration": 600.0, "speed": 1.0, "idle-active": false})
	e, d, _ := pipeEngine(t, deadPort(t), []engine.PlayerPipe{{ID: core.Mpv, Path: song.path, Events: true}, {ID: core.MPCQT, Path: video.path}})
	e.Start()
	eventually(t, "the video shown", func() bool { s := e.Status(); return s.NowPlaying != nil && s.Player == "MPC-QT" })

	video.set("idle-active", true) // only the song is left
	eventually(t, "the song shown", func() bool { s := e.Status(); return s.Player == "mpv" && s.NowPlaying != nil })
	eventually(t, "sent as Listening", func() bool {
		l := d.list()
		if len(l) == 0 {
			return false
		}
		act, _ := l[len(l)-1]["activity"].(map[string]any)
		return act != nil && act["type"] == float64(2) && act["name"] == "01 Sample Artist - Sample Song"
	})
	eventually(t, "the window's preview says Listening to", func() bool { p := e.Status().Preview; return p != nil && p.Listening })
}

func TestMissingPipesMeanNoPlayer(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, _, l := pipeEngine(t, deadPort(t), []engine.PlayerPipe{{ID: core.MPCQT, Path: pipetest.Path(t) + "-none"}})
		e.Start()
		time.Sleep(700 * time.Millisecond)
		if s := e.Status(); s.PlayerAnswers || s.Player != "" || s.NowPlaying != nil {
			t.Errorf("nothing listens, yet %+v", s)
		}
		if l.has("detected") {
			t.Error("nothing should be detected")
		}
	})
}

// MPC-QT imitates MPC-HC's page with quirks: "playbackRate" (meaningless), state 3 while seeking, raw "&".
func TestMpcQtWebPageQuirks(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		var mu sync.Mutex
		state := 2
		srv := newMemServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			st := state
			mu.Unlock()
			fmt.Fprintf(w, `<html><head><title>MPC-HC WebServer - Variables</title></head><body class="page-variables">
       <p id="file">Sample Movie & Friends (2001) 1080p.mkv</p>
       <p id="filepath">C:/Videos/Movies/Sample Movie & Friends (2001) 1080p.mkv</p>
       <p id="filedir">C:/Videos/Movies</p>
       <p id="state">%d</p>
       <p id="position">60000</p>
       <p id="duration">900000</p>
       <p id="playbackRate">1.24611e-306</p>
</body></html>`, st)
		}))
		defer srv.Close()
		port, _ := strconv.Atoi(srv.URL[len("http://127.0.0.1:"):])
		e, d, _ := pipeEngine(t, port, nil)
		e.Start()
		eventually(t, "MPC-QT shown", func() bool { s := e.Status(); return s.NowPlaying != nil && s.Player == "MPC-QT" })
		eventually(t, "activity sent", func() bool { return len(d.list()) > 0 && !isClear(d) })
		act := d.list()[len(d.list())-1]["activity"].(map[string]any)
		ts, _ := act["timestamps"].(map[string]any)
		if ts == nil {
			t.Fatalf("no timestamps: %v", act)
		}
		start, end := ts["start"].(float64), ts["end"].(float64)
		if span := end - start; span < 800000 || span > 1000000 {
			t.Errorf("the progress bar must use normal speed: span %v ms", span)
		}
		if *e.Status().NowPlaying == "" || e.Status().Player != "MPC-QT" {
			t.Error("wrong status")
		}

		n := len(d.list())
		mu.Lock()
		state = 3 // seeking
		mu.Unlock()
		time.Sleep(800 * time.Millisecond)
		if isClear(d) || e.Status().NowPlaying == nil {
			t.Errorf("a seek must not clear the status (%d -> %d activities)", n, len(d.list()))
		}
	})
}
func TestMpcQtPipePreferredOverItsWebPage(t *testing.T) {
	t.Parallel()
	srv := newMemServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body class="page-variables"><p id="file">Web.Name.mkv</p><p id="state">2</p><p id="position">1000</p><p id="duration">900000</p><p id="playbackRate">1.24611e-306</p></body></html>`)
	}))
	defer srv.Close()
	port, _ := strconv.Atoi(srv.URL[len("http://127.0.0.1:"):])
	q := newFakeMpv(t, map[string]any{"path": `C:\Videos\Pipe.Name.mkv`, "pause": false, "time-pos": 1.0, "duration": 900.0, "speed": 1.5, "idle-active": false})
	e, d, _ := pipeEngine(t, port, []engine.PlayerPipe{{ID: core.MPCQT, Path: q.path}})
	e.Start()
	eventually(t, "shown from the pipe", func() bool { s := e.Status(); return s.NowPlaying != nil && s.Player == "MPC-QT" })
	eventually(t, "activity sent", func() bool { return len(d.list()) > 0 && !isClear(d) })
	ts := d.list()[len(d.list())-1]["activity"].(map[string]any)["timestamps"].(map[string]any)
	if span := ts["end"].(float64) - ts["start"].(float64); span < 590000 || span > 610000 {
		t.Errorf("1.5x speed from the pipe should give a 600 s bar, got %v ms", span)
	}
}
