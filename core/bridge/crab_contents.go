package bridge

import (
	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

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
		meta, _ := nbtNum(m["Damage"])
		in := protocol.ItemStack{Count: uint16(count), ItemType: protocol.ItemType{NetworkID: p.items().ids[name], MetadataValue: uint32(meta)}}
		if tag, ok := m["tag"].(map[string]any); ok {
			in.NBTData = make(map[string]any, len(tag))
			for k, v := range tag {
				if k != "Items" { // no boxes within boxes
					in.NBTData[k] = v
				}
			}
		}
		st := &slots[slot]
		if in.NetworkID != 0 {
			p.javaStack(in, st)
		} else {
			st.Count, st.ID, st.ItemName = int32(count), javaPaper, jitem.Text{Text: prettyName(name)}
			st.Add(jitem.CompItemName)
		}
		last = max(last, int(slot))
	}
	if last >= 0 {
		js.SetContainer(slots[:last+1])
	}
}
