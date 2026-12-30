package main

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func staticFixture(t *testing.T, root, path, contents string) {
	t.Helper()
	dest := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func staticGET(t *testing.T, base, path, token string, want int, marker string) {
	t.Helper()
	req, err := http.NewRequest("GET", base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Twin-Token", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != want {
		t.Fatalf("%s got %d want %d: %s", path, resp.StatusCode, want, body)
	}
	if want == 200 && marker != "" && string(body) != marker {
		t.Fatalf("%s expected approved bytes, got %q", path, body)
	}
	if want != 200 && strings.Contains(string(body), "PRIVATE-FIXTURE") {
		t.Fatalf("%s leaked private bytes", path)
	}
}

func TestStudioStaticAllowlistHTTP(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "admin-only-fixture")
	t.Setenv("TWIN_VIEW_TOKEN", "view-only-fixture")
	root := t.TempDir()
	const private = "PRIVATE-FIXTURE"
	for _, p := range []string{".env", ".env.local", "factory-private.json", "operations-export.csv",
		"README.md", "css/studio-accounts.css", "css/studio-onboarding.css", "css/studio-ops13.css", "css/studio-portable.css", "css/studio-runtime-detail.css", "css/studio-scene-ai.css", "css/studio-visit-admin.css", "css/studio-visit.css", "css/studio.css", "js/studio-accounts.js", "js/studio-ai.js", "js/studio-home.js", "js/studio-mqtt-ui.js", "js/studio-onboarding.js", "js/studio-portable.js", "js/studio-release-archive.js", "js/studio-scene-ai.js", "js/studio-scene-commands.js", "js/studio-ui.js", "js/studio-view.js", "js/studio-visit-admin.js", "js/studio-visit.js", "js/studio.js", "ui/unlisted.js", "frontend/package.json", "frontend/src/editor.jsx", "frontend/dist/ui/secret.js", "config/private.json", "config/points/agv-points.json", "js/injected.js",
		"assets/glb/custom.glb", "assets/thumbnails/custom.png", "assets/studio-private.svg",
		"assets/glb/car.glb.b64", "other/index.html", "index.html.bak"} {
		staticFixture(t, root, p, private)
	}
	for p := range studioStaticFiles {
		staticFixture(t, root, p, "approved "+p)
	}
	for p := range studioDemoFiles {
		staticFixture(t, root, p, "demo "+p)
	}
	for p := range studioDemoConfig {
		staticFixture(t, root, p, "demo config "+p)
	}
	for _, n := range studioBuiltinNames {
		staticFixture(t, root, "assets/glb/"+n+".glb", "builtin "+n)
		staticFixture(t, root, "assets/thumbnails/"+n+".png", "thumbnail "+n)
	}
	s := &Server{root: root}
	ts := httptest.NewServer(http.HandlerFunc(s.route))
	defer ts.Close()
	for p := range studioStaticFiles {
		if p == "/studio-visit-page.html" {
			staticGET(t, ts.URL, p, "", 404, "")
			continue
		}
		marker := "approved " + p
		if p == "/factory.html" || p == "/studio-workshop.html" {
			marker = "approved /studio-runtime-page.html"
		}
		staticGET(t, ts.URL, p, "", 200, marker)
	}
	for _, n := range studioBuiltinNames {
		staticGET(t, ts.URL, "/assets/glb/"+n+".glb", "", 200, "builtin "+n)
		staticGET(t, ts.URL, "/assets/thumbnails/"+n+".png", "", 200, "thumbnail "+n)
	}
	for _, p := range []string{"/css/studio-accounts.css", "/css/studio-onboarding.css", "/css/studio-ops13.css", "/css/studio-portable.css", "/css/studio-runtime-detail.css", "/css/studio-scene-ai.css", "/css/studio-visit-admin.css", "/css/studio-visit.css", "/css/studio.css", "/js/studio-accounts.js", "/js/studio-ai.js", "/js/studio-home.js", "/js/studio-mqtt-ui.js", "/js/studio-onboarding.js", "/js/studio-portable.js", "/js/studio-release-archive.js", "/js/studio-scene-ai.js", "/js/studio-scene-commands.js", "/js/studio-ui.js", "/js/studio-view.js", "/js/studio-visit-admin.js", "/js/studio-visit.js", "/js/studio.js", "/ui/unlisted.js", "/frontend/package.json", "/frontend/src/editor.jsx", "/frontend/dist/ui/secret.js", "/.env", "/.env.local", "/factory-private.json", "/operations-export.csv", "/README.md",
		"/.ENV.LOCAL", "/factory-private.json.", "/factory-private.json%20", "/factory-private.json::$DATA",
		"/%2eenv.local", "/%252eenv.local", "/assets/glb/custom.glb", "/assets/glb/car.glb.b64",
		"/assets/thumbnails/custom.png", "/assets/studio-private.svg", "/js/injected.js", "/other/", "/other/index.html",
		"/assets/", "/js/", "/assets/glb/", "/config/private.json", "/config/points/agv-points.json",
		"/config/bindings.json", "/config/datasource.json", "/PLATFORM.HTML", "/platform.html.",
		"/platform.html%20", "/%70latform.html", "/platform%2ehtml", "/assets%2fglb/car.glb",
		"/assets%5cglb/car.glb", "/assets./glb/car.glb", "/assets/glb/../glb/car.glb",
		"/assets//glb/car.glb", "/assets/glb/car.glb/", "/assets/glb/car.glb::$DATA", "/STUDIO-VISIT-PAGE.HTML"} {
		staticGET(t, ts.URL, p, "", 404, "")
		staticGET(t, ts.URL, p, "admin-only-fixture", 404, "")
	}
	for p := range studioDemoFiles {
		staticGET(t, ts.URL, p, "", 404, "")
	}
	ts.Close()
	// Legacy JS fallback names are only retained under demo + existing
	// view authorization. Other files stay denied even in demo.
	ds := &Server{root: root, studioDemo: true}
	demo := httptest.NewServer(http.HandlerFunc(ds.route))
	defer demo.Close()
	for p := range studioDemoFiles {
		staticGET(t, demo.URL, p, "", 200, "demo "+p)
	}
	for p := range studioDemoConfig {
		staticGET(t, demo.URL, p, "", 403, "")
		staticGET(t, demo.URL, p, "view-only-fixture", 200, "demo config "+p)
	}
	for _, p := range []string{"/config/private.json", "/config/points/agv-points.json", "/.env.local", "/operations-export.csv"} {
		staticGET(t, demo.URL, p, "admin-only-fixture", 404, "")
	}
}

