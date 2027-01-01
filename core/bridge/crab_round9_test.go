package bridge

import (
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/text"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	jserver "delta/core/internal/jserver"
)

// TestElsewhere: an effect of another dimension is not shown, one of the player's own is.
func TestElsewhere(t *testing.T) {
	p, take := fixPlayer(t)
	for _, c := range []struct {
		in   int32
		sent byte
		want int
	}{{1005, 237, 1}, {1005, 236, 0}, {1005, 0, 0}, {0, 0, 1}, {0, 237, 0}, {2, 2, 1}} {
		p.world.bdim = c.in
		p.spawnParticleEffect(&packet.SpawnParticleEffect{Dimension: c.sent, EntityUniqueID: -1, ParticleName: "minecraft:heart_particle"})
		if n := count(take(), latest.ClientboundPlayLevelParticles); n != c.want {
			t.Errorf("in %d, sent for %d: %d effects", c.in, c.sent, n)
		}
	}
}

// TestOwnRow: the player's own row in the list is found by the id, with the prefix taken out of its name.
func TestOwnRow(t *testing.T) {
	setOption(t, "name_prefix", "_")
	p, take := fixPlayer(t)
	p.name, p.rem.gd.EntityUniqueID = "Ozorical", -42
	p.crabTabList(tabMark + `{"h":["x"],"f":[],"n":[{"id":"-42","name":"Ozorical","text":"[owner] Ozorical  Spawn","order":0},{"id":"-7","name":"Other","text":"no","order":1}]}`)
	if p.selfDress.Text != "[owner] Ozorical  Spawn" || count(take(), latest.ClientboundPlayPlayerInfoUpdate) != 1 {
		t.Errorf("own row: %+v", p.selfDress)
	}
}

func TestHits(t *testing.T) {
	p, take := fixPlayer(t)
	who := func(rid uint64, java string, at mgl32.Vec3) *entity {
		e := &entity{rid: rid, uniq: int64(rid), id: int32(rid) + 100, bedrock: java, java: java, t: entityTypes[java], spawned: true, pos: vec64(at)}
		p.ents.shown[rid], p.ents.byJava[e.id], p.ents.byUnique[int64(rid)] = e, e, rid
		return e
	}
	who(20, "minecraft:player", mgl32.Vec3{50, 0, 0})
	who(21, "minecraft:zombie", mgl32.Vec3{52, 0, 0})
	swing := func(ev string) {
		p.levelSound(&packet.LevelSoundEvent{SoundType: ev, EntityType: "minecraft:player", EntityUniqueID: 20, Position: mgl32.Vec3{50, 1, 0}})
	}
	sounds := func() int {
		out := take()
		return count(out, latest.ClientboundPlaySound) + count(out, latest.ClientboundPlaySoundEntity)
	}
	wait := func() {
		for range blowWait + 1 {
			p.hitsTick()
		}
	}
	swing("attack.nodamage")
	wait()
	if n := sounds(); n != 0 {
		t.Errorf("a swing at the air: %d sounds", n)
	}
	swing("attack.strong")
	wait()
	if n := sounds(); n != 0 || len(p.hits.blows) != 0 {
		t.Errorf("a blow at nothing: %d sounds", n)
	}
	swing("attack.strong")
	p.hitsTick()
	p.dispatchBedrock(&packet.ActorEvent{EntityRuntimeID: 21, EventType: packet.ActorEventHurt})
	take()
	wait()
	if n := sounds(); n != 1 {
		t.Errorf("a blow that lands: %d sounds", n)
	}
	p.playSound(&packet.PlaySound{SoundName: "sweep", Position: mgl32.Vec3{-200, 0, 90}, Volume: 1, Pitch: 1})
	if n := sounds(); n != 0 {
		t.Errorf("a hit where nobody is: %d sounds", n)
	}
	p.playSound(&packet.PlaySound{SoundName: "sweep", Position: mgl32.Vec3{51, 0, 0}, Volume: 1, Pitch: 1})
	p.playSound(&packet.PlaySound{SoundName: "random.orb", Position: mgl32.Vec3{-200, 0, 90}, Volume: 1, Pitch: 1})
	if n := sounds(); n != 2 {
		t.Errorf("a hit at somebody and another sound: %d sounds", n)
	}
}

func info(brand, locale string, view int8, skin uint8, mods ...string) *jserver.ClientInfo {
	i := &jserver.ClientInfo{Brand: brand, Locale: locale, ViewDistance: view, ChatColours: true, SkinParts: skin, MainHand: 1, AllowListing: true}
	for _, m := range mods {
		i.Channels = append(i.Channels, m+":main", m+":other")
	}
	return i
}

