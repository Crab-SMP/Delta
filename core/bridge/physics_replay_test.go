package bridge

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"delta/core/internal/bdsphys"
	"delta/core/internal/blocks"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/go-gl/mathgl/mgl64"
)

// TestPhysicsReplay runs recorded inputs through bdsphys and through stepAhead and compares both with the
// places the server's player was at. It needs recordings: PHYS_LANES is the file with the blocks,
// PHYS_LOGS the directories (;) with <scenario>.log (JB_DEBUG_MOVE) and <scenario>.bds, PHYS_ONLY a
// pattern for the scenarios, PHYS_SHOW prints every input of those.
func TestPhysicsReplay(t *testing.T) {
	if os.Getenv("PHYS_LANES") == "" {
		t.Skip("no recordings")
	}
	w := readLanes(t, os.Getenv("PHYS_LANES"))
	only := regexp.MustCompile(os.Getenv("PHYS_ONLY"))
	show := os.Getenv("PHYS_SHOW") != ""
	p, _ := movePlayer(t)
	p.self.speed = 0.1
	fill := false
	type key struct{ group string }
	sums := map[string]*[4][]float64{}
	files := 0
	for _, pat := range strings.Split(os.Getenv("PHYS_LOGS"), ";") {
		dirs, _ := filepath.Glob(pat)
		for _, d := range dirs {
			logs, _ := filepath.Glob(filepath.Join(d, "*.bds"))
			for _, f := range logs {
				name := strings.TrimSuffix(filepath.Base(f), ".bds")
				lane := w.scen[name]
				if lane == "" || !only.MatchString(name) {
					continue
				}
				rows := readRows(f)
				in := readInputs(strings.TrimSuffix(f, ".bds") + ".log")
				if len(rows) < 20 || len(in) < 20 {
					continue
				}
				files++
				if !fill {
					w.fillWorld(p, lane)
					fill = true
				}
				at := match(rows, in, func(j int) mgl64.Vec3 { return in[j].pos })
				// The client may be elsewhere (knockback): match with our own run, which starts with the first match.
				if os.Getenv("PHYS_CLIENT") == "" {
					free := &replay{w: w.lanes[lane], p: p, in: in, at: at, creative: !strings.HasPrefix(name, "flsv"), free: true, sim: make([]mgl64.Vec3, len(in))}
					free.run()
					at = match(rows, in, func(j int) mgl64.Vec3 { return free.sim[j] })
				}
				r := &replay{w: w.lanes[lane], p: p, in: in, at: at, show: show, creative: !strings.HasPrefix(name, "flsv")}
				if show {
					fmt.Println("=====", f)
				}
				r.run()
				g := name
				if os.Getenv("PHYS_GROUP") == "lane" {
					g = lane
				}
				s := sums[g]
				if s == nil {
					s = &[4][]float64{}
					sums[g] = s
				}
				for i := range s {
					s[i] = append(s[i], r.err[i]...)
				}
			}
		}
	}
	var names []string
	for n := range sums {
		names = append(names, n)
	}
	sort.Strings(names)
	fmt.Printf("%d recordings. Distance to the server's place in blocks: mean / 95%% / largest\n", files)
	fmt.Printf("%-22s %6s | %-24s | %-24s | %-24s | %-24s\n", "", "inputs", "1 step, physics", "1 step, stepAhead", "10 steps, physics", "10 steps, stepAhead")
	var all [4][]float64
	line := func(n string, s *[4][]float64) {
		fmt.Printf("%-22s %6d", n, len(s[0]))
		for i := range s {
			fmt.Printf(" | %s", stats(s[i]))
		}
		fmt.Println()
	}
	for _, n := range names {
		line(n, sums[n])
		for i := range all {
			all[i] = append(all[i], sums[n][i]...)
		}
	}
	line("ALL", &all)
}

