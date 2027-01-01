package bridge

import (
	"strings"

	"github.com/ezchr/go-mcjava/latest"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Small things both games have and the bridge did not pass on: item cooldowns, the wear of armour, inputs the server
// locks, writing in books, the game mode keys and the links in the pause menu.

// Cooldowns. Bedrock counts them by category, Java by group: an item without one of its own is its own group.
var javaCooldownGroups = map[string]string{"shield": "minecraft:shield", "ender_pearl": "minecraft:ender_pearl", "chorusfruit": "minecraft:chorus_fruit",
	"goat_horn": "minecraft:goat_horn", "wind_charge": "minecraft:wind_charge"}

func cooldownGroup(category string) string {
	if g, ok := javaCooldownGroups[category]; ok {
		return g
	}
	clean := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' {
			return r
		}
		return '_'
	}, strings.ToLower(category))
	return "crab:" + clean
}

func (p *Player) startCooldown(pk *packet.ClientStartItemCooldown) {
	w := p.pk()
	w.String(cooldownGroup(pk.Category))
	w.VarInt(max(0, pk.Duration))
	p.send(latest.ClientboundPlayCooldown, w)
}

// wearArmour puts the damage BDS names for worn armour on it: all it has now, not what is added (seen on 1.26.71). BDS
// sends no slot for that, so without this the wear only showed when something else changed the inventory.
func (p *Player) wearArmour(pk *packet.PlayerArmourDamage) {
	for _, d := range pk.List {
		if d.ArmourSlot < 0 || d.ArmourSlot > 3 || d.Damage <= 0 {
			continue
		}
		k := slotKey{protocol.ContainerArmor, byte(d.ArmourSlot)}
		it, ok := p.win.auth[k]
		if !ok || it.Stack.Count == 0 {
			continue
		}
		nbt := copyNBT(it.Stack.NBTData)
		nbt["Damage"] = int32(d.Damage)
		it.Stack.NBTData = nbt
		p.win.auth[k] = it
		p.win.sendSlot(k)
	}
}

// Locked inputs (a frozen player, the countdown of a duel). A Java client takes no such order, so it gets no speed and no
// jump: else it walks off and is put back all the time.
const (
	locksMoving  = packet.ClientInputLockMovement | packet.ClientInputLockLateralMovement
	locksJumping = packet.ClientInputLockMovement | packet.ClientInputLockJump
)

func (p *Player) movesLocked() bool { return p.self.locks&locksMoving != 0 }

func (p *Player) walkSpeed(pace float64) float64 {
	if p.movesLocked() {
		return 0
	}
	return float64(p.self.speed) * pace
}

func (p *Player) jumpStrength() float64 {
	if p.self.locks&locksJumping != 0 {
		return 0
	}
	return bedrockJumpStrength
}

// viewSpeed is the speed the client's field of view goes by; 0 leaves it alone.
func (p *Player) viewSpeed() float64 {
	if p.movesLocked() {
		return 0
	}
	return javaWalk * p.mv.pace.sent()
}

func (p *Player) lockInputs(locks uint32) {
	s := &p.self
	was := s.locks
	if s.locks = locks; was&(locksMoving|locksJumping) == locks&(locksMoving|locksJumping) {
		return
	}
	p.sendMovementAttributes()
	p.sendAbilities(s.mode, s.mayFly, s.flying, s.flySpeed)
}

// Books. Java sends all pages at once when the book is closed or signed, Bedrock a page at a time.
const (
	bedrockBookPages = 50
	bedrockBookPage  = 256 // characters
)

func bookPages(pages []string) []string {
	var out []string
	for _, t := range pages {
		r := []rune(t)
		for len(r) > bedrockBookPage {
			cut := bedrockBookPage
			for i := cut; i > cut/2; i-- {
				if r[i-1] == ' ' || r[i-1] == '\n' {
					cut = i
					break
				}
			}
			out, r = append(out, string(r[:cut])), r[cut:]
		}
		out = append(out, string(r))
	}
	return out[:min(len(out), bedrockBookPages)]
}

func (p *Player) editBook(r *wireReader) error {
	slot := r.VarInt()
	n := r.VarInt()
	if r.Err != nil || n < 0 || n > 100 {
		return r.Err
	}
	pages := make([]string, n)
	for i := range pages {
		pages[i] = r.String(4096)
	}
	title, sign := "", r.Bool()
	if sign {
		title = r.String(128)
	}
	if r.Err != nil || p.rem == nil || p.inWaiting || slot < 0 || slot > 8 {
		return r.Err // Bedrock writes in the hand only, not in the off hand
	}
	k := slotKey{protocol.ContainerHotBar, byte(slot)}
	if p.itemName(p.win.auth[k].Stack.NetworkID) != "minecraft:writable_book" {
		return nil
	}
	for i, t := range bookPages(pages) {
		p.Write(&packet.BookEdit{InventorySlot: slot, ActionType: packet.BookActionReplacePage, PageNumber: int32(i), Text: t})
	}
	if sign {
		id := p.rem.conn.IdentityData()
		p.Write(&packet.BookEdit{InventorySlot: slot, ActionType: packet.BookActionSign, Title: title, Author: shownBedrock(id.DisplayName), XUID: id.XUID})
	}
	return nil
}

// sendLinks puts the server's links in the pause menu: option links, "Name=https://...;Name=https://...".
func (p *Player) sendLinks() {
	var names, urls []string
	for _, l := range strings.Split(option("links", ""), ";") {
		name, url, ok := strings.Cut(strings.TrimSpace(l), "=")
		if ok && name != "" && (strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://")) {
			names, urls = append(names, name), append(urls, url)
		}
	}
	if len(names) == 0 {
		return
	}
	w := p.pk()
	w.VarInt(int32(len(names)))
	for i := range names {
		w.Bool(false) // a name of its own, none of Java's known ones
		writeText(w, names[i])
		w.String(urls[i])
	}
	p.send(latest.ClientboundPlayServerLinks, w)
}

var gameModeNames = []string{"survival", "creative", "adventure", "spectator"}

func init() {
	OnBedrock(packet.IDClientStartItemCooldown, (*Player).startCooldown)
	OnBedrock(packet.IDPlayerArmourDamage, (*Player).wearArmour)
	OnBedrock(packet.IDUpdateClientInputLocks, func(p *Player, pk *packet.UpdateClientInputLocks) { p.lockInputs(pk.Locks) })
	OnJava(latest.ServerboundPlayEditBook, (*Player).editBook)
	OnJava(latest.ServerboundPlayChangeGameMode, func(p *Player, r *wireReader) error { // F3 + F4; the server asks who may
		if mode := r.VarInt(); r.Err == nil && p.rem != nil && mode >= 0 && int(mode) < len(gameModeNames) {
			p.runServerCommand("/gamemode " + gameModeNames[mode])
		}
		return r.Err
	})
	OnJava(latest.ServerboundPlayPickItemFromEntity, func(p *Player, r *wireReader) error {
		target := r.VarInt()
		if e, ok := p.ents.byJava[target]; ok && r.Err == nil && p.rem != nil && p.self.mode == GameCreative {
			p.Write(&packet.ActorPickRequest{EntityUniqueID: e.uniq, HotBarSlot: byte(p.win.held)})
		}
		return r.Err
	})
}
