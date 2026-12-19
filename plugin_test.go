package main

import (
	"context"
	"time"

	"github.com/poweredbyporkers/silo-plugin-common/kit"
	"encoding/json"
	"strings"
	"testing"

	publicmanifest "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"
)

type memState map[string][]byte

func (m memState) Read(k string) ([]byte, bool, error) { b, ok := m[k]; return b, ok, nil }
func (m memState) Write(k string, b []byte) error      { m[k] = append([]byte(nil), b...); return nil }

func TestManifestLoadsAndEveryRouteIsAdminOnly(t *testing.T) {
	m, err := publicmanifest.Load(manifestJSON)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.GetHttpRoutes()) == 0 {
		t.Fatal("no routes")
	}
	for _, r := range m.GetHttpRoutes() {
		if r.GetAccess() != "admin" {
			t.Fatalf("route %s is %q", r.GetPath(), r.GetAccess())
		}
	}
}

func TestSettingsKeepSecretsAndNeverEchoThem(t *testing.T) {
	st := memState{}
	a := newApp(st)
	if _, err := a.SaveSettings([]byte(`{"silo_url":"http://silo:8090/","silo_admin_key":"sa_secret","plex_url":"http://plex:32400","plex_token":"plex_secret"}`)); err != nil {
		t.Fatal(err)
	}
	v, err := a.SaveSettings([]byte(`{"silo_url":"http://silo:8090","plex_url":"http://plex:32400"}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "secret") || !strings.Contains(string(b), `"has_silo_admin_key":true`) {
		t.Fatalf("view: %s", b)
	}
	got := newApp(st).store.Get()
	if got.SiloKey != "sa_secret" || got.PlexToken != "plex_secret" {
		t.Fatalf("blank secrets must keep the saved ones across a restart: %+v", got.Conn)
	}
	if _, err := newApp(memState{}).Task("", false); err == nil {
		t.Fatal("a run with no settings must be refused")
	}
}

func TestModeDefaultsToInternalAndRejectsNonsense(t *testing.T) {
	a := newApp(memState{})
	v, _ := a.SaveSettings([]byte(`{"mode":"sideways"}`))
	if v.(view).Mode != modeInternal {
		t.Fatalf("mode=%q", v.(view).Mode)
	}
	v, _ = a.SaveSettings([]byte(`{"mode":"both"}`))
	if v.(view).Mode != modeBoth {
		t.Fatalf("mode=%q", v.(view).Mode)
	}
}

func TestManifestEventSubscriptionsAreDeliverable(t *testing.T) {
	m, err := publicmanifest.Load(manifestJSON)
	if err != nil {
		t.Fatal(err)
	}
	if p := publicmanifest.SubscriptionProblems(m); len(p) > 0 {
		t.Fatal(p)
	}
}

func TestAutoWaitsForPlexToSettleAndRequeuesWhenBusy(t *testing.T) {
	a := newApp(memState{})
	a.UseRunner(kit.NewRunner())
	_, _ = a.SaveSettings([]byte(`{"silo_url":"http://127.0.0.1:1","silo_admin_key":"k","plex_url":"http://127.0.0.1:1","plex_token":"t","mode":"internal"}`))
	now := time.Now()
	a.auto.now = func() time.Time { return now }
	a.plexChanged("42")
	if a.startQueued() {
		t.Fatal("must wait for Plex to settle")
	}
	release := make(chan struct{})
	_, _ = a.jobs.Start("x", false, func(context.Context, *kit.Job) error { <-release; return nil })
	now = now.Add(time.Minute)
	if a.startQueued() {
		t.Fatal("must not start while another job runs")
	}
	if st := a.Status().(autoStatus); st.Queued != 1 || !st.Enabled {
		t.Fatalf("change lost while busy: %+v", st)
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && a.jobs.Latest().Running() {
		time.Sleep(5 * time.Millisecond)
	}
	if !a.startQueued() {
		t.Fatal("queued change did not start once free")
	}
	if v := a.jobs.Latest().Summary(); v.Origin != "Plex change (1 items)" || v.Step != "auto" {
		t.Fatalf("job=%+v", v)
	}
}

func TestAutoIsOffForExternalOnlyAndWhenPaused(t *testing.T) {
	a := newApp(memState{})
	_, _ = a.SaveSettings([]byte(`{"silo_url":"u","silo_admin_key":"k","plex_url":"p","plex_token":"t","mode":"external"}`))
	if st := a.Status().(autoStatus); st.Enabled {
		t.Fatalf("external only must not auto-upload: %+v", st)
	}
	_, _ = a.SaveSettings([]byte(`{"mode":"internal","auto":false}`))
	if st := a.Status().(autoStatus); st.Enabled || !strings.Contains(st.Why, "switched off") {
		t.Fatalf("paused: %+v", st)
	}
}
