package bridge

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
)

// One player, two editions. A Java account linked to a Bedrock player logs in as that player: their name, their XUID
// and their client id. BDS files a save under the client id (the login's identity and its SelfSignedId, one and the
// same for a Bedrock client), the engine under the name and the XUID, so both editions open the very same data and
// nothing is ever copied. The save of the Java account itself stays as it was, for when the link ends.
//
// Kept in <data dir>/links.json. The engine decides who may link (codes, a question in the game) and uses the control
// socket: POST /link. The plugin reports Bedrock players coming and going (BedrockSeen), so a link follows a new
// gamertag.
//
// One player is never on twice: joining on one edition takes them off the other. A Java login waits here until the
// plugin has sent the Bedrock player away (BedrockLeave); a Bedrock login sends the Java player away itself
// (editions.py).

const linksFile = "links.json"

type javaLink struct {
	Java     string    `json:"java"`
	JavaUUID string    `json:"java_uuid"`
	Bedrock  string    `json:"bedrock"`
	XUID     string    `json:"xuid"`
	ClientID string    `json:"client_id"`
	At       time.Time `json:"at"`
}

type linkBook struct {
	mu     sync.Mutex
	dir    string
	links  []javaLink
	online map[string]bool // XUIDs playing on Bedrock now
	wanted map[string]bool // those of them who are joining on Java and have to leave (BedrockLeave)
}

var javaLinks linkBook

func (b *linkBook) load(dir string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dir, b.links = dir, nil
	if b.online == nil {
		b.online = map[string]bool{}
	}
	raw, err := os.ReadFile(filepath.Join(dir, linksFile))
	if os.IsNotExist(err) {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &b.links)
	}
	return err
}

