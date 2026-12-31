package bridge

// packHud is option pack_hud ("off": the pack's own HUD is not drawn on Java. It needs the resource pack's
// text shaders, which a client with a shader mod replaces, and then every action bar text is lost too).
func packHud() bool { return option("pack_hud", "on") != "off" }
