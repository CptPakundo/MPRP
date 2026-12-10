package engine

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/songtags"
)

// songWait is how long a check waits for the tags of a file whose read it has just started. A file on a network drive
// that does not answer must not hold the check loop (Hide, the pause clock): the check goes on with the file name.
const songWait = time.Second

// songReader gives the words of the song file that plays, read once per file and never on the check loop's time. One
// read is in flight at most, whatever files come and go: while one hangs, nothing else is read. The answer of a read
// for a file that no longer plays is dropped. A file with no tags is an answer too (an empty Song), not read again.
type songReader struct {
	read func(path string) core.Song // nil: songtags.Read; tests replace it
	late func()                      // called when a read ends that its check no longer waits for

	mu   sync.Mutex
	path string     // the file that plays; song is its words, nil while they are not read
	song *core.Song // the last answer for path
	busy bool
}

// get is the words of the song at path: at once when they are read; else the read is started and waited for up to
// songWait (or the end of ctx). Not ready: nil; s.late is called once the read ends, and that check finds them.
func (s *songReader) get(ctx context.Context, path string) *core.Song {
	s.mu.Lock()
	if path != s.path {
		s.path, s.song = path, nil
	}
	if s.song != nil || s.busy {
		defer s.mu.Unlock()
		return s.song
	}
	s.busy = true
	done := make(chan struct{})
	read := s.read
	if read == nil {
		read = songtags.Read
	}
	go func() {
		defer close(done)
		song := readSafely(read, path)
		s.mu.Lock()
		s.busy = false
		if s.path == path {
			s.song = &song
		}
		s.mu.Unlock()
	}()
	s.mu.Unlock()
	select {
	case <-done:
	case <-time.After(songWait):
		go func() { <-done; s.late() }()
	case <-ctx.Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != path {
		return nil
	}
	return s.song
}

// forget drops the words kept: no song plays any more, and the file may have new tags when it plays again.
func (s *songReader) forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path, s.song = "", nil
}

// readSafely reads the tags of one file. A file that makes the reader panic has no tags: off the check loop nothing else
// catches a panic, and it would end the program.
func readSafely(read func(string) core.Song, path string) (song core.Song) {
	defer func() {
		if recover() != nil {
			song = core.Song{}
		}
	}()
	return read(path)
}

// songPath is where the tags of the song that plays are, "" when this computer cannot know: the player's folder must
// be known and the path whole.
func songPath(info *core.Info) string {
	path := filepath.Join(info.FullDir, info.File)
	if info.FullDir == "" || !filepath.IsAbs(path) {
		return ""
	}
	return path
}

// withSong gives info the words of its song file when the player gave none. ready is false while they are still being
// read: info is then as it was.
func (e *Engine) withSong(ctx context.Context, info *core.Info) (with *core.Info, ready bool) {
	if !info.IsSong() {
		e.songs.forget()
		return info, true
	}
	path := songPath(info)
	if info.Song != nil || path == "" {
		return info, true
	}
	song := e.songs.get(ctx, path)
	if song == nil {
		return info, false
	}
	copied := *info
	copied.Song = song
	return &copied, true
}

// listed reports whether the Never show list holds what plays: its path, where a server keeps it, or what a song says
// about itself (title, artist, album).
func listed(info *core.Info, entries []string) bool {
	if core.MatchesHideList(info.File, info.FullDir, entries) {
		return true
	}
	texts := info.Where
	if s := info.Song; s != nil {
		texts = append(append([]string(nil), texts...), s.Title, s.Artist, s.Album)
	}
	for _, t := range texts {
		if core.MatchesHideList(t, "", entries) {
			return true
		}
	}
	return false
}
