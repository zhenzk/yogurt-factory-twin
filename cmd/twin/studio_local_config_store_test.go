package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

type studioConfigFixture struct {
	URL     string
	Secret  string
	Enabled bool
}

func TestStudioLocalConfigStoreReopen(t *testing.T) {
	db := filepath.Join(t.TempDir(), "factory.db")
	s := newStudioLocalConfigStore(db)
	var a, m studioConfigFixture
	if found, e := s.Load("ai", &a); found || e != nil {
		t.Fatalf("empty: %v %v", found, e)
	}
	if _, e := os.Stat(db + ".settings"); !os.IsNotExist(e) {
		t.Fatal("empty read created directory")
	}
	ai := studioConfigFixture{"https://synthetic.invalid/v1", "unit-test-ai-secret", true}
	mqtt := studioConfigFixture{"tcp://127.0.0.1:12345", "synthetic-mqtt-password", true}
	if e := s.Save("ai", ai); e != nil {
		t.Fatal(e)
	}
	if e := s.Save("mqtt", mqtt); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"ai.enc", "mqtt.enc", "config.key"} {
		b, e := os.ReadFile(filepath.Join(s.dir, name))
		if e != nil {
			t.Fatal(e)
		}
		for _, p := range []string{ai.URL, ai.Secret, mqtt.Secret, mqtt.URL} {
			if bytes.Contains(b, []byte(p)) {
				t.Fatalf("plaintext in %s", name)
			}
		}
	}
	s = newStudioLocalConfigStore(db)
	if found, e := s.Load("ai", &a); !found || e != nil || a != ai {
		t.Fatalf("ai reload: %v %v", found, e)
	}
	if found, e := s.Load("mqtt", &m); !found || e != nil || m != mqtt {
		t.Fatalf("mqtt reload: %v %v", found, e)
	}
	ai.Secret = "replacement-test-secret"
	if e := s.Save("ai", ai); e != nil {
		t.Fatal(e)
	}
	if found, e := s.Load("ai", &a); !found || e != nil || a != ai {
		t.Fatal("replace and reread failed")
	}
	if e := s.Delete("ai"); e != nil {
		t.Fatal(e)
	}
	if found, e := s.Load("ai", &a); found || e != nil {
		t.Fatal("deleted record still present")
	}
	if found, e := s.Load("mqtt", &m); !found || e != nil || m != mqtt {
		t.Fatal("delete altered independent record")
	}
}
func TestStudioLocalConfigStoreTamperAndMissingKey(t *testing.T) {
	db := filepath.Join(t.TempDir(), "factory.db")
	s := newStudioLocalConfigStore(db)
	v := studioConfigFixture{"https://synthetic.invalid", "not-real-secret", true}
	var out studioConfigFixture
	if e := s.Save("ai", v); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(s.dir, "ai.enc")
	saved, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	damaged := append([]byte(nil), saved...)
	damaged[len(damaged)-1] ^= 1
	if e = os.WriteFile(p, damaged, 0600); e != nil {
		t.Fatal(e)
	}
	if found, e := s.Load("ai", &out); found || e == nil {
		t.Fatal("tamper accepted")
	}
	if e = s.Save("ai", v); e == nil {
		t.Fatal("tamper overwritten")
	}
	now, e := os.ReadFile(p)
	if e != nil || !bytes.Equal(now, damaged) {
		t.Fatal("tamper silently altered")
	}
	if e = s.Delete("ai"); e != nil {
		t.Fatal(e)
	}
	if e = s.Save("mqtt", v); e != nil {
		t.Fatal(e)
	}
	keypath := filepath.Join(s.dir, studioKeyFile)
	if e = os.Remove(keypath); e != nil {
		t.Fatal(e)
	}
	s = newStudioLocalConfigStore(db)
	if found, e := s.Load("mqtt", &out); found || e == nil {
		t.Fatal("missing key accepted")
	}
	if e = s.Save("mqtt", v); e == nil {
		t.Fatal("missing key regenerated on existing record")
	}
	if e = s.Save("ai", v); e == nil {
		t.Fatal("missing key regenerated despite different existing record")
	}
	if _, e = os.Stat(keypath); !os.IsNotExist(e) {
		t.Fatal("missing key recreated")
	}
	if e = s.Delete("mqtt"); e != nil {
		t.Fatal(e)
	}
	if e = s.Save("ai", v); e != nil {
		t.Fatal("explicit deletion failed to enable fresh record")
	}
}
func TestStudioLocalConfigStoreRejectCrossRecord(t *testing.T) {
	s := newStudioLocalConfigStore(filepath.Join(t.TempDir(), "factory.db"))
	v := studioConfigFixture{"https://synthetic.invalid", "not-real-secret", true}
	var out studioConfigFixture
	if e := s.Save("ai", v); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(s.dir, "ai.enc"))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(s.dir, "mqtt.enc"), b, 0600); e != nil {
		t.Fatal(e)
	}
	if found, e := s.Load("mqtt", &out); found || e == nil {
		t.Fatal("record substitution accepted")
	}
	if e = s.Save("../escape", v); e == nil {
		t.Fatal("arbitrary record name accepted")
	}
}
func TestStudioLocalConfigStoreRejectDirectoryLink(t *testing.T) {
	dir := t.TempDir()
	s := newStudioLocalConfigStore(filepath.Join(dir, "factory.db"))
	target := filepath.Join(dir, "another-dir")
	if e := os.Mkdir(target, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(target, s.dir); e != nil {
		t.Skip("symlink creation unavailable on this host")
	}
	if e := s.Save("ai", studioConfigFixture{}); e == nil {
		t.Fatal("directory link accepted")
	}
	entries, e := os.ReadDir(target)
	if e != nil || len(entries) != 0 {
		t.Fatal("link target modified")
	}
}

func TestStudioLocalConfigStoreWrongKey(t *testing.T) {
	a := newStudioLocalConfigStore(filepath.Join(t.TempDir(), "factory-a.db"))
	b := newStudioLocalConfigStore(filepath.Join(t.TempDir(), "factory-b.db"))
	v := studioConfigFixture{Secret: "synthetic"}
	var out studioConfigFixture
	if e := a.Save("ai", v); e != nil {
		t.Fatal(e)
	}
	if e := b.Save("ai", v); e != nil {
		t.Fatal(e)
	}
	wrong, e := os.ReadFile(filepath.Join(b.dir, studioKeyFile))
	if e != nil {
		t.Fatal(e)
	}
	keypath := filepath.Join(a.dir, studioKeyFile)
	if e = os.WriteFile(keypath, wrong, 0600); e != nil {
		t.Fatal(e)
	}
	if found, e := a.Load("ai", &out); found || e == nil {
		t.Fatal("wrong key accepted")
	}
	if e = a.Save("ai", v); e == nil {
		t.Fatal("wrong key overwrote record")
	}
	if e = a.Save("mqtt", v); e == nil {
		t.Fatal("wrong key accepted for independent record with surviving ciphertext")
	}
	if e = a.Delete("ai"); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(keypath); !os.IsNotExist(e) {
		t.Fatal("explicitly clearing final record didn't retire bad key")
	}
	if e = a.Save("ai", v); e != nil {
		t.Fatal(e)
	}
}

func TestStudioLocalConfigStoreBounded(t *testing.T) {
	s := newStudioLocalConfigStore(filepath.Join(t.TempDir(), "factory.db"))
	v := studioConfigFixture{Secret: string(bytes.Repeat([]byte("x"), 64<<10))}
	if e := s.Save("mqtt", v); e != nil {
		t.Fatal("validated certificate-sized JSON rejected:", e)
	}
	var out studioConfigFixture
	if found, e := s.Load("mqtt", &out); !found || e != nil || out != v {
		t.Fatal("certificate-sized configuration did not reload")
	}
	oversize := studioConfigFixture{Secret: string(bytes.Repeat([]byte("x"), studioConfigLimit+1))}
	if e := s.Save("mqtt", oversize); e == nil {
		t.Fatal("oversized record accepted")
	}
	if found, e := s.Load("mqtt", &out); !found || e != nil || out != v {
		t.Fatal("oversize damaged old record")
	}
}

func TestStudioLocalConfigStoreRejectParentLink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "parent-target")
	if e := os.Mkdir(target, 0700); e != nil {
		t.Fatal(e)
	}
	link := filepath.Join(dir, "parent-link")
	if e := os.Symlink(target, link); e != nil {
		t.Skip("symlink creation unavailable on this host")
	}
	s := newStudioLocalConfigStore(filepath.Join(link, "factory.db"))
	if e := s.Save("ai", studioConfigFixture{}); e == nil {
		t.Fatal("symlink parent accepted")
	}
	entries, e := os.ReadDir(target)
	if e != nil || len(entries) != 0 {
		t.Fatal("link target modified")
	}
}
