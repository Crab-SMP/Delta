package particles

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"

	"github.com/ezchr/delta/bedrockpack/molang"
)

// Live effects are worked out particle by particle while they play, because what they look like comes with the packet
// that spawns them (variables: a radius, a count, a tint) or they are large pictures, which no Java particle is. Parse
// keeps their file; the other effects are the one Java particle it picked.
//
// A small particle is dust in its colour where the file says it is at 0.35 of its life. One with a Sheet is a Sprite:
// the caller shows the texture itself, at its place, size and turn.

// Live is what a live effect keeps of its file.
type Live struct {
	// Parts are the components, as JSON.
	Parts []byte
	// Texture is the path of the picture, Sheet the item model with its tiles ("" for a small particle), Cols and Rows how
	// many there are. Picture is its average colour.
	Texture    string
	Sheet      string
	Cols, Rows int
	Picture    [3]float64
}

// What live effects may cost one player.
const (
	liveAtOnce  = 32  // particles a tick of one effect
	sheetAtOnce = 4   // sprites a tick of an effect that goes on
	sheetBurst  = 90  // and of one that comes at once
	mostSprites = 160 // in the world
	liveLongest = 20.0
	smallTile   = 256 // pixels: pictures under that are dust
)

// How a sprite is turned.
const (
	FacesViewer = iota // all the way
	FacesAround        // upright, towards the viewer
	FacesUp            // flat on the floor
)

// Sprite is one large particle.
type Sprite struct {
	Sheet  string
	Facing int
	// Life is how many ticks it is there, Every how often it should be looked at again.
	Life, Every int
	p           *livePart
}

// Look is how a sprite is at a moment of its life: where its middle is, half its width and height, its turn in
// degrees, its colour (RGB) and the number of its tile.
type Look struct {
	At     [3]float64
	W, H   float64
	Turn   float64
	Colour uint32
	Tile   int
}

// At is how the sprite is tick ticks after it came.
func (s *Sprite) At(tick int) Look { return s.p.at(min(float64(tick)/20, s.p.life)) }

// liveDef is a live effect's file, read once.
type liveDef struct {
	syms                           *molang.Symbols
	burst                          bool
	count, rate, most              *molang.Expr
	active, sleep                  *molang.Expr
	loop                           bool
	shape                          string
	offset, normal, half, dir, acc [3]*molang.Expr
	hasDir, inwards, surface       bool
	radius, speed, drag, life      *molang.Expr
	turn, turnRate                 *molang.Expr
	size                           [2]*molang.Expr
	colour                         [4]*molang.Expr
	facing                         int
	uv                             [2]*molang.Expr
	tile                           [2]float64
	flip                           *liveFlip
}

type liveFlip struct {
	step        [2]float64
	fps, frames float64
	stretch     bool
	loop        bool
}

type livePart struct {
	d      *liveDef
	l      *Live
	env    *molang.Env
	from   [3]float64
	v, acc [3]float64
	drag   float64
	life   float64
	born   float64 // the effect's age then
	turn   float64
	rate   float64
}

var liveDefs sync.Map // *Live -> *liveDef

func (l *Live) def() *liveDef {
	if d, ok := liveDefs.Load(l); ok {
		return d.(*liveDef)
	}
	d, _ := liveDefs.LoadOrStore(l, readLive(l.Parts))
	return d.(*liveDef)
}

type liveReader struct {
	c    map[string]json.RawMessage
	syms *molang.Symbols
}

func (r *liveReader) x(raw json.RawMessage, def float64) *molang.Expr {
	var f float64
	var s string
	if len(raw) == 0 || string(raw) == "null" {
		return molang.Num(def)
	}
	if json.Unmarshal(raw, &f) == nil {
		return molang.Num(f)
	}
	if json.Unmarshal(raw, &s) == nil {
		if x, err := molang.Compile(s, r.syms); err == nil {
			return x
		}
	}
	return molang.Num(def)
}