func stats(v []float64) string {
	if len(v) == 0 {
		return fmt.Sprintf("%-24s", "-")
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	var sum float64
	for _, x := range s {
		sum += x
	}
	return fmt.Sprintf("%7.4f %7.4f %8.4f", sum/float64(len(s)), s[len(s)*95/100], s[len(s)-1])
}

type recWorld struct {
	pal   *blocks.Palette
	lanes map[string]*recLane
	scen  map[string]string
	known map[uint32]bdsphys.Block
}

type recLane struct {
	w  *recWorld
	at map[[3]int]uint32
}

func (l *recLane) Block(x, y, z int) bdsphys.Block {
	i, ok := l.at[[3]int{x, y, z}]
	if !ok {
		return bdsphys.Block{Air: true}
	}
	b, ok := l.w.known[i]
	if !ok {
		b, _ = bdsphys.FromPalette(l.w.pal, i)
		l.w.known[i] = b
	}
	return b
}

func readLanes(t *testing.T, file string) *recWorld {
	pal, err := blocks.NewPalette(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	w := &recWorld{pal: pal, lanes: map[string]*recLane{}, scen: map[string]string{}, known: map[uint32]bdsphys.Block{}}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cache := map[string]uint32{}
	missing := map[string]bool{}
	index := func(b string) (uint32, bool) {
		if i, ok := cache[b]; ok {
			return i, true
		}
		name, st, _ := strings.Cut(b, " ")
		alias := map[string]string{"wooden_door": "wooden_door", "stonecutter": "stonecutter_block"}
		if a := alias[name]; a != "" {
			name = a
		}
		def, ok := blocks.Registry{P: pal}.DefaultProperties("minecraft:" + name)
		if !ok {
			if !missing[name] {
				fmt.Println("no block", b)
				missing[name] = true
			}
			return 0, false
		}
		props := map[string]any{}
		for k, v := range def {
			props[k] = v
			switch v.(type) { // the first state is not always the default one
			case uint8:
				props[k] = uint8(0)
			case int32:
				props[k] = int32(0)
			}
		}
		if _, ok := props["minecraft:vertical_half"]; ok {
			props["minecraft:vertical_half"] = "bottom"
		}
		if _, ok := props["minecraft:corner"]; ok {
			props["minecraft:corner"] = "none"
		}
		var over map[string]any
		if st = strings.Trim(st, " []"); st != "" {
			if err := json.Unmarshal([]byte("{"+strings.ReplaceAll(st, `"=`, `":`)+"}"), &over); err != nil {
				fmt.Println("states", b, err)
			}
		}
		for k, v := range over {
			if _, ok := props[k]; !ok && props["minecraft:"+k] != nil {
				k = "minecraft:" + k
			}
			switch props[k].(type) {
			case uint8:
				n := uint8(0)
				if v == true || v == 1.0 {
					n = 1
				}
				props[k] = n
			case int32:
				if x, ok := v.(float64); ok {
					props[k] = int32(x)
				}
			default:
				props[k] = v
			}
		}
		i, ok := pal.Lookup("minecraft:"+name, props)
		if !ok {
			if i, ok = pal.Lookup("minecraft:"+name, def); !missing[b] {
				fmt.Println("no state", b, props)
				missing[b] = true
			}
		}
		cache[b] = i
		return i, ok
	}
	l := &recLane{w: w, at: map[[3]int]uint32{}}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := strings.Fields(sc.Text())
		n := func(i int) int { v, _ := strconv.Atoi(p[i]); return v }
		switch p[0] {
		case "lane":
			w.lanes[p[1]] = l
		case "scenario":
			w.scen[p[1]] = p[2]
		case "setblock", "fill":
			a := [6]int{n(1), n(2), n(3), n(1), n(2), n(3)}
			r := 4
			if p[0] == "fill" {
				a[3], a[4], a[5] = n(4), n(5), n(6)
				r = 7
			}
			i, ok := index(strings.TrimPrefix(strings.Join(p[r:], " "), "minecraft:"))
			if !ok {
				continue
			}
			for x := min(a[0], a[3]); x <= max(a[0], a[3]); x++ {
				for y := min(a[1], a[4]); y <= max(a[1], a[4]); y++ {
					for z := min(a[2], a[5]); z <= max(a[2], a[5]); z++ {
						if pal.IsAir(i) {
							delete(l.at, [3]int{x, y, z})
						} else {
							l.at[[3]int{x, y, z}] = i
						}
					}
				}
			}
		}
	}
	return w
}

// fillWorld gives the lane to the bridge's world, for stepAhead.
func (w *recWorld) fillWorld(p *Player, lane string) {
	for at, i := range w.lanes[lane].at {
		cp := ChunkPos{int32(at[0] >> 4), int32(at[2] >> 4)}
		if p.world.cols[cp] == nil {
			p.world.cols[cp] = &column{c: chunk.New(p.world.reg, p.world.r)}
		}
		s := w.pal.States[i]
		j, _ := p.rem.pal.Lookup(s.Name, s.Properties)
		p.world.cols[cp].c.SetBlock(uint8(at[0]&15), int16(at[1]), uint8(at[2]&15), 0, j)
	}
	_ = cube.Pos{}
}

type recInput struct {
	tick  int
	pos   mgl64.Vec3
	in    bdsphys.Input
	raw   string
	flags map[string]bool
	mv    [2]float32
}

var (
	inputLine = regexp.MustCompile(`MV input .*?tick=(\d+) pos="(\S+) (\S+) (\S+)" delta="\S+ \S+ \S+" yaw=(\S+) mv="\[(\S+) (\S+)\]" flags=(\S*)`)
	rowLine   = regexp.MustCompile(`(?:MVS |;)(\d+) (\S+) (\S+) (\S+) (\S+) (\S+) (\S+) ([gG-])[^;\s]*`)
)

func num(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }

// What the server did to the player, by the last tick before it.
var (
	motionLine = regexp.MustCompile(`motion.*? vel="\[(\S+) (\S+) (\S+)\]" tick=(\d+)`)
	movedLine  = regexp.MustCompile(`server moved us .*?pos="\[(\S+) (\S+) (\S+)\]" mode=\d+ tick=(\d+)`)
)

func readInputs(file string) (out []recInput) {
	b, _ := os.ReadFile(file)
	motion, moved := map[int]*bdsphys.Vec3{}, map[int]*bdsphys.Vec3{}
	for re, to := range map[*regexp.Regexp]map[int]*bdsphys.Vec3{motionLine: motion, movedLine: moved} {
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			t, _ := strconv.Atoi(m[4])
			to[t+1] = &bdsphys.Vec3{float32(num(m[1])), float32(num(m[2])), float32(num(m[3]))}
		}
	}
	for _, l := range strings.Split(string(b), "\n") {
		m := inputLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		r := recInput{raw: m[8], flags: map[string]bool{}, pos: mgl64.Vec3{num(m[2]), num(m[3]), num(m[4])}}
		r.tick, _ = strconv.Atoi(m[1])
		for _, f := range strings.Split(m[8], ",") {
			r.flags[f] = true
		}
		r.in.Motion = motion[r.tick]
		r.in.Teleport = moved[r.tick]
		has := func(f string) bool { return r.flags[f] }
		r.mv = [2]float32{float32(num(m[6])), float32(num(m[7]))}
		in := &r.in
		c := f32(r.pos)
		in.Client = &c
		in.CollidedXZ, in.CollidedY = has("HColl"), has("VColl")
		in.Yaw = float32(num(m[5]))
		// The analogue vector is the one that counts; it is sent without the slowing of a sneaking player.
		in.Move = r.mv
		if (has("Sneaking") || has("SneakDown")) && math.Abs(math.Hypot(float64(r.mv[0]), float64(r.mv[1]))-0.3) < 0.01 {
			in.Move = [2]float32{r.mv[0] / 0.3, r.mv[1] / 0.3}
		}
		in.Jump = has("Jumping")
		in.Sneak = has("SneakDown")
		in.StartSneak, in.StopSneak = has("Sneaking"), !has("Sneaking")
		in.StartSprint, in.StopSprint = has("StartSprint"), has("StopSprint")
		in.StartFly, in.StopFly = has("StartFly"), has("StopFly")
		in.StartSwim, in.StopSwim = has("29"), has("30")
		in.Ascend, in.Descend = has("WantUp"), has("WantDown")
		in.AscendSlow, in.DescendSlow = has("WantUpSlow"), has("WantDownSlow")
		in.AscendBlock, in.DescendBlock = has("21"), has("22")
		out = append(out, r)
	}
	return out
}

