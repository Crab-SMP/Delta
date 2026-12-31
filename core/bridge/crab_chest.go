package bridge

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/ezchr/delta/bedrockpack/javapack"
	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Chest menus: a form whose title is chestMark and a chestSpec is shown as a Java chest. The server
// lays the menu out (which item is in which slot of which page, what a click does); this draws it,
// turns pages and flips switches without the server, and answers the form. A form without the mark is
// a dialog as before (forms.go).

const (
	chestMark   = "§j§c§h"
	chestLinger = 10 // ticks an answered menu stays open for the next one
	chestPages  = 256
)

// chestSpec is the menu as the server describes it.
type chestSpec struct {
	Title string      `json:"t"`
	Rows  int         `json:"r"`
	Page  int         `json:"p"`
	Items []chestItem `json:"i"`
	// Submit: a form of inputs (switches and choices), answered by an item that submits.
	Submit bool `json:"f"`
	// Filled: the empty slots get a plain pane, so the menu reads as one.
	Filled bool `json:"b"`
}

type chestItem struct {
	Slot  int      `json:"s"`
	Pages []int    `json:"g"` // the pages it is on; none: every page
	Name  string   `json:"n"`
	Lore  []string `json:"l"`
	Icon  string   `json:"i"`
	Plain string   `json:"u"` // the icon when the client has no picture of Icon
	Count int      `json:"c"`
	Shiny bool     `json:"e"`
	// What a click does: "b" answers with button X, "p" turns to page X, "t" flips input X, "d" picks
	// the next choice of input X, "s" submits, "g" flips input X and submits. "" nothing.
	Do      string   `json:"a"`
	X       int      `json:"x"`
	On      bool     `json:"v"`
	Pick    int      `json:"k"`
	Choices []string `json:"o"`
}

type chestMenu struct {
	open   bool
	jid    int32
	form   uint32
	spec   chestSpec
	page   int
	values []any
	linger int // ticks left of a screen whose form is answered
	state  int32
}

func (c *chestMenu) shown() bool { return c.open || c.linger > 0 }

// showChest shows a form made for the chest; false when it is not one.
func (p *Player) showChest(id uint32, bf *bedrockForm) bool {
	rest, ok := strings.CutPrefix(string(bf.Title), chestMark)
	if !ok {
		return false
	}
	var spec chestSpec
	if err := json.Unmarshal([]byte(rest), &spec); err != nil {
		p.log.Warn("bad chest menu from the server", "err", err)
		return false
	}
	spec.Rows = min(6, max(1, spec.Rows))
	c := &p.chest
	if c.open {
		p.answerChest(nil)
	}
	reuse := c.linger > 0 && c.spec.Rows == spec.Rows && c.spec.Title == spec.Title
	if !reuse {
		p.win.nextID = p.win.nextID%100 + 1
		c.jid = p.win.nextID
	}
	c.open, c.form, c.spec, c.linger = true, id, spec, 0
	c.page = min(max(spec.Page, 0), chestPages-1)
	c.values = nil
	if spec.Submit {
		var elems []formElement
		_ = json.Unmarshal(bf.Content, &elems)
		c.values = make([]any, len(elems))
		for _, it := range spec.Items {
			if it.X < 0 || it.X >= len(elems) {
				continue
			}
			switch it.Do {
			case "t", "g":
				c.values[it.X] = it.On
			case "d":
				c.values[it.X] = it.Pick
			}
		}
	}
	p.win.endLinger()
	if !reuse {
		w := p.pk()
		w.VarInt(c.jid)
		w.VarInt(menuID(p.ver(), "generic_9x"+strconv.Itoa(spec.Rows)))
		writeText(w, spec.Title)
		p.send(latest.ClientboundPlayOpenScreen, w)
	}
	p.drawChest()
	p.log.Info("menu opened", "title", stripCodes(spec.Title), "items", len(spec.Items), "rows", spec.Rows, "form", id)
	return true
}

func (it *chestItem) on(page int) bool {
	for _, g := range it.Pages {
		if g == page {
			return true
		}
	}
	return len(it.Pages) == 0
}

