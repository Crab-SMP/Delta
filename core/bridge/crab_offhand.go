package bridge

import (
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Using what is in the off hand: bows, crossbows, food, potions, pearls, tridents, shields, rockets. Since 1.26.70
// (experiment offhand_parity) BDS takes a use with the hand in it, as Java has it. A Java client asks for the main hand
// first and for the off hand when that did nothing, the order BDS has too.

// offItem is what the player has in the off hand.
func (p *Player) offItem() protocol.ItemInstance {
	return p.win.auth[slotKey{protocol.ContainerOffhand, 0}]
}

// inUse is the item in the hand that was used last, and that hand.
func (p *Player) inUse() (protocol.ItemInstance, byte) {
	if p.mv.use.off {
		return p.offItem(), protocol.HandSlotOffHand
	}
	return p.HeldItem(), protocol.HandSlotMainHand
}

// useOffItem is useItem with the off hand.
func (p *Player) useOffItem() {
	held, m := p.offItem(), &p.mv
	if held.Stack.Count == 0 || m.use.srv && !m.use.off {
		return
	}
	name := p.itemName(held.Stack.NetworkID)
	m.use.off = true
	if p.cannotEat(name) {
		p.sendUsingFlags(false)
		return
	}
	m.use.start = true
	p.Write(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
		ActionType:       protocol.UseItemActionClickAir,
		TriggerType:      protocol.TriggerTypePlayerInput,
		BlockFace:        -1,
		HotBarSlot:       int32(p.win.held),
		HeldItem:         held,
		Position:         vec32(p.eyePos()),
		ClientPrediction: protocol.ClientPredictionSuccess,
		Hand:             protocol.HandSlotOffHand,
	}})
	p.useSent(name)
}

// releaseUse tells the server that the client let go of the item in use. For the off hand the slot is the off hand's own
// one, 0: with the hotbar's it was taken only while the first slot was held, and with any other the server went on using
// the item and held its player at that speed until the next use.
func (p *Player) releaseUse() {
	w, u := p.win, &p.mv.use
	used, hand := p.inUse()
	slot := w.held
	if u.off && u.again != 2 {
		slot = 0
	}
	p.Write(&packet.InventoryTransaction{TransactionData: &protocol.ReleaseItemTransactionData{
		ActionType:   protocol.ReleaseItemActionRelease,
		HotBarSlot:   int32(slot),
		HeldItem:     used,
		HeadPosition: vec32(p.eyePos()),
		Hand:         hand,
	}})
}

const releaseTries = 3

// releaseTick lets go once more when the server still says its player uses an item that the client let go of.
func (p *Player) releaseTick() {
	m := &p.mv
	u := &m.use
	if u.let == 0 || u.srv || !p.self.usingItem || m.tick-u.let <= m.srvLag+useWait || u.again >= releaseTries {
		return
	}
	u.let, u.again = m.tick, u.again+1
	p.log.Info("the server still uses an item that was let go", "try", u.again, "off", u.off, "held", p.win.held, "item", u.name)
	p.releaseUse()
}

// entityItems are items that do something to an entity. Only those are told for the off hand: a click with the main
// hand alone opens an NPC's menu, and a second click for the off hand would open it again.
var entityItems = map[string]bool{"name_tag": true, "lead": true, "shears": true, "bucket": true, "water_bucket": true, "bowl": true, "saddle": true,
	"bone": true, "honeycomb": true, "brush": true, "flint_and_steel": true, "wheat": true, "sugar": true, "hay_block": true, "golden_apple": true,
	"enchanted_golden_apple": true, "golden_carrot": true, "wheat_seeds": true, "beetroot_seeds": true, "melon_seeds": true, "pumpkin_seeds": true,
	"torchflower_seeds": true, "pitcher_pod": true, "slime_ball": true, "bamboo": true, "cactus": true, "seagrass": true, "crimson_fungus": true,
	"warped_fungus": true, "iron_ingot": true, "glow_berries": true, "tropical_fish_bucket": true, "wolf_armor": true, "armadillo_scute": true}

func usedOnEntities(name string) bool {
	n := strings.TrimPrefix(name, "minecraft:")
	return entityItems[n] || hungerFoods[name] || strings.HasSuffix(n, "_dye") || strings.HasSuffix(n, "_horse_armor") || strings.HasSuffix(n, "_harness")
}

// offOnEntity uses the off hand's item on an entity.
func (p *Player) offOnEntity(e *entity, click mgl32.Vec3) {
	held := p.offItem()
	if held.Stack.Count == 0 || e.bedrock == "minecraft:frame" || !usedOnEntities(p.itemName(held.Stack.NetworkID)) {
		return
	}
	p.Write(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
		TargetEntityRuntimeID: e.rid,
		ActionType:            protocol.UseItemOnEntityActionInteract,
		HotBarSlot:            int32(p.win.held),
		HeldItem:              held,
		Position:              vec32(p.eyePos()),
		ClickedPosition:       click,
		Hand:                  protocol.HandSlotOffHand,
	}})
}

// heldUses are the items another player can be seen using for a while, next to food and drinks.
var heldUses = []string{"bow", "crossbow", "trident", "shield", "spyglass", "goat_horn", "brush", "spear"}

func (p *Player) usable(st protocol.ItemStack) bool {
	if st.Count == 0 || st.NetworkID == 0 {
		return false
	}
	name := p.itemName(st.NetworkID)
	if hungerFoods[name] || slowUses[name] {
		return true
	}
	for _, s := range heldUses {
		if strings.HasSuffix(name, s) {
			return true
		}
	}
	return false
}

// usesOff reports whether an entity that uses an item does so with its off hand. BDS tells only that it uses one; the
// main hand comes first when both could be.
func (p *Player) usesOff(e *entity) bool {
	return e.hasEquip && !p.usable(e.equip[slotMainHand]) && p.usable(e.equip[slotOffHand])
}

// livingFlags are an entity's living entity flags: using an item, and with the off hand.
func (p *Player) livingFlags(e *entity) byte {
	if !e.flag(protocol.EntityDataFlagUsingItem) && !(e.flag(protocol.EntityDataFlagBlocking) && e.t.kind&entPlayer != 0) {
		return 0
	}
	if p.usesOff(e) {
		return 0x03
	}
	return 0x01
}

func init() {
	OnInput(func(p *Player, pk *packet.PlayerAuthInput, flags *protocol.InputFlags) {
		if u := &p.mv.use; u.start {
			u.start = false
			flags.Set(packet.InputFlagStartUsingItem)
		}
	})
}