func TestDevices(t *testing.T) {
	dir := t.TempDir()
	if err := javaModules.load(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { javaModules = moduleBook{} })
	g := &guard{proxies: []netip.Prefix{netip.MustParsePrefix("109.0.0.1/32")}}
	if err := g.load(dir); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	proxy := &net.TCPAddr{IP: net.ParseIP("109.0.0.1"), Port: 9}
	join := func(name string, i *jserver.ClientInfo) []altMatch {
		if _, why, _ := g.admit(name, name, proxy, now); why != "" {
			t.Fatal(name, why)
		}
		return g.seen(name, deviceOf(778, i), now)
	}
	none := func(name string, i *jserver.ClientInfo) {
		t.Helper()
		if m := join(name, i); len(m) != 0 {
			t.Errorf("%s: %+v", name, m)
		}
	}
	none("plain1", info("vanilla", "en_us", 12, 0x7f))
	none("plain2", info("vanilla", "en_us", 12, 0x7f)) // the same proxy and the same game as everybody
	none("brit1", info("lunarclient:v2.1", "en_gb", 12, 0x7f, "lunar"))
	none("brit2", info("lunarclient:v2.2", "en_gb", 12, 0x7f, "lunar"))
	none("modder", info("fabric", "en_gb", 14, 0x7f, "voicechat", "journeymap", "xaero", "emotes"))
	if m := join("modder2", info("fabric", "en_gb", 14, 0x7f, "voicechat", "journeymap", "xaero", "emotes")); len(m) != 1 || m[0].Name != "modder" || !strings.Contains(m[0].Why, "the same 4 mods") {
		t.Errorf("the alt: %+v", m)
	}
	none("other", info("fabric", "de_de", 14, 0x7f, "voicechat", "sodium", "create"))
	if _, err := g.do(guardOrder{Action: "ban", Name: "modder", Reason: "x"}); err != nil {
		t.Fatal(err)
	}
	if m := g.matches("modder2", now); len(m) != 1 || !m[0].Banned {
		t.Errorf("of a banned player: %+v", m)
	}
	// A mod pack many people play makes no alts.
	for _, n := range []string{"pack1", "pack2", "pack3"} {
		join(n, info("fabric", "en_us", 12, 0x7f, "a", "b", "c", "d"))
	}
	none("pack5", info("fabric", "en_us", 12, 0x7f, "a", "b", "c", "d"))
	if _, err := javaModules.change(modAlts, "off"); err != nil {
		t.Fatal(err)
	}
	if m := g.matches("modder2", now); m != nil {
		t.Errorf("switched off: %+v", m)
	}
	h := &guard{}
	if err := h.load(dir); err != nil || h.data.Accounts["modder"].Device.Brand != "fabric" || len(h.data.Accounts["modder"].From) != 0 {
		t.Errorf("read back: %v", err)
	}
}

func TestHear(t *testing.T) {
	var i jserver.ClientInfo
	say := func(channel, body string, asString bool) {
		var w wire.Writer
		w.String(channel)
		if asString {
			w.String(body)
		} else {
			w.B = append(w.B, body...)
		}
		i.Hear(wire.NewReader(w.B))
	}
	say("minecraft:brand", "fabric", true)
	say("minecraft:register", "voicechat:a\x00journeymap:b\x00voicechat:a", false)
	say("other:thing", "xx", false)
	if i.Brand != "fabric" || strings.Join(i.Channels, " ") != "voicechat:a journeymap:b" {
		t.Errorf("%+v", i)
	}
}

