package resolver

import (
	"testing"

	"github.com/mstipanov/stremio-jellyfin/internal/torrentio"
)

func TestSelectStreamsPrefersCached1080AndSkipsX265(t *testing.T) {
	in := []torrentio.Stream{
		{Name: "Torrentio", Title: "1080p x265", InfoHash: "a"},
		{Name: "Torrentio", Title: "1080p cached", InfoHash: "b"},
		{Name: "Torrentio", Title: "720p cached", InfoHash: "c"},
		{Name: "Torrentio", Title: "1080p cam", InfoHash: "d"},
	}
	out := selectStreams(in, "1080p", true)
	if len(out) != 3 {
		t.Fatalf("got %d streams, want 3", len(out))
	}
	if out[0].InfoHash != "b" {
		t.Fatalf("best = %q, want cached 1080p b", out[0].InfoHash)
	}
}

func TestBuildMagnetIsRaw(t *testing.T) {
	got := buildMagnet(torrentio.Stream{InfoHash: "ABC", Title: "My Movie"})
	want := "magnet:?xt=urn:btih:ABC&dn=My+Movie"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