type recRow struct {
	pos    mgl64.Vec3
	ground bool
	moved  mgl64.Vec3
}

func readRows(file string) (out []recRow) {
	b, _ := os.ReadFile(file)
	last := 0
	for _, m := range rowLine.FindAllStringSubmatch(string(b), -1) {
		n, _ := strconv.Atoi(m[1])
		if n <= last {
			continue
		}
		last = n
		out = append(out, recRow{mgl64.Vec3{num(m[2]), num(m[3]), num(m[4])}, m[8] != "-", mgl64.Vec3{num(m[5]), num(m[6]), num(m[7])}})
	}
	return out
}

// match finds the input after which the server's player was at each place: a server tick runs none, one or
// more inputs. The result has the place for every input that has one.
func match(rows []recRow, in []recInput, place func(int) mgl64.Vec3) []*recRow {
	const most = 12
	n, m := len(rows), len(in)
	inf := math.Inf(1)
	cost := make([][]float64, n)
	from := make([][]int8, n)
	for i := range rows {
		cost[i], from[i] = make([]float64, m), make([]int8, m)
		for j := range in {
			d := min(rows[i].pos.Sub(place(j)).Len(), 3)
			best, k := inf, 0
			if i == 0 {
				best = 0
			} else {
				for s := 0; s <= most && s <= j; s++ {
					pen := 0.0
					if s != 1 {
						pen = 1e-4
					}
					if s == 0 && rows[i].pos != rows[i-1].pos {
						pen = 0.02 // no input came: the server moves the player on by itself
					}
					if s > 2 {
						pen = 0.001 * float64(s)
					}
					if c := cost[i-1][j-s] + pen; c < best {
						best, k = c, s
					}
				}
			}
			cost[i][j], from[i][j] = best+d, int8(k)
		}
	}
	out := make([]*recRow, m)
	j := 0
	for k := range in {
		if cost[n-1][k] < cost[n-1][j] {
			j = k
		}
	}
	for i := n - 1; i >= 0; i-- {
		out[j] = &rows[i] // of several the first: the others came without an input
		j -= int(from[i][j])
	}
	return out
}

