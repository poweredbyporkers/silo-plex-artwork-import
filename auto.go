package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/poweredbyporkers/silo-plugin-common/provision/plexsource"
	"github.com/poweredbyporkers/silo-plugin-common/provision/silotarget"
	"github.com/poweredbyporkers/silo-plugin-common/provision/steps"
	"github.com/poweredbyporkers/silo-plugin-common/kit"
)

const (
	settleDelay = 20 * time.Second
	tickEvery   = 5 * time.Second
)

type auto struct {
	mu          sync.Mutex
	started     bool
	connKey     string
	cancel      context.CancelFunc
	listening   bool
	connectedAt time.Time
	listenErr   string
	lastChange  time.Time
	keys        map[string]bool
	libs        map[string]string
	full        string
	lastQueued  time.Time
	now         func() time.Time
}

type autoStatus struct {
	Enabled     bool       `json:"enabled"`
	Why         string     `json:"why,omitempty"`
	Listening   bool       `json:"listening"`
	ConnectedAt *time.Time `json:"connected_at,omitempty"`
	ListenError string     `json:"listen_error,omitempty"`
	LastChange  *time.Time `json:"last_plex_change,omitempty"`
	Queued      int        `json:"queued_changes"`
	QueuedFull  string     `json:"queued_full,omitempty"`
}

func newAuto() *auto {
	return &auto{keys: map[string]bool{}, libs: map[string]string{}, now: time.Now}
}

func ptr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func (s saved) autoProblem() string {
	switch {
	case s.Paused:
		return "automatic updates are switched off"
	case len(s.Missing()) > 0:
		return "the connection details are not complete"
	case s.mode() == modeExternal:
		return "only the Internal and Both choices upload artwork automatically"
	}
	return ""
}

func (a *app) Status() any {
	s := a.store.Get()
	a.auto.mu.Lock()
	defer a.auto.mu.Unlock()
	st := autoStatus{Why: s.autoProblem(), Listening: a.auto.listening, ConnectedAt: ptr(a.auto.connectedAt), ListenError: a.auto.listenErr,
		LastChange: ptr(a.auto.lastChange), Queued: len(a.auto.keys) + len(a.auto.libs), QueuedFull: a.auto.full}
	st.Enabled = st.Why == ""
	if !a.auto.listening {
		st.ConnectedAt = nil
	}
	return st
}

func (a *app) ensureAuto() {
	s := a.store.Get()
	a.auto.mu.Lock()
	defer a.auto.mu.Unlock()
	if !a.auto.started {
		a.auto.started = true
		go a.tick()
	}
	key := ""
	if s.autoProblem() == "" {
		key = s.PlexURL + "\x00" + s.PlexToken
	}
	if key == a.auto.connKey {
		return
	}
	if a.auto.cancel != nil {
		a.auto.cancel()
		a.auto.cancel = nil
	}
	a.auto.connKey = key
	a.auto.listening = false
	a.auto.listenErr = ""
	if key == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.auto.cancel = cancel
	go a.listen(ctx, plexsource.New(s.PlexURL, s.PlexToken))
}

func (a *app) listen(ctx context.Context, src *plexsource.Client) {
	wait := 5 * time.Second
	for ctx.Err() == nil {
		err := src.Watch(ctx, func() {
			a.auto.mu.Lock()
			a.auto.listening, a.auto.connectedAt, a.auto.listenErr = true, a.auto.now(), ""
			a.auto.mu.Unlock()
			wait = 5 * time.Second
		}, a.plexChanged)
		if ctx.Err() != nil {
			return
		}
		a.auto.mu.Lock()
		a.auto.listening = false
		if err != nil {
			a.auto.listenErr = err.Error()
		}
		a.auto.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, 5*time.Minute)
	}
}

func (a *app) plexChanged(key string) {
	a.auto.mu.Lock()
	defer a.auto.mu.Unlock()
	a.auto.keys[key] = true
	a.auto.lastChange = a.auto.now()
	a.auto.lastQueued = a.auto.now()
}

func (a *app) queueFull(origin string) {
	a.auto.mu.Lock()
	defer a.auto.mu.Unlock()
	if a.auto.full == "" {
		a.auto.full = origin
	}
	a.auto.lastQueued = time.Time{}
}

func (a *app) queueLibrary(id, origin string) {
	a.auto.mu.Lock()
	defer a.auto.mu.Unlock()
	a.auto.libs[id] = origin
	a.auto.lastQueued = time.Time{}
}

func (a *app) tick() {
	for {
		time.Sleep(tickEvery)
		a.ensureAuto()
		a.startQueued()
	}
}

func (a *app) startQueued() bool {
	s := a.store.Get()
	if s.autoProblem() != "" || a.jobs == nil {
		return false
	}
	a.auto.mu.Lock()
	if !a.auto.lastQueued.IsZero() && a.auto.now().Sub(a.auto.lastQueued) < settleDelay {
		a.auto.mu.Unlock()
		return false
	}
	var scope steps.ArtScope
	var origin string
	switch {
	case a.auto.full != "":
		origin = a.auto.full
	case len(a.auto.libs) > 0:
		scope.SiloLibraries = map[string]bool{}
		var why []string
		for id, o := range a.auto.libs {
			scope.SiloLibraries[id] = true
			why = append(why, o)
		}
		sort.Strings(why)
		origin = strings.Join(why, ", ")
	case len(a.auto.keys) > 0:
		for k := range a.auto.keys {
			scope.PlexKeys = append(scope.PlexKeys, k)
		}
		sort.Strings(scope.PlexKeys)
		origin = fmt.Sprintf("Plex change (%d items)", len(scope.PlexKeys))
	default:
		a.auto.mu.Unlock()
		return false
	}
	full, libs, keys := a.auto.full, a.auto.libs, a.auto.keys
	a.auto.full, a.auto.libs, a.auto.keys = "", map[string]string{}, map[string]bool{}
	a.auto.mu.Unlock()

	_, err := a.jobs.StartAs("auto", true, origin, func(ctx context.Context, j *kit.Job) error {
		if err := a.art.Load(); err != nil {
			return fmt.Errorf("read upload history: %w", err)
		}
		fmt.Fprintf(j, "AUTOMATIC UPDATE (%s)\n", origin)
		src := plexsource.New(s.PlexURL, s.PlexToken)
		tgt := silotarget.New(s.SiloURL, s.SiloKey)
		return steps.UploadArtworkScoped(ctx, src, tgt, kit.ParseNames(s.LibraryNames), a.art, scope, true, j)
	})
	if err != nil {
		a.auto.mu.Lock()
		if full != "" && a.auto.full == "" {
			a.auto.full = full
		}
		for id, o := range libs {
			a.auto.libs[id] = o
		}
		for k := range keys {
			a.auto.keys[k] = true
		}
		a.auto.mu.Unlock()
		return false
	}
	return true
}

func (a *app) RunScheduled(_ context.Context, key string) error {
	a.ensureAuto()
	origin := "hourly check"
	if strings.Contains(key, "startup") {
		origin = "Silo start"
	}
	a.queueFull(origin)
	return nil
}

func (a *app) HandleEvent(_ context.Context, name, _ string, payload map[string]any) error {
	a.ensureAuto()
	if name != "scan.completed" {
		return nil
	}
	if id, _ := payload["library_id"].(string); id != "" {
		a.queueLibrary(id, "after a Silo scan")
	}
	return nil
}

func (a *app) UseRunner(r *kit.Runner) { a.jobs = r }
