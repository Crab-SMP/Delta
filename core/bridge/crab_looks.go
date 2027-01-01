package bridge

import (
	"sync"

	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/delta/bedrockpack/molang"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Which of its looks (javapack.Entity.Looks) a custom entity shows: the first whose condition
// holds for its properties.

var lookConds sync.Map // Molang -> *molang.Expr

func lookShown(cond string, e *entity) bool {
	if cond == "" {
		return true
	}
	x, ok := lookConds.Load(cond)
	if !ok {
		c, err := molang.Compile(cond, molang.NewSymbols())
		if err != nil {
			c = molang.Num(0)
		}
		x, _ = lookConds.LoadOrStore(cond, c)
	}
	return x.(*molang.Expr).Eval(molang.NewEnv(e, 1)) != 0
}

// lookOf is the number of e's look and its models, -1 and base when it has only the one or none holds.
func lookOf(base javapack.Entity, e *entity) (int, javapack.Entity) {
	for i, l := range base.Looks {
		if lookShown(l.Cond, e) {
			return i, l.Ent
		}
	}
	return -1, base
}

func init() {
	OnBedrock(packet.IDSetActorData, func(p *Player, pk *packet.SetActorData) {
		me, e := p.packs.ents[pk.EntityRuntimeID], p.ents.shown[pk.EntityRuntimeID]
		if me == nil || e == nil || len(me.base.Looks) == 0 {
			return
		}
		p.applyProps(e, pk.EntityProperties)
		n, m := lookOf(me.base, e)
		if n == me.look {
			return
		}
		p.dropAnimParts(e, me)
		p.fx.Stop(me, nil)
		me.look, me.m, me.bright = n, m, n >= 0 && me.base.Looks[n].Bright
		me.anim = p.newModelAnim(e, m.Anim)
		p.animEffects(e, me)
		p.packs.animRankNow = p.packs.animRankNow || me.anim != nil
		p.sendModelData(e, me, true)
	})
}
