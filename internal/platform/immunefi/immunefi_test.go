package immunefi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yubrew/huntdeck/internal/httpclient"
	"github.com/yubrew/huntdeck/internal/platform"
	"github.com/yubrew/huntdeck/internal/scope"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "bounties.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// feed serves whatever body and status point at, with a tag when tagged.
type feed struct {
	body   atomic.Pointer[string]
	status atomic.Int64
	tagged atomic.Bool
	sent   atomic.Int64 // documents sent whole
}

func serve(t *testing.T, body string) (*feed, *Client) {
	t.Helper()
	f := &feed{}
	f.body.Store(&body)
	f.status.Store(http.StatusOK)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status := int(f.status.Load()); status != http.StatusOK {
			if status == http.StatusTooManyRequests {
				w.Header().Set("Retry-After", "1")
			}
			w.WriteHeader(status)
			return
		}
		if f.tagged.Load() {
			if r.Header.Get("If-None-Match") == `"v1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"v1"`)
		}
		f.sent.Add(1)
		_, _ = w.Write([]byte(*f.body.Load()))
	}))
	t.Cleanup(srv.Close)
	c, err := New(Options{
		HTTP: httpclient.New(httpclient.Options{RatePerSecond: 100, MaxAttempts: 2, BaseBackoff: time.Millisecond,
			Sleep: func(context.Context, time.Duration) error { return nil }}),
		URL: srv.URL + "/public-api/bounties.json",
		Now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return f, c
}

// The document lists its programs, complete: bounties, competitions that
// ended, paused and invite-only ones, each with its page.
func TestListPrograms(t *testing.T) {
	t.Parallel()
	_, c := serve(t, string(fixture(t)))
	l, err := c.ListPrograms(context.Background())
	if err != nil || !l.Complete || len(l.Programs) != 3 {
		t.Fatalf("listing = %+v, %v", l, err)
	}
	acme, globex, initech := l.Programs[0], l.Programs[1], l.Programs[2]
	if acme.Handle != "acme" || acme.Name != "Acme Finance" || acme.URL != "https://immunefi.com/bug-bounty/acme/" ||
		acme.State != platform.StateOpen || acme.Private || !acme.OffersBounty || acme.Currency != "USD" || *acme.BountyMax != 500000 ||
		acme.StartedAt == nil || acme.ScopeChangedAt == nil || acme.ScopeChangedAt.Month() != time.December {
		t.Errorf("acme = %+v", acme)
	}
	if r := acme.Requirements; r == nil || !r.IDVerified || r.Application {
		t.Errorf("acme requirements = %+v", r)
	}
	for _, want := range []string{`"ecosystem":["ETH","Arbitrum"]`, `"language":["Solidity"]`, `"kyc":true`, `"rewardsToken":"USDC"`} {
		if !strings.Contains(string(acme.Raw), want) {
			t.Errorf("acme raw lacks %s: %s", want, acme.Raw)
		}
	}
	// An ended competition is closed, whatever else it says.
	if globex.URL != "https://immunefi.com/audit-competition/globex-boost/" || globex.State != platform.StateClosed {
		t.Errorf("globex = %+v", globex)
	}
	if initech.State != platform.StatePaused || initech.OffersBounty || initech.BountyMax != nil || initech.Currency != "" ||
		!initech.Requirements.Application {
		t.Errorf("initech = %+v", initech)
	}
}

// Scope comes from the document the listing read: typed, dated and keyed
// by Immunefi's own IDs, with the bounty table.
func TestFetchScopeDetail(t *testing.T) {
	t.Parallel()
	f, c := serve(t, string(fixture(t)))
	ctx := context.Background()
	if _, err := c.FetchScope(ctx, platform.Program{Handle: "acme"}); err == nil {
		t.Error("a scope before any listing")
	}
	if _, err := c.ListPrograms(ctx); err != nil {
		t.Fatal(err)
	}
	entries, d, err := c.FetchScopeDetail(ctx, platform.Program{Handle: "acme"})
	if err != nil || len(entries) != 3 {
		t.Fatalf("scope = %+v, %v", entries, err)
	}
	added := time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)
	want := []platform.ScopeEntry{
		{PlatformID: "a-1", InScope: true, AssetType: scope.AssetSmartContract, PlatformAssetType: "smart_contract",
			Identifier: "https://etherscan.io/address/0x00000000000000000000000000000000000000a1", BountyEligible: true,
			MaxSeverity: "critical", Instruction: "Vault", CreatedAt: &added},
		{PlatformID: "a-2", InScope: true, AssetType: scope.AssetSmartContract, PlatformAssetType: "smart_contract",
			Identifier: "https://github.com/acme-example/contracts/blob/main/src/Pool.sol", BountyEligible: true,
			MaxSeverity: "critical", Instruction: "Pool"},
		{PlatformID: "a-3", InScope: true, AssetType: scope.AssetURL, PlatformAssetType: "websites_and_applications",
			Identifier: "https://app.acme.example.com", BountyEligible: true, MaxSeverity: "medium"},
	}
	for i, w := range want {
		g := entries[i]
		if i == 0 && (g.CreatedAt == nil || !g.CreatedAt.Equal(*w.CreatedAt)) {
			t.Errorf("entry 0 added %v", g.CreatedAt)
		}
		if i == 1 && g.CreatedAt == nil {
			t.Error("entry 1 has no date")
		}
		g.CreatedAt, w.CreatedAt = nil, nil
		if g != w {
			t.Errorf("entry %d = %+v\nwant %+v", i, g, w)
		}
	}
	rows := []platform.RewardRow{
		{Scope: "Smart Contract", High: platform.RewardRange{Max: 10000}, Critical: platform.RewardRange{Min: 50000, Max: 500000}},
		{Scope: "Websites and Applications", Medium: platform.RewardRange{Max: 5000}},
	}
	if len(d.Rewards) != len(rows) || d.Rewards[0] != rows[0] || d.Rewards[1] != rows[1] {
		t.Errorf("rewards = %+v", d.Rewards)
	}
	if d.Requirements == nil || !d.Requirements.IDVerified {
		t.Errorf("requirements = %+v", d.Requirements)
	}

	g, gd, err := c.FetchScopeDetail(ctx, platform.Program{Handle: "globex-boost"})
	if err != nil || len(g) != 2 || g[0].AssetType != scope.AssetSourceCode || g[1].AssetType != scope.AssetOther ||
		g[0].MaxSeverity != "low" || gd.Rewards != nil {
		t.Errorf("globex scope = %+v, %+v, %v", g, gd.Rewards, err)
	}
	// Hidden assets aren't an empty scope.
	if _, err := c.FetchScope(ctx, platform.Program{Handle: "initech"}); !errors.Is(err, platform.ErrScopeUnavailable) {
		t.Errorf("initech scope: %v", err)
	}
	if _, err := c.FetchScope(ctx, platform.Program{Handle: "nope"}); err == nil || errors.Is(err, platform.ErrScopeUnavailable) {
		t.Errorf("a program the document lacks: %v", err)
	}
	if requests, _ := c.Stats(); requests != 1 || f.sent.Load() != 1 {
		t.Errorf("requests = %d, documents = %d: scope should cost none", requests, f.sent.Load())
	}
}

