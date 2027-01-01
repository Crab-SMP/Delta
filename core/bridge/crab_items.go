package bridge

import (
	"strings"
	"sync"

	jitem "github.com/ezchr/go-mcjava/item"
)

// Custom tools and weapons are the Java tool they are named after instead of paper, so the client
// shows its own attack indicator, swings and digs at the tool's speed. The add-on's model and name
// stay, except for the ones that are the game's own item under another name (javaTwins).

const javaTwins = "bf:"

var (
	customBases sync.Map // custom item name -> Java item id
	toolTiers   = []string{"wooden", "stone", "copper", "iron", "golden", "diamond", "netherite"}
	toolKinds   = []string{"pickaxe", "axe", "sword", "shovel", "hoe", "spear"}
)

func toolBase(name string) string {
	_, short, _ := strings.Cut(name, ":")
	words := strings.Split(short, "_")
	has := func(w string) bool {
		for _, x := range words {
			if x == w {
				return true
			}
		}
		return false
	}
	for _, kind := range toolKinds {
		if !has(kind) {
			continue
		}
		for _, tier := range toolTiers {
			if has(tier) {
				return tier + "_" + kind
			}
		}
		return "netherite_" + kind
	}
	for _, kind := range []string{"mace", "trident", "bow", "shield"} {
		if has(kind) {
			return kind
		}
	}
	return ""
}

func customBase(name string) int32 {
	if id, ok := customBases.Load(name); ok {
		return id.(int32)
	}
	id := javaPaper
	if base := toolBase(name); base != "" {
		if n, ok := jitem.ByName("minecraft:" + base); ok {
			id = n
		}
	}
	customBases.Store(name, id)
	return id
}

func dressAsJava(name string, js *jitem.Stack) {
	if js.ID == javaPaper || !strings.HasPrefix(name, javaTwins) {
		return
	}
	js.Added.Del(jitem.CompItemModel)
	js.ItemModel = ""
	js.Added.Del(jitem.CompItemName)
	js.ItemName = jitem.Text{}
}
