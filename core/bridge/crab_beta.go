package bridge

import (
	"os"
	"path/filepath"
	"strings"
)

// The beta list: with option beta_list on, only the Java names in <data dir>/beta.txt (one a line) can
// join. The file is read at every join, so a change needs no restart.

const betaText = "§cCrabSMP§r\n\nJava support is still being tested.\nJoin on Bedrock at §eplay.crabsmp.net§r for now."

func betaRefusal(name string) string {
	if !optionOn("beta_list") {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(cfg.DataDir, "beta.txt"))
	if err != nil {
		return betaText
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.EqualFold(strings.TrimSpace(l), name) {
			return ""
		}
	}
	return betaText
}
