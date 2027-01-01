package bridge

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ezchr/go-mcjava/latest"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	jserver "delta/core/internal/jserver"
)

// Alt accounts without addresses. Behind the proxy every Java player has the same one, and a Java client names no
// hardware: no id of the machine, the disk or the installation is in the protocol (a Bedrock client sends a device id,
// a Java one does not). What it does say is which client it is, which channels its mods opened and how its settings
// stand. All of that is the game folder's, not the account's: it stays when somebody changes accounts. Each part counts
// by how seldom it is, so two players with the game as it comes out of the box never match.

type clientDevice struct {
	Brand    string   `json:"brand,omitempty"`
	Mods     []string `json:"mods,omitempty"`
	Version  int32    `json:"version,omitempty"`
	Locale   string   `json:"locale,omitempty"`
	View     int8     `json:"view,omitempty"`
	Chat     int32    `json:"chat,omitempty"`
	Plain    bool     `json:"plain_chat,omitempty"` // chat colours off
	Skin     uint8    `json:"skin"`
	Hand     int32    `json:"hand"`
	Unlisted bool     `json:"unlisted,omitempty"`
	Filter   bool     `json:"filter,omitempty"`
	Sparks   int32    `json:"particles,omitempty"`
}

const (
	allSkinParts  = 0x7f
	rightHand     = 1
	usualView     = 12
	commonSetup   = 3 // a mod list this many other accounts have is a mod pack, not a person
	switchedQuick = 3 * time.Minute
	deviceWait    = 12 * time.Second // mods announce themselves in the first seconds of play
)

func deviceOf(protocol int32, i *jserver.ClientInfo) *clientDevice {
	d := &clientDevice{Brand: i.Brand, Version: protocol, Locale: strings.ToLower(i.Locale), View: i.ViewDistance, Chat: i.ChatMode, Plain: !i.ChatColours,
		Skin: i.SkinParts & allSkinParts, Hand: i.MainHand, Unlisted: !i.AllowListing, Filter: i.TextFiltering, Sparks: i.ParticleStatus}
	for _, c := range i.Channels {
		if name, _, _ := strings.Cut(c, ":"); name != "minecraft" && name != "c" && name != "" && !slices.Contains(d.Mods, name) {
			d.Mods = append(d.Mods, name)
		}
	}
	slices.Sort(d.Mods)
	return d
}

func (d *clientDevice) vanilla() bool { return d.Brand == "" || d.Brand == "vanilla" }

// client is the brand without its version, which changes with every update.
func (d *clientDevice) client() string {
	name, _, _ := strings.Cut(d.Brand, ":")
	name, _, _ = strings.Cut(name, " ")
	return strings.ToLower(name)
}

// like counts how much speaks for a and b being one player's, and says what. others is how many more accounts have a's
// mods.
func (d *clientDevice) like(o *clientDevice, others int) (points int, same []string) {
	add := func(n int, what string) { points, same = points+n, append(same, what) }
	shared := 0
	for _, m := range d.Mods {
		if slices.Contains(o.Mods, m) {
			shared++
		}
	}
	switch most := max(len(d.Mods), len(o.Mods)); {
	case most == 0:
	case shared == most && others >= commonSetup:
		add(1, "the same mod pack")
	case shared == most && most >= 3:
		add(4, fmt.Sprintf("the same %d mods", most))
	case shared == most:
		add(1, "the same mods")
	case most >= 5 && shared*5 >= most*4:
		add(3, fmt.Sprintf("%d of %d mods", shared, most))
	case shared*3 < most && most >= 3:
		points -= 3
	}
	if d.client() != o.client() {
		points--
	} else if !d.vanilla() {
		add(1, "client "+d.client())
	}
	if d.Locale != o.Locale {
		points -= 2
	} else if d.Locale != "en_us" && d.Locale != "" {
		add(1, "language "+d.Locale)
	}
	if d.Hand != o.Hand {
		points -= 2
	} else if d.Hand != rightHand {
		add(2, "left handed")
	}
	if d.View == o.View && d.View != usualView && d.View != 0 {
		n := 2
		if slices.Contains([]int8{8, 10, 16, 32}, d.View) {
			n = 1
		}
		add(n, fmt.Sprintf("view distance %d", d.View))
	}
	if d.Skin == o.Skin && d.Skin != allSkinParts {
		n := 2
		if d.Skin == allSkinParts&^1 { // only the cape off
			n = 1
		}
		add(n, "skin layers")
	}
	if d.Sparks == o.Sparks && d.Sparks != 0 {
		add(1, "particle setting")
	}
	if d.Plain && o.Plain || d.Chat == o.Chat && d.Chat != 0 {
		add(1, "chat settings")
	}
	if d.Unlisted && o.Unlisted {
		add(1, "hidden from server lists")
	}
	return points, same
}

// needed is how many points make two accounts one player.
func needed() int {
	switch setting(modAltsLevel) {
	case "careful":
		return 7
	case "strict":
		return 3
	}
	return 5
}

const sameConnection = 5

type altMatch struct {
	Name   string `json:"name"`
	Points int    `json:"points"`
	Why    string `json:"why"`
	Banned bool   `json:"banned"`
	id     string
}