// at is the item in a slot of the page shown.
func (c *chestMenu) at(slot int) *chestItem {
	var found *chestItem
	for i := range c.spec.Items {
		if it := &c.spec.Items[i]; it.Slot == slot && it.on(c.page) {
			found = it
		}
	}
	return found
}

func (p *Player) drawChest() {
	c := &p.chest
	size := c.spec.Rows * 9
	w := p.pk()
	c.state++
	w.VarInt(c.jid)
	w.VarInt(c.state & 0x7fff)
	w.VarInt(int32(size + 36))
	for i := range size {
		p.writeChestItem(w, c, c.at(i))
	}
	for i := range 36 {
		k, _ := playerSlot((i + 9) % 36)
		p.writeStack(w, p.win.auth[k].Stack)
	}
	jitem.WriteEmpty(w)
	p.send(latest.ClientboundPlayContainerSetContent, w)
}

func (p *Player) writeChestItem(w *wire.Writer, c *chestMenu, it *chestItem) {
	js := &p.win.scratch
	js.Reset()
	if it == nil {
		if !c.spec.Filled || !p.chestIcon("java:gray_stained_glass_pane", js) {
			jitem.WriteEmpty(w)
			return
		}
		js.Count, js.TooltipDisplay.HideTooltip = 1, true
		js.Add(jitem.CompTooltipDisplay)
		js.EncodeFor(w, p.win.proto())
		return
	}
	js.ID, js.Count = javaPaper, int32(min(max(it.Count, 1), 99))
	switch {
	case p.chestIcon(it.Icon, js):
	case it.Do == "t":
		on, _ := c.input(it.X).(bool)
		if on {
			p.chestIcon("java:lime_dye", js)
		} else {
			p.chestIcon("java:gray_dye", js)
		}
	default:
		p.chestIcon(it.Plain, js)
	}
	if js.Count > 1 {
		js.MaxStackSize = 99
		js.Add(jitem.CompMaxStackSize)
	}
	name := it.Name
	if strings.TrimSpace(stripCodes(name)) == "" {
		name = "§r "
	}
	js.CustomName = itemText(name, true)
	js.Add(jitem.CompCustomName)
	lore := append([]string(nil), it.Lore...)
	if c.values != nil && it.X >= 0 && it.X < len(c.values) {
		switch it.Do {
		case "t":
			if on, _ := c.values[it.X].(bool); on {
				lore = append(lore, "", "§aOn", "§7Click to turn it off")
			} else {
				lore = append(lore, "", "§cOff", "§7Click to turn it on")
			}
		case "d":
			pick, _ := c.values[it.X].(int)
			lore = append(lore, "")
			for i, o := range it.Choices {
				if i == pick {
					lore = append(lore, "§e> "+o)
				} else {
					lore = append(lore, "§7  "+o)
				}
			}
		}
	}
	for _, l := range lore {
		js.Lore = append(js.Lore, itemText("§r§7"+l, true))
	}
	if len(js.Lore) > 0 {
		js.Add(jitem.CompLore)
	}
	if on, _ := c.input(it.X).(bool); it.Shiny || on && it.Do == "t" {
		js.EnchantmentGlintOverride = true
		js.Add(jitem.CompEnchantmentGlintOverride)
	}
	js.EncodeFor(w, p.win.proto())
}

// chestIcon gives a stack the look of a menu picture: an item id of the server, a texture of its packs or
// one of the game's own.
func (p *Player) chestIcon(icon string, js *jitem.Stack) bool {
	byName := func(name string) bool {
		id, ok := jitem.ByName("minecraft:" + name)
		if !ok || p.ver().BuiltinID("minecraft:item", "minecraft:"+name) < 0 {
			return false
		}
		js.ID = id
		return true
	}
	switch {
	case icon == "":
		return false
	case strings.HasPrefix(icon, "java:"):
		return byName(strings.TrimPrefix(icon, "java:"))
	case strings.HasPrefix(icon, "textures/"):
		if jp := p.packFor(); jp != nil {
			if m, ok := jp.res.ChestIcon(icon); ok {
				js.ItemModel = m
				js.Add(jitem.CompItemModel)
				return true
			}
		}
		game := javapack.GameItemOf(icon)
		if game == "" {
			return false
		}
		for _, cut := range []string{"", "_side", "_top", "_front"} {
			if byName(strings.TrimSuffix(game, cut)) {
				return true
			}
		}
		return false
	}
	name := icon
	if !strings.Contains(name, ":") {
		name = "minecraft:" + name
	}
	id, ok := p.items().ids[name]
	if !ok {
		return false
	}
	count := js.Count
	p.javaStack(protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: id}, Count: 1}, js)
	js.Count, js.Lore = count, js.Lore[:0]
	return true
}

