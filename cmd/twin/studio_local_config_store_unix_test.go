//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStudioLocalConfigStorePermissions(t *testing.T) {
	s := newStudioLocalConfigStore(filepath.Join(t.TempDir(), "factory.db"))
	v := studioConfigFixture{Secret: "synthetic"}
	var out studioConfigFixture
	if e := s.Save("ai", v); e != nil {
		t.Fatal(e)
	}
	for _, x := range []struct {
		path string
		mode os.FileMode
	}{{s.dir, 0700}, {filepath.Join(s.dir, "ai.enc"), 0600}, {filepath.Join(s.dir, studioKeyFile), 0600}} {
		i, e := os.Stat(x.path)
		if e != nil || i.Mode().Perm() != x.mode {
			t.Fatal("wrong private mode")
		}
	}
	p := filepath.Join(s.dir, studioKeyFile)
	if e := os.Chmod(p, 0644); e != nil {
		t.Fatal(e)
	}
	if found, e := s.Load("ai", &out); found || e == nil {
		t.Fatal("insecure key accepted")
	}
	if e := s.Save("ai", v); e == nil {
		t.Fatal("insecure key accepted for writes")
	}
	if e := os.Chmod(p, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Chmod(s.dir, 0755); e != nil {
		t.Fatal(e)
	}
	if e := s.Save("ai", v); e == nil {
		t.Fatal("insecure directory accepted")
	}
}