// matches finds the accounts that look like the same player as account id, the surest first. g.mu is held.
func (g *guard) matches(id string, now time.Time) (out []altMatch) {
	a := g.data.Accounts[id]
	if a == nil || !settingOn(modAlts) {
		return nil
	}
	want, connections := needed(), settingOn(modAltsFrom)
	others := 0
	if a.Device != nil && len(a.Device.Mods) > 0 {
		for k, o := range g.data.Accounts {
			if k != id && o.Device != nil && slices.Equal(o.Device.Mods, a.Device.Mods) {
				others++
			}
		}
	}
	for k, o := range g.data.Accounts {
		if k == id {
			continue
		}
		points, same := 0, []string(nil)
		if a.Device != nil && o.Device != nil {
			points, same = a.Device.like(o.Device, others)
		}
		if connections && a.Here != "" && slices.Contains(o.From, a.Here) {
			points, same = max(points, 0)+sameConnection, append([]string{"the same connection"}, same...)
		}
		if gap := a.Last.Sub(o.Left); points > 0 && !o.Left.IsZero() && gap >= 0 && gap < switchedQuick {
			points, same = points+1, append(same, "joined as the other left")
		}
		if points >= want {
			out = append(out, altMatch{Name: o.Name, Points: points, Why: strings.Join(same, ", "), Banned: g.banOf(o.Name, k, now) != nil, id: k})
		}
	}
	slices.SortFunc(out, func(x, y altMatch) int {
		if x.Points != y.Points {
			return y.Points - x.Points
		}
		return strings.Compare(x.Name, y.Name)
	})
	return out
}

// seen notes the device of an account that plays now and who else it looks like.
func (g *guard) seen(id string, d *clientDevice, now time.Time) []altMatch {
	g.mu.Lock()
	defer g.mu.Unlock()
	a := g.data.Accounts[id]
	if a == nil {
		return nil
	}
	a.Device = d
	_ = g.save()
	return g.matches(id, now)
}

func (g *guard) left(id string, now func() time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if a := g.data.Accounts[id]; a != nil {
		a.Left, a.Here = now(), ""
		_ = g.save()
	}
}

// altNote is a find the staff in the game are to hear of; the plugin takes them (NewAlts).
type altNote struct {
	Player string `json:"player"`
	Like   string `json:"like"`
	Why    string `json:"why"`
	Banned bool   `json:"banned"`
}

func (g *guard) note(n altNote) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.notes) < 20 {
		g.notes = append(g.notes, n)
	}
}

// NewAlts are the finds since the last call.
func NewAlts() []altNote {
	g := &javaGuard
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.notes
	g.notes = nil
	return append([]altNote{}, out...)
}

// checkDevice looks at the player once the client has said all it says.
func (p *Player) checkDevice() {
	p.mu.Lock()
	if p.gone {
		p.mu.Unlock()
		return
	}
	d := deviceOf(p.jp.Protocol, &p.info)
	p.mu.Unlock()
	found := javaGuard.seen(uuid.UUID(p.profile.UUID).String(), d, time.Now())
	p.mu.Lock()
	p.guard.alts = found
	p.mu.Unlock()
	if len(found) == 0 {
		return
	}
	javaGuard.note(altNote{Player: shownBedrock(p.name), Like: found[0].Name, Why: found[0].Why, Banned: found[0].Banned})
	for _, m := range found[:min(len(found), 3)] {
		p.log.Warn("possible alt account", "looks_like", m.Name, "banned", m.Banned, "points", m.Points, "because", m.Why)
	}
	if i := slices.IndexFunc(found, func(m altMatch) bool { return m.Banned }); i >= 0 && settingOn(modEvaders) {
		javaGuard.refused(p.name, "looks like "+found[i].Name+", who is banned")
		p.Kick("§cCrabSMP§r\n\nThis account looks like one of a banned player.\n\n§9" + supportLink() + "§r if that is wrong.")
	}
}

// viewFor is the view distance a client that wants chunks gets.
func (p *Player) viewFor(chunks int8) int32 {
	most := int32(cfg.ViewDistance)
	if n := int32(settingNumber(modView)); n > 0 && (most == 0 || n < most) {
		most = n
	}
	if v := int32(chunks); v > 1 && v < most {
		return v
	}
	return most
}

// changeView follows the render distance a player sets while they play.
func (p *Player) changeView(to int32) {
	if to == p.viewDistance || to <= 0 || p.rem == nil || p.world == nil || !p.javaLoaded {
		return
	}
	p.viewDistance = to
	w := p.pk()
	w.VarInt(to)
	p.send(latest.ClientboundPlaySetChunkCacheRadius, w)
	p.viewMoved()
	p.rem.write(&packet.RequestChunkRadius{ChunkRadius: min(to+2, fullChunkRadius), MaxChunkRadius: clientMaxChunkRadius})
}

func init() {
	OnJava(latest.ServerboundPlayCustomPayload, func(p *Player, r *wireReader) error {
		p.info.Hear(r)
		return nil // mods send what they like here
	})
	OnJava(latest.ServerboundPlayClientInformation, func(p *Player, r *wireReader) error {
		i := jserver.ClientInfo{Locale: r.String(16), ViewDistance: r.Int8(), ChatMode: r.VarInt(), ChatColours: r.Bool(), SkinParts: r.Byte(),
			MainHand: r.VarInt(), TextFiltering: r.Bool(), AllowListing: r.Bool(), ParticleStatus: r.VarInt()}
		if r.Err != nil {
			return nil
		}
		was := &p.info
		i.CoreVersion, i.PacksLoaded, i.Brand, i.Channels = was.CoreVersion, was.PacksLoaded, was.Brand, was.Channels
		p.info = i
		p.changeView(p.viewFor(i.ViewDistance))
		return nil
	})
}