func (r *liveReader) list(raw json.RawMessage, into []*molang.Expr, def float64) bool {
	var l []json.RawMessage
	ok := json.Unmarshal(raw, &l) == nil && len(l) > 0
	for i := range into {
		into[i] = molang.Num(def)
		if ok && i < len(l) {
			into[i] = r.x(l[i], def)
		}
	}
	return ok
}

func (r *liveReader) get(name string, v any) bool {
	raw, ok := r.c["minecraft:"+name]
	return ok && json.Unmarshal(raw, v) == nil
}

type liveUV struct {
	W    float64         `json:"texture_width"`
	H    float64         `json:"texture_height"`
	UV   json.RawMessage `json:"uv"`
	Size json.RawMessage `json:"uv_size"`
	Flip *struct {
		Base    json.RawMessage `json:"base_UV"`
		Size    json.RawMessage `json:"size_UV"`
		Step    json.RawMessage `json:"step_UV"`
		FPS     float64         `json:"frames_per_second"`
		Max     float64         `json:"max_frame"`
		Stretch bool            `json:"stretch_to_lifetime"`
		Loop    bool            `json:"loop"`
	} `json:"flipbook"`
}

// tiles is how a picture is cut; false when its file does not say it in numbers.
func (u *liveUV) tiles() (w, h float64, ok bool) {
	raw := u.Size
	if u.Flip != nil {
		raw = u.Flip.Size
	}
	var s [2]float64
	if json.Unmarshal(raw, &s) != nil || s[0] <= 0 || s[1] <= 0 || u.W < s[0] || u.H < s[1] {
		return 0, 0, false
	}
	return s[0], s[1], true
}

func readLive(parts []byte) *liveDef {
	r := &liveReader{syms: molang.NewSymbols()}
	_ = json.Unmarshal(parts, &r.c)
	d := &liveDef{syms: r.syms}
	var n struct {
		Num  json.RawMessage `json:"num_particles"`
		Rate json.RawMessage `json:"spawn_rate"`
		Max  json.RawMessage `json:"max_particles"`
	}
	d.burst = r.get("emitter_rate_instant", &n)
	if !d.burst {
		r.get("emitter_rate_steady", &n)
	}
	d.count, d.rate, d.most = r.x(n.Num, 1), r.x(n.Rate, 1), r.x(n.Max, 50)
	var t struct {
		Active json.RawMessage `json:"active_time"`
		Sleep  json.RawMessage `json:"sleep_time"`
	}
	if d.loop = r.get("emitter_lifetime_looping", &t); !d.loop {
		r.get("emitter_lifetime_once", &t)
	}
	d.active, d.sleep = r.x(t.Active, 1), r.x(t.Sleep, 0)
	var s struct {
		Offset    json.RawMessage `json:"offset"`
		Radius    json.RawMessage `json:"radius"`
		Half      json.RawMessage `json:"half_dimensions"`
		Normal    json.RawMessage `json:"plane_normal"`
		Surface   bool            `json:"surface_only"`
		Direction json.RawMessage `json:"direction"`
	}
	for _, shape := range []string{"point", "sphere", "box", "disc", "custom", "entity_aabb"} {
		if r.get("emitter_shape_"+shape, &s) {
			d.shape = shape
			break
		}
	}
	r.list(s.Offset, d.offset[:], 0)
	r.list(s.Half, d.half[:], 0.5)
	if !r.list(s.Normal, d.normal[:], 0) {
		d.normal[1] = molang.Num(1)
	}
	d.hasDir = r.list(s.Direction, d.dir[:], 0)
	d.inwards = strings.Contains(string(s.Direction), "inwards")
	d.surface, d.radius = s.Surface, r.x(s.Radius, 1)
	d.speed = r.x(r.c["minecraft:particle_initial_speed"], 0)
	var l struct {
		Max json.RawMessage `json:"max_lifetime"`
	}
	r.get("particle_lifetime_expression", &l)
	d.life = r.x(l.Max, 1)
	var m struct {
		Acc  json.RawMessage `json:"linear_acceleration"`
		Drag json.RawMessage `json:"linear_drag_coefficient"`
	}
	r.get("particle_motion_dynamic", &m)
	r.list(m.Acc, d.acc[:], 0)
	d.drag = r.x(m.Drag, 0)
	var spin struct {
		Turn json.RawMessage `json:"rotation"`
		Rate json.RawMessage `json:"rotation_rate"`
	}
	r.get("particle_initial_spin", &spin)
	d.turn, d.turnRate = r.x(spin.Turn, 0), r.x(spin.Rate, 0)
	var b struct {
		Size   json.RawMessage `json:"size"`
		Facing string          `json:"facing_camera_mode"`
		UV     liveUV          `json:"uv"`
	}
	r.get("particle_appearance_billboard", &b)
	r.list(b.Size, d.size[:], 0.1)
	switch b.Facing {
	case "emitter_transform_xz":
		d.facing = FacesUp
	case "lookat_y", "rotate_y":
		d.facing = FacesAround
	}
	d.tile[0], d.tile[1], _ = b.UV.tiles()
	if f := b.UV.Flip; f != nil {
		r.list(f.Base, d.uv[:], 0)
		d.flip = &liveFlip{fps: f.FPS, frames: max(f.Max, 1), stretch: f.Stretch, loop: f.Loop}
		_ = json.Unmarshal(f.Step, &d.flip.step)
	} else {
		r.list(b.UV.UV, d.uv[:], 0)
	}
	var c struct {
		Color json.RawMessage `json:"color"`
	}
	r.get("particle_appearance_tinting", &c)
	r.list(c.Color, d.colour[:], 1)
	return d
}

