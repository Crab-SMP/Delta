package javapack

import "strings"

// The text shaders of a pack carry two steps, run before a vertex is projected: the menu step
// (below) and the HUD overlay's (hudshader.go). One file has both, also when a pack needs only
// one of them.
//
// The menu step places the quads of a GPU menu. A menu is one line of the dialog's body, the
// body's first, whose glyphs have height 0; the shader moves and stretches each quad. A menu quad
// is one whose x is far left of the screen: a glyph is pushed 2048 GUI pixels left for each
// quarter pixel it lies below the line (yi, with 64 for the line itself, so 13 pixels above the
// line to 495 below it are reachable while a float still holds quarter pixels). The font's
// ascent, 7-8192*mode, gives the mode. The data is the text's shadow colour, which reaches the
// shader as the Color of a second quad standing 1 pixel right and down; the main quad has the
// marker colour #000FFF and is hidden. Modes (payload a r g b):
//
//	0 a glyph of the client's own fonts: its colour; only moved. The shadow of the client's
//	  unifont stands 0.5 pixels off, not 1, so the encoder adds those 0.5 to x and y.
//	1 picture: alpha, 12 bits width, 12 bits height (quarter pixels)
//	2 letter: side of the square (a<192: a/8, else a/2-72), colour
//	3 tinted picture: index of the tint, then width and height as 1
//	4 italic letter: as 2, the top edge side/8 pixels further right
//
// Corners come from the texture coordinate: the client puts a glyph's edges 0.01 texels inside
// its cell of the atlas, and gl_VertexID does not tell them. The atlas is 256 texels a side;
// multiplying by 4096 also reads the atlas a mod has made up to 4096. The line's own y may be
// above the screen (a scrolled body), hence the offset in the mode.
const gpuShaderFunc = `
// Delta GPU menus: the quads of a menu's line are placed and stretched from their shadow colour.
bool deltaGpu(inout vec3 pos, inout vec4 col, vec2 uv) {
    if (ProjMat[3].x != -1.0 || pos.x >= -16384.0) {
        return false;
    }
    ivec4 c = ivec4(col * 255.0 + 0.5);
    float middle = ceil(2.0 / ProjMat[0][0]) * 0.5;
    float yi = -floor((pos.x - middle + 1024.0) / 2048.0);
    float mode = floor((pos.y + 4096.0) / 8192.0);
    if (c == ivec4(0, 15, 255, 255) || mode < 0.0 || mode > 4.0) {
        pos = vec3(-9999.0);
        return true;
    }
    vec2 at = vec2(pos.x + 2048.0 * yi, pos.y - 8192.0 * mode + (yi - 64.0) * 0.25) - 1.0;
    if (mode == 0.0) {
        pos.xy = at;
        return true;
    }
    vec2 corner = step(0.5, fract(uv * 4096.0));
    vec2 size;
    if (mode == 2.0 || mode == 4.0) {
        float side = c.a < 192 ? float(c.a) / 8.0 : float(c.a) / 2.0 - 72.0;
        size = vec2(side);
        col = vec4(col.rgb, 1.0);
        if (mode == 4.0) {
            at.x += (1.0 - corner.y) * side * 0.125;
        }
    } else {
        size = vec2(float(c.r << 4 | c.g >> 4), float((c.g & 15) << 8 | c.b)) * 0.25;
        if (mode == 1.0) {
            col = vec4(1.0, 1.0, 1.0, col.a);
        } else if (c.a < 216) {
            col = vec4(vec3(float(c.a / 36), float(c.a / 6 % 6), float(c.a % 6)) / 5.0, 1.0);
        } else {
            col = vec4(vec3(float(c.a - 216) / 39.0), 1.0);
        }
    }
    pos.xy = at + corner * size;
    return true;
}
`

func init() { gpuShaderHook = (*builder).gpuShaders }

// gpuShaders writes the pack's text shaders for GPU menus. A pack with a HUD overlay has them
// already, with both steps.
func (b *builder) gpuShaders() {
	list := b.textShaderList()
	if _, ok := b.files[list[0].name()]; !ok {
		b.textShaders(hudShaderFunc(nil))
	}
}

func (b *builder) textShaderList() []hudShaderOverlay {
	if b.in.OldClients {
		return hudOldShaderOverlays
	}
	return hudShaderOverlays
}

// name is the shader's file in the pack.
func (o hudShaderOverlay) name() string {
	name := "assets/minecraft/shaders/core/text.vsh"
	if strings.HasPrefix(o.file, "rendertype_text") {
		name = "assets/minecraft/shaders/core/rendertype_text.vsh"
	}
	if o.dir != "" {
		name = o.dir + "/" + name
	}
	return name
}

// patchTextShader puts both steps into a version's vertex shader; hud is the HUD overlay's
// function (hudShaderFunc). A menu quad's colour is taken as it is, without the lightmap.
func patchTextShader(src, hud string) string {
	s := strings.ReplaceAll(src, "\r\n", "\n")
	s = strings.Replace(s, "void main() {", hud+gpuShaderFunc+"\nvoid main() {", 1)
	s = strings.Replace(s, "gl_Position = ProjMat * ModelViewMat * vec4(Position, 1.0);",
		`vec3 deltaPos = Position;
    vec4 deltaColor = Color;
    float deltaAlpha = 1.0;
    bool deltaMenu = deltaGpu(deltaPos, deltaColor, UV0);
    if (!deltaMenu) {
        deltaHud(deltaPos, deltaAlpha);
    }
    gl_Position = ProjMat * ModelViewMat * vec4(deltaPos, 1.0);`, 1)
	// The fog of the place the vertex ends at (menus start millions of pixels away).
	s = strings.ReplaceAll(s, "_distance(Position", "_distance(deltaPos")
	return strings.Replace(s, "    texCoord0 = UV0;", `    if (deltaMenu) {
        vertexColor = deltaColor;
    }
    vertexColor.a *= deltaAlpha;
    texCoord0 = UV0;`, 1)
}

// textShaders writes every version's text shader, the base one and the pack overlays'.
func (b *builder) textShaders(hud string) {
	for _, o := range b.textShaderList() {
		src, err := hudShaderFiles.ReadFile("hudshaders/" + o.file)
		if err != nil {
			continue
		}
		name := o.name()
		if _, done := b.files[name]; !done && o.dir != "" {
			e := map[string]any{"directory": o.dir, "min_format": o.min, "max_format": o.max}
			if b.in.OldClients {
				e["formats"] = []int{o.min, o.max}
			}
			b.hudOverlayDirs = append(b.hudOverlayDirs, e)
		}
		b.files[name] = []byte(patchTextShader(string(src), hud))
	}
}