// input is the value of input x of a form of inputs, nil without one.
func (c *chestMenu) input(x int) any {
	if x < 0 || x >= len(c.values) {
		return nil
	}
	return c.values[x]
}

func (p *Player) clickChest(slot, button, mode int) {
	c := &p.chest
	defer func() {
		if c.shown() {
			p.drawChest() // whatever the client moved goes back
		}
	}()
	if !c.open || mode > 1 && mode != 6 {
		return
	}
	it := c.at(slot)
	if slot >= c.spec.Rows*9 || it == nil {
		return
	}
	input := c.values != nil && it.X >= 0 && it.X < len(c.values)
	click := func() { p.sendSound("minecraft:ui.button.click", 0, p.self.pos, 0.3, 1) }
	switch it.Do {
	case "b":
		click()
		p.answerChest(int32(it.X))
	case "p":
		click()
		c.page = min(max(it.X, 0), chestPages-1)
	case "t":
		if on, ok := c.values[max(0, it.X)].(bool); input && ok {
			click()
			c.values[it.X] = !on
		}
	case "d":
		if n := len(it.Choices); input && n > 0 {
			click()
			pick, _ := c.values[it.X].(int)
			step := 1
			if button == 1 {
				step = n - 1
			}
			c.values[it.X] = (pick + step) % n
		}
	case "g":
		if input {
			click()
			on, _ := c.values[it.X].(bool)
			c.values[it.X] = !on
			p.answerChest(c.values)
		}
	case "s":
		click()
		p.answerChest(c.values)
	}
}

// answerChest answers the open menu's form: with a button's number, the inputs' values or nil (closed).
// Its screen stays a moment for the menu that comes next.
func (p *Player) answerChest(answer any) {
	c := &p.chest
	if !c.open {
		return
	}
	bf := p.win.forms.open[c.form]
	delete(p.win.forms.open, c.form)
	c.open, c.linger = false, chestLinger
	if n, ok := answer.(int32); ok && bf != nil && bf.Type == "modal" {
		answer = n == 0
	}
	if p.rem == nil {
		return
	}
	if answer == nil {
		p.Write(&packet.ModalFormResponse{FormID: c.form, CancelReason: protocol.Option[uint8](packet.ModalFormCancelReasonUserClosed)})
		return
	}
	resp, err := json.Marshal(answer)
	if err != nil {
		p.log.Warn("menu answer", "err", err)
		return
	}
	p.log.Info("menu answered", "title", stripCodes(c.spec.Title), "answer", string(resp))
	p.Write(&packet.ModalFormResponse{FormID: c.form, ResponseData: protocol.Option(resp)})
}

// closeChest takes the screen away.
func (p *Player) closeChest() {
	c := &p.chest
	if !c.shown() {
		return
	}
	p.answerChest(nil)
	c.linger = 0
	w := p.pk()
	w.VarInt(c.jid)
	p.send(latest.ClientboundPlayContainerClose, w)
	p.win.resync()
}

func stripCodes(s string) string {
	var b strings.Builder
	skip := false
	for _, r := range s {
		switch {
		case skip:
			skip = false
		case r == '§':
			skip = true
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func init() {
	OnTick(func(p *Player) {
		c := &p.chest
		if c.linger > 0 && !c.open {
			if c.linger--; c.linger == 0 {
				c.linger = 1
				p.closeChest()
			}
		}
	})
	OnReset(func(p *Player, newConn bool) {
		if p.chest.shown() && !newConn {
			p.closeChest()
		}
		p.chest = chestMenu{}
	})
}
