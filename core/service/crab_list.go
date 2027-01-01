package service

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"delta/core/bridge"

	jserver "github.com/ezchr/go-mcjava/server"
	"github.com/ezchr/go-mcjava/text"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

// The server list entry with pictures. motd.json in the data folder has two lines of three texts ({"lines": [{"left":
// "", "middle": "", "right": ""}, {..}]}), each put at its place by the widths of Java's letters. A text has § codes,
// the colours of crab_paint.go ({fade #.. #..}text{/}) and pictures of 8 by 8:
//
//	{icon items item/diamond_sword}   a picture of the game (atlas, name)
//	{head 0123abcd...}                the face of a skin on textures.minecraft.net
//
// Clients before 1.21.9 know no pictures and get motd.txt. The status is answered here (portMux.sniff), as the
// listener's own can only send a text.

const (
	listWidth    = 266 // a row's 305 less its edges, the icon and what the client keeps free
	listPictures = 773 // the protocol of 1.21.9
	listSpace    = 4
	pictureWide  = 8
)

var listTag = regexp.MustCompile(`\{(icon) ([a-z_]+) ([a-z0-9_/]+)\}|\{(head) ([0-9a-f]{20,64})\}`)

type listLine struct{ Left, Middle, Right string }

// readList reads motd.json. nil: there is none, or it is no list.
func readList(dir string) []listLine {
	b, err := os.ReadFile(filepath.Join(dir, "motd.json"))
	var in struct{ Lines []listLine }
	if err != nil || json.Unmarshal(b, &in) != nil {
		return nil
	}
	return in.Lines[:min(len(in.Lines), 2)]
}

func listComponent(c *text.Component) map[string]any {
	m := map[string]any{"text": c.Text}
	if c.Color != "" {
		m["color"] = c.Color
	}
	for k, f := range map[string]text.Flag{"bold": c.Bold, "italic": c.Italic, "strikethrough": c.Strikethrough} {
		if f != 0 {
			m[k] = f == text.On
		}
	}
	if len(c.Extra) > 0 {
		var ex []any
		for i := range c.Extra {
			ex = append(ex, listComponent(&c.Extra[i]))
		}
		m["extra"] = ex
	}
	return m
}

func listTextWidth(c *text.Component, bold bool) (n int) {
	if c.Bold != 0 {
		bold = c.Bold == text.On
	}
	for _, r := range c.Text {
		w, ok := listWidths[r]
		if !ok {
			w = 6
		}
		if n += w; bold {
			n++
		}
	}
	for i := range c.Extra {
		n += listTextWidth(&c.Extra[i], bold)
	}
	return n
}

// listText is a text with its pictures, and how wide it is.
func listText(s string) (out []any, width int) {
	words := func(s string) {
		if s != "" {
			c := bridge.PaintedText(s)
			out, width = append(out, listComponent(&c)), width+listTextWidth(&c, false)
		}
	}
	at := 0
	for _, m := range listTag.FindAllStringSubmatchIndex(s, -1) {
		words(s[at:m[0]])
		at = m[1]
		pic := map[string]any{"color": "white", "bold": false}
		if m[2] >= 0 {
			pic["object"], pic["atlas"], pic["sprite"] = "atlas", "minecraft:"+s[m[4]:m[5]], "minecraft:"+s[m[6]:m[7]]
		} else {
			skin := fmt.Sprintf(`{"textures":{"SKIN":{"url":"http://textures.minecraft.net/texture/%s"}}}`, s[m[10]:m[11]])
			pic["object"], pic["hat"] = "player", true
			pic["player"] = map[string]any{"properties": []any{map[string]any{"name": "textures", "value": base64.StdEncoding.EncodeToString([]byte(skin))}}}
		}
		out, width = append(out, pic), width+pictureWide
	}
	words(s[at:])
	return out, width
}

// gap is a run of spaces this wide: plain ones are 4, bold ones 5.
func gap(px int) []any {
	if px < listSpace {
		return nil
	}
	n := px / listSpace
	fat := min(px%listSpace, n)
	return []any{map[string]any{"text": strings.Repeat(" ", n-fat), "bold": false}, map[string]any{"text": strings.Repeat(" ", fat), "bold": true}}
}

func listDescription(lines []listLine) map[string]any {
	all := []any{}
	for i, l := range lines {
		if i > 0 {
			all = append(all, map[string]any{"text": "\n"})
		}
		left, lw := listText(l.Left)
		middle, mw := listText(l.Middle)
		right, rw := listText(l.Right)
		start := max((listWidth-mw)/2, lw)
		all = append(append(all, left...), gap(start-lw)...)
		all = append(append(all, middle...), gap(listWidth-start-mw-rw)...)
		all = append(all, right...)
	}
	return map[string]any{"text": "", "extra": all}
}

func listVersion(protocol int32) map[string]any {
	v := version.ByProtocol(protocol)
	if v == nil {
		v = version.All[0]
	}
	return map[string]any{"name": v.Name, "protocol": v.Protocol}
}

func statusJSON(st jserver.Status, lines []listLine, protocol int32) []byte {
	resp := map[string]any{
		"version": listVersion(protocol), "players": map[string]any{"max": st.MaxPlayers, "online": st.Online},
		"description": map[string]any{"text": st.MOTD}, "enforcesSecureChat": false,
	}
	if len(lines) > 0 && protocol >= listPictures && protocol < 1<<30 {
		resp["description"] = listDescription(lines)
	}
	if st.Favicon != "" {
		resp["favicon"] = st.Favicon
	}
	b, _ := json.Marshal(resp)
	return b
}

// asksStatus reads from a connection's first bytes, which stay unread, whether it asks for the server list entry.
func asksStatus(peek func(int) ([]byte, error)) (protocol int32, ok bool) {
	b, err := peek(2)
	if err != nil || b[0] < 7 || b[0] > 127 || b[1] != 0 {
		return 0, false // a handshake longer than that is no client's server list
	}
	if b, err = peek(1 + int(b[0])); err != nil {
		return 0, false
	}
	r := wire.NewReader(b[2:])
	protocol = r.VarInt()
	r.String(255)
	r.Uint16()
	return protocol, r.VarInt() == 1 && r.Err == nil
}

// answerStatus is the whole server list exchange: the handshake, the entry, a ping.
func answerStatus(nc net.Conn, entry func(protocol int32) []byte, protocol int32) {
	defer nc.Close()
	_ = nc.SetDeadline(time.Now().Add(sniffTimeout))
	c := wire.NewConn(nc)
	c.SetMaxPacket(1 << 10)
	if _, _, err := c.ReadPacket(); err != nil {
		return
	}
	for asked := false; ; asked = true {
		id, body, err := c.ReadPacket()
		switch {
		case err != nil:
			return
		case id == 0 && len(body) == 0 && !asked:
			var w wire.Writer
			w.String(string(entry(protocol)))
			if c.Send(0, w.B) != nil {
				return
			}
		case id == 1 && len(body) == 8:
			_ = c.Send(1, body)
			return
		default:
			return
		}
	}
}
