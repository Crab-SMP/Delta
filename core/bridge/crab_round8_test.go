package bridge

import (
	"math"
	"testing"

	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/delta/bedrockpack/particles"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const warnFile = `{"particle_effect": {"description": {"identifier": "t:warn", "basic_render_parameters": {"material": "particles_blend", "texture": "textures/warn"}},
	"components": {"minecraft:emitter_rate_instant": {"num_particles": 1}, "minecraft:emitter_lifetime_once": {"active_time": 0.1}, "minecraft:emitter_shape_point": {},
	"minecraft:particle_lifetime_expression": {"max_lifetime": "v.time"}, "minecraft:particle_appearance_billboard": {"size": ["v.radius", "v.radius"], "facing_camera_mode": "emitter_transform_xz",
	"uv": {"texture_width": 768, "texture_height": 64, "flipbook": {"base_UV": [0, 0], "size_UV": [64, 64], "step_UV": [64, 0], "max_frame": 12, "stretch_to_lifetime": true}}},
	"minecraft:particle_appearance_tinting": {"color": ["v.tint.r", "v.tint.g", "v.tint.b", 1]}}}}`

// TestSprite: a warning circle is a display that comes, changes and goes with the effect.
func TestSprite(t *testing.T) {
	p, take := fixPlayer(t)
	e, ok := particles.Parse([]byte(warnFile), nil)
	if !ok || !e.NeedsLive {
		t.Fatalf("%+v", e)
	}
	e.Live.Sheet, e.Live.Cols, e.Live.Rows = "delta:particle/warn", 12, 1
	p.rem.jpack = &javaPack{packBuild: &packBuild{res: &javapack.Result{}}}
	p.packEffects = particles.Set{"t:warn": e}
	vars := `[{"name":"variable.radius","value":{"type":"float","value":4.0}},{"name":"variable.time","value":{"type":"float","value":1.0}},
		{"name":"variable.tint","value":{"type":"member_array","value":[{"name":".r","value":{"type":"float","value":1.0}},{"name":".g","value":{"type":"float","value":0.5}},{"name":".b","value":{"type":"float","value":0.0}}]}}]`
	p.spawnParticleEffect(&packet.SpawnParticleEffect{ParticleName: "t:warn", Position: mgl32.Vec3{3, 1, 4}, EntityUniqueID: -1, MoLangVariables: protocol.Option([]byte(vars))})
	out := take()
	if count(out, latest.ClientboundPlayAddEntity) != 1 || count(out, latest.ClientboundPlaySetEntityData) != 1 || len(p.sprites) != 1 {
		t.Fatalf("%d packets, %d sprites", len(out), len(p.sprites))
	}
	sp := p.sprites[0]
	if l := sp.At(0); l.W != 4 || l.Colour != 0xff8000 || l.Tile != 0 || sp.At(19).Tile != 11 || sp.Life != 20 || l.At != [3]float64{3, 1, 4} {
		t.Errorf("look %+v, life %d, last tile %d", l, sp.Life, sp.At(19).Tile)
	}
	// It lies on the floor: what the picture faces (z) goes up, whatever its turn.
	for _, turn := range []float64{0, 70, 200} {
		ps := sp.pose(particles.Look{W: 1, H: 1, Turn: turn}, particles.Look{})
		q := mgl32.Quat{W: ps.Q[3], V: mgl32.Vec3{ps.Q[0], ps.Q[1], ps.Q[2]}}
		if up := q.Rotate(mgl32.Vec3{0, 0, 1}); math.Abs(float64(up[1]-1)) > 1e-4 {
			t.Errorf("turned %v it faces %v", turn, up)
		}
	}
	for range 21 {
		p.spriteTick()
	}
	out = take()
	if count(out, latest.ClientboundPlayRemoveEntities) != 1 || len(p.sprites) != 0 || count(out, latest.ClientboundPlaySetEntityData) < 8 {
		t.Errorf("does not change and go: %d packets, %d left", len(out), len(p.sprites))
	}
}

// TestTitleTimes: the times of a message of the engine do not end a title that is shown.
func TestTitleTimes(t *testing.T) {
	p, _ := movePlayer(t)
	title := func(action int32, text string, stay int32) {
		p.bedrockTitle(&packet.SetTitle{ActionType: action, Text: text, RemainDuration: stay})
	}
	stays := func() (out []int32) {
		for _, b := range sentIDs(p, latest.ClientboundPlaySetTitlesAnimation) {
			r := wire.NewReader(b)
			r.Int32()
			out = append(out, r.Int32())
		}
		p.java.out = nil
		return out
	}
	title(packet.TitleActionSetDurations, "", 40)
	title(packet.TitleActionSetTitle, "3", 0)
	if s := stays(); len(s) != 1 || s[0] != 40 {
		t.Errorf("a title stays %v", s)
	}
	title(packet.TitleActionSetDurations, "", 0)
	title(packet.TitleActionSetTitle, barMark+`{"i":"event","t":"Boss","p":1,"c":"red"}`, 0)
	p.giveTitleTimes()
	if s := stays(); len(s) != 0 {
		t.Errorf("the engine's message sends times %v", s)
	}
}
