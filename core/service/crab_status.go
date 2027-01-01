package service

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	jserver "github.com/ezchr/go-mcjava/server"
)

// The server list entry from files in the data folder, read again every few seconds, so it can be changed
// while the server runs: motd.txt (two lines, § codes), server-icon.png (64 x 64) and online.txt (how many
// play, both editions; the plugin writes it).

const statusEvery = 5 * time.Second

type statusFiles struct {
	dir  string
	mu   sync.Mutex
	at   time.Time
	motd string
	icon string
	on   int
	rows []listLine // motd.json (crab_list.go)
}

func (f *statusFiles) apply(st jserver.Status) jserver.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	if time.Since(f.at) > statusEvery {
		f.at, f.motd, f.icon, f.on = time.Now(), "", "", 0
		if b, err := os.ReadFile(filepath.Join(f.dir, "motd.txt")); err == nil {
			f.motd = strings.TrimRight(strings.ReplaceAll(string(b), "\r", ""), "\n")
		}
		if b, err := os.ReadFile(filepath.Join(f.dir, "server-icon.png")); err == nil && len(b) < 64<<10 {
			f.icon = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
		}
		f.rows = readList(f.dir)
		if b, err := os.ReadFile(filepath.Join(f.dir, "online.txt")); err == nil {
			f.on, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
	}
	if f.motd != "" {
		st.MOTD = f.motd
	}
	st.Favicon, st.Online = f.icon, max(st.Online, f.on)
	return st
}

func (f *statusFiles) picturesNow() []listLine {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rows
}
