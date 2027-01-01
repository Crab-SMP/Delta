package bridge

import jitem "github.com/ezchr/go-mcjava/item"

const contentsSlots = 27 // of a shulker box; Java refuses more than 256

// contents gives a shulker box (or a chest picked with what is in it) its items, which Java lists under its name.
func (p *Player) contents(nbt map[string]any, js *jitem.Stack) {
	list, _ := nbt["Items"].([]any)
	if len(list) == 0 {
		return
	}
	var slots [contentsSlots]jitem.Stack
	last := -1
	for _, v := range list {
		m, _ := v.(map[string]any)
		name, _ := m["Name"].(string)
		slot, _ := nbtNum(m["Slot"])
		count, _ := nbtNum(m["Count"])
		if name == "" || slot < 0 || slot >= contentsSlots || count <= 0 {
			continue
		}
		p.stackOf(m, &slots[slot])
		last = max(last, int(slot))
	}
	if last >= 0 {
		js.SetContainer(slots[:last+1])
	}
}