// The policy carries what's in scope and what isn't, in sections, and
// none for placeholders.
func TestPolicy(t *testing.T) {
	t.Parallel()
	_, c := serve(t, string(fixture(t)))
	l, err := c.ListPrograms(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	policy := l.Programs[0].Policy
	want := []string{
		"## Overview\n\nAcme Finance is a made-up lending protocol.",
		"## Impacts in scope\n\n### Smart Contract\n\n**Critical**\n\n- Direct theft of any user funds\n\n**High**\n\n- Temporary freezing of funds",
		"### Websites and Applications\n\n**Medium**\n\n- Changing details of other users",
		"## Assets in scope\n\nOnly the contracts listed are in scope.",
		"## Out of scope\n\n- Issues in the test suite",
		"### All programs\n\n- Impacts needing leaked keys",
		"### Smart Contract\n\n- Incorrect data from third party oracles",
		"### Websites and Applications\n\n- Self-XSS",
		"## Prohibited activities\n\n- Test only on a local fork.\n\n- Any testing on mainnet",
		"## Feasibility limitations\n\nAttacks must be feasible.",
		"## Known issues\n\n- Rounding in the fee calculation https://docs.acme.example.com/known (impact: Theft of unclaimed yield)",
		"## Audits\n\n- Initech Audits, 2026-05-20, https://audits.example.net/acme.pdf",
		"## Proof of concept\n\nA proof of concept is required for:\n\n- smart_contract - critical\n- smart_contract - high",
		"## Rewards\n\nRewards are paid by **severity**.\n\n- Paid in USDC.\n- KYC (an identity check) is required before a payout.\n- Immunefi's 10% economic rule applies.",
		"## Eligibility\n\n- no_employee\n- no_auditor",
	}
	at := 0
	for _, w := range want {
		i := strings.Index(policy[at:], w)
		if i < 0 {
			t.Fatalf("policy lacks, or has out of order:\n%s\n\nin:\n%s", w, policy)
		}
		at += i + len(w)
	}
	for _, no := range []string{"_blank_", "### Blockchain/DLT", "2026-06-01"} {
		if strings.Contains(policy, no) {
			t.Errorf("policy has %q", no)
		}
	}
	globex := l.Programs[1].Policy
	if !strings.Contains(globex, "## Competition\n\nEnds 30 September 2026 23:00 UTC.") || strings.Contains(globex, "tbd") ||
		!strings.Contains(globex, "### Blockchain/DLT\n\n**Low**") ||
		// Standard exclusions alone still come under their heading.
		!strings.Contains(globex, "## Out of scope\n\n### Blockchain/DLT\n\n- Attacks needing over half the stake") {
		t.Errorf("globex policy:\n%s", globex)
	}
	if got := l.Programs[2].Policy; got != "## Overview\n\nInvited researchers only.\n\n## Rewards\n\n- Invite only." {
		t.Errorf("initech policy:\n%s", got)
	}
}

// Nothing is listed, and so nothing removed, from a document that failed
// or isn't one; a program without a usable slug leaves it incomplete.
func TestListingFailures(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tt := range []struct {
		name, body string
		status     int
	}{
		{"server error", "", http.StatusBadGateway},
		{"rate limited", "", http.StatusTooManyRequests},
		{"forbidden", "", http.StatusForbidden},
		{"not JSON", "<html>", http.StatusOK},
		{"not a list", `{"programs": []}`, http.StatusOK},
		{"empty", `[]`, http.StatusOK},
	} {
		f, c := serve(t, tt.body)
		f.status.Store(int64(tt.status))
		if l, err := c.ListPrograms(ctx); err == nil || l.Complete || len(l.Programs) != 0 {
			t.Errorf("%s: listing = %+v, %v", tt.name, l, err)
		}
	}
	_, c := serve(t, `[{"slug": "acme", "project": "Acme"}, {"slug": "a b", "project": "B"}, {"slug": "acme", "project": "Twice"}, {"slug": "hooli", "project": " "}]`)
	l, err := c.ListPrograms(ctx)
	if err == nil || l.Complete || len(l.Programs) != 1 || !strings.Contains(err.Error(), "programs 2, 3, 4 of 4") {
		t.Errorf("listing = %+v, %v", l, err)
	}
	_, c = serve(t, "[]")
	c.http = httpclient.New(httpclient.Options{RatePerSecond: 100, MaxAttempts: 1})
	c.url = "http://127.0.0.1:1/bounties.json"
	if _, err := c.ListPrograms(ctx); err == nil {
		t.Error("an unreachable server lists programs")
	}
	if _, err := New(Options{}); err == nil {
		t.Error("a client without an HTTP client")
	}
}

// A document the server says hasn't changed isn't sent again, and still
// lists; a failure after it keeps nothing stale.
func TestUnchangedDocument(t *testing.T) {
	t.Parallel()
	f, c := serve(t, string(fixture(t)))
	f.tagged.Store(true)
	ctx := context.Background()
	for i := range 3 {
		if l, err := c.ListPrograms(ctx); err != nil || !l.Complete || len(l.Programs) != 3 {
			t.Fatalf("poll %d: %+v, %v", i+1, l, err)
		}
	}
	if requests, _ := c.Stats(); requests != 3 || f.sent.Load() != 1 {
		t.Errorf("requests = %d, documents sent = %d", requests, f.sent.Load())
	}
	f.status.Store(http.StatusBadGateway)
	if _, err := c.ListPrograms(ctx); err == nil {
		t.Error("a 502 lists programs")
	}
}

var _ platform.ScopeDetailFetcher = (*Client)(nil)
