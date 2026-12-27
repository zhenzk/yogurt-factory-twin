package main

import (
	"os"
	"path/filepath"
	"strings"
)

const studioConcreteTexture = "builtin:concrete048-color"

// These are individually reviewed, shipped public visual assets only.
// Dynamic project assets must never be resolved through this function.
func (s *Server) studioBuiltinMeta(id string) (StudioAsset, bool) {
	if id == studioConcreteTexture {
		const p = "assets/textures/concrete048-color.jpg"
		a := StudioAsset{ID: id, Name: "工业混凝土地坪（ambientCG CC0）", Kind: "texture", URL: "/" + p}
		if f, e := os.Stat(filepath.Join(s.root, filepath.FromSlash(p))); e == nil {
			a.Size = int(f.Size())
		}
		return a, true
	}
	for _, n := range studioBuiltins {
		if id == "builtin:"+n {
			p := "assets/glb/" + n + ".glb"
			a := StudioAsset{ID: id, Name: studioBuiltinName(n), Kind: "model", URL: "/" + p}
			if f, e := os.Stat(filepath.Join(s.root, filepath.FromSlash(p))); e == nil {
				a.Size = int(f.Size())
			}
			return a, true
		}
	}
	return StudioAsset{}, false
}

func studioBuiltinKind(id string) string {
	if id == studioConcreteTexture {
		return "texture"
	}
	if strings.HasPrefix(id, "builtin:") {
		for _, n := range studioBuiltins {
			if id == "builtin:"+n {
				return "model"
			}
		}
	}
	return "invalid"
}
