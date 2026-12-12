package syncer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yubrew/huntdeck/internal/httpclient"
	"github.com/yubrew/huntdeck/internal/platform/immunefi"
	"github.com/yubrew/huntdeck/internal/store"
)

// Immunefi's document polls like a platform, full or quick: scope, the
// bounty table and the rules are stored and their changes recorded, a
// second identical poll changes nothing, and nothing is removed unless a
// complete document leaves it out.
func TestImmunefi(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	raw, err := os.ReadFile(filepath.Join("..", "platform", "immunefi", "testdata", "bounties.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc []map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		_ = json.NewEncoder(w).Encode(doc)
	}))
	defer srv.Close()
	// edit changes the document, or the server's answer, under the lock.
	edit := func(f func()) {
		mu.Lock()
		defer mu.Unlock()
		f()
	}
	c, err := immunefi.New(immunefi.Options{
		HTTP: httpclient.New(httpclient.Options{RatePerSecond: 100, MaxAttempts: 1}),
		URL:  srv.URL, Now: func() time.Time { return e.clock },
	})
	if err != nil {
		t.Fatal(err)
	}
	poll := func(mode string) (store.Run, error) {
		e.clock = e.clock.Add(time.Hour)
		return e.sync.Poll(context.Background(), c, Options{Mode: mode, Trigger: "manual"})
	}
	// changed polls, and checks how each change it recorded starts.
	changed := func(mode string, want ...string) {
		t.Helper()
		run, err := poll(mode)
		if err != nil {
			t.Fatalf("poll: %v", err)
		}
		got := e.changes(run.ID)
		// Long texts: how each starts is enough.
		if !slices.EqualFunc(got, want, strings.HasPrefix) {
			t.Errorf("changes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	acme := doc[0]
	assets := acme["assets"].([]any)

	run, err := poll(ModeFull)
	if err != nil || run.Status != "ok" || run.ProgramsSeen != 3 || run.ScopesFetched != 2 || run.Requests != 1 {
		t.Fatalf("first poll: %+v, %v", run, err)
	}
	if got := e.targets("domain"); !slices.Equal(got, []string{"app.acme.example.com"}) {
		t.Errorf("domain targets = %q", got)
	}
	changed(ModeFull)
	changed(ModeQuick)

	// A quick poll sees a new asset, though the document's own date for
	// the program hasn't moved.
	edit(func() {
		acme["assets"] = append(assets, map[string]any{"id": "a-9", "type": "smart_contract",
			"url": "https://arbiscan.io/address/0x00000000000000000000000000000000000000b2", "description": "Router"})
	})
	changed(ModeQuick, "acme scope_added in_scope →https://arbiscan.io/address/0x00")
	changed(ModeQuick)

	// Rules, rewards and state: each is its own change.
	edit(func() {
		acme["customOutOfScopeInformation"] = "- Issues in the test suite\n- Gas optimisations"
		acme["rewards"].([]any)[1].(map[string]any)["maxReward"] = 750000
		acme["isPaused"] = true
	})
	changed(ModeFull,
		"acme policy_changed policy ## Overview\n\nAcme Finance is a made-up",
		`acme rewards_changed rewards [{"scope":"Smart Contract","low":{},"m`,
		"acme state_changed state open→paused")
	changed(ModeFull)

	// A failed download, or a document with a program HuntDeck can't
	// read, removes nothing.
	edit(func() { status = http.StatusBadGateway })
	if run, err := poll(ModeFull); err == nil && run.Status == "ok" {
		t.Errorf("a 502 polled ok: %+v", run)
	} else if got := e.changes(run.ID); len(got) != 0 {
		t.Errorf("a 502 changed %q", got)
	}
	edit(func() {
		status = http.StatusOK
		acme["assets"] = assets[:1]
		doc[1]["slug"] = "not a slug"
	})
	run, err = poll(ModeFull)
	if run.Status == "ok" {
		t.Errorf("an unreadable program polled ok: %+v, %v", run, err)
	}
	for _, g := range e.changes(run.ID) {
		if strings.Contains(g, "program_removed") {
			t.Errorf("an incomplete document removed a program: %q", g)
		}
	}

	// A program that starts hiding its assets keeps the scope it had; one
	// a complete document leaves out is removed.
	edit(func() {
		doc[1]["slug"] = "globex-boost"
		acme["assets"] = []any{}
		acme["hideAssetsInScope"] = true
		doc = doc[:2]
	})
	run, err = poll(ModeFull)
	if err != nil {
		t.Fatal(err)
	}
	var removed, scopeGone []string
	for _, g := range e.changes(run.ID) {
		switch {
		case strings.Contains(g, "program_removed"):
			removed = append(removed, g)
		case strings.HasPrefix(g, "acme scope_removed") && strings.Contains(g, "etherscan.io"):
			scopeGone = append(scopeGone, g)
		}
	}
	if !slices.Equal(removed, []string{"initech program_removed  →"}) || len(scopeGone) != 0 {
		t.Errorf("removed %q, hidden scope removed %q", removed, scopeGone)
	}
}
