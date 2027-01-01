package bridge

import (
	"regexp"
	"strings"

	"github.com/ezchr/go-mcjava/text"
)

// Web addresses in the server's texts can be clicked. A Bedrock player has to type them over; a Java client opens one when
// it is told to, after asking. Only our own sites and the ones players vote on (option link_sites adds more): anybody can
// write an address in the chat.

const ownSites = "crabsmp.net,store.crabsmp.net,map.crabsmp.net,discord.gg/es6snXqXW5,minecraft.buzz/vote,realmexplorer.xyz/server,minecraftpocket-servers.com/crabsmp," +
	"minecraftservers.org/vote,minecraft-server-list.com/server,minecraft-serverlist.com/server"

var webAddress = regexp.MustCompile(`(?:https?://)?(?:[a-z0-9-]+\.)+[a-z]{2,6}(?:/[A-Za-z0-9_\-./#?=&]*[A-Za-z0-9_/#=])?`)

func ownSite(address string) bool {
	for _, s := range strings.Split(ownSites+","+option("link_sites", ""), ",") {
		if s = strings.TrimSpace(s); s != "" && (address == s || strings.HasPrefix(address, s+"/")) {
			return true
		}
	}
	return false
}

func withWebLinks(c *text.Component) {
	for i := range c.Extra {
		withWebLinks(&c.Extra[i])
	}
	if c.Click != nil || !strings.Contains(c.Text, ".") {
		return
	}
	var parts []text.Component
	last := 0
	for _, at := range webAddress.FindAllStringIndex(c.Text, -1) {
		found := c.Text[at[0]:at[1]]
		address := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(found, "https://"), "http://"), "www.")
		if !ownSite(address) {
			continue
		}
		if at[0] > last {
			parts = append(parts, text.Plain(c.Text[last:at[0]]))
		}
		parts = append(parts, text.Component{Text: found, Underlined: text.On, Click: &text.ClickEvent{Action: text.ClickOpenURL, Value: "https://" + address}})
		last = at[1]
	}
	if last == 0 {
		return
	}
	if last < len(c.Text) {
		parts = append(parts, text.Plain(c.Text[last:]))
	}
	c.Text, c.Extra = "", append(parts, c.Extra...)
}
