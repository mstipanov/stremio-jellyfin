package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultIsUsable(t *testing.T) {
	c := Default()
	if c.TargetMovies != 500 || c.TargetSeries != 500 {
		t.Fatalf("unexpected targets: %d/%d", c.TargetMovies, c.TargetSeries)
	}
	if len(c.MovieCatalogs) == 0 || len(c.SeriesCatalogs) == 0 {
		t.Fatal("default catalogs are missing")
	}
	if c.SyncTime != "04:15" {
		t.Fatalf("sync time = %q", c.SyncTime)
	}
}

func TestValidateRejectsLocalhostBridge(t *testing.T) {
	c := Default()
	c.RealDebridToken = "x"
	c.BridgeBaseURL = "http://127.0.0.1:8101"
	if err := c.Validate(); err == nil {
		t.Fatal("localhost bridge should be rejected")
	}
}

func TestSaveLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	c := Default()
	c.RealDebridToken = "secret"
	c.BridgeBaseURL = "http://192.168.1.5:8101"
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0600 {
		t.Fatalf("mode = %o", st.Mode().Perm())
	}
	got, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("load: %v existed=%v", err, existed)
	}
	if got.RealDebridToken != "secret" {
		t.Fatal("token did not round-trip")
	}
}
