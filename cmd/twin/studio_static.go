package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"

	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Only reviewed, shipped frontend artifacts may be exposed. Never add a
// directory wildcard, operator-generated file, or upload path to this list.
var studioStaticFiles = map[string]bool{
	// Reviewed procedural thumbnails rendered from actual region geometry.
	"/assets/thumbnails/region-parking.png":      true,
	"/assets/thumbnails/region-road.png":         true,
	"/assets/thumbnails/region-green.png":        true,
	"/assets/thumbnails/region-fence.png":        true,
	"/assets/thumbnails/region-wall.png":         true,
	"/assets/thumbnails/region-gate.png":         true,
	"/assets/thumbnails/region-lamp.png":         true,
	"/assets/thumbnails/region-tree.png":         true,
	"/assets/thumbnails/region-pool.png":         true,
	"/assets/thumbnails/region-chimney.png":      true,
	"/assets/thumbnails/region-solar.png":        true,
	"/assets/thumbnails/region-solarcarport.png": true,
	"/assets/thumbnails/region-windturbine.png":  true,
	"/assets/thumbnails/region-coolingtower.png": true,
	"/assets/thumbnails/region-wastewater.png":   true,
	"/assets/thumbnails/region-substation.png":   true,
	"/assets/thumbnails/region-firepool.png":     true,
	"/assets/thumbnails/region-piperack.png":     true,
	"/assets/thumbnails/region-trestle.png":      true,
	"/assets/thumbnails/region-silos.png":        true,
	"/assets/thumbnails/region-charger.png":      true,
	"/platform.html":                             true, "/factory.html": true, "/studio-workshop.html": true,
	"/studio-runtime-page.html": true, "/studio-visit-page.html": true,
	"/css/arco.css": true, "/assets/textures/concrete048-color.jpg": true,
	"/assets/textures/epoxy-gray.jpg": true, "/assets/textures/epoxy-green.jpg": true, "/assets/textures/asphalt-industrial.jpg": true, "/assets/textures/concrete-fine.jpg": true, "/assets/textures/diamond-steel.jpg": true, "/assets/textures/brushed-steel.jpg": true, "/assets/textures/ribbed-metal.jpg": true, "/assets/textures/industrial-brick.jpg": true,
	"/js/studio-renderer.js": true,
	"/js/studio-runtime.js":  true,

	"/js/vendor/three.bundle.js": true,
	"/assets/studio-icons.svg":   true, "/assets/studio-mark.svg": true,
}

var studioDemoFiles = map[string]bool{
	"/index.html": true, "/workshop.html": true, "/device.html": true, "/admin.html": true,
	"/css/app.css": true, "/js/admin.js": true, "/js/data.js": true, "/js/device.js": true,
	"/js/nav.js": true, "/js/overview.js": true, "/js/perf.js": true, "/js/points-registry.js": true,
	"/js/scene.js": true, "/js/workshop.js": true, "/js/workshops.js": true,
}

// Legacy JS has explicit JSON fallback fetches. Exactly these two
// files, and only in demo under the established business-view access rules.
var studioDemoConfig = map[string]bool{
	"/config/bindings.json": true, "/config/datasource.json": true,
}

// Immutable built-in release assets; operator models use authenticated APIs.
var studioBuiltinNames = []string{
	"agv", "aircompressor", "boiler", "car", "chiller", "cip", "cip-realistic", "coldstore", "conveyor",
	"energybuilding", "factorybuilding", "fermenter", "filler", "homogenizer", "palletizer",
	"pasteurizer", "silo", "truck", "warehousebuilding", "officebuilding", "site-sign", "firehydrant", "landscapetree", "sanitaryskid", "cipdualskid", "platecoolerskid", "palletrack",
}

var studioBuiltinFallbacks = map[string]bool{
	// Reviewed procedural thumbnails rendered from actual region geometry.
	"/assets/thumbnails/region-parking.png":      true,
	"/assets/thumbnails/region-road.png":         true,
	"/assets/thumbnails/region-green.png":        true,
	"/assets/thumbnails/region-fence.png":        true,
	"/assets/thumbnails/region-wall.png":         true,
	"/assets/thumbnails/region-gate.png":         true,
	"/assets/thumbnails/region-lamp.png":         true,
	"/assets/thumbnails/region-tree.png":         true,
	"/assets/thumbnails/region-pool.png":         true,
	"/assets/thumbnails/region-chimney.png":      true,
	"/assets/thumbnails/region-solar.png":        true,
	"/assets/thumbnails/region-solarcarport.png": true,
	"/assets/thumbnails/region-windturbine.png":  true,
	"/assets/thumbnails/region-coolingtower.png": true,
	"/assets/thumbnails/region-wastewater.png":   true,
	"/assets/thumbnails/region-substation.png":   true,
	"/assets/thumbnails/region-firepool.png":     true,
	"/assets/thumbnails/region-piperack.png":     true,
	"/assets/thumbnails/region-trestle.png":      true,
	"/assets/thumbnails/region-silos.png":        true,
	"/assets/thumbnails/region-charger.png":      true,
	"/assets/textures/epoxy-gray.jpg":            true, "/assets/textures/epoxy-green.jpg": true, "/assets/textures/asphalt-industrial.jpg": true, "/assets/textures/concrete-fine.jpg": true, "/assets/textures/diamond-steel.jpg": true, "/assets/textures/brushed-steel.jpg": true, "/assets/textures/ribbed-metal.jpg": true, "/assets/textures/industrial-brick.jpg": true,
	"/assets/glb/aircompressor.glb": true, "/assets/glb/boiler.glb": true,
	"/assets/glb/car.glb": true, "/assets/glb/chiller.glb": true,
	"/assets/glb/homogenizer.glb": true, "/assets/glb/pasteurizer.glb": true,
	"/assets/glb/silo.glb": true, "/assets/glb/truck.glb": true,
	"/assets/glb/officebuilding.glb": true,
	"/assets/glb/site-sign.glb":      true, "/assets/glb/firehydrant.glb": true, "/assets/glb/landscapetree.glb": true,
}

