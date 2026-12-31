package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// The name a Java player has on the server: option name_prefix and their Java name. BDS refuses a name
// over 16 letters or with a dot in it (tried on 1.26.71.1: "_" is fine). A name too long with the prefix is
// cut and ends in a space and five digits of its account's hash: no Java name has a space and no Bedrock
// name an underscore, so it is nobody else's.

const longestBedrockName = 16

func bedrockName(j JavaPlayer) string {
	name := option("name_prefix", "") + j.Name
	if len(name) <= longestBedrockName {
		return name
	}
	sum := sha256.Sum256([]byte("crab:name:" + j.UUID.String()))
	return name[:longestBedrockName-6] + " " + hex.EncodeToString(sum[:])[:5]
}

// shownBedrock is a name on the server as players are to see it: another Java player's without the prefix.
func shownBedrock(name string) string {
	if prefix := option("name_prefix", ""); prefix != "" && len(name) > len(prefix) {
		return strings.TrimPrefix(name, prefix)
	}
	return name
}
