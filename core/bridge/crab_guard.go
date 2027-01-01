package bridge

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Who may play on Java, and the staff's hand on it. The Bedrock side has its proxy for this. Kept in
// <data dir>/guard.json: bans, and per account when it played, what its client says about itself (crab_device.go) and
// from where, as salted hashes, never the address itself.
//   - a banned account is refused,
//   - an account that looks like another one's is let in and noted (alts).
//
// Players come through a TCP proxy (option proxy_from). Its own address says nothing about them and is never noted; the
// one it names in a PROXY header is.
//
// The panel and the Discord bot use <data dir>/control.sock: GET /status, POST /action, POST /module.

const (
	guardFile     = "guard.json"
	controlSocket = "control.sock"
	keptAccounts  = 5000
	keptAddresses = 8
	keptRefusals  = 40
)

type guardBan struct {
	Name   string    `json:"name"`
	UUID   string    `json:"uuid,omitempty"`
	Reason string    `json:"reason"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
	Until  time.Time `json:"until,omitzero"`
}

type guardAccount struct {
	Name  string    `json:"name"`
	UUID  string    `json:"uuid"`
	From  []string  `json:"from"`
	First time.Time `json:"first"`
	Last  time.Time `json:"last"`
	Left  time.Time `json:"left,omitzero"`
	Joins int       `json:"joins"`

	Device *clientDevice `json:"device,omitempty"`
	Here   string        `json:"-"` // where it plays from now, as in From
}

type guardRefusal struct {
	Name string    `json:"name"`
	Why  string    `json:"why"`
	At   time.Time `json:"at"`
}

type guardData struct {
	Salt     string                   `json:"salt"`
	Bans     []guardBan               `json:"bans"`
	Accounts map[string]*guardAccount `json:"accounts"`
}

type guard struct {
	mu       sync.Mutex
	data     guardData
	refusals []guardRefusal
	dir      string
	proxies  []netip.Prefix // option proxy_from
	through  proxySeen
	notes    []altNote
	flags    []guardFlag // finds of the checks (crab_watch.go)
}

var javaGuard guard

type guardSession struct {
	joined time.Time
	alts   []altMatch
}

// proxySeen is how the last players came in, for the panel.
type proxySeen struct {
	Direct time.Time `json:"direct,omitzero"` // without the proxy
	Proxy  time.Time `json:"proxy,omitzero"`  // through it
	Named  bool      `json:"named"`           // and the last of those with their own address
}

// viaProxy is a connection that knows how it came in (service/portmux.go).
type viaProxy interface{ ViaProxy() (proxy, named bool) }

func (g *guard) load(dir string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dir, g.data = dir, guardData{}
	b, err := os.ReadFile(filepath.Join(dir, guardFile))
	if err == nil {
		err = json.Unmarshal(b, &g.data)
	} else if os.IsNotExist(err) {
		err = nil
	}
	if g.data.Accounts == nil {
		g.data.Accounts = map[string]*guardAccount{}
	}
	if g.data.Salt == "" {
		var s [16]byte
		_, _ = rand.Read(s[:])
		g.data.Salt = hex.EncodeToString(s[:])
	}
	return err
}

func (g *guard) save() error {
	b, err := json.Marshal(&g.data)
	if err != nil {
		return err
	}
	f := filepath.Join(g.dir, guardFile)
	if err := os.WriteFile(f+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(f+".new", f)
}

func (b *guardBan) holds(now time.Time) bool { return b.Until.IsZero() || now.Before(b.Until) }

func (b *guardBan) text() string {
	how := "for good"
	if !b.Until.IsZero() {
		how = "until " + b.Until.UTC().Format("2 Jan 2006 15:04") + " UTC"
	}
	return "§cYou are banned from CrabSMP§r\n\n§7Reason: §f" + b.Reason + "\n§7Banned " + how + "\n\n§9" + supportLink()
}

// banOf is the ban that holds for an account, nil without one. g.mu is held.
func (g *guard) banOf(name, id string, now time.Time) *guardBan {
	for i := range g.data.Bans {
		if b := &g.data.Bans[i]; b.holds(now) && (strings.EqualFold(b.Name, name) || b.UUID != "" && b.UUID == id) {
			return b
		}
	}
	return nil
}

func (g *guard) isProxy(ip netip.Addr) bool {
	return slices.ContainsFunc(g.proxies, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// cameBy notes how a player's connection came in.
func (g *guard) cameBy(c net.Conn, now time.Time) {
	v, ok := c.(viaProxy)
	if !ok {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if proxy, named := v.ViaProxy(); proxy {
		g.through.Proxy, g.through.Named = now, named
	} else {
		g.through.Direct = now
	}
}

const (
	closedText = "§cCrabSMP§r\n\nJava is closed for a moment.\nJoin on Bedrock at §eplay.crabsmp.net§r, or try again later."
	fullText   = "§cCrabSMP§r\n\nAll places for Java players are taken.\nTry again in a few minutes."
)

// admit decides about a login: the text it is refused with, "" when it may play.
func (g *guard) admit(name, id string, addr net.Addr, now time.Time) (refusal, why string, s guardSession) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s.joined = now
	if b := g.banOf(name, id, now); b != nil {
		return b.text(), "banned: " + b.Reason, s
	}
	switch setting(modJoins) {
	case joinsNobody:
		return closedText, "Java is closed", s
	case joinsList:
		if no := betaRefusal(name); no != "" {
			return no, "not on the beta list", s
		}
	}
	if most := settingNumber(modPlaces); most > 0 && Online() > most {
		return fullText, "no place left for Java", s
	}
	var ip netip.Addr
	if t, ok := addr.(*net.TCPAddr); ok {
		ip, _ = netip.AddrFromSlice(t.IP)
		ip = ip.Unmap()
	}
	from := ""
	if ip.IsValid() && !ip.IsLoopback() && !g.isProxy(ip) {
		sum := sha256.Sum256([]byte(g.data.Salt + ip.String()))
		from = hex.EncodeToString(sum[:8])
	}
	a := g.data.Accounts[id]
	if a == nil {
		a = &guardAccount{UUID: id, First: now}
		g.data.Accounts[id] = a
	}
	a.Name, a.Last, a.Here = name, now, from
	a.Joins++
	if from != "" {
		if i := slices.Index(a.From, from); i >= 0 {
			a.From = slices.Delete(a.From, i, i+1)
		}
		a.From = append([]string{from}, a.From...)
		a.From = a.From[:min(len(a.From), keptAddresses)]
	}
	if len(g.data.Accounts) > keptAccounts {
		oldest := ""
		for k, o := range g.data.Accounts {
			if oldest == "" || o.Last.Before(g.data.Accounts[oldest].Last) {
				oldest = k
			}
		}
		delete(g.data.Accounts, oldest)
	}
	_ = g.save()
	return "", "", s
}

func (g *guard) refused(name, why string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refusals = append([]guardRefusal{{name, why, time.Now()}}, g.refusals...)
	g.refusals = g.refusals[:min(len(g.refusals), keptRefusals)]
}

type guardOrder struct {
	Action, Name, Reason, By string
	Minutes                  int
}

// do carries out an order of the staff and says what it did.
func (g *guard) do(o guardOrder) (string, error) {
	name := strings.TrimPrefix(strings.TrimSpace(o.Name), option("name_prefix", ""))
	if name == "" || len(name) > 16 || strings.ContainsAny(name, " \n§") {
		return "", fmt.Errorf("that is no Java name")
	}
	reason := strings.TrimSpace(strings.ReplaceAll(o.Reason, "\n", " "))
	if len(reason) > 200 {
		reason = reason[:200]
	}
	online := PlayerByName(name)
	if online == nil {
		players.Range(func(_, v any) bool {
			if p := v.(*Player); strings.EqualFold(p.name, name) {
				online = p
			}
			return online == nil
		})
	}
	switch o.Action {
	case "kick":
		if online == nil {
			return "", fmt.Errorf("%s is not online on Java", name)
		}
		if reason == "" {
			reason = "Kicked by staff"
		}
		online.Kick("§cYou were kicked from CrabSMP§r\n\n§7Reason: §f" + reason)
		return "kicked " + online.name, nil
	case "ban":
		if reason == "" {
			reason = "Breaking the rules"
		}
		b := guardBan{Name: name, Reason: reason, By: o.By, At: time.Now()}
		if o.Minutes > 0 {
			b.Until = b.At.Add(time.Duration(o.Minutes) * time.Minute)
		}
		g.mu.Lock()
		for id, a := range g.data.Accounts {
			if strings.EqualFold(a.Name, name) {
				b.Name, b.UUID = a.Name, id
			}
		}
		g.data.Bans = slices.DeleteFunc(g.data.Bans, func(x guardBan) bool { return strings.EqualFold(x.Name, name) })
		g.data.Bans = append(g.data.Bans, b)
		err := g.save()
		g.mu.Unlock()
		if online != nil {
			online.Kick(b.text())
		}
		return "banned " + b.Name, err
	case "unban":
		g.mu.Lock()
		defer g.mu.Unlock()
		had := len(g.data.Bans)
		g.data.Bans = slices.DeleteFunc(g.data.Bans, func(b guardBan) bool { return strings.EqualFold(b.Name, name) })
		if had == len(g.data.Bans) {
			return "", fmt.Errorf("%s is not banned", name)
		}
		return "unbanned " + name, g.save()
	case "beta-add", "beta-remove":
		return betaEdit(g.dir, name, o.Action == "beta-add")
	}
	return "", fmt.Errorf("unknown action %q", o.Action)
}

func betaEdit(dir, name string, add bool) (string, error) {
	names := slices.DeleteFunc(betaNames(dir), func(n string) bool { return strings.EqualFold(n, name) })
	said := name + " is off the beta list"
	if add {
		names, said = append(names, name), name+" is on the beta list"
	}
	return said, os.WriteFile(filepath.Join(dir, "beta.txt"), []byte(strings.Join(names, "\n")+"\n"), 0o644)
}

func betaNames(dir string) []string {
	b, _ := os.ReadFile(filepath.Join(dir, "beta.txt"))
	return strings.Fields(string(b))
}

func (g *guard) status() map[string]any {
	type row struct {
		Name    string     `json:"name"`
		Shown   string     `json:"server_name"`
		UUID    string     `json:"uuid"`
		Version string     `json:"version"`
		Ping    int64      `json:"ping"`
		Route   int64      `json:"route"` // of the ping, the part between this server and the proxy
		Joined  time.Time  `json:"joined"`
		Alts    []string   `json:"alts"` // names only, for the Discord bot
		Looks   []altMatch `json:"looks_like"`
		Client  string     `json:"client"`
		Mods    []string   `json:"mods"`
		Linked  string     `json:"linked"`
	}
	rows := []row{}
	ForEachPlayer(func(p *Player) {
		p.mu.Lock()
		at, looks, d := p.guard.joined, slices.Clone(p.guard.alts), deviceOf(p.jp.Protocol, &p.info)
		p.mu.Unlock()
		if at.IsZero() {
			return
		}
		names := []string{}
		for _, m := range looks {
			names = append(names, m.Name)
		}
		shown, linked := bedrockName(p.who), ""
		if l := p.login; l != nil && l.IdentityData.DisplayName != shown {
			shown, linked = l.IdentityData.DisplayName, l.IdentityData.DisplayName
		}
		rows = append(rows, row{p.name, shown, uuid.UUID(p.profile.UUID).String(), p.ver().Name, p.pingMS(), routeMS(p.jp.Conn.NetConn()), at, names, append([]altMatch{}, looks...), d.Brand, append([]string{}, d.Mods...), linked})
	})
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	bans := []guardBan{}
	for _, b := range g.data.Bans {
		if b.holds(now) {
			bans = append(bans, b)
		}
	}
	proxies := []string{}
	for _, p := range g.proxies {
		proxies = append(proxies, p.Addr().String())
	}
	return map[string]any{"players": rows, "bans": bans, "modules": javaModules.all(), "refusals": append([]guardRefusal{}, g.refusals...),
		"accounts": len(g.data.Accounts), "beta": map[string]any{"on": setting(modJoins) == joinsList, "names": append([]string{}, betaNames(g.dir)...)},
		"proxy": map[string]any{"addresses": proxies, "seen": g.through}}
}

// StartGuard reads the lists and opens the control socket. The returned function closes it.
func StartGuard(dir string, proxies []netip.Prefix) (stop func(), err error) {
	g := &javaGuard
	g.mu.Lock()
	g.proxies = proxies
	g.mu.Unlock()
	if err := javaModules.load(dir); err != nil {
		guardLog.Error("the Java settings cannot be read, the defaults hold", "file", modulesFile, "err", err)
	}
	if err := g.load(dir); err != nil {
		return func() {}, fmt.Errorf("%s: %w", guardFile, err)
	}
	if err := javaLinks.load(dir); err != nil {
		guardLog.Error("the linked accounts cannot be read", "file", linksFile, "err", err)
	}
	path := filepath.Join(dir, controlSocket)
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return func() {}, err
	}
	_ = os.Chmod(path, 0o600)
	mux := http.NewServeMux()
	answer := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) { answer(w, 200, g.status()) })
	mux.HandleFunc("POST /action", func(w http.ResponseWriter, r *http.Request) {
		var o guardOrder
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&o); err != nil {
			answer(w, 400, map[string]string{"error": "bad request"})
			return
		}
		said, err := g.do(o)
		if err != nil {
			answer(w, 409, map[string]string{"error": err.Error()})
			return
		}
		guardLog.Info("java moderation", "did", said, "by", o.By, "reason", o.Reason)
		answer(w, 200, map[string]string{"ok": said})
	})
	mux.HandleFunc("POST /module", func(w http.ResponseWriter, r *http.Request) {
		var o struct{ Key, Value, By string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&o); err != nil {
			answer(w, 400, map[string]string{"error": "bad request"})
			return
		}
		said, err := javaModules.change(o.Key, o.Value)
		if err != nil {
			answer(w, 409, map[string]string{"error": err.Error()})
			return
		}
		guardLog.Info("java setting changed", "to", said, "by", o.By)
		answer(w, 200, map[string]string{"ok": said})
	})
	mux.HandleFunc("POST /link", func(w http.ResponseWriter, r *http.Request) {
		var o linkOrder
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&o); err != nil {
			answer(w, 400, map[string]string{"error": "bad request"})
			return
		}
		did, err := javaLinks.do(o)
		if err != nil {
			answer(w, 409, map[string]string{"error": err.Error()})
			return
		}
		answer(w, 200, did)
	})
	srv := &http.Server{Handler: mux, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return func() { _ = srv.Close(); _ = os.Remove(path) }, nil
}

func supportLink() string { return option("support_link", "discord.gg/es6snXqXW5") }

// SetLog sets the log the control socket writes to before Run does.
func SetLog(l *slog.Logger) { guardLog = l }

var guardLog = slog.Default()

func (p *Player) pingMS() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	ms, _ := p.javaPing.ms()
	return ms
}
