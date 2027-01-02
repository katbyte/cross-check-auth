package gate

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/sirupsen/logrus"
)

// saveEvery is how often what changed is written to the state file. It is also written when the gate is told to stop.
const saveEvery = 30 * time.Second

// kept is the state file: who was last confirmed at each address, when, and what they asked to play. It never holds a key.
type kept struct {
	// Version is keptVersion in a file this program wrote, and less in one from before it kept what is playing
	Version   int                 `json:"version"`
	Addresses map[string]keptName `json:"addresses"`
}

// keptVersion is the state file's version since it says what each address is playing.
const keptVersion = 2

type keptName struct {
	User  string    `json:"user"`
	At    time.Time `json:"at"`
	Until time.Time `json:"until"`
	// Playing is each item the address asked to play, and when
	Playing map[string]time.Time `json:"playing,omitempty"`
}

// restore reads the state file, so a restart does not forget who is signed in where. What has aged out is left behind. A file that is not
// there is a first start, and one that cannot be read is a warning: either way the gate starts with nothing remembered. What it read is said
// among the decisions.
func (g *Gate) restore() {
	if g.o.State == "" {
		return
	}

	raw, err := os.ReadFile(g.o.State)
	if errors.Is(err, fs.ErrNotExist) {
		g.o.Decisions.WithField("file", g.o.State).Info("no state file yet")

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

		if playing := inDate(n.Playing, now); len(playing) > 0 && len(playing) <= mostPlaying {
			g.playing[address] = playing
		}
	}

	g.restored = len(g.names) > 0
	g.unsure = g.restored && was.Version < keptVersion

	is := g.keeping(now)

	g.tell("state read", is, now, logrus.Fields{"aged_out": len(was.Addresses) - len(is.Addresses)})
}

// keeping is what the state file should hold now: every address whose name is in date, with what it is playing. The caller holds the lock, or
// is the only one there yet.
func (g *Gate) keeping(now time.Time) kept {
	is := kept{Version: keptVersion, Addresses: map[string]keptName{}}
	for address, n := range g.names {
		if now.Before(n.until) {
			is.Addresses[address] = keptName{User: n.user, At: n.at, Until: n.until, Playing: inDate(g.playing[address], now)}
		}
	}

	return is
}

// inDate is a copy of the items an address is playing, less any asked for longer ago than playingFor.
func inDate(playing map[string]time.Time, now time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	for item, at := range playing {
		if now.Before(at.Add(playingFor)) {
			out[item] = at
		}
	}

	return out
}

// tell says among the decisions what the state file holds: one line for the file, then one for each address with who is remembered there
// and for how much longer.
func (g *Gate) tell(msg string, is kept, now time.Time, more logrus.Fields) {
	g.o.Decisions.WithFields(logrus.Fields{"file": g.o.State, "remembered": len(is.Addresses)}).WithFields(more).Info(msg)

	for _, address := range slices.Sorted(maps.Keys(is.Addresses)) {
		n := is.Addresses[address]
		g.o.Decisions.WithFields(logrus.Fields{"client": address, "user": n.User, "for": n.Until.Sub(now).Round(time.Second).String(), "playing": len(n.Playing)}).Info("remembered")
	}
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
			g.save(true)

			return
		case <-tick.C:
			g.save(false)
		}
	}
}

// save writes the state file if anything changed since it was last written: whole, under another name first, so a reader never sees half.
// The last write, as the gate stops, is made whatever changed, and what it wrote is said among the decisions.
func (g *Gate) save(last bool) {
	g.mu.Lock()
	if !g.unsaved && !last {
		g.mu.Unlock()

		return
	}

	now := g.o.Now()
	is := g.keeping(now)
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

		return
	}

	if last {
		g.tell("state written", is, now, nil)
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
