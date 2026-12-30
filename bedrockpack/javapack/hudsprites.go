package javapack

import (
	"bytes"
	"image"
)

// The pictures of the game's own HUD a pack replaces: Bedrock draws hearts, armour, food,
// bubbles, the crosshair and the jump bar with textures/ui files, Java with sprites of its own,
// which the converted pack replaces with the server's. Only what a server's pack has and the
// game's pack has not (or has otherwise): a pack that ships the game's own pictures again leaves
// Java's as they are.

// hudSpritePictures are Java's HUD sprites (textures/gui/sprites/hud/) and the Bedrock textures
// (textures/ui/) they show.
var hudSpritePictures = func() map[string]string {
	m := map[string]string{
		"armor_empty": "armor_empty", "armor_half": "armor_half", "armor_full": "armor_full",
		"food_empty": "hunger_background", "food_half": "hunger_half", "food_full": "hunger_full",
		"food_empty_hunger": "hunger_effect_background", "food_half_hunger": "hunger_effect_half", "food_full_hunger": "hunger_effect_full",
		"air": "bubble", "air_bursting": "bubble_pop", "air_empty": "bubble_empty",
		"crosshair":           "cross_hair",
		"jump_bar_background": "horse_jump_empty", "jump_bar_progress": "horse_jump_full",
		"heart/vehicle_container": "heart_background", "heart/vehicle_full": "horse_heart", "heart/vehicle_half": "horse_heart_half",
	}
	// Java's hearts by kind, with the Bedrock names of the whole and the half one; "flash" is
	// the white one of a heart just lost.
	kinds := []struct{ java, full, half, flash, flashHalf string }{
		{"", "heart", "heart_half", "heart_flash", "heart_flash_half"},
		{"poisoned_", "poison_heart", "poison_heart_half", "poison_heart_flash", "poison_heart_flash_half"},
		{"withered_", "wither_heart", "wither_heart_half", "wither_heart_flash", "wither_heart_flash_half"},
		{"frozen_", "freeze_heart", "freeze_heart_half", "freeze_heart_flash", "freeze_heart_flash_half"},
		{"absorbing_", "absorption_heart", "absorption_heart_half", "absorption_heart", "absorption_heart_half"},
	}
	for _, hard := range []struct{ java, dir string }{{"", ""}, {"hardcore_", "hardcore/"}} {
		container := "heart/container"
		if hard.java != "" {
			container += "_hardcore"
		}
		m[container], m[container+"_blinking"] = hard.dir+"heart_background", hard.dir+"heart_blink"
		for _, k := range kinds {
			at := "heart/" + k.java + hard.java
			m[at+"full"], m[at+"half"] = hard.dir+k.full, hard.dir+k.half
			m[at+"full_blinking"], m[at+"half_blinking"] = hard.dir+k.flash, hard.dir+k.flashHalf
		}
	}
	return m
}()

// hudSpriteSide is the most pixels a side of such a sprite (the client keeps them in memory).
const hudSpriteSide = 144

// hudSprites replaces Java's HUD sprites with the packs'.
func (b *builder) hudSprites() {
	done := map[string][]byte{}
	for java, name := range hudSpritePictures {
		path := "textures/ui/" + name
		data, ext, ok := b.packPicture(path)
		if !ok {
			continue
		}
		if g := b.in.GameUI; g != nil {
			if own, ok := g.File(path + ext); ok && bytes.Equal(own, data) {
				continue
			}
		}
		png, seen := done[java+"|"+path]
		if !seen {
			png = hudSprite(data, ext == ".tga", java == "crosshair")
			done[java+"|"+path] = png
		}
		if png == nil {
			b.res.Stats.miss("HUD sprite %s unreadable", path)
			continue
		}
		b.files["assets/minecraft/textures/gui/sprites/hud/"+java+".png"] = png
		b.res.Stats.Overrides++
	}
}

// packPicture is the picture at path (no extension) of the top pack that has one, and its
// extension.
func (b *builder) packPicture(path string) ([]byte, string, bool) {
	for i := len(b.in.Packs) - 1; i >= 0; i-- {
		for _, ext := range picExts {
			if data, ok := b.in.Packs[i].File(path + ext); ok {
				return data, ext, true
			}
		}
	}
	return nil, "", false
}

// hudSprite is the sprite of a picture's file, nil when it cannot be read. Bedrock draws its
// crosshair 16 units wide and Java 15: a picture of 16 (or a multiple) loses its last column and
// row, so that the others stay whole.
func hudSprite(data []byte, tga, crosshair bool) []byte {
	t := &uiTexture{data: data, tga: tga}
	img := t.decodeUpTo(1024)
	if img == nil || img.Bounds().Empty() {
		return nil
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if crosshair && w == h && w%16 == 0 {
		img = crop(img, image.Rect(0, 0, w/16*15, h/16*15))
		w, h = w/16*15, h/16*15
	}
	if side := max(w, h); side > hudSpriteSide && side <= 1024 && w > 0 && h > 0 {
		img = shrink(img, max(1, w*hudSpriteSide/side), max(1, h*hudSpriteSide/side))
	}
	var buf bytes.Buffer
	if encodePNG(&buf, img) != nil {
		return nil
	}
	return buf.Bytes()
}