func (b *linkBook) save() error {
	raw, err := json.MarshalIndent(b.links, "", " ")
	if err != nil {
		return err
	}
	f := filepath.Join(b.dir, linksFile)
	if err := os.WriteFile(f+".new", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(f+".new", f)
}

func (b *linkBook) find(is func(l *javaLink) bool) (javaLink, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if i := slices.IndexFunc(b.links, func(l javaLink) bool { return is(&l) }); i >= 0 {
		return b.links[i], true
	}
	return javaLink{}, false
}

func (b *linkBook) ofJava(id uuid.UUID) (javaLink, bool) {
	s := id.String()
	return b.find(func(l *javaLink) bool { return l.JavaUUID == s })
}

// ofName finds a link by either of its names on the server.
func (b *linkBook) ofName(name string) (javaLink, bool) {
	if l, ok := b.find(func(l *javaLink) bool { return strings.EqualFold(l.Bedrock, name) }); ok {
		return l, true
	}
	return b.find(func(l *javaLink) bool { return strings.EqualFold(l.server(), name) })
}

// server is the name the Java account has on the server without the link.
func (l *javaLink) server() string { return serverName(l.Java, l.JavaUUID) }

func serverName(java, id string) string {
	u, _ := uuid.Parse(id)
	return bedrockName(JavaPlayer{Name: java, UUID: u})
}

type linkAnswer struct {
	javaLink
	Server string `json:"server_name"`
}

const switchWait = 10 * time.Second

// leftBedrock waits until the player is no longer on with Bedrock.
func (b *linkBook) leftBedrock(xuid string, wait time.Duration) bool {
	defer func() {
		b.mu.Lock()
		delete(b.wanted, xuid)
		b.mu.Unlock()
	}()
	for end := time.Now().Add(wait); ; time.Sleep(50 * time.Millisecond) {
		b.mu.Lock()
		busy := b.online[xuid]
		if busy {
			if b.wanted == nil {
				b.wanted = map[string]bool{}
			}
			b.wanted[xuid] = true
		}
		b.mu.Unlock()
		if !busy || time.Now().After(end) {
			return !busy
		}
	}
}

// BedrockLeave lists the XUIDs of Bedrock players who are joining on Java now.
func BedrockLeave() []string {
	b := &javaLinks
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Collect(maps.Keys(b.wanted))
}

// login is the login of a linked Java player: the one their Bedrock client sends.
func (b *linkBook) login(id uuid.UUID, secret string) (*BedrockLogin, error) {
	l, ok := b.ofJava(id)
	if !ok {
		return nil, nil
	}
	if !b.leftBedrock(l.XUID, switchWait) {
		return nil, fmt.Errorf("§cYou are still playing on Bedrock§r\n\nLeave there and join again.")
	}
	return &BedrockLogin{
		IdentityData: login.IdentityData{DisplayName: l.Bedrock, Identity: l.ClientID, XUID: l.XUID},
		trustSecret:  secret,
		selfSignedID: l.ClientID,
	}, nil
}

// BedrockSeen notes a Bedrock player joining or leaving; a linked one's name and client id are kept up to date.
func BedrockSeen(xuid, name, clientID string, online bool) error {
	b := &javaLinks
	b.mu.Lock()
	defer b.mu.Unlock()
	if xuid == "" || b.online == nil {
		return nil
	}
	if !online {
		delete(b.online, xuid)
		return nil
	}
	b.online[xuid] = true
	i := slices.IndexFunc(b.links, func(l javaLink) bool { return l.XUID == xuid })
	if i < 0 || name == "" || uuid.Validate(clientID) != nil || b.links[i].Bedrock == name && b.links[i].ClientID == clientID {
		return nil
	}
	b.links[i].Bedrock, b.links[i].ClientID = name, clientID
	return b.save()
}

type linkOrder struct{ Action, Java, Bedrock, XUID, ClientID, Name string }

// do links a Java account to a Bedrock player, ends a link, or finds one by a name.
func (b *linkBook) do(o linkOrder) (any, error) {
	switch o.Action {
	case "find":
		if l, ok := b.ofName(o.Name); ok {
			return linkAnswer{l, l.server()}, nil
		}
		return struct{}{}, nil
	case "link":
		id, name := javaGuard.account(o.Java)
		if id == "" {
			return nil, fmt.Errorf("%s has not played here on Java yet", o.Java)
		}
		if o.Bedrock == "" || o.XUID == "" || strings.Trim(o.XUID, "0123456789") != "" || uuid.Validate(o.ClientID) != nil {
			return nil, fmt.Errorf("%s has to join on Bedrock once more first", o.Bedrock)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, l := range b.links {
			if l.JavaUUID == id {
				return nil, fmt.Errorf("that Java account is already linked to %s", l.Bedrock)
			}
			if l.XUID == o.XUID {
				return nil, fmt.Errorf("that Bedrock account is already linked to %s", l.Java)
			}
		}
		l := javaLink{Java: name, JavaUUID: id, Bedrock: o.Bedrock, XUID: o.XUID, ClientID: o.ClientID, At: time.Now()}
		b.links = append(b.links, l)
		if err := b.save(); err != nil {
			b.links = b.links[:len(b.links)-1]
			return nil, err
		}
		guardLog.Info("java account linked", "java", l.Java, "bedrock", l.Bedrock)
		go sendAway(id, "§aYour accounts are linked§r\n\nJoin again to play as §f"+l.Bedrock+"§r.")
		return linkAnswer{l, l.server()}, nil
	case "unlink":
		l, ok := b.ofName(o.Name)
		if !ok {
			return nil, fmt.Errorf("%s is not linked", o.Name)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		was := b.links
		b.links = slices.DeleteFunc(slices.Clone(b.links), func(x javaLink) bool { return x.JavaUUID == l.JavaUUID })
		if err := b.save(); err != nil {
			b.links = was
			return nil, err
		}
		guardLog.Info("java account unlinked", "java", l.Java, "bedrock", l.Bedrock)
		go sendAway(l.JavaUUID, "§eYour accounts are no longer linked§r\n\nJoin again to play as your Java account.")
		return linkAnswer{l, l.server()}, nil
	}
	return nil, fmt.Errorf("unknown action %q", o.Action)
}

// sendAway disconnects a Java account whose link changed: who they are is settled at the login. The message in the
// game that says so comes first.
func sendAway(javaUUID, text string) {
	time.Sleep(3 * time.Second)
	ForEachPlayer(func(p *Player) {
		if uuid.UUID(p.profile.UUID).String() == javaUUID {
			p.Kick(text)
		}
	})
}

// account is the Java account that had this name on the server last.
func (g *guard) account(name string) (id, exact string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var last time.Time
	for k, a := range g.data.Accounts {
		if strings.EqualFold(serverName(a.Name, k), name) && a.Last.After(last) {
			id, exact, last = k, a.Name, a.Last
		}
	}
	return id, exact
}
