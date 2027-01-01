package bridge

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"delta/core/internal/blocks"
)

// The player list finds the words for a Java player whose name lost its prefix on the way, and keeps them apart from a
// Bedrock player of that name.
func TestTabByID(t *testing.T) {
	p, take := fixPlayer(t)
	java, bedrock := uuid.New(), uuid.New()
	p.ents.tab[java] = &tabEntry{id: java, name: "Ezchr", bedrock: "Ezchr", uniq: -5, sent: true, listed: true}
	p.ents.tab[bedrock] = &tabEntry{id: bedrock, name: "Ezchr", bedrock: "Ezchr", uniq: -9, sent: true, listed: true}
	take()
	p.rem.conn = nil
	p.crabTabList(tabMark + `{"h":[],"f":[],"n":[{"id":"-5","name":"_Ezchr","text":"[java]","order":1},{"id":"-9","name":"Ezchr","text":"[bedrock]","order":2}]}`)
	if a, b := p.ents.tab[java].dress.Text, p.ents.tab[bedrock].dress.Text; a != "[java]" || b != "[bedrock]" {
		t.Errorf("%q %q", a, b)
	}
}

// The jump key is told as it is held: one press for a held key that hops, and a press of its own in the air.
func TestJumpButton(t *testing.T) {
	p, take := movePlayer(t)
	tick(t, p, 0, mgl64.Vec3{0.5, 64, 0.5}, 0, 0, true)
	take()
	y := []float64{64, 64.42, 64.75, 65, 64.75, 64.42, 64, 64, 64.42, 64.75, 65}
	presses := 0
	for i := 1; i < len(y); i++ {
		tick(t, p, keyJump, mgl64.Vec3{0.5, y[i], 0.5}, 0, 0, y[i] == 64)
		f := take()[0].InputData
		if f.Load(packet.InputFlagJumpPressedRaw) {
			presses++
		}
		if !f.Load(packet.InputFlagJumpCurrentRaw) {
			t.Errorf("tick %d: the key is not down", i)
		}
	}
	if presses != 1 {
		t.Errorf("%d presses of a held key", presses)
	}
	tick(t, p, 0, mgl64.Vec3{0.5, 65.1, 0.5}, 0, 0, false)
	if f := take()[0].InputData; f.Load(packet.InputFlagJumpCurrentRaw) || !f.Load(packet.InputFlagJumpReleasedRaw) {
		t.Error("a key let go is not told")
	}
	tick(t, p, keyJump, mgl64.Vec3{0.5, 65.1, 0.5}, 0, 0, false)
	f := take()[0].InputData
	if !f.Load(packet.InputFlagJumpPressedRaw) || !f.Load(packet.InputFlagJumpCurrentRaw) || f.Load(packet.InputFlagJumping) || f.Load(packet.InputFlagJumpDown) {
		t.Error("a press in the air is not one, or jumps")
	}
}

func give(p *Player, k slotKey, name string, rid int32) {
	p.rem.gd.Items = append(p.rem.gd.Items, protocol.ItemEntry{Name: name, RuntimeID: int16(rid)})
	p.win.auth[k] = protocol.ItemInstance{StackNetworkID: rid, Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: rid}, Count: 1}}
}

func use(t *testing.T, p *Player, hand int32) {
	javaIn(t, p, latest.ServerboundPlayUseItem, func(w *wire.Writer) { w.VarInt(hand); w.VarInt(1); w.Float32(0); w.Float32(0) })
}

