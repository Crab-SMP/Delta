package javapack

import (
	"archive/zip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// textShaderFiles are the shader files of a pack made by calls, each call of the builder's in turn.
func textShaderFiles(old bool, calls ...string) *builder {
	b := &builder{in: &Input{OldClients: old}, files: map[string][]byte{}}
	lays := []hudLayout{{x: lin{0.5, 0}, y: lin{1, -30}, sx: "1.0", sy: "1.0", alpha: 1}}
	for _, c := range calls {
		if c == "hud" {
			b.hudShaders(lays)
		} else {
			b.gpuShaders()
		}
	}
	return b
}

// Every version's file carries the menu step and the HUD's once, whatever the pack needs.
func TestTextShaderSteps(t *testing.T) {
	once := []string{"bool deltaGpu(", "void deltaHud(", "deltaGpu(deltaPos, deltaColor, UV0)", "deltaHud(deltaPos, deltaAlpha)",
		"gl_Position = ProjMat * ModelViewMat * vec4(deltaPos, 1.0);", "vertexColor = deltaColor;", "vertexColor.a *= deltaAlpha;", "void main() {"}
	for _, old := range []bool{false, true} {
		list := hudShaderOverlays
		if old {
			list = hudOldShaderOverlays
		}
		for _, calls := range [][]string{{"gpu"}, {"hud"}, {"hud", "gpu"}, {"gpu", "hud"}, {"gpu", "gpu"}} {
			b := textShaderFiles(old, calls...)
			if len(b.files) != len(list) || len(b.hudOverlayDirs) != len(list)-1 {
				t.Errorf("old %v %v: %d files, %d overlays", old, calls, len(b.files), len(b.hudOverlayDirs))
			}
			for _, o := range list {
				s := string(b.files[o.name()])
				for _, part := range once {
					if n := strings.Count(s, part); n != 1 {
						t.Errorf("old %v %v %s: %q %d times", old, calls, o.name(), part, n)
					}
				}
				if strings.Contains(s, "_distance(Position") || strings.Contains(s, "vec4(Position") {
					t.Errorf("old %v %v %s: the old position is left", old, calls, o.name())
				}
				if hud := strings.Contains(s, "case 1:"); hud != strings.Contains(strings.Join(calls, " "), "hud") {
					t.Errorf("old %v %v %s: HUD elements %v", old, calls, o.name(), hud)
				}
			}
		}
	}
}

// TestTextShadersCompile runs glslangValidator over every produced shader against the files of
// real clients: DELTA_GLSLANG is the program, DELTA_MC_JARS a folder of <version>/client.jar.
func TestTextShadersCompile(t *testing.T) {
	tool, jars := os.Getenv("DELTA_GLSLANG"), os.Getenv("DELTA_MC_JARS")
	if tool == "" || jars == "" {
		t.Skip("DELTA_GLSLANG and DELTA_MC_JARS not set")
	}
	versions := map[string][]string{ // the clients that read each file
		"rendertype_text_1_21_4.vsh": {"1.21.4", "1.21.5"},
		"rendertype_text_1_21_6.vsh": {"1.21.6", "1.21.8"},
		"rendertype_text_1_21_9.vsh": {"1.21.9", "1.21.11"},
		"rendertype_text_26_1.vsh":   {"26.1", "26.1.2"},
		"text_26_2.vsh":              {"26.2"},
		"text_26_3.vsh":              {"26.3"},
		"text_26_4.vsh":              {"26.4", "26.4.1"},
	}
	// The defines the clients build their variants of the shader with.
	variants := func(file string) [][]string {
		switch file {
		case "text_26_2.vsh", "text_26_3.vsh":
			return [][]string{nil, {"IS_GUI"}, {"IS_GUI", "IS_GRAYSCALE"}, {"IS_SEE_THROUGH"}}
		case "text_26_4.vsh":
			return [][]string{nil, {"AFFECTED_BY_FOG_AND_LIGHT"}, {"IS_GRAYSCALE"}}
		}
		return [][]string{nil}
	}
	imports := regexp.MustCompile(`(?m)^[ \t]*#(?:moj_import|include) <minecraft:([^>]+)>.*$`)
	versionLine := regexp.MustCompile(`(?m)^#version.*$`)
	n := 0
	for _, old := range []bool{false, true} {
		b := textShaderFiles(old, "hud")
		list := hudShaderOverlays
		if old {
			list = hudOldShaderOverlays
		}
		for _, o := range list {
			for _, v := range versions[o.file] {
				z, err := zip.OpenReader(filepath.Join(jars, v, "client.jar"))
				if err != nil {
					t.Logf("%s: %v", v, err)
					continue
				}
				read := func(name string) string {
					f, err := z.Open("assets/minecraft/shaders/" + name)
					if err != nil {
						t.Fatalf("%s: %v", v, err)
					}
					defer f.Close()
					data, _ := io.ReadAll(f)
					return strings.ReplaceAll(string(data), "\r\n", "\n")
				}
				var resolve func(s string) string
				resolve = func(s string) string {
					return imports.ReplaceAllStringFunc(s, func(line string) string {
						name := imports.FindStringSubmatch(line)[1]
						return resolve(versionLine.ReplaceAllString(read("include/"+name), ""))
					})
				}
				dir := t.TempDir()
				frag := "core/rendertype_text.fsh"
				if strings.HasPrefix(o.file, "text_") {
					frag = "core/text.fsh"
				}
				for _, defs := range variants(o.file) {
					d := ""
					for _, name := range defs {
						d += "\n#define " + name
					}
					write := func(name, s string) string {
						s = versionLine.ReplaceAllStringFunc(s, func(l string) string { return l + d })
						p := filepath.Join(dir, name)
						os.WriteFile(p, []byte(resolve(s)), 0o644)
						return p
					}
					vsh := write("text.vert", string(b.files[o.name()]))
					fsh := write("text.frag", read(frag))
					targets := [][]string{{"-l"}}
					if strings.HasPrefix(o.file, "text_") { // 26.2 and later also have a Vulkan backend
						targets = append(targets, []string{"-V", "-R", "--amb", "--aml", "-l"})
					}
					for _, target := range targets {
						cmd := exec.Command(tool, append(target, vsh, fsh)...)
						cmd.Dir = dir // -V writes its output where it runs
						if out, err := cmd.CombinedOutput(); err != nil {
							t.Errorf("%s for %s %v %v: %v\n%s", o.file, v, defs, target, err, out)
						}
						n++
					}
				}
				z.Close()
			}
		}
	}
	if n == 0 {
		t.Fatal("no jars")
	}
	t.Logf("%d programs compiled and linked", n)
}
