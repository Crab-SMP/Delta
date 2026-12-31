package javapack

import (
	"archive/zip"
	"bytes"
	"os"
	"strings"
	"testing"
)

// CRAB_PACK=<unpacked resource pack> CRAB_OUT=<zip> converts a real pack.
func TestCrabPack(t *testing.T) {
	dir := os.Getenv("CRAB_PACK")
	if dir == "" {
		t.Skip("CRAB_PACK not set")
	}
	src, err := ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Convert(&Input{Packs: []*Source{src}, FormIcons: true, MaxParts: 24})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("zip %.1f MB, stats %+v", float64(len(res.Zip))/1e6, res.Stats)
	glow := res.Entities["astral:glow"]
	if len(glow.Looks) != 27 {
		t.Errorf("glow looks: %d", len(glow.Looks))
	}
	seen := map[string]bool{}
	for _, l := range glow.Looks {
		seen[l.Ent.Model] = true
	}
	if len(seen) != 27 {
		t.Errorf("glow models: %d", len(seen))
	}
	logos := 0
	z, _ := zip.NewReader(bytes.NewReader(res.Zip), int64(len(res.Zip)))
	for _, f := range z.File {
		if strings.Contains(f.Name, "logo") && strings.HasSuffix(f.Name, ".mcmeta") {
			logos++
		}
	}
	t.Logf("moving logo textures %d, chest icons %d", logos, len(res.ChestIcons))
	if logos == 0 || len(res.ChestIcons) == 0 {
		t.Error("no logo or icon")
	}
	if out := os.Getenv("CRAB_OUT"); out != "" {
		_ = os.WriteFile(out, res.Zip, 0o644)
	}
}