// liveRun is a live effect that plays.
type liveRun struct {
	d     *liveDef
	l     *Live
	env   *molang.Env
	age   int
	due   float64
	total int
	on    int // ticks it makes particles for
	rest  int
	rate  float64
	most  int
}

func newLiveRun(l *Live, vars map[string]float64) *liveRun {
	d := l.def()
	r := &liveRun{d: d, l: l, env: molang.NewEnv(noHost{}, rand.Uint64()|1)}
	for n, v := range vars {
		r.env.Set(d.syms.Var(n), v)
	}
	for i := 1; i <= 4; i++ {
		r.env.Set(d.syms.Var("emitter_random_"+strconv.Itoa(i)), rand.Float64())
	}
	r.clock()
	secs := clamp(finite(d.active.Eval(r.env)), 0, liveLongest)
	r.env.Set(d.syms.Var("emitter_lifetime"), secs)
	r.on, r.rest = max(1, int(math.Round(secs*20))), int(clamp(finite(d.sleep.Eval(r.env)), 0, liveLongest)*20)
	r.rate, r.most = clamp(finite(d.rate.Eval(r.env)), 0, 2000)/20, int(clamp(finite(d.most.Eval(r.env)), 1, 1000))
	return r
}

func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func (r *liveRun) clock() {
	r.env.Set(r.d.syms.Var("emitter_age"), float64(r.age)/20)
	r.env.LifeTime = float64(r.age) / 20
}

// make is how many particles come this tick.
func (r *liveRun) make() int {
	n, at := 0, liveAtOnce
	if r.d.burst {
		if r.age == 0 {
			n = int(clamp(math.Round(finite(r.d.count.Eval(r.env))), 0, 1000))
		}
		if at = sheetBurst; r.l.Sheet == "" {
			at = 2 * liveAtOnce
		}
	} else if r.age < r.on {
		r.due += r.rate
		n = int(r.due)
		r.due -= float64(n)
		n = min(n, r.most-r.total)
		if r.l.Sheet != "" {
			at = sheetAtOnce
		}
	}
	n = max(0, min(n, at))
	r.total += n
	return n
}

func axis(e *molang.Env, x [3]*molang.Expr) (v [3]float64) {
	for i := range x {
		v[i] = finite(x[i].Eval(e))
	}
	return v
}

func length(v [3]float64) float64 { return math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2]) }