// A bow in the off hand is drawn and let go as the off hand's.
func TestOffHandBow(t *testing.T) {
	p, _ := movePlayer(t)
	p.win = newWindows(p)
	give(p, slotKey{protocol.ContainerHotBar, 0}, "bf:iron_sword", 31)
	give(p, slotKey{protocol.ContainerOffhand, 0}, "minecraft:bow", 32)
	p.rem.testOut = nil
	use(t, p, 0)
	use(t, p, 1)
	var uses []*protocol.UseItemTransactionData
	for _, pk := range p.rem.testOut {
		if tr, ok := pk.(*packet.InventoryTransaction); ok {
			uses = append(uses, tr.TransactionData.(*protocol.UseItemTransactionData))
		}
	}
	if len(uses) != 2 || uses[0].Hand != protocol.HandSlotMainHand || uses[1].Hand != protocol.HandSlotOffHand || uses[1].HeldItem.Stack.NetworkID != 32 {
		t.Fatalf("%d uses: %+v", len(uses), uses)
	}
	if !p.mv.use.srv || !p.mv.use.off {
		t.Error("the bow is not drawn")
	}
	p.rem.testOut = nil
	tick(t, p, 0, mgl64.Vec3{0.5, 64, 0.5}, 0, 0, true)
	for _, pk := range p.rem.testOut {
		if in, ok := pk.(*packet.PlayerAuthInput); ok && !in.InputData.Load(packet.InputFlagStartUsingItem) {
			t.Error("the input does not say that a use starts")
		}
	}
	p.rem.testOut = nil
	p.playerAction(releaseUse, protocol.BlockPos{}, 0)
	tr, _ := p.rem.testOut[0].(*packet.InventoryTransaction)
	if r, ok := tr.TransactionData.(*protocol.ReleaseItemTransactionData); !ok || r.Hand != protocol.HandSlotOffHand || r.HeldItem.Stack.NetworkID != 32 {
		t.Errorf("let go as %+v", tr.TransactionData)
	}
	// The main hand again, next time.
	give(p, slotKey{protocol.ContainerHotBar, 0}, "minecraft:bow", 33)
	use(t, p, 0)
	if p.mv.use.off {
		t.Error("the main hand's bow is taken for the off hand's")
	}
}

// The server takes the end of an off hand's use only with slot 0, whatever slot is held. When it says that the use goes
// on, it is told again.
func TestOffHandLetGo(t *testing.T) {
	p, _ := movePlayer(t)
	p.win = newWindows(p)
	p.win.held = 5
	give(p, slotKey{protocol.ContainerOffhand, 0}, "minecraft:bow", 32)
	says := func(using bool) {
		var flags int64
		if using {
			flags = 1 << protocol.EntityDataFlagUsingItem
		}
		p.selfMetadata(protocol.EntityMetadata{protocol.EntityDataKeyFlags: flags}, p.mv.tick)
	}
	released := func() (slots []int32) {
		for _, pk := range p.rem.testOut {
			if tr, ok := pk.(*packet.InventoryTransaction); ok {
				if r, ok := tr.TransactionData.(*protocol.ReleaseItemTransactionData); ok {
					slots = append(slots, r.HotBarSlot)
				}
			}
		}
		p.rem.testOut = nil
		return slots
	}
	stand := func(n int) {
		for range n {
			tick(t, p, 0, mgl64.Vec3{0.5, 64, 0.5}, 0, 0, true)
		}
	}
	use(t, p, 1)
	stand(2)
	says(true)
	stand(10)
	p.rem.testOut = nil
	p.playerAction(releaseUse, protocol.BlockPos{}, 0)
	if got := released(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("let go with the slots %v", got)
	}
	stand(3)
	says(false)
	stand(60)
	if got := released(); len(got) != 0 {
		t.Errorf("let go again with %v though the server had ended it", got)
	}
	use(t, p, 1)
	stand(2)
	says(true)
	stand(10)
	p.playerAction(releaseUse, protocol.BlockPos{}, 0)
	released()
	stand(100)
	if got := released(); len(got) != releaseTries || got[0] != 0 || got[1] != 5 {
		t.Errorf("the server went on, let go again with %v", got)
	}
	// Pressed so shortly that the server's word comes after the end: the client does not draw again.
	use(t, p, 1)
	p.playerAction(releaseUse, protocol.BlockPos{}, 0)
	says(false)
	p.playerAction(releaseUse, protocol.BlockPos{}, 0)
	p.java.out = nil
	says(true)
	for _, o := range p.java.out {
		if o.id == latest.ClientboundPlaySetEntityData {
			t.Error("the client is told to draw a bow it has let go of")
		}
	}
	// The main hand names the slot held.
	give(p, slotKey{protocol.ContainerHotBar, 5}, "minecraft:bow", 33)
	use(t, p, 0)
	p.rem.testOut = nil
	p.playerAction(releaseUse, protocol.BlockPos{}, 0)
	if got := released(); len(got) != 1 || got[0] != 5 {
		t.Errorf("the main hand let go with %v", got)
	}
}

