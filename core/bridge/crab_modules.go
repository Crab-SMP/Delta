package bridge

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
)

// What the staff can switch for Java players while the server runs: the panel's Java tab shows this table (GET /status)
// and changes it (POST /module). Kept in <data dir>/modules.json, only what differs from the default.

const modulesFile = "modules.json"

type moduleChoice struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

type module struct {
	Key     string         `json:"key"`
	Group   string         `json:"group"`
	Title   string         `json:"title"`
	Text    string         `json:"text"`
	Choices []moduleChoice `json:"choices,omitempty"` // none: a switch, "on" or "off"
	Value   string         `json:"value"`
	start   string
}

func (m *module) takes(v string) bool {
	if len(m.Choices) == 0 {
		return v == "on" || v == "off"
	}
	return slices.ContainsFunc(m.Choices, func(c moduleChoice) bool { return c.Value == v })
}

const (
	modJoins     = "joins"
	modPlaces    = "places"
	modAlts      = "alts"
	modAltsLevel = "alts_level"
	modAltsFrom  = "alts_connection"
	modEvaders   = "evaders"
	modEffects   = "boss_effects"
	modView      = "view"
	modPictures  = "list_pictures"
	modGuard     = "guard"
	modGuardDoes = "guard_does"
	modOres      = "ores"

	guardTells, guardStops = "tell", "stop"

	joinsOpen, joinsList, joinsNobody = "everyone", "list", "nobody"
)

var moduleTable = []module{
	{Key: modJoins, Group: "Joining", Title: "Who can join on Java", Text: "The list is the beta list below.", start: joinsOpen,
		Choices: []moduleChoice{{joinsOpen, "Everyone"}, {joinsList, "Only the list"}, {joinsNobody, "Nobody"}}},
	{Key: modPlaces, Group: "Joining", Title: "Places for Java players", Text: "How many can be on at once.", start: "0",
		Choices: []moduleChoice{{"0", "No limit"}, {"10", "10"}, {"25", "25"}, {"50", "50"}, {"75", "75"}}},
	{Key: modGuard, Group: "Anti-cheat", Title: "Anti-cheat for Java", Text: "Checks reach, aim, game speed, movement, digging and building. Finds go to the same Discord channel as CrabGuardAC.", start: "on"},
	{Key: modGuardDoes, Group: "Anti-cheat", Title: "When it finds something", Text: "Stop it: a hit or block from too far away does not count, and a game that runs too fast is held back.", start: guardStops,
		Choices: []moduleChoice{{guardTells, "Only tell staff"}, {guardStops, "Tell and stop it"}}},
	{Key: modOres, Group: "Anti-cheat", Title: "Hide buried ores", Text: "Against X-ray: an ore nobody can see yet is sent as plain stone. Counts from the next join or world change.", start: "on"},
	{Key: modAlts, Group: "Alt accounts", Title: "Alt detection", Text: "Compares what each game client says about itself: its mods, its client and its settings. Staff get a note, nobody is kicked for it.", start: "on"},
	{Key: modAltsLevel, Group: "Alt accounts", Title: "How sure it has to be", Text: "Strict finds more alts and is wrong more often.", start: "normal",
		Choices: []moduleChoice{{"careful", "Careful"}, {"normal", "Normal"}, {"strict", "Strict"}}},
	{Key: modAltsFrom, Group: "Alt accounts", Title: "Compare connections too", Text: "Counts a shared internet connection. Only works while the proxy passes on the players' own addresses.", start: "on"},
	{Key: modEvaders, Group: "Alt accounts", Title: "Turn away alts of banned players", Text: "Kicks an account that looks like the same player as a banned one. A friend with the same mods can be hit too.", start: "off"},
	{Key: modEffects, Group: "In the game", Title: "Big boss effects", Text: "Warning circles and shock waves of the bosses. Fewer helps slow computers.", start: "all",
		Choices: []moduleChoice{{"all", "All"}, {"some", "Fewer"}, {"off", "Off"}}},
	{Key: modView, Group: "In the game", Title: "Furthest view distance", Text: "In chunks. Counts from the next join or when a player changes their own setting.", start: "0",
		Choices: []moduleChoice{{"0", "Like the server"}, {"6", "6"}, {"8", "8"}, {"10", "10"}, {"12", "12"}}},
	{Key: modPictures, Group: "In the game", Title: "Icons in the server list", Text: "Off shows the plain text instead.", start: "on"},
}

type moduleBook struct {
	mu  sync.Mutex
	dir string
	set map[string]string
}

var javaModules moduleBook

func (b *moduleBook) load(dir string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dir, b.set = dir, map[string]string{}
	raw, err := os.ReadFile(filepath.Join(dir, modulesFile))
	if os.IsNotExist(err) {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &b.set)
	}
	return err
}

func (b *moduleBook) value(m *module) string {
	if v, ok := b.set[m.Key]; ok && m.takes(v) {
		return v
	}
	if m.Key == modJoins && optionOn("beta_list") {
		return joinsList
	}
	return m.start
}

func (b *moduleBook) all() []module {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := slices.Clone(moduleTable)
	for i := range out {
		out[i].Value = b.value(&out[i])
	}
	return out
}

func moduleNamed(key string) *module {
	if i := slices.IndexFunc(moduleTable, func(m module) bool { return m.Key == key }); i >= 0 {
		return &moduleTable[i]
	}
	return nil
}

func setting(key string) string {
	b := &javaModules
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.value(moduleNamed(key))
}

func settingOn(key string) bool { return setting(key) == "on" }

func settingNumber(key string) int {
	n, _ := strconv.Atoi(setting(key))
	return n
}

// ListPictures reports whether the server list shows its icons.
func ListPictures() bool { return settingOn(modPictures) }

func (b *moduleBook) change(key, value string) (string, error) {
	m := moduleNamed(key)
	if m == nil || !m.takes(value) {
		return "", fmt.Errorf("there is no such setting")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.set == nil {
		b.set = map[string]string{}
	}
	was, had := b.set[key]
	b.set[key] = value
	raw, err := json.MarshalIndent(b.set, "", " ")
	if err == nil {
		f := filepath.Join(b.dir, modulesFile)
		if err = os.WriteFile(f+".new", raw, 0o600); err == nil {
			err = os.Rename(f+".new", f)
		}
	}
	if err != nil {
		if delete(b.set, key); had {
			b.set[key] = was
		}
		return "", err
	}
	return m.Title + ": " + value, nil
}
