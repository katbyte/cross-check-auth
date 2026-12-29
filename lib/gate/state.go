package gate

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"time"
)

// saveEvery is how often what changed is written to the state file. It is also written when the gate is told to stop.
const saveEvery = 30 * time.Second

// kept is the state file: who was last confirmed at each address, and when. It never holds a key.
type kept struct {
	Addresses map[string]keptName `json:"addresses"`
}

type keptName struct {
	User  string    `json:"user"`
	At    time.Time `json:"at"`
	Until time.Time `json:"until"`
}

// restore reads the state file, so a restart does not forget who is signed in where. What has aged out is left behind. A file that is not
// there is a first start, and one that cannot be read is a warning: either way the gate starts with nothing remembered.
func (g *Gate) restore() {
	if g.o.State == "" {
		return
	}

	raw, err := os.ReadFile(g.o.State)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}

	var was kept
	if err == nil {
		err = json.Unmarshal(raw, &was)
	}
	if err != nil {
		g.o.Log.Warnf("the state file %s could not be read, so nobody is remembered from before: %v", g.o.State, err)

		return
	}

	now := g.o.Now()
	for address, n := range was.Addresses {
		if _, err := netip.ParseAddr(address); err != nil || n.User == "" || !now.Before(n.Until) || n.At.After(now) || len(g.names) >= mostNames {
			continue
		}

		g.names[address] = named{user: n.User, at: n.At, until: n.Until}
	}

	g.restored = len(g.names) > 0
}

// Keep writes the state file now and then, and once more when ctx ends. It returns at once when there is no state file.
func (g *Gate) Keep(ctx context.Context) {
	if g.o.State == "" {
		return
	}

	tick := time.NewTicker(saveEvery)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			g.save()

			return
		case <-tick.C:
			g.save()
		}
	}
}

// save writes the state file if anything changed since it was last written: whole, under another name first, so a reader never sees half.
func (g *Gate) save() {
	g.mu.Lock()
	if !g.unsaved {
		g.mu.Unlock()

		return
	}

	now, is := g.o.Now(), kept{Addresses: map[string]keptName{}}
	for address, n := range g.names {
		if now.Before(n.until) {
			is.Addresses[address] = keptName{User: n.user, At: n.at, Until: n.until}
		}
	}
	g.unsaved = false
	g.mu.Unlock()

	if err := write(g.o.State, is); err != nil {
		g.mu.Lock()
		told := g.unwritable
		g.unsaved, g.unwritable = true, true
		g.mu.Unlock()

		// said once: a folder that cannot be written to stays that way
		if !told {
			g.o.Log.Warnf("the state file %s could not be written, so a restart will forget who is signed in: %v", g.o.State, err)
		}
	}
}

// write puts the state in a file only its owner can read, since it names users and their addresses.
func write(path string, is kept) error {
	raw, err := json.Marshal(is)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck // gone already when the rename worked

	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()

		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	return os.Rename(tmp.Name(), path)
}