func TestCooldownArmourLocks(t *testing.T) {
	p, take := fixPlayer(t)
	p.rem.gd.Items = []protocol.ItemEntry{{Name: "minecraft:diamond_chestplate", RuntimeID: 41}}
	take()
	p.startCooldown(&packet.ClientStartItemCooldown{Category: "shield", Duration: 100})
	out := take()
	if len(out) != 1 || out[0].id != latest.ClientboundPlayCooldown {
		t.Fatalf("%+v", out)
	}
	if r := wire.NewReader(out[0].w.B); r.String(64) != "minecraft:shield" || r.VarInt() != 100 {
		t.Error("the shield's cooldown")
	}
	if g := cooldownGroup("Astral Combat:Fish"); g != "crab:astral_combat_fish" {
		t.Error(g)
	}
	k := slotKey{protocol.ContainerArmor, 1}
	p.win.auth[k] = protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: 41}, Count: 1, NBTData: map[string]any{"Damage": int32(4)}}}
	p.wearArmour(&packet.PlayerArmourDamage{List: []protocol.PlayerArmourDamageEntry{{ArmourSlot: 1, Damage: 7}, {ArmourSlot: 2, Damage: 3}}})
	if d, _ := nbtNum(p.win.auth[k].Stack.NBTData["Damage"]); d != 7 || count(take(), latest.ClientboundPlayContainerSetSlot) != 1 {
		t.Errorf("damage %d", d)
	}
	p.self.speed = 0.1
	p.lockInputs(packet.ClientInputLockMovement)
	if p.walkSpeed(1) != 0 || p.jumpStrength() != 0 || count(take(), latest.ClientboundPlayUpdateAttributes) != 1 {
		t.Error("a locked player can walk")
	}
	p.lockInputs(0)
	if p.walkSpeed(1) == 0 || p.jumpStrength() == 0 || count(take(), latest.ClientboundPlayUpdateAttributes) != 1 {
		t.Error("a freed player cannot")
	}
}

func TestBookPages(t *testing.T) {
	long := strings.Repeat("word ", 120)
	pages := bookPages([]string{"short", long, ""})
	if len(pages) != 5 || pages[0] != "short" || strings.Join(pages[1:4], "") != long || pages[4] != "" {
		t.Errorf("%d pages %q", len(pages), pages)
	}
	for _, pg := range pages {
		if len([]rune(pg)) > bedrockBookPage {
			t.Error("a page too long")
		}
	}
}

func TestJavaPing(t *testing.T) {
	p, take := fixPlayer(t)
	other := uuid.New()
	p.rem.gd.EntityUniqueID = -1
	p.ents.tab[other] = &tabEntry{id: other, name: "B", uniq: -2, sent: true, listed: true}
	if _, ok := p.javaPing.ms(); ok {
		t.Error("a ping before one was measured")
	}
	for _, ms := range []int{40, 900, 42, 41, 39} {
		p.javaPing.add(time.Duration(ms) * time.Millisecond)
	}
	if ms, _ := p.javaPing.ms(); ms != 41 {
		t.Errorf("%d ms", ms)
	}
	javaPings.Store(int64(-2), sharedPing{120, time.Now()})
	take()
	p.sharePing()
	p.sharePing()
	if n := count(take(), latest.ClientboundPlayPlayerInfoUpdate); n != 1 {
		t.Errorf("the other's ping told %d times", n)
	}
	if w := pingWords("Your", 41, true); w != pingTick+"§7Your ping: §a41 ms" {
		t.Error(w)
	}
}

