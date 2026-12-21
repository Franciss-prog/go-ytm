package notify

import "testing"

func TestFormat(t *testing.T) {
	tests := []struct {
		name   string
		format string
		title  string
		artist []string
		album  string
		want   string
	}{
		{"default", "{title} — {artist}", "Song", []string{"Band"}, "LP", "Song — Band"},
		{"two artists", "{title} — {artist}", "Song", []string{"A", "B"}, "", "Song — A, B"},
		{"no artist", "{title} — {artist}", "Song", nil, "", "Song — "},
		{"album", "{artist} / {album}", "Song", []string{"A"}, "LP", "A / LP"},
		{"unknown placeholder", "{title} ({year})", "Song", nil, "", "Song ({year})"},
		{"empty format", "", "Song", []string{"A"}, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Format(tt.format, tt.title, tt.artist, tt.album); got != tt.want {
				t.Errorf("Format = %q, want %q", got, tt.want)
			}
		})
	}
}