func studioBuiltinPublic(path string) bool {
	for _, t := range studioBuiltinTextures {
		if path == "/assets/textures/"+t.Stem+".jpg" {
			return true
		}
	}
	for _, name := range studioBuiltinNames {
		if path == "/assets/glb/"+name+".glb" || path == "/assets/thumbnails/"+name+".png" {
			return true
		}
	}
	return false
}

var errStudioUnsafeStatic = errors.New("unsafe static path")

// Check each path component without following links, including Windows
// reparse points, then ensure canonical target stays within canonical root.
// Deployment files/root must be writable only by trusted service operators;
// this is not a sandbox for concurrent malicious local filesystem mutation.
func readStudioStatic(root, path string) ([]byte, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	canonicalRoot, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	rootInfo, err := os.Stat(canonicalRoot)
	if err != nil {
		return nil, err
	}
	if !rootInfo.IsDir() {
		return nil, errStudioUnsafeStatic
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	target := canonicalRoot
	var info os.FileInfo
	for i, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") ||
			strings.ContainsAny(part, "\\:%") || strings.TrimRight(part, " .") != part {
			return nil, errStudioUnsafeStatic
		}
		target = filepath.Join(target, part)
		info, err = os.Lstat(target)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || studioStaticReparse(info) {
			return nil, errStudioUnsafeStatic
		}
		if i < len(parts)-1 && !info.IsDir() {
			return nil, errStudioUnsafeStatic
		}
	}
	if info == nil || !info.Mode().IsRegular() {
		return nil, errStudioUnsafeStatic
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(canonicalRoot, realTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) ||
		filepath.IsAbs(rel) {
		return nil, errStudioUnsafeStatic
	}
	// Check that the opened object is the validated object.
	f, err := os.Open(realTarget)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, errStudioUnsafeStatic
	}
	const maxStatic = 32 << 20
	if opened.Size() > maxStatic {
		return nil, fmt.Errorf("static file too large")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxStatic+1))
	if len(data) > maxStatic {
		return nil, fmt.Errorf("static file too large")
	}
	return data, err
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request, path string) {
	// URL.Path is already decoded. No second decode, clean, case fold,
	// directory fallback or alias is permitted at this filesystem boundary.
	if r.URL.RawPath != "" || strings.ContainsAny(path, "\\%") {
		http.NotFound(w, r)
		return
	}
	if path == "/studio-visit-page.html" && !strings.HasPrefix(r.URL.Path, "/visit/") {
		visitError(w, 404, "")
		return
	}
	allowed := studioStaticFiles[path] || studioBuiltinPublic(path)
	if s.studioDemo {
		allowed = allowed || studioDemoFiles[path]
		if studioDemoConfig[path] {
			if _, e := checkRead(r); e != nil {
				deny(w, e)
				return
			}
			allowed = true
		}
	}
	if !allowed {
		http.NotFound(w, r)
		return
	}
	data, err := readStudioStatic(s.root, path)
	// Fallback only for declared shipped b64 counterparts; do not read
	// arbitrary .b64 files or fallback on an unsafe path.
	if errors.Is(err, os.ErrNotExist) && studioBuiltinFallbacks[path] {
		var raw []byte
		raw, err = readStudioStatic(s.root, path+".b64")
		if err == nil {
			data, err = base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		}
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ext := filepath.Ext(path)
	ctype := "application/octet-stream"
	switch ext {
	case ".glb":
		ctype = "model/gltf-binary"
	case ".html":
		ctype = "text/html; charset=utf-8"
	case ".js":
		ctype = "text/javascript; charset=utf-8"
	case ".css":
		ctype = "text/css; charset=utf-8"
	case ".json":
		ctype = "application/json; charset=utf-8"
	case ".svg":
		ctype = "image/svg+xml"
	case ".png":
		ctype = "image/png"
	case ".jpg":
		ctype = "image/jpeg"
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("X-Content-Type-Options", "nosniff")
	if ext == ".html" || ext == ".js" || ext == ".json" {
		h.Set("Cache-Control", "no-store")
	} else {
		h.Set("Cache-Control", "max-age=3600")
	}
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(200)
	_, _ = w.Write(data)
}