// Plushies and the mailbox of the real pack (CRAB_PACK, and CRAB_WARM: the packs/warm.nbt of a server with it): each
// state has its turn and its texture, and a display that comes and goes with the block.
func TestPlacedBlocks(t *testing.T) {
	dir, warm := os.Getenv("CRAB_PACK"), os.Getenv("CRAB_WARM")
	if dir == "" || warm == "" {
		t.Skip("CRAB_PACK or CRAB_WARM not set")
	}
	data, err := os.ReadFile(warm)
	var w packWarm
	if err != nil || nbt.UnmarshalEncoding(data, &w, nbt.LittleEndian) != nil {
		t.Fatal(err)
	}
	pal, err := blocks.NewPalette(w.Blocks, w.Hashes)
	if err != nil {
		t.Fatal(err)
	}
	slots, state := freeSlots(pal)
	in := &javapack.Input{MaxParts: 24, Slots: slots}
	for _, b := range w.Blocks {
		if !strings.HasPrefix(b.Name, "minecraft:") {
			in.Blocks = append(in.Blocks, javapack.Block{Name: b.Name, Props: b.Properties})
		}
	}
	src, _ := javapack.ReadDir(dir)
	in.Packs = []*javapack.Source{src}
	res, err := javapack.Convert(in)
	if err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("CRAB_OUT"); out != "" {
		_ = os.WriteFile(out, res.Zip, 0o644)
	}
	looks := placedLooks(pal, res, state[res.Hollow])
	t.Logf("%d blocks with displays, %d states, %d on full blocks, empty block %s", len(res.Placed), len(looks), len(res.Blocks), slots[res.Hollow].Key())
	seen := map[string]placedLook{}
	var west uint32
	pal.EachCustom("plushies:cat_plushie", func(i uint32, props map[string]any) {
		k := props["minecraft:cardinal_direction"].(string) + " " + props["plushies:finish"].(string)
		seen[k] = looks[i]
		if k == "west gold" {
			west = i
		}
	})
	if len(seen) != 12 || seen["south none"].yaw != 180 || seen["north none"].yaw != 0 || seen["west none"].yaw != -90 || seen["east none"].yaw != 90 {
		t.Errorf("%v", seen)
	}
	if a, b, c := seen["west none"].model, seen["west gold"].model, seen["west rainbow"].model; a == b || b == c || a == c || a == "" {
		t.Errorf("finishes %q %q %q", a, b, c)
	}
	if pal.Filter(west) != 0 || !pal.Solid(west) || pal.FullSolid(west) {
		t.Error("a plushie takes light away")
	}

	p, take := fixPlayer(t)
	p.rem.placed = looks
	take()
	at := cube.Pos{3, 70, -5}
	p.placeBlock(at, west)
	p.placeBlock(at, west)
	if out := take(); count(out, latest.ClientboundPlayAddEntity) != 1 || count(out, latest.ClientboundPlaySetEntityData) != 1 {
		t.Error("not one display")
	}
	p.placeBlock(at, pal.Air)
	if out := take(); count(out, latest.ClientboundPlayRemoveEntities) != 1 || len(p.small) != 0 {
		t.Error("the display stays")
	}
}

// A second dimension change before the first is loaded: the server hears that one is done, and only the last.
func TestTwoDimensionChanges(t *testing.T) {
	p, _ := movePlayer(t)
	p.win = newWindows(p)
	p.changeDimension(&packet.ChangeDimension{Dimension: 1, LoadingScreenID: protocol.Option(uint32(1))})
	first := p.dimLoaded
	p.changeDimension(&packet.ChangeDimension{Dimension: 2, LoadingScreenID: protocol.Option(uint32(2))})
	p.rem.testOut = nil
	p.dimLoaded()
	first() // its timeout
	var ids []uint32
	for _, pk := range p.rem.testOut {
		if s, ok := pk.(*packet.ServerBoundLoadingScreen); ok {
			id, _ := s.LoadingScreenID.Value()
			ids = append(ids, id)
		}
	}
	if len(ids) != 2 || ids[0] != 2 || ids[1] != 2 {
		t.Errorf("loading screens told: %v", ids)
	}
}
