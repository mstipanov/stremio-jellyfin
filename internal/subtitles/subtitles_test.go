package subtitles

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTargetFromFile(t *testing.T) {
	dir := t.TempDir()
	movie := filepath.Join(dir, "movie.strm")
	if err := os.WriteFile(movie, []byte("http://host:8101/play/movie/tt0111161\n"), 0644); err != nil {
		t.Fatal(err)
	}
	typ, id, ok := targetFromFile(movie)
	if !ok || typ != "movie" || id != "tt0111161" {
		t.Fatalf("movie: %q %q %v", typ, id, ok)
	}
	ep := filepath.Join(dir, "ep.strm")
	if err := os.WriteFile(ep, []byte("http://host:8101/play/series/tt0903747/1/2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	typ, id, ok = targetFromFile(ep)
	if !ok || typ != "series" || id != "tt0903747:1:2" {
		t.Fatalf("series: %q %q %v", typ, id, ok)
	}
}

func TestPickAliases(t *testing.T) {
	subs := []Subtitle{{Lang: "hr", URL: "u"}}
	if _, ok := pick(subs, "hrv"); !ok {
		t.Fatal("hrv should match hr")
	}
}
