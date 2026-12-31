package bridge

// attackSpeed is the base attack speed the client is told: Java's own when the server fights by Java's
// cooldown (option attack_cooldown = "java"), else one that recharges at once, as on Bedrock.
func attackSpeed() float64 {
	if option("attack_cooldown", "") == "java" {
		return 4
	}
	return noAttackCooldown
}

// packHud is option pack_hud ("off": the pack's own HUD is not drawn on Java. It needs the resource pack's
// text shaders, which a client with a shader mod replaces, and then every action bar text is lost too).
func packHud() bool { return option("pack_hud", "on") != "off" }
