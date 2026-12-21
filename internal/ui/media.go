package ui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Franciss-Prog/go-ytm/internal/art"
	"github.com/Franciss-Prog/go-ytm/internal/keys"
	"github.com/Franciss-Prog/go-ytm/internal/player"
	"github.com/Franciss-Prog/go-ytm/internal/queue"
)

// Media status values in MediaSnapshot.Status.
const (
	MediaStopped = "stopped"
	MediaPlaying = "playing"
	MediaPaused  = "paused"
)

// MediaSnapshot is what the OS (MPRIS) shows for the current playback.
type MediaSnapshot struct {
	Status   string // MediaStopped, MediaPlaying or MediaPaused
	Position time.Duration
	Duration time.Duration
	Volume   float64 // 0..1
	Shuffle  bool
	Repeat   string // off, all or one
	VideoID  string
	Title    string
	Artists  []string
	Album    string
	ArtURL   string
	URL      string
	CanNext  bool
	CanPrev  bool
}

// equal reports whether everything visible to the OS matches.
func (s MediaSnapshot) equal(o MediaSnapshot) bool {
	return s.Status == o.Status && s.Position == o.Position && s.Duration == o.Duration &&
		s.Volume == o.Volume && s.Shuffle == o.Shuffle && s.Repeat == o.Repeat &&
		s.VideoID == o.VideoID && s.Title == o.Title && s.Album == o.Album &&
		s.ArtURL == o.ArtURL && s.URL == o.URL && s.CanNext == o.CanNext &&
		s.CanPrev == o.CanPrev && slices.Equal(s.Artists, o.Artists)
}

// Media publishes the playback state to the OS. Publish must not block.
type Media interface{ Publish(MediaSnapshot) }

// MediaCommandMsg runs a control coming from the OS (MPRIS) inside Update.
// Command is one of play, pause, toggle, stop, next, previous, seek,
// position, volume, shuffle, loop or quit.
type MediaCommandMsg struct {
	Command  string
	Offset   time.Duration // seek: relative offset
	Position time.Duration // position: absolute position
	Volume   float64       // volume: 0..1
	Shuffle  bool          // shuffle
	Loop     string        // loop: off, all or one
}

// mediaSnapshot builds the snapshot from the live model state.
func (m *Model) mediaSnapshot() MediaSnapshot {
	st := m.bar.st
	q := m.pb.q
	s := MediaSnapshot{
		Position: max(st.Position, 0),
		Duration: max(st.Duration, 0),
		Volume:   float64(st.Volume) / 100,
		Shuffle:  q.Shuffle(),
		Repeat:   q.Repeat().String(),
		CanNext:  q.Remaining() > 0 || q.Repeat() != queue.RepeatOff,
		CanPrev:  q.CurrentIndex() > 0 || st.Position > restartThreshold,
	}
	switch {
	case st.Item.IsZero() || st.Status == player.Stopped || st.Status == player.Error || st.Status == player.Crashed:
		s.Status = MediaStopped
	case st.Paused || st.Status == player.Paused:
		s.Status = MediaPaused
	default:
		s.Status = MediaPlaying
	}
	if st.Item.IsZero() {
		return s
	}
	s.VideoID = st.Item.ID
	t, ok := q.Current()
	switch {
	case ok && t.VideoID == st.Item.ID:
		s.Title = t.Title
		for _, a := range t.Artists {
			s.Artists = append(s.Artists, a.Name)
		}
		if t.Album != nil {
			s.Album = t.Album.Name
		}
		if t.ThumbnailURL != "" {
			s.ArtURL = art.URL(t.ThumbnailURL, artFetchPx)
		}
		if t.Duration > 0 && s.Duration == 0 {
			s.Duration = t.Duration
		}
	case m.bar.now.VideoID == st.Item.ID:
		s.Title = m.bar.now.Title
		if m.bar.now.Artist != "" {
			s.Artists = []string{m.bar.now.Artist}
		}
		s.Album = m.bar.now.Album
	default:
		s.Title = st.Item.Title
	}
	if s.Title == "" {
		s.Title = st.Item.Title
	}
	s.URL = "https://music.youtube.com/watch?v=" + s.VideoID
	return s
}

// syncMedia publishes the playback state to the OS when it changed.
func (m *Model) syncMedia() {
	if m.o.Media == nil {
		return
	}
	s := m.mediaSnapshot()
	if s.equal(m.mediaLast) {
		return
	}
	m.mediaLast = s
	m.o.Media.Publish(s)
}

// mediaCommand runs a control from the OS like the matching keypress.
func (m *Model) mediaCommand(msg MediaCommandMsg) tea.Cmd {
	switch msg.Command {
	case "quit":
		return m.global(keys.Action{Name: "quit"})
	case "toggle":
		return m.playback(keys.Action{Name: "play_pause"})
	case "next":
		return m.queueAction("next_track")
	case "previous":
		return m.queueAction("previous_track")
	case "shuffle":
		if m.pb.q.Shuffle() != msg.Shuffle {
			return m.queueAction("toggle_shuffle")
		}
		return nil
	case "loop":
		r := queue.ParseRepeat(msg.Loop)
		if m.pb.q.Repeat() != r {
			m.pb.q.SetRepeat(r)
			return m.queueEdited()
		}
		return nil
	}
	p := m.o.Player
	if p == nil {
		return nil
	}
	var err error
	switch msg.Command {
	case "play":
		if m.bar.st.Item.IsZero() {
			if cmd, ok := m.startRestored(); ok {
				return cmd
			}
			return nil
		}
		err = p.Play()
	case "pause":
		err = p.Pause()
	case "stop":
		err = p.Pause()
		if err == nil {
			err = p.Seek(0, player.SeekAbsolute)
		}
	case "seek":
		err = p.Seek(msg.Offset, player.SeekRelative)
	case "position":
		err = p.Seek(msg.Position, player.SeekAbsolute)
	case "volume":
		v := int(msg.Volume*100 + 0.5)
		m.bar.st.Volume = v
		err = p.SetVolume(v)
	}
	if err != nil {
		m.log.Warn("ui: media command failed", "cmd", msg.Command, "err", err)
	}
	return nil
}
