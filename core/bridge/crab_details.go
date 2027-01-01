package bridge

import (
	"math/rand/v2"
	"reflect"
	"strings"

	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// What is in an item's data and was not told a Java client: the arrow in a loaded crossbow (without it the client shows
// it empty and draws it again), rockets and firework stars, the sound of a goat horn, the banner on a shield.

// dyes are the colours of Java's fireworks by Bedrock dye (0 black).
var dyes = [16]int32{1973019, 11743532, 3887386, 5320730, 2437522, 8073150, 2651799, 11250603, 4408131, 14188952, 4312372, 14602026, 6719955, 12801229, 15435844, 15790320}

// fireworkShapes are Java's shapes by Bedrock's: small, large, star, creeper, burst. They are the same.
const fireworkShapes = 5

func dyeList(v any) (out []int32) {
	r := reflect.ValueOf(v)
	if k := r.Kind(); k != reflect.Array && k != reflect.Slice {
		return nil
	}
	for i := range min(r.Len(), 64) {
		if c, ok := nbtNum(r.Index(i).Interface()); ok && int(c)&15 == int(c) {
			out = append(out, dyes[int(c)])
		}
	}
	return out
}

func explosionOf(m map[string]any) jitem.FireworkExplosion {
	shape, _ := nbtNum(m["FireworkType"])
	trail, _ := nbtNum(m["FireworkTrail"])
	twinkle, _ := nbtNum(m["FireworkFlicker"])
	e := jitem.FireworkExplosion{Colors: dyeList(m["FireworkColor"]), FadeColors: dyeList(m["FireworkFade"]), Trail: trail != 0, Twinkle: twinkle != 0}
	if shape > 0 && shape < fireworkShapes {
		e.Shape = int32(shape)
	}
	return e
}

func (p *Player) details(name string, meta int16, nbt map[string]any, js *jitem.Stack) {
	switch strings.TrimPrefix(name, "minecraft:") {
	case "goat_horn":
		if id := latest.RegistryID("minecraft:instrument", "minecraft:"+hornOf(meta)); id >= 0 {
			js.SetHolder(jitem.CompInstrument, id)
		}
	case "crossbow":
		if m, ok := nbt["chargedItem"].(map[string]any); ok {
			var in jitem.Stack
			if p.stackOf(m, &in); !in.Empty() {
				js.SetChargedProjectiles([]jitem.Stack{in})
			}
		}
	case "firework_rocket":
		m, ok := nbt["Fireworks"].(map[string]any)
		if !ok {
			return
		}
		f := jitem.Fireworks{FlightDuration: 1}
		if n, ok := nbtNum(m["Flight"]); ok && n >= 0 && n < 128 {
			f.FlightDuration = int32(n)
		}
		list, _ := m["Explosions"].([]any)
		for _, v := range list[:min(len(list), 16)] {
			if e, ok := v.(map[string]any); ok {
				f.Explosions = append(f.Explosions, explosionOf(e))
			}
		}
		js.SetFireworks(f)
	case "firework_star":
		if m, ok := nbt["FireworksItem"].(map[string]any); ok {
			js.SetFireworkExplosion(explosionOf(m))
		}
	case "shield":
		if c, ok := nbtNum(nbt["Base"]); ok && c >= 0 && c < 16 {
			js.SetInt(jitem.CompBaseColor, int32(15-c))
		}
	}
}

// hornOf is a goat horn's tune by its data value, in the order both editions have.
func hornOf(meta int16) string {
	tunes := [...]string{"ponder", "sing", "seek", "feel", "admire", "call", "yearn", "dream"}
	return tunes[int(meta)&7] + "_goat_horn"
}

// stackOf is an item kept in another one's data: Name, Count, Damage, tag.
func (p *Player) stackOf(m map[string]any, st *jitem.Stack) {
	name, _ := m["Name"].(string)
	count, _ := nbtNum(m["Count"])
	if name == "" || count <= 0 {
		return
	}
	meta, _ := nbtNum(m["Damage"])
	in := protocol.ItemStack{Count: uint16(count), ItemType: protocol.ItemType{NetworkID: p.items().ids[name], MetadataValue: uint32(meta)}}
	if tag, ok := m["tag"].(map[string]any); ok {
		in.NBTData = make(map[string]any, len(tag))
		for k, v := range tag {
			if k != "Items" && k != "chargedItem" { // no boxes within boxes
				in.NBTData[k] = v
			}
		}
	}
	if in.NetworkID != 0 {
		p.javaStack(in, st)
		return
	}
	st.Count, st.ID, st.ItemName = int32(count), javaPaper, jitem.Text{Text: prettyName(name)}
	st.Add(jitem.CompItemName)
}

// A shaking camera: Java has none a server can ask for but the tilt of being hurt, without the hurt. It is worked through
// every few ticks for as long as the shake lasts; the client's "damage tilt" setting holds for it.

const (
	tiltTicks   = 7
	leastShake  = 0.02
	longestTilt = 60
)

func (p *Player) shakeTick() {
	if p.shake <= 0 {
		return
	}
	if p.shake%tiltTicks == 0 {
		w := p.pk()
		w.VarInt(SelfEntityID)
		w.Float32(rand.Float32() * 360)
		p.send(latest.ClientboundPlayHurtAnimation, w)
	}
	p.shake--
}

func init() {
	OnBedrock(packet.IDCameraShake, func(p *Player, pk *packet.CameraShake) {
		if pk.Action != packet.CameraShakeActionAdd {
			p.shake = 0
			return
		}
		if pk.Intensity < leastShake || pk.Duration <= 0 {
			return
		}
		turns := int(min(pk.Duration*20, longestTilt))/tiltTicks + 1
		p.shake = max(p.shake, turns*tiltTicks)
	})
	OnTick((*Player).shakeTick)
	OnReset(func(p *Player, newConn bool) { p.shake = 0 })
}
