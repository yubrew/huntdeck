package immunefi

import (
	"fmt"
	"slices"
	"strings"
)

// blank reports whether a text of the document says nothing: empty, or
// one of the placeholders programs leave in it.
func blank(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "_blank_", "tbd", "to be determined", "n/a", "-":
		return true
	}
	return false
}

// policy is the program's rules as one Markdown text, in the order
// Immunefi's pages give them: what it is, the impacts and assets in
// scope, what's out of scope and prohibited, then known issues, audits
// and how it pays. A change to any part is a change to the policy.
func (p docProgram) policy() string {
	var b strings.Builder
	section := func(level int, title, body string) {
		if blank(body) {
			return
		}
		fmt.Fprintf(&b, "%s %s\n\n%s\n\n", strings.Repeat("#", level), title, strings.TrimSpace(body))
	}

	section(2, "Overview", p.Overview)
	if p.EndDate != nil {
		section(2, "Competition", "Ends "+p.EndDate.UTC().Format("2 January 2006 15:04 UTC")+".")
	}

	section(2, "Impacts in scope", p.impactsText())
	section(2, "Assets in scope", p.AssetsBody)

	// The program's own exclusions, then Immunefi's standard ones. The
	// heading stands when only the standard ones are given.
	own := joinTexts(p.CustomOutOfScope, p.OutOfScopeRules)
	if own == "" && !blank(joinTexts(p.DefaultGeneral, p.DefaultContract, p.DefaultBlockchain, p.DefaultWeb)) {
		b.WriteString("## Out of scope\n\n")
	}
	section(2, "Out of scope", own)
	section(3, "All programs", p.DefaultGeneral)
	section(3, typeLabel(typeSmartContract), p.DefaultContract)
	section(3, typeLabel(typeBlockchain), p.DefaultBlockchain)
	section(3, typeLabel(typeWeb), p.DefaultWeb)
	section(2, "Prohibited activities", joinTexts(bullets(p.CustomProhibited), p.DefaultProhibited))
	section(2, "Feasibility limitations", p.Feasibility)

	section(2, "Known issues", p.knownIssuesText())
	section(2, "Audits", p.auditsText())
	section(2, "Proof of concept", p.pocText())
	section(2, "Rewards", p.rewardsText())
	section(2, "Eligibility", bullets(p.Eligibility))
	return strings.TrimSpace(b.String())
}

// joinTexts joins the texts that say something, a blank line between.
func joinTexts(texts ...string) string {
	var out []string
	for _, t := range texts {
		if !blank(t) {
			out = append(out, strings.TrimSpace(t))
		}
	}
	return strings.Join(out, "\n\n")
}

// bullets is a Markdown list of the items.
func bullets(items []string) string {
	var b strings.Builder
	for _, it := range items {
		if it = oneLine(it); it != "" {
			b.WriteString("- " + it + "\n")
		}
	}
	return b.String()
}

// oneLine is s on one line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// impactsText lists the impacts in scope by asset type, most severe
// first, under what the program says of them.
func (p docProgram) impactsText() string {
	var b strings.Builder
	if !blank(p.Prioritized) {
		b.WriteString(strings.TrimSpace(p.Prioritized) + "\n\n")
	}
	var types []string
	for _, im := range p.Impacts {
		types = append(types, im.Type)
	}
	for _, t := range byType(types) {
		fmt.Fprintf(&b, "### %s\n\n", typeLabel(t))
		for _, sev := range slices.Backward(severities) {
			var titles []string
			for _, im := range p.Impacts {
				if im.Type == t && im.Severity == sev {
					titles = append(titles, im.Title)
				}
			}
			if list := bullets(titles); list != "" {
				fmt.Fprintf(&b, "**%s**\n\n%s\n", strings.ToUpper(sev[:1])+sev[1:], list)
			}
		}
	}
	if !blank(p.ImpactsBody) {
		b.WriteString(strings.TrimSpace(p.ImpactsBody) + "\n")
	}
	return b.String()
}

// knownIssuesText lists the issues the program already knows of, which
// it won't pay for again.
func (p docProgram) knownIssuesText() string {
	var b strings.Builder
	for _, k := range p.KnownIssues {
		line := oneLine(k.Description)
		if link := strings.TrimSpace(k.Link); link != "" {
			line = strings.TrimSpace(line + " " + link)
		}
		if line == "" {
			continue
		}
		if im := oneLine(k.Impact); im != "" {
			line += " (impact: " + im + ")"
		}
		b.WriteString("- " + line + "\n")
	}
	return b.String()
}

// auditsText lists the program's past audits.
func (p docProgram) auditsText() string {
	var b strings.Builder
	for _, a := range p.Audits {
		parts := []string{oneLine(a.Auditor)}
		// The day is enough, and an audit's date never needs its time.
		if day, _, _ := strings.Cut(strings.TrimSpace(a.Date), "T"); day != "" {
			parts = append(parts, day)
		}
		parts = append(parts, strings.TrimSpace(a.URL))
		parts = slices.DeleteFunc(parts, func(s string) bool { return s == "" })
		if len(parts) > 0 {
			b.WriteString("- " + strings.Join(parts, ", ") + "\n")
		}
	}
	return b.String()
}

// pocText says which reports need a proof of concept.
func (p docProgram) pocText() string {
	if list := bullets(p.PoC); list != "" {
		return "A proof of concept is required for:\n\n" + list
	}
	return ""
}

// rewardsText is what the program says of its rewards, and how it pays.
func (p docProgram) rewardsText() string {
	var facts []string
	if t := oneLine(p.RewardsToken); t != "" {
		facts = append(facts, "Paid in "+t+".")
	}
	if p.KYC {
		facts = append(facts, "KYC (an identity check) is required before a payout.")
	}
	if p.TenPercent != nil && *p.TenPercent {
		facts = append(facts, "Immunefi's 10% economic rule applies.")
	}
	if p.InviteOnly {
		facts = append(facts, "Invite only.")
	}
	return joinTexts(p.RewardsBody, bullets(facts))
}
