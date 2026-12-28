package main

import (
	"os"
	"path/filepath"
	"strings"
)

const studioConcreteTexture = "builtin:concrete048-color"

var studioBuiltinTextures = []struct{ Stem, Name string }{
	{"concrete048-color", "工业混凝土地坪（ambientCG CC0）"},
	{"epoxy-gray", "灰色环氧地坪"},
	{"epoxy-green", "绿色环氧地坪"},
	{"asphalt-industrial", "工业沥青道路"},
	{"concrete-fine", "细纹混凝土"},
	{"diamond-steel", "花纹防滑钢板"},
	{"brushed-steel", "拉丝不锈钢"},
	{"ribbed-metal", "压型金属板"},
	{"industrial-brick", "工业砖墙"},
}

// These are individually reviewed, shipped public visual assets only.
// Dynamic project assets must never be resolved through this function.
func (s *Server) studioBuiltinMeta(id string) (StudioAsset, bool) {
	for _, t := range studioBuiltinTextures {
		if id != "builtin:"+t.Stem {
			continue
		}
		p := "assets/textures/" + t.Stem + ".jpg"
		a := StudioAsset{ID: id, Name: t.Name, Kind: "texture", URL: "/" + p}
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
	for _, t := range studioBuiltinTextures {
		if id == "builtin:"+t.Stem {
			return "texture"
		}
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
