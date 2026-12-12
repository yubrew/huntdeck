// Package immunefi reads Immunefi's bug bounty programs and audit
// competitions from the one public document its website publishes
// (immunefi.com/public-api/bounties.json): every program with its assets,
// impacts in scope, bounty table and rules. It needs no account.
//
// Immunefi's terms of use ask for its consent before automated access, so
// it's off until the user says they have it (IMF_ENABLED).
//
// Request budget: one GET per poll, full or quick, and none per program:
// scope comes from the document that poll read. A document that hasn't
// changed since the last poll isn't sent again (If-None-Match), where the
// server gives it a tag.
//
// Like other platform packages it never touches the database.
package immunefi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yubrew/huntdeck/internal/httpclient"
	"github.com/yubrew/huntdeck/internal/platform"
	"github.com/yubrew/huntdeck/internal/scope"
)

// Name is the platform's stored name.
const Name = "immunefi"

// DefaultURL is the document every poll reads.
const DefaultURL = "https://immunefi.com/public-api/bounties.json"

// site is where program pages live.
const site = "https://immunefi.com"

// MaxBytes bounds the document (it was 6.5 MB in December 2026).
const MaxBytes = 64 << 20

// Asset types as the document names them.
const (
	typeSmartContract = "smart_contract"
	typeBlockchain    = "blockchain_dlt"
	typeWeb           = "websites_and_applications"
)

// Options configure a Client.
type Options struct {
	HTTP *httpclient.Client
	URL  string           // the document's address; DefaultURL when empty
	Now  func() time.Time // the clock, for competitions that have ended; time.Now when nil
}

// Client reads Immunefi's document.
type Client struct {
	http *httpclient.Client
	url  string
	now  func() time.Time

	mu      sync.Mutex
	etag    string // the last document's, with its body
	body    []byte
	details map[string]detail // by handle, from the last listing
}

// detail is what the listing read of one program besides the listing's
// own fields.
type detail struct {
	entries []platform.ScopeEntry
	hidden  bool // the program doesn't publish its assets
	scope   platform.ScopeDetail
}

// New returns a Client.
func New(o Options) (*Client, error) {
	if o.HTTP == nil {
		return nil, errors.New("immunefi: an HTTP client is needed")
	}
	c := &Client{http: o.HTTP, url: o.URL, now: o.Now}
	if c.url == "" {
		c.url = DefaultURL
	}
	if c.now == nil {
		c.now = time.Now
	}
	return c, nil
}

// Name implements platform.Platform.
func (c *Client) Name() string { return Name }

// Stats implements platform.Platform.
func (c *Client) Stats() (requests, rateLimited int64) { return c.http.Stats() }

// ListPrograms implements platform.Platform: it reads the document, and
// keeps each program's scope and rules for FetchScopeDetail. A program
// the document gives no usable handle for leaves the listing incomplete.
func (c *Client) ListPrograms(ctx context.Context) (platform.Listing, error) {
	raw, err := c.read(ctx)
	if err != nil {
		return platform.Listing{}, err
	}
	var doc []docProgram
	if err := json.Unmarshal(raw, &doc); err != nil {
		return platform.Listing{}, fmt.Errorf("immunefi: the document isn't the list of programs expected: %w", err)
	}
	if len(doc) == 0 {
		// An empty list would read as every program removed.
		return platform.Listing{}, errors.New("immunefi: the document lists no programs")
	}
	now := c.now()
	l := platform.Listing{Complete: true}
	details := make(map[string]detail, len(doc))
	var bad []string
	for i, p := range doc {
		if _, dup := details[p.Slug]; dup || !slugPattern.MatchString(p.Slug) || strings.TrimSpace(p.Project) == "" {
			bad = append(bad, fmt.Sprintf("%d", i+1))
			continue
		}
		prog, d := p.platform(now)
		l.Programs = append(l.Programs, prog)
		details[p.Slug] = d
	}
	c.mu.Lock()
	c.details = details
	c.mu.Unlock()
	if len(bad) > 0 {
		l.Complete = false
		return l, fmt.Errorf("immunefi: programs %s of %d have no usable slug or name", strings.Join(bad, ", "), len(doc))
	}
	return l, nil
}

