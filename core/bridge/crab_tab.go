package bridge

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/text"
)

// The player list as the server words it for Java players: tabMark and {"h": header lines, "f": footer lines, "n": rows}
// in a title. A line that starts with {shine} has a light running over it, which the bridge moves by itself.

const (
	tabMark      = "§j§t§b"
	tabShine     = "{shine}"
	tabPing      = "{ping}" // this client's own, which only the bridge knows
	tabOrder     = 0x40     // player_info_update action: list order
	shineTicks   = 4
	shineMaxRows = 200
)

type tabRow struct {
	ID    string `json:"id"` // the server's unique id of the player
	Name  string `json:"name"`
	Text  string `json:"text"`
	Order int32  `json:"order"`
}

type crabTab struct {
	head, foot []string
	rows       map[string]tabRow // by unique id, and by Bedrock name
	step       int
}

func (p *Player) crabTabList(t string) bool {
	rest, ok := strings.CutPrefix(t, tabMark)
	if !ok {
		return false
	}
	var in struct {
		H, F []string
		N    []tabRow
	}
	if err := json.Unmarshal([]byte(rest), &in); err != nil {
		p.log.Warn("bad player list from the server", "err", err)
		return true
	}
	ct := &p.tabs
	ct.head, ct.foot = in.H, in.F
	rows := make(map[string]tabRow, 2*len(in.N))
	for _, r := range in.N[:min(len(in.N), shineMaxRows)] {
		rows[r.Name] = r
		if r.ID != "" {
			rows["#"+r.ID] = r
		}
	}
	ct.rows = rows
	for _, te := range p.ents.tab {
		p.dressTab(te)
	}
	p.dressSelf()
	p.sendTabHead()
	return true
}

// rowFor finds the words for an entry. By the id first: the names in the server's player list can be changed on their way
// (plain_names.py takes the prefix of Java players out), and "Ezchr" may be the Java player _Ezchr or a Bedrock one.
func (ct *crabTab) rowFor(te *tabEntry) (tabRow, bool) {
	if te.uniq != 0 {
		if r, ok := ct.rows["#"+strconv.FormatInt(te.uniq, 10)]; ok {
			return r, true
		}
	}
	name := cmp.Or(te.bedrock, te.name)
	if r, ok := ct.rows[name]; ok {
		return r, true
	}
	r, ok := ct.rows[option("name_prefix", "")+name]
	return r, ok
}

// dressTab gives an entry the server's words for it, when they changed.
func (p *Player) dressTab(te *tabEntry) {
	r, ok := p.tabs.rowFor(te)
	if !ok || !te.sent || te.dress == r {
		return
	}
	te.dress = r
	p.sendTabRow(te.id, r)
}

// dressSelf does the same for the player's own entry. By the id: the engine takes the prefix out of every name in a
// title, also out of these rows, so the player's name on the server is not in them.
func (p *Player) dressSelf() {
	if r, ok := p.tabs.rowFor(&tabEntry{uniq: p.rem.gd.EntityUniqueID, name: p.name}); ok && p.selfDress != r {
		p.selfDress = r
		p.sendTabRow(p.profile.UUID, r)
	}
}

func (p *Player) sendTabRow(id [16]byte, r tabRow) {
	w := p.pk()
	w.Byte(tabDisplay | tabOrder)
	w.VarInt(1)
	w.UUID(id)
	w.Bool(true)
	writeText(w, r.Text)
	w.VarInt(r.Order)
	p.send(latest.ClientboundPlayPlayerInfoUpdate, w)
}

func (p *Player) tabPing() string {
	ms, ok := p.javaPing.ms()
	if !ok {
		return "§7..."
	}
	return fmt.Sprintf("%s%d ms", pingColour(ms), ms)
}

func (p *Player) sendTabHead() {
	ct := &p.tabs
	if len(ct.head)+len(ct.foot) == 0 {
		return
	}
	w := p.pk()
	for _, lines := range [2][]string{ct.head, ct.foot} {
		c := text.Component{}
		for i, l := range lines {
			if i > 0 {
				c.Extra = append(c.Extra, text.Plain("\n"))
			}
			l = strings.ReplaceAll(l, tabPing, p.tabPing())
			if s, ok := strings.CutPrefix(l, tabShine); ok {
				c.Extra = append(c.Extra, shine(s, ct.step)...)
			} else if l != "" {
				line := readPaint(l)
				c.Extra = append(c.Extra, line.paint(0, ct.step, popTicks))
			}
		}
		c.Write(w)
	}
	p.send(latest.ClientboundPlayTabList, w)
}

// shine is a text in the server's reds with a light at a place that moves with the step.
func shine(s string, step int) []text.Component {
	rs := []rune(s)
	period := float64(len(rs) + 10)
	at := math.Mod(float64(step)*0.6, period) - 5
	out := make([]text.Component, 0, len(rs))
	for i, r := range rs {
		k := math.Exp(-math.Pow((float64(i)-at)/1.8, 2))
		base := [3]float64{226, 59, 44}
		if (i/2)%2 == 1 {
			base = [3]float64{240, 92, 52}
		}
		light := [3]float64{255, 236, 190}
		c := [3]int{}
		for j := range c {
			c[j] = int(base[j] + (light[j]-base[j])*k)
		}
		out = append(out, text.Component{Text: string(r), Bold: text.On, Color: fmt.Sprintf("#%02X%02X%02X", c[0], c[1], c[2])})
	}
	return out
}

func (p *Player) tabTick() {
	ct := &p.tabs
	if p.rem == nil || !p.javaLoaded || len(ct.head) == 0 {
		return
	}
	if ct.step++; ct.step%shineTicks == 0 {
		p.sendTabHead()
	}
}

func init() {
	OnTick((*Player).tabTick)
	OnReset(func(p *Player, newConn bool) {
		if newConn {
			p.tabs, p.selfDress = crabTab{}, tabRow{}
		}
	})
}
