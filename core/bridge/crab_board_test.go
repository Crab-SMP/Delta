package bridge

import (
	"log/slog"
	"testing"

	"github.com/ezchr/go-mcjava/latest"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func TestBoard(t *testing.T) {
	p, take := hudPlayer()
	p.log = slog.New(slog.DiscardHandler)
	p.win = newWindows(p)
	p.rem = &Remote{}
	p.hudMarkers, p.hudPanels = []string{"jcb", "loading_anim"}, nil
	text := `§j§s§b{"t":"§c§lCrabSMP","l":["§cOnline §a 1/100"," "," ","§9discord"]}`
	raw := `{"rawtext":[{"text":"§j§s§b{\"t\":\"§c§lCrabSMP\",\"l\":[\"§cOnline §a 1/100\",\" \"]}"}]}`
	for _, pk := range []*packet.SetTitle{{ActionType: packet.TitleActionSetTitle, Text: text}, {ActionType: packet.TitleActionTitleTextObject, Text: raw},
		{ActionType: packet.TitleActionTitleTextObject, Text: raw + "\n"}} {
		p.board9 = crabBoard{}
		p.bedrockTitle(pk)
		out := take()
		if sidebarShown(out) != boardObjective || count(out, latest.ClientboundPlaySetScore) == 0 {
			t.Errorf("action %d: sidebar %q, %d lines", pk.ActionType, sidebarShown(out), count(out, latest.ClientboundPlaySetScore))
		}
	}
	p.resetState(false)
	t.Logf("after a dimension change: on=%v", p.board9.on)
	p.setDisplayObjective(&packet.SetDisplayObjective{DisplaySlot: "sidebar", ObjectiveName: ""})
	if s := sidebarShown(take()); s != "-" && s != boardObjective {
		t.Errorf("the server cleared the sidebar: %q", s)
	}
}