// FetchScope implements platform.Platform, from the document the listing
// read.
func (c *Client) FetchScope(ctx context.Context, p platform.Program) ([]platform.ScopeEntry, error) {
	entries, _, err := c.FetchScopeDetail(ctx, p)
	return entries, err
}

// FetchScopeDetail implements platform.ScopeDetailFetcher: the program's
// assets with its bounty table and requirements. A program that hides its
// assets has no scope to show (platform.ErrScopeUnavailable).
func (c *Client) FetchScopeDetail(_ context.Context, p platform.Program) ([]platform.ScopeEntry, platform.ScopeDetail, error) {
	c.mu.Lock()
	d, ok := c.details[p.Handle]
	c.mu.Unlock()
	switch {
	case !ok:
		return nil, platform.ScopeDetail{}, fmt.Errorf("immunefi: no program %q in the document", p.Handle)
	case d.hidden:
		return nil, platform.ScopeDetail{}, fmt.Errorf("immunefi: %s hides its assets: %w", p.Handle, platform.ErrScopeUnavailable)
	}
	return d.entries, d.scope, nil
}

// read is the document's bytes: fetched, or the last ones when the server
// says they haven't changed.
func (c *Client) read(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return nil, fmt.Errorf("immunefi: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	c.mu.Lock()
	etag, last := c.etag, c.body
	c.mu.Unlock()
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	res, err := c.http.Do(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("immunefi: fetch the programs: %w", err)
	}
	switch {
	case res.StatusCode == http.StatusNotModified && etag != "":
		return last, nil
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("immunefi: fetch the programs: HTTP %d", res.StatusCode)
	}
	c.mu.Lock()
	c.etag, c.body = res.Header.Get("ETag"), nil
	if c.etag != "" {
		c.body = res.Body
	}
	c.mu.Unlock()
	return res.Body, nil
}

var slugPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// docProgram is one program of the document: the fields HuntDeck reads.
type docProgram struct {
	Slug    string `json:"slug"`
	Project string `json:"project"`

	MaxBounty   float64    `json:"maxBounty"`
	LaunchDate  *time.Time `json:"launchDate"`
	EndDate     *time.Time `json:"endDate"` // competitions
	EvalEndDate *time.Time `json:"evaluationEndDate"`
	IsPaused    bool       `json:"isPaused"`
	InviteOnly  bool       `json:"inviteOnly"`
	KYC         bool       `json:"kyc"`
	HideAssets  *bool      `json:"hideAssetsInScope"`

	ProgramType []string `json:"programType"`
	ProductType []string `json:"productType"`
	Ecosystem   []string `json:"ecosystem"`
	Language    []string `json:"language"`
	Features    []string `json:"features"`

	Overview     string `json:"programOverview"`
	Prioritized  string `json:"prioritizedVulnerabilities"`
	ImpactsBody  string `json:"impactsBody"`
	AssetsBody   string `json:"assetsBodyV2"`
	RewardsBody  string `json:"rewardsBody"`
	RewardsToken string `json:"rewardsToken"`
	TenPercent   *bool  `json:"tenPercentEconomicRule"`

	CustomOutOfScope  string   `json:"customOutOfScopeInformation"`
	OutOfScopeRules   string   `json:"outOfScopeAndRules"`
	CustomProhibited  []string `json:"customProhibitedActivities"`
	DefaultGeneral    string   `json:"defaultOutOfScopeGeneral"`
	DefaultContract   string   `json:"defaultOutOfScopeSmartContract"`
	DefaultBlockchain string   `json:"defaultOutOfScopeBlockchain"`
	DefaultWeb        string   `json:"defaultOutOfScopeWebAndApplications"`
	DefaultProhibited string   `json:"defaultProhibitedActivities"`
	Feasibility       string   `json:"defaultFeasibilityLimitations"`
	Eligibility       []string `json:"eligibilityCriteria"`
	PoC               []string `json:"pocPerTypeAndSeverity"`

	Assets      []docAsset      `json:"assets"`
	Impacts     []docImpact     `json:"impacts"`
	Rewards     []docReward     `json:"rewards"`
	KnownIssues []docKnownIssue `json:"knownIssues"`
	Audits      []docAudit      `json:"audits"`
}

type docAsset struct {
	ID          string     `json:"id"`
	URL         string     `json:"url"`
	Type        string     `json:"type"`
	Description string     `json:"description"`
	AddedAt     *time.Time `json:"addedAt"`
}

type docImpact struct {
	Type     string `json:"type"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
}

type docReward struct {
	AssetType string   `json:"assetType"`
	Severity  string   `json:"severity"`
	Min       *float64 `json:"minReward"`
	Max       *float64 `json:"maxReward"`
}

type docKnownIssue struct {
	Description string `json:"description"`
	Link        string `json:"link"`
	Impact      string `json:"relatedImpactInScope"`
}

type docAudit struct {
	Auditor string `json:"auditor"`
	Date    string `json:"date"`
	URL     string `json:"url"`
}

// competition reports whether the program is an audit competition: time
// boxed, with a prize pool, on pages of its own.
func (p docProgram) competition() bool {
	return slices.Contains(p.Features, "Boost") || slices.Contains(p.Features, "Attackathon")
}

// platform is the program, and its scope and rules, as the sync engine
// takes them.
func (p docProgram) platform(now time.Time) (platform.Program, detail) {
	section := "bug-bounty"
	if p.competition() {
		section = "audit-competition"
	}
	prog := platform.Program{
		Handle: p.Slug, PlatformID: p.Slug, Name: strings.Join(strings.Fields(p.Project), " "),
		URL:   site + "/" + section + "/" + p.Slug + "/",
		State: platform.StateOpen, StartedAt: p.LaunchDate,
		// Scope costs no request, so every poll, quick or full, compares it:
		// the document's updatedDate misses some changes (an asset added
		// after it, in December 2026).
		ScopeChangedAt: &now,
		Policy:         p.policy(),
		// Paid on Immunefi means identity checked first (KYC); an
		// invite-only program takes reports from invited researchers.
		Requirements: &platform.Requirements{IDVerified: p.KYC, Application: p.InviteOnly},
		Raw:          p.raw(),
	}
	switch {
	case p.EndDate != nil && !p.EndDate.After(now):
		prog.State = platform.StateClosed
	case p.IsPaused:
		prog.State = platform.StatePaused
	}
	if p.MaxBounty > 0 {
		prog.OffersBounty, prog.Currency = true, "USD"
		prog.BountyMax = &p.MaxBounty
	}

	worst := map[string]string{} // the highest severity an impact gives each asset type
	for _, im := range p.Impacts {
		if severityRank(im.Severity) > severityRank(worst[im.Type]) {
			worst[im.Type] = im.Severity
		}
	}
	d := detail{hidden: p.HideAssets != nil && *p.HideAssets, entries: make([]platform.ScopeEntry, 0, len(p.Assets))}
	for _, a := range p.Assets {
		ident := strings.TrimSpace(a.URL)
		if ident == "" {
			continue
		}
		d.entries = append(d.entries, platform.ScopeEntry{
			PlatformID: a.ID, InScope: true, AssetType: assetType(a.Type, ident), PlatformAssetType: a.Type,
			Identifier: ident, BountyEligible: prog.OffersBounty, MaxSeverity: worst[a.Type],
			Instruction: strings.TrimSpace(a.Description), CreatedAt: a.AddedAt,
		})
	}
	d.scope = platform.ScopeDetail{Rewards: p.rewards(), Requirements: prog.Requirements}
	return prog, d
}

// assetType maps the document's asset type onto HuntDeck's: a contract
// stays one whether it's given as an address or as its source; a chain's
// own code is source code; a web asset is typed by its address.
func assetType(docType, ident string) string {
	switch docType {
	case typeSmartContract:
		return scope.AssetSmartContract
	case typeBlockchain:
		if strings.Contains(ident, "github.com/") || strings.Contains(ident, "gitlab.com/") {
			return scope.AssetSourceCode
		}
		return scope.AssetOther
	case typeWeb:
		return scope.WebType(ident)
	}
	return scope.AssetOther
}

var severities = []string{platform.SeverityLow, platform.SeverityMedium, platform.SeverityHigh, platform.SeverityCritical}

// severityRank orders severities; 0 for anything else.
func severityRank(s string) int { return slices.Index(severities, s) + 1 }

// typeLabel names an asset type as Immunefi's pages do.
func typeLabel(t string) string {
	switch t {
	case typeSmartContract:
		return "Smart Contract"
	case typeBlockchain:
		return "Blockchain/DLT"
	case typeWeb:
		return "Websites and Applications"
	}
	return t
}

// typeOrder is the order asset types are listed in.
var typeOrder = []string{typeSmartContract, typeBlockchain, typeWeb}

// byType orders asset types as typeOrder does, then any others by name.
func byType(types []string) []string {
	slices.SortFunc(types, func(a, b string) int {
		ia, ib := slices.Index(typeOrder, a), slices.Index(typeOrder, b)
		if ia < 0 {
			ia = len(typeOrder)
		}
		if ib < 0 {
			ib = len(typeOrder)
		}
		if ia != ib {
			return ia - ib
		}
		return strings.Compare(a, b)
	})
	return slices.Compact(types)
}

// rewards is the bounty table: a row per asset type, each severity's
// range the widest its rows give. Rows without a severity or an amount
// (rewards described in words) are left to the policy text. Nil when no
// row has an amount.
func (p docProgram) rewards() []platform.RewardRow {
	rows := map[string]*platform.RewardRow{}
	var types []string
	for _, r := range p.Rewards {
		lo, hi := 0.0, 0.0
		if r.Min != nil {
			lo = *r.Min
		}
		if r.Max != nil {
			hi = *r.Max
		}
		if hi == 0 {
			lo, hi = 0, lo // a single amount
		}
		if severityRank(r.Severity) == 0 || hi <= 0 {
			continue
		}
		row := rows[r.AssetType]
		if row == nil {
			row = &platform.RewardRow{Scope: typeLabel(r.AssetType)}
			rows[r.AssetType] = row
			types = append(types, r.AssetType)
		}
		var rng *platform.RewardRange
		switch r.Severity {
		case platform.SeverityLow:
			rng = &row.Low
		case platform.SeverityMedium:
			rng = &row.Medium
		case platform.SeverityHigh:
			rng = &row.High
		default:
			rng = &row.Critical
		}
		if rng.Max == 0 || (lo > 0 && (rng.Min == 0 || lo < rng.Min)) {
			rng.Min = lo
		}
		rng.Max = max(rng.Max, hi)
		if rng.Min >= rng.Max {
			rng.Min = 0
		}
	}
	if len(rows) == 0 {
		return nil
	}
	out := make([]platform.RewardRow, 0, len(rows))
	for _, t := range byType(types) {
		out = append(out, *rows[t])
	}
	return out
}

// raw is what the document says of the program that HuntDeck has no
// column for yet: what it is, where it runs and how it pays. Never its
// texts, which are in the policy.
func (p docProgram) raw() json.RawMessage {
	b, err := json.Marshal(struct {
		ProgramType []string   `json:"programType,omitempty"`
		ProductType []string   `json:"productType,omitempty"`
		Ecosystem   []string   `json:"ecosystem,omitempty"`
		Language    []string   `json:"language,omitempty"`
		Features    []string   `json:"features,omitempty"`
		KYC         bool       `json:"kyc"`
		InviteOnly  bool       `json:"inviteOnly"`
		Token       string     `json:"rewardsToken,omitempty"`
		EndDate     *time.Time `json:"endDate,omitempty"`
		EvalEndDate *time.Time `json:"evaluationEndDate,omitempty"`
	}{p.ProgramType, p.ProductType, p.Ecosystem, p.Language, p.Features, p.KYC, p.InviteOnly,
		strings.TrimSpace(p.RewardsToken), p.EndDate, p.EvalEndDate})
	if err != nil {
		return nil
	}
	return b
}