type replay struct {
	w        *recLane
	p        *Player
	in       []recInput
	at       []*recRow
	show     bool
	creative bool
	free     bool         // only follow the server's player: no errors, and a new place only when far off
	sim      []mgl64.Vec3 // where that was
	err      [4][]float64 // 1 step: physics, stepAhead; 10 steps: the same
}

func f32(v mgl64.Vec3) bdsphys.Vec3 { return bdsphys.Vec3{float32(v[0]), float32(v[1]), float32(v[2])} }
func f64(v bdsphys.Vec3) mgl64.Vec3 { return mgl64.Vec3{float64(v[0]), float64(v[1]), float64(v[2])} }

func (r *replay) run() {
	first := 0
	for first < len(r.at) && r.at[first] == nil {
		first++
	}
	// Standing is the best start: the speed in the air is a guess.
	for i := first; i < min(first+40, len(r.at)); i++ {
		if r.at[i] != nil && r.at[i].ground {
			first = i
			break
		}
	}
	if first >= len(r.at)-2 {
		return
	}
	at := bdsphys.Default()
	at.Creative = r.creative
	r.p.self.mode = GameSurvival
	if r.creative {
		r.p.self.mode = GameCreative
	}
	// The speed is not recorded: what the last move leaves of it.
	speed := func(o *recRow) mgl64.Vec3 {
		k := 0.91
		if o.ground {
			k = 0.546
			return mgl64.Vec3{o.moved[0] * k, -0.0784, o.moved[2] * k}
		}
		if r.w.Block(int(math.Floor(o.pos[0])), int(math.Floor(o.pos[1])), int(math.Floor(o.pos[2]))).Liquid == bdsphys.LiquidWater {
			return mgl64.Vec3{o.moved[0] * 0.8, o.moved[1]*0.8 - 0.005, o.moved[2] * 0.8}
		}
		return mgl64.Vec3{o.moved[0] * k, (o.moved[1] - 0.08) * 0.98, o.moved[2] * k}
	}
	for i := range r.sim {
		r.sim[i] = r.in[i].pos
	}
	o := r.at[first]
	s := bdsphys.State{Pos: f32(o.pos), OnGround: o.ground, Vel: f32(speed(o)), Width: 0.6, Height: 1.8, Credit: 0.5, Sprinting: r.in[first].flags["Sprinting"]}
	a := ahead{on: true, pos: o.pos, vel: speed(o), ground: o.ground}
	// The server moves its player at most 0.005 a tick towards the place the client says.
	near := func(at, client mgl64.Vec3) mgl64.Vec3 {
		d := client.Sub(at)
		if l := d.Len(); l > 0.005 {
			d = d.Mul(0.005 / l)
		}
		return at.Add(d)
	}
	type fork struct {
		s    bdsphys.State
		a    ahead
		left int
	}
	var forks []fork
	calm := 0 // ticks on the ground: the speed at the start is a guess
	old := func(a *ahead, in *recInput, sprint bool) {
		if r.p.self.flying = s.Flying; s.Flying {
			f := flightState{known: true, vel: a.vel, ground: a.ground, body: a.body}
			a.pos, _, _ = r.p.stepFlight(a.pos, &f, moveInput{move: [2]float64{float64(in.in.Move[0]), float64(in.in.Move[1])}, yaw: in.in.Yaw, sprint: sprint, up: in.in.Ascend, down: in.in.DescendSlow})
			a.vel, a.ground, a.body = f.vel, f.ground, f.body
			return
		}
		r.p.stepAhead(a, moveInput{move: [2]float64{float64(in.in.Move[0]), float64(in.in.Move[1])}, yaw: in.in.Yaw, pitch: in.in.Pitch, sprint: sprint, sneak: in.in.Sneak, jump: in.in.Jump})
	}
	for i := first + 1; i < len(r.in); i++ {
		in := &r.in[i]
		was := s
		s = bdsphys.Step(s, &in.in, &at, r.w)
		if in.in.Teleport != nil {
			forks = forks[:0]
		}
		old(&a, in, s.Sprinting)
		a.pos = near(a.pos, in.pos)
		for k := range forks {
			forks[k].s = bdsphys.Step(forks[k].s, &in.in, &at, r.w)
			old(&forks[k].a, in, s.Sprinting)
			forks[k].a.pos = near(forks[k].a.pos, in.pos)
			forks[k].left--
		}
		srv := r.at[i]
		if r.free {
			r.sim[i] = f64(s.Pos)
			if srv != nil && srv.pos.Sub(r.sim[i]).Len() > 1.5 {
				s.Pos = f32(srv.pos)
			}
			continue
		}
		if r.show {
			line := fmt.Sprintf("%4d yaw %4.0f mv %5.2f %5.2f sim %9.4f %9.4f %9.4f v %7.4f %7.4f %7.4f %d", in.tick, in.in.Yaw, in.in.Move[0], in.in.Move[1], s.Pos[0], s.Pos[1], s.Pos[2], s.Vel[0], s.Vel[1], s.Vel[2], b2i(s.OnGround)) + fmt.Sprintf(" snt %.2f %.2f cli %.4f %.4f %.4f", in.mv[0], in.mv[1], in.pos[0], in.pos[1], in.pos[2])
			if srv != nil {
				d := srv.pos.Sub(f64(s.Pos))
				line += fmt.Sprintf(" srv %9.4f %9.4f %9.4f %d off %7.4f %7.4f %7.4f", srv.pos[0], srv.pos[1], srv.pos[2], b2i(srv.ground), d[0], d[1], d[2])
			}
			fmt.Println(line, in.raw)
		}
		_ = was
		if srv == nil {
			continue
		}
		d := srv.pos.Sub(f64(s.Pos)).Len()
		if d > 2 { // a teleport
			s = bdsphys.State{Pos: f32(srv.pos), OnGround: srv.ground, Width: 0.6, Height: 1.8, Sprinting: s.Sprinting}
			a = ahead{on: true, pos: srv.pos, ground: srv.ground}
			forks = forks[:0]
			continue
		}
		if s.OnGround {
			calm++
		}
		if calm < 6 && i < first+40 {
			s.Pos, a.pos = f32(srv.pos), srv.pos
			continue
		}
		r.err[0] = append(r.err[0], d)
		r.err[1] = append(r.err[1], srv.pos.Sub(a.pos).Len())
		if d > 1e-4 { // else the log's digits would only take some away
			s.Pos = f32(srv.pos)
		}
		a.pos = srv.pos
		keep := forks[:0]
		for _, f := range forks {
			if f.left > 0 {
				keep = append(keep, f)
				continue
			}
			r.err[2] = append(r.err[2], srv.pos.Sub(f64(f.s.Pos)).Len())
			r.err[3] = append(r.err[3], srv.pos.Sub(f.a.pos).Len())
		}
		forks = append(keep, fork{s, a, 10})
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
