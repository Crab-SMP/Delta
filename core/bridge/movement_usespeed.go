package bridge

import (
	"strings"

	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/wire"

	"delta/core/internal/bdsphys"
)

// How much an item in use slows. The server goes by the item's own movement modifier, squared, and ends a sprint
// when that slows enough. The Java client goes by the use_effects of the item's stack (0.2 for every item but
// the spears), so the stack is given the server's: both walk alike from the first tick.

// serverSprintLeast is the input a sprint goes on with.
const serverSprintLeast = 0.7071

// useModifier is the movement modifier of an item as the server has it: its own, else the usual one.
func (p *Player) useModifier(name string) float32 {
	if p.win != nil {
		if m, ok := p.items().modifiers[name]; ok {
			return min(max(m, 0.001), 1) // 0 would read as nothing in use
		}
	}
	if strings.HasSuffix(name, "_spear") {
		return 1
	}
	return bdsphys.UseDefault
}

// modifier is that of the item last used.
func (u *itemUse) modifier() float32 {
	if u.mod == 0 {
		return bdsphys.UseDefault
	}
	return u.mod
}

// endsSprint reports whether the server ends a sprint while that item is used.
func (u *itemUse) endsSprint() bool {
	k := u.modifier()
	return k*k < serverSprintLeast
}

// useEffects is what the item's stack tells the Java client of its use. ok false: nothing, Java's own counts.
func (p *Player) useEffects(name string) (speed float32, sprint, ok bool) {
	if !hungerFoods[name] && !slowUses[name] && name != "minecraft:crossbow" && name != "minecraft:goat_horn" {
		if p.win == nil {
			return 0, false, false
		}
		t := p.items()
		if _, ok := t.modifiers[name]; !ok && t.custom[t.ids[name]].useAnim == 0 {
			return 0, false, false
		}
	}
	k := p.useModifier(name)
	return k * k, k*k >= serverSprintLeast, true
}

// setUseEffects puts it on a stack.
func (p *Player) setUseEffects(name string, js *jitem.Stack) {
	speed, sprint, ok := p.useEffects(name)
	if !ok {
		return
	}
	var w wire.Writer
	w.Bool(sprint)
	w.Bool(true) // interact_vibrations
	w.Float32(speed)
	js.SetRaw(jitem.CompUseEffects, w.B)
}

// javaUseSpeed is the factor the Java client slows by while it uses the item (0: its usual 0.2).
func (p *Player) javaUseSpeed(name string) float64 {
	if speed, _, ok := p.useEffects(name); ok {
		return float64(speed)
	}
	if strings.HasSuffix(name, "_spear") {
		return 1
	}
	return 0
}

// endSprintForUse ends the Java client's sprint when the server does for an item in use: Java starts no sprint
// then, but sprints on with one it has.
func (p *Player) endSprintForUse() {
	m := &p.mv
	if m.sprinting && m.use.endsSprint() && !m.sim.srv.Swimming {
		p.stopJavaSprint()
	}
}