// part makes one particle; nil: it does not live.
func (r *liveRun) part() *livePart {
	d := r.d
	e := r.env.Clone(noHost{})
	for i := 1; i <= 4; i++ {
		e.Set(d.syms.Var("particle_random_"+strconv.Itoa(i)), rand.Float64())
	}
	e.WithRandom(molang.NewEnv(noHost{}, rand.Uint64()|1)) // a copy goes on with those of the one it was copied from
	p := &livePart{d: d, l: r.l, env: e, born: float64(r.age) / 20}
	e.Set(d.syms.Var("particle_age"), 0)
	if p.life = min(finite(d.life.Eval(e)), liveLongest); p.life < 0.04 {
		return nil
	}
	e.Set(d.syms.Var("particle_lifetime"), p.life)
	var out [3]float64 // away from the middle
	rad := math.Abs(finite(d.radius.Eval(e)))
	switch d.shape {
	case "sphere", "disc":
		for length(out) < 1e-6 {
			for i := range out {
				out[i] = rand.NormFloat64()
			}
			if n := axis(e, d.normal); d.shape == "disc" && length(n) > 0 {
				l := length(n)
				dot := (out[0]*n[0] + out[1]*n[1] + out[2]*n[2]) / l
				for i := range out {
					out[i] -= dot * n[i] / l
				}
			}
		}
		k, l := rad, length(out)
		if !d.surface {
			if d.shape == "disc" {
				k *= math.Sqrt(rand.Float64())
			} else {
				k *= math.Cbrt(rand.Float64())
			}
		}
		for i := range out {
			out[i] /= l
			p.from[i] = out[i] * k
		}
	case "box":
		half := axis(e, d.half)
		for i := range half {
			p.from[i] = half[i] * (2*rand.Float64() - 1)
		}
		out = p.from
	}
	off := axis(e, d.offset)
	for i := range off {
		p.from[i] += off[i]
	}
	way := out
	if d.hasDir {
		way = axis(e, d.dir)
	} else if d.inwards {
		way = [3]float64{-out[0], -out[1], -out[2]}
	}
	if l, speed := length(way), finite(d.speed.Eval(e)); l > 1e-9 {
		for i := range way {
			p.v[i] = way[i] / l * speed
		}
	}
	p.acc, p.drag = axis(e, d.acc), max(0, finite(d.drag.Eval(e)))
	p.turn, p.rate = finite(d.turn.Eval(e)), finite(d.turnRate.Eval(e))
	return p
}

// place is where it is t seconds after it came.
func (p *livePart) place(t float64) (at [3]float64) {
	far := t // how long it has flown, less what the air took
	if p.drag > 1e-6 {
		far = (1 - math.Exp(-p.drag*t)) / p.drag
	}
	for i := range at {
		at[i] = p.from[i] + p.v[i]*far + p.acc[i]*far*far/2
	}
	return at
}

func (p *livePart) at(t float64) Look {
	d, e := p.d, p.env
	e.Set(d.syms.Var("particle_age"), t)
	e.Set(d.syms.Var("emitter_age"), p.born+t)
	l := Look{At: p.place(t), W: math.Abs(finite(d.size[0].Eval(e))), H: math.Abs(finite(d.size[1].Eval(e))), Turn: p.turn + p.rate*t}
	var c [3]float64
	for i := range c {
		c[i] = clamp(finite(d.colour[i].Eval(e)), 0, 1)
	}
	l.Colour = argb(c) & 0xffffff
	u, v := finite(d.uv[0].Eval(e)), finite(d.uv[1].Eval(e))
	if f := d.flip; f != nil {
		n := math.Floor(t * f.fps)
		if f.stretch {
			n = math.Floor(t / p.life * f.frames)
		}
		if f.loop {
			n = math.Mod(n, f.frames)
		}
		n = clamp(n, 0, f.frames-1)
		u, v = u+f.step[0]*n, v+f.step[1]*n
	}
	if p.l.Cols > 0 && d.tile[0] > 0 && d.tile[1] > 0 {
		col, row := int(u/d.tile[0]+1e-6), int(v/d.tile[1]+1e-6)
		l.Tile = min(max(row, 0), p.l.Rows-1)*p.l.Cols + min(max(col, 0), p.l.Cols-1)
	}
	return l
}