func TestStudioStaticLinksAndFallbackHTTP(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	staticFixture(t, outside, "platform.html", "PRIVATE-FIXTURE")
	staticFixture(t, outside, "glb/car.glb", "PRIVATE-FIXTURE")
	staticFixture(t, outside, "glb/car.glb.b64", base64.StdEncoding.EncodeToString([]byte("PRIVATE-FIXTURE")))
	staticFixture(t, root, "assets/glb/boiler.glb.b64", base64.StdEncoding.EncodeToString([]byte("approved fallback")))
	staticFixture(t, root, "assets/glb/agv.glb.b64", base64.StdEncoding.EncodeToString([]byte("PRIVATE-FIXTURE")))
	s := &Server{root: root}
	ts := httptest.NewServer(http.HandlerFunc(s.route))
	defer ts.Close()
	staticGET(t, ts.URL, "/assets/glb/boiler.glb", "", 200, "approved fallback")
	staticGET(t, ts.URL, "/assets/glb/boiler.glb.b64", "", 404, "")
	staticGET(t, ts.URL, "/assets/glb/agv.glb", "", 404, "")
	// File symbolic links may require extra Windows privileges.
	link := filepath.Join(root, "platform.html")
	if err := os.Symlink(filepath.Join(outside, "platform.html"), link); err == nil {
		staticGET(t, ts.URL, "/platform.html", "", 404, "")
	} else {
		t.Logf("file symlink unavailable: %v", err)
	}
	fallback := filepath.Join(root, "assets", "glb", "car.glb.b64")
	if err := os.Symlink(filepath.Join(outside, "glb", "car.glb.b64"), fallback); err == nil {
		staticGET(t, ts.URL, "/assets/glb/car.glb", "", 404, "")
	} else {
		t.Logf("fallback symlink unavailable: %v", err)
	}
	// Junctions are common on Windows and do not require symlink privileges.
	junctionRoot := t.TempDir()
	dest := filepath.Join(junctionRoot, "assets")
	var err error
	if runtime.GOOS == "windows" {
		var output []byte
		output, err = exec.Command("cmd", "/c", "mklink", "/J", dest, outside).CombinedOutput()
		if err != nil {
			t.Fatalf("could not exercise Windows junction: %v %s", err, output)
		}
	} else {
		err = os.Symlink(outside, dest)
	}
	if err != nil {
		t.Fatal(err)
	}
	js := &Server{root: junctionRoot}
	jt := httptest.NewServer(http.HandlerFunc(js.route))
	defer jt.Close()
	staticGET(t, jt.URL, "/assets/glb/car.glb", "", 404, "")
	// Remove regular model within synthetic outside fixture, then try b64 via junction.
	if err := os.Remove(filepath.Join(outside, "glb", "car.glb")); err != nil {
		t.Fatal(err)
	}
	staticGET(t, jt.URL, "/assets/glb/car.glb", "", 404, "")
}

func TestStudioStaticShippedManifest(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc((&Server{root: root, studioDemo: true}).route))
	defer ts.Close()
	// Real shipped JS/CSS/HTML and binary files must still be served.
	for p := range studioStaticFiles {
		if p != "/studio-visit-page.html" {
			staticGET(t, ts.URL, p, "", 200, "")
		}
	}
	for p := range studioDemoFiles {
		staticGET(t, ts.URL, p, "", 200, "")
	}
	for _, n := range studioBuiltinNames {
		staticGET(t, ts.URL, "/assets/glb/"+n+".glb", "", 200, "")
		staticGET(t, ts.URL, "/assets/thumbnails/"+n+".png", "", 200, "")
	}
}

func TestStudioLocalConfigNotStatic(t *testing.T) {
	root := t.TempDir()
	store := newStudioLocalConfigStore(filepath.Join(root, "synthetic.db"))
	if err := store.Save("ai", map[string]string{"credential": "fixture-only"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc((&Server{root: root}).route))
	defer ts.Close()
	for _, p := range []string{"/synthetic.db.settings/config.key", "/synthetic.db.settings/ai.enc"} {
		staticGET(t, ts.URL, p, "", 404, "")
	}
}
