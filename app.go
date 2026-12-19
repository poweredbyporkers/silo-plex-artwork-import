package main

import (
	"context"
	"encoding/json"
	"fmt"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"

	"github.com/poweredbyporkers/silo-plugin-common/provision/plexsource"
	"github.com/poweredbyporkers/silo-plugin-common/provision/silotarget"
	"github.com/poweredbyporkers/silo-plugin-common/provision/steps"
	"github.com/poweredbyporkers/silo-plugin-common/kit"
)

const (
	modeInternal = "internal"
	modeExternal = "external"
	modeBoth     = "both"
)

type saved struct {
	kit.Conn
	Mode         string `json:"mode"`
	LibraryNames string `json:"library_names"`
	Paused       bool   `json:"paused"`
}

type view struct {
	kit.ConnView
	Mode         string `json:"mode"`
	LibraryNames string `json:"library_names"`
	Auto         bool   `json:"auto"`
}

type app struct {
	store *kit.Store[saved]
	art   *kit.ShardedMap
	auto  *auto
	jobs  *kit.Runner
}

func newApp(p kit.Persister) *app {
	return &app{store: &kit.Store[saved]{P: p}, art: &kit.ShardedMap{P: p, Prefix: "art"}, auto: newAuto()}
}

func (v saved) mode() string {
	switch v.Mode {
	case modeExternal, modeBoth:
		return v.Mode
	}
	return modeInternal
}

func (v saved) view() view {
	return view{ConnView: v.Conn.View(), Mode: v.mode(), LibraryNames: v.LibraryNames, Auto: !v.Paused}
}

func (a *app) Conn() kit.Conn { return a.store.Get().Conn }

func (a *app) Settings() any {
	a.ensureAuto()
	return a.store.Get().view()
}

func (a *app) SaveSettings(body []byte) (any, error) {
	var in struct {
		saved
		Auto *bool `json:"auto"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, err
	}
	v, err := a.store.Update(func(old saved) saved {
		next := in.saved
		next.Conn = next.Conn.Merge(old.Conn)
		next.Mode = next.mode()
		next.Paused = old.Paused
		if in.Auto != nil {
			next.Paused = !*in.Auto
		}
		return next
	})
	a.ensureAuto()
	return v.view(), err
}

func (a *app) Route(context.Context, *pluginv1.HandleHTTPRequest) (*pluginv1.HandleHTTPResponse, bool, error) {
	a.ensureAuto()
	return nil, false, nil
}

func (a *app) Configure(map[string]map[string]any) { a.ensureAuto() }

func (a *app) Task(_ string, apply bool) (kit.Task, error) {
	s := a.store.Get()
	if m := s.Missing(); len(m) > 0 {
		return nil, fmt.Errorf("settings are incomplete: %v", m)
	}
	return func(ctx context.Context, j *kit.Job) error {
		tgt := silotarget.New(s.SiloURL, s.SiloKey)
		mode := s.mode()
		if mode == modeExternal || mode == modeBoth {
			fmt.Fprintln(j, "EXTERNAL: make Silo re-read the artwork files beside the media")
			if err := steps.RefreshArtwork(ctx, tgt, apply, j); err != nil {
				return err
			}
			fmt.Fprintln(j)
		}
		if mode == modeInternal || mode == modeBoth {
			fmt.Fprintln(j, "INTERNAL: upload Plex artwork into Silo")
			if err := a.art.Load(); err != nil {
				return fmt.Errorf("read upload history: %w", err)
			}
			src := plexsource.New(s.PlexURL, s.PlexToken)
			return steps.UploadArtwork(ctx, src, tgt, kit.ParseNames(s.LibraryNames), a.art, apply, j)
		}
		return nil
	}, nil
}
