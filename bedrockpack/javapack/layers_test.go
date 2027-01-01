package javapack

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

// solid is a texture with something to see.
func solid(t *testing.T) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A pack's player entity adds its conditional render controllers as player layers, and a custom
// entity's further controllers are its layers; the game's own player controllers and outline
// materials are left out.
func TestLayers(t *testing.T) {
	client := func(id, rcs string) []byte {
		return []byte(`{"format_version":"1.10.0","minecraft:client_entity":{"description":{"identifier":"` + id + `",
			"materials":{"default":"entity_alphatest","rim":"my_outline"},"textures":{"default":"textures/entity/a","hat":"textures/entity/b"},
			"geometry":{"default":"geometry.t_body","hat":"geometry.t_hat"},"render_controllers":[` + rcs + `]}}}`)
	}
	cube := `"cubes":[{"origin":[-4,24,-4],"size":[8,8,8],"uv":[0,0]}]`
	files := map[string][]byte{
		"manifest.json":         []byte(`{"header":{"name":"T"}}`),
		"textures/entity/a.png": solid(t),
		"textures/entity/b.png": solid(t),
		"entity/mob.json":       client("t:mob", `"controller.render.t.body",{"controller.render.t.hat":"q.property('t:hat') == 1"},"controller.render.t.rim"`),
		"entity/player.json": client("minecraft:player", `{"controller.render.player.third_person":"!variable.is_first_person"},
			{"controller.render.t.hat":"q.property('t:hat') == 1"}`),
		"render_controllers/t.json": []byte(`{"format_version":"1.8.0","render_controllers":{
			"controller.render.t.body":{"geometry":"Geometry.default","textures":["Texture.default"],"materials":[{"*":"Material.default"}]},
			"controller.render.t.hat":{"geometry":"Geometry.hat","textures":["Texture.hat"],"materials":[{"*":"Material.default"}]},
			"controller.render.t.rim":{"geometry":"Geometry.hat","textures":["Texture.hat"],"materials":[{"*":"Material.rim"}]}}}`),
		"models/entity/t.geo.json": []byte(`{"format_version":"1.12.0","minecraft:geometry":[
			{"description":{"identifier":"geometry.t_body","texture_width":64,"texture_height":64},"bones":[{"name":"head","pivot":[0,24,0],` + cube + `}]},
			{"description":{"identifier":"geometry.t_hat","texture_width":64,"texture_height":64},"bones":[{"name":"head","pivot":[0,24,0],` + cube + `}]}]}`),
	}
	z := zipOf(t, files)
	s, err := ReadSource(bytes.NewReader(z), int64(len(z)), "u", "1", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Convert(&Input{Packs: []*Source{s}})
	if err != nil {
		t.Fatal(err)
	}
	mob := res.Entities["t:mob"]
	if len(mob.Layers) != 1 || mob.Layers[0].When != "q.property('t:hat') == 1" || mob.Layers[0].Entity.Model == "" {
		t.Fatalf("mob layers %+v", mob.Layers)
	}
	if len(res.PlayerLayers) != 1 || res.PlayerLayers[0].Entity.Model == "" {
		t.Fatalf("player layers %+v", res.PlayerLayers)
	}
	if _, ok := res.Entities["minecraft:player"]; ok {
		t.Fatal("the player is not a custom entity")
	}
}

// A controller whose part_visibility picks it (one colour of many) is shown only under that
// condition, the first one too: the entity then has no model of its own.
func TestLayersByPartVisibility(t *testing.T) {
	rc := func(colour string) string {
		return `"controller.render.t.` + colour + `":{"geometry":"Geometry.default","textures":["Texture.` + colour + `"],"materials":[{"*":"Material.default"}],
			"part_visibility":[{"*":"q.property('t:colour') == '` + colour + `'"}]}`
	}
	files := map[string][]byte{
		"manifest.json":         []byte(`{"header":{"name":"T"}}`),
		"textures/entity/a.png": solid(t),
		"textures/entity/b.png": solid(t),
		"entity/glow.json": []byte(`{"format_version":"1.10.0","minecraft:client_entity":{"description":{"identifier":"t:glow",
			"materials":{"default":"entity_beam_additive"},"textures":{"default":"textures/entity/b","red":"textures/entity/a","blue":"textures/entity/b"},
			"geometry":{"default":"geometry.t"},"render_controllers":["controller.render.t.red","controller.render.t.blue"]}}}`),
		"render_controllers/t.json": []byte(`{"format_version":"1.8.0","render_controllers":{` + rc("red") + `,` + rc("blue") + `}}`),
		"models/entity/t.geo.json": []byte(`{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.t","texture_width":64,"texture_height":64},
			"bones":[{"name":"b","pivot":[0,0,0],"cubes":[{"origin":[-4,0,-4],"size":[8,8,8],"uv":[0,0]}]}]}]}`),
	}
	z := zipOf(t, files)
	s, err := ReadSource(bytes.NewReader(z), int64(len(z)), "u", "1", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Convert(&Input{Packs: []*Source{s}})
	if err != nil {
		t.Fatal(err)
	}
	e := res.Entities["t:glow"]
	if e.Model != "" || len(e.Layers) != 2 {
		t.Fatalf("model %q, layers %+v", e.Model, e.Layers)
	}
	for i, want := range []string{"q.property('t:colour') == 'red'", "q.property('t:colour') == 'blue'"} {
		if l := e.Layers[i]; l.When != want || !l.Entity.FullBright {
			t.Fatalf("layer %d: %+v", i, l)
		}
	}
}