// TestDetails: what is in an item's data comes back out of what the client is sent.
func TestDetails(t *testing.T) {
	p, _ := movePlayer(t)
	p.win = newWindows(p)
	for i, n := range []string{"minecraft:crossbow", "minecraft:arrow", "minecraft:firework_rocket", "minecraft:firework_star", "minecraft:goat_horn", "minecraft:shield"} {
		p.rem.gd.Items = append(p.rem.gd.Items, protocol.ItemEntry{Name: n, RuntimeID: int16(50 + i)})
	}
	send := func(id int32, meta uint32, nbt map[string]any) *jitem.Stack {
		var w wire.Writer
		p.writeStack(&w, protocol.ItemStack{Count: 1, ItemType: protocol.ItemType{NetworkID: id, MetadataValue: meta}, NBTData: nbt})
		r := wire.NewReader(w.B)
		var js jitem.Stack
		js.Decode(r)
		if r.Err != nil || js.Empty() {
			t.Fatalf("item %d: %v", id, r.Err)
		}
		return &js
	}
	arrow, _ := jitem.ByName("minecraft:arrow")
	if in, ok := send(50, 0, map[string]any{"chargedItem": map[string]any{"Name": "minecraft:arrow", "Count": uint8(1), "Damage": int16(0)}}).ChargedProjectiles(); !ok || len(in) != 1 || in[0].ID != arrow {
		t.Errorf("a loaded crossbow: %v %+v", ok, in)
	}
	if _, ok := send(50, 0, map[string]any{"Damage": int32(3)}).ChargedProjectiles(); ok {
		t.Error("an empty crossbow is loaded")
	}
	burst := map[string]any{"FireworkColor": [2]byte{1, 15}, "FireworkFade": []byte{4}, "FireworkType": uint8(4), "FireworkTrail": uint8(1)}
	f, ok := send(52, 0, map[string]any{"Fireworks": map[string]any{"Flight": uint8(3), "Explosions": []any{burst}}}).Fireworks()
	if !ok || f.FlightDuration != 3 || len(f.Explosions) != 1 || f.Explosions[0].Shape != 4 || len(f.Explosions[0].Colors) != 2 || f.Explosions[0].Colors[1] != 15790320 || !f.Explosions[0].Trail {
		t.Errorf("a rocket: %v %+v", ok, f)
	}
	if e, ok := send(53, 0, map[string]any{"FireworksItem": burst}).FireworkExplosion(); !ok || len(e.FadeColors) != 1 {
		t.Errorf("a star: %v %+v", ok, e)
	}
	call, _ := send(54, 5, nil).Holder(jitem.CompInstrument)
	if want := latest.RegistryID("minecraft:instrument", "minecraft:call_goat_horn"); want < 0 || call != want {
		t.Errorf("a horn plays %d, not %d", call, want)
	}
	s := send(55, 0, map[string]any{"Base": int32(15), "Patterns": []any{map[string]any{"Pattern": "bo", "Color": int32(0)}}})
	if l, ok := s.BannerPatterns(); !ok || len(l) != 1 || !s.Has(jitem.CompBaseColor) {
		t.Errorf("a shield: %v %+v", ok, l)
	}
}

func TestShake(t *testing.T) {
	p, take := fixPlayer(t)
	p.dispatchBedrock(&packet.CameraShake{Intensity: 0.3, Duration: 0.7})
	for range 200 {
		p.shakeTick()
	}
	if n := count(take(), latest.ClientboundPlayHurtAnimation); n != 3 {
		t.Errorf("%d tilts", n)
	}
}

// TestView: a new render distance in the client's settings is followed while it plays.
func TestView(t *testing.T) {
	p, take := fixPlayer(t)
	was := cfg.ViewDistance
	cfg.ViewDistance = 16
	t.Cleanup(func() { cfg.ViewDistance = was })
	p.viewDistance = 12
	say := func(view byte) {
		var w wire.Writer
		w.String("en_gb")
		w.Byte(view)
		w.VarInt(0)
		w.Bool(true)
		w.Byte(0x7f)
		w.VarInt(1)
		w.Bool(false)
		w.Bool(true)
		w.VarInt(0)
		for _, h := range javaHandlers[latest.ServerboundPlayClientInformation] {
			if _, err := h(p, wire.NewReader(w.B)); err != nil {
				t.Error(err)
			}
		}
	}
	say(12)
	if n := count(take(), latest.ClientboundPlaySetChunkCacheRadius); n != 0 {
		t.Errorf("nothing changed, %d told", n)
	}
	say(6)
	if n := count(take(), latest.ClientboundPlaySetChunkCacheRadius); n != 1 || p.viewDistance != 6 || p.info.Locale != "en_gb" {
		t.Errorf("%d told, view %d", n, p.viewDistance)
	}
	ok := false
	for _, pk := range p.rem.testOut {
		r, is := pk.(*packet.RequestChunkRadius)
		ok = ok || is && r.ChunkRadius == 8
	}
	if !ok {
		t.Error("the server was not asked")
	}
}

func TestWebLinks(t *testing.T) {
	c := legacy("§7Vote: §bminecraftservers.org/vote/698772§7, or https://minecraft-server-list.com/server/526807/#vote. Join play.crabsmp.net or evil.com/x")
	withWebLinks(&c)
	var urls []string
	all := ""
	var walk func(c *text.Component)
	walk = func(c *text.Component) {
		all += c.Text
		if c.Click != nil {
			urls = append(urls, c.Click.Value)
		}
		for i := range c.Extra {
			walk(&c.Extra[i])
		}
	}
	walk(&c)
	if got := strings.Join(urls, " "); got != "https://minecraftservers.org/vote/698772 https://minecraft-server-list.com/server/526807/#vote" {
		t.Errorf("links: %s", got)
	}
	if all != "Vote: minecraftservers.org/vote/698772, or https://minecraft-server-list.com/server/526807/#vote. Join play.crabsmp.net or evil.com/x" {
		t.Errorf("words: %q", all)
	}
}