// tick makes this tick's particles at pos.
func (r *liveRun) tick(m *Emitters, pos [3]float64, show bool) {
	r.clock()
	for n := r.make(); n > 0; n-- {
		p := r.part()
		if p == nil || !show {
			continue
		}
		for i := range p.from {
			p.from[i] += pos[i]
		}
		if r.l.Sheet != "" {
			if m.Sprite != nil {
				s := &Sprite{Sheet: r.l.Sheet, Facing: r.d.facing, Life: max(1, int(math.Round(p.life*20))), p: p}
				if s.Every = 2; r.total > 8 {
					s.Every = max(2, (s.Life+1)/2) // one of many
				}
				m.Sprite(s)
			}
			continue
		}
		l := p.at(p.life * 0.35)
		for i, k := range [3]uint{16, 8, 0} {
			l.Colour = l.Colour&^(0xff<<k) | uint32(float64(l.Colour>>k&0xff)*clamp(r.l.Picture[i], 0, 1))<<k
		}
		size := max(l.W, l.H)
		if size <= 0 {
			continue
		}
		m.Show(&Effect{Particle: Particle{Java: "dust", Colour: 0xff<<24 | l.Colour}, Size: float32(clamp(size/dustHalf*0.65, 0.35, 3))}, l.At, Draw{}, 0)
	}
	r.age++
}

// over reports whether the run is done; one that loops starts again.
func (r *liveRun) over() bool {
	if r.age < r.on+r.rest {
		return false
	}
	if !r.d.loop {
		return true
	}
	r.age, r.total = 0, 0
	return false
}

// builtin are the variables a particle has by itself.
func builtin(name string) bool {
	for _, p := range []string{"particle_", "emitter_", "color", "colour", "entity_scale"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// needsVariables reports whether a file asks for variables of the one who spawns it.
func needsVariables(c map[string]json.RawMessage) bool {
	all, _ := json.Marshal(c)
	s := strings.ToLower(string(all))
	for _, p := range []string{"v.", "variable."} {
		for at := 0; ; {
			i := strings.Index(s[at:], p)
			if i < 0 {
				break
			}
			at += i + len(p)
			if i := at - len(p) - 1; i >= 0 && (s[i] >= 'a' && s[i] <= 'z' || s[i] == '_' || s[i] == '.') {
				continue // the end of another word
			}
			if !builtin(s[at:]) {
				return true
			}
		}
	}
	return false
}

// canLive reports whether a file uses only what live effects know.
func canLive(c map[string]json.RawMessage) bool {
	for _, n := range []string{"emitter_initialization", "particle_initialization", "emitter_lifetime_expression", "emitter_rate_manual", "particle_motion_parametric", "emitter_local_space"} {
		if _, has := c["minecraft:"+n]; has {
			return false
		}
	}
	var t struct {
		Color json.RawMessage `json:"color"`
	}
	if raw, has := c["minecraft:particle_appearance_tinting"]; has {
		var l []json.RawMessage
		return json.Unmarshal(raw, &t) == nil && json.Unmarshal(t.Color, &l) == nil
	}
	return true
}

// liveOf keeps what a live effect needs of its file.
func liveOf(c map[string]json.RawMessage, texture string, picture [3]float64) *Live {
	l := &Live{Texture: texture, Picture: picture}
	l.Parts, _ = json.Marshal(c)
	return l
}

// Tiles is how the picture of a live effect is cut: a tile's size of the picture's (the file's own units) and how many
// there are. ok is false for one too small to be more than a speck.
func (l *Live) Tiles() (cols, rows int, ok bool) {
	var c map[string]json.RawMessage
	_ = json.Unmarshal(l.Parts, &c)
	var b struct {
		UV liveUV `json:"uv"`
	}
	if json.Unmarshal(c["minecraft:particle_appearance_billboard"], &b) != nil {
		return 0, 0, false
	}
	w, h, ok := b.UV.tiles()
	if !ok || w*h < smallTile {
		return 0, 0, false
	}
	return int(b.UV.W / w), int(b.UV.H / h), true
}
