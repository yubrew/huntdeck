#!/usr/bin/env python3
"""Print one Immunefi program as JSON, with nothing dropped.

usage: immunefi.py SLUG [--raw]

Reads the local store that capture.py fills, and makes no request. Prints
the program in the website's order: facts, overview, the full reward
table and reward text, assets with contract address and chain, impacts,
what's out of scope and prohibited, known issues and audits, and for a
competition its dates, pools, texts and leaderboard. Every text
is whole, as Immunefi has it. --raw prints the program's entry exactly as
the document has it.
"""
import sys
sys.dont_write_bytecode = True
import json, re
from urllib.parse import urlparse

import store

TYPES = {"smart_contract": "Smart Contract", "blockchain_dlt": "Blockchain/DLT",
         "websites_and_applications": "Websites and Applications"}
# Explorer host -> chain. An explorer missing here is reported by its host.
CHAINS = {"etherscan.io": "ethereum", "optimistic.etherscan.io": "optimism", "arbiscan.io": "arbitrum",
          "polygonscan.com": "polygon", "basescan.org": "base", "bscscan.com": "bsc", "snowtrace.io": "avalanche",
          "snowscan.xyz": "avalanche", "gnosisscan.io": "gnosis", "explorer.zksync.io": "zksync",
          "scrollscan.com": "scroll", "lineascan.build": "linea", "sonicscan.org": "sonic", "celoscan.io": "celo",
          "ftmscan.com": "fantom", "berascan.com": "berachain", "sepolia.etherscan.io": "ethereum-sepolia"}
ADDRESS = re.compile(r"/(?:address|token)/(0x[0-9a-fA-F]{40})(?:[/#?]|$)")


def asset(a):
    out = {"type": TYPES.get(a["type"], a["type"]), "url": a["url"].strip(), "name": a.get("description") or "",
           "added": (a.get("addedAt") or "")[:10], "primacy_of_impact": bool(a.get("isPrimacyOfImpact"))}
    u = urlparse(out["url"])
    host = (u.hostname or "").removeprefix("www.")
    if m := ADDRESS.search(u.path):
        out["contract"] = {"chain": CHAINS.get(host, host), "address": m[1]}
    elif host in ("github.com", "gitlab.com") and (parts := [x for x in u.path.split("/") if x]):
        # A link to an organisation alone names no repository.
        out["repo"] = {"owner": parts[0], "name": parts[1] if len(parts) > 1 else None}
        if len(parts) > 3 and parts[2] in ("blob", "tree"):
            out["repo"] |= {"ref": parts[3], "path": "/".join(parts[4:]), "pinned": bool(re.fullmatch(r"[0-9a-f]{40}", parts[3]))}
    return out


def reward(r):
    # A row is a range (min to max), a flat amount (fixed) or "up to" max. A
    # row with no primacy of its own follows the rules, as the website shows.
    return {"asset_type": TYPES.get(r["assetType"], r["assetType"]), "severity": r.get("severity") or r.get("level"),
            "model": r.get("rewardModel"), "min": r.get("minReward"), "max": r.get("maxReward"),
            "fixed": r.get("fixedReward"), "percent_of_funds_affected": r.get("rewardCalculationPercentage") or None,
            "primacy": "impact" if r.get("primacy") == "primacy_of_impact" else "rules", "payout": r.get("payout")}


def text(p, name):
    """A text of the document, whole; None when it says nothing."""
    v = p.get(name)
    return v if isinstance(v, str) and not store.blank(v) else None


def program(p, snap, man):
    kind = "audit-competition" if {"Boost", "Attackathon"} & set(p["features"]) else "bug-bounty"
    # A competition, or an older time-limited program: it has an end, a
    # pool or a leaderboard. The leaderboard's rows are as Immunefi has them.
    timed = kind != "bug-bounty" or p.get("endDate") or p.get("rewardsPool") or p.get("boostedLeaderboard")
    competition = {
        "ends": p.get("endDate"), "evaluation_ends": p.get("evaluationEndDate"),
        "pool": p.get("rewardsPool") or None, "primary_pool": p.get("primaryPool") or None,
        "all_stars_pool": p.get("allStarsPool") or None, "podium_pool": p.get("podiumPool") or None,
        "intro": {"starting_in": text(p, "boostedIntroStartingIn"), "live": text(p, "boostedIntroLive"),
                  "evaluating": text(p, "boostedIntroEvaluating"), "finished": text(p, "boostedIntroFinished")},
        "summary_report": text(p, "boostedSummaryReport"), "leaderboard": p.get("boostedLeaderboard") or [],
    } if timed else None
    return {
        "name": p["project"], "slug": p["slug"], "kind": kind, "url": f"https://immunefi.com/{kind}/{p['slug']}/",
        "fetched": store.last_run(), "unchanged_since": man["fetched_at"],
        "max_bounty": p.get("maxBounty"), "pool": p.get("rewardsPool") or None, "paid_in": p.get("rewardsToken"),
        "kyc": p.get("kyc"), "invite_only": p.get("inviteOnly"), "paused": p.get("isPaused"),
        "launched": (p.get("launchDate") or "")[:10], "updated": (p.get("updatedDate") or "")[:10],
        "ends": (p.get("endDate") or "")[:10] or None, "competition": competition,
        "tags": {"ecosystem": p.get("ecosystem"), "project": p.get("projectType"), "product": p.get("productType"),
                 "language": p.get("language")},
        "website": p.get("websiteUrl"), "codebase": p.get("githubUrl"),
        "responsible_publication": p.get("responsiblePublicationCategory"),
        "ten_percent_economic_rule": p.get("tenPercentEconomicRule"),
        "poc_required": p.get("pocPerTypeAndSeverity"), "eligibility": p.get("eligibilityCriteria"),
        "overview": text(p, "programOverview"),
        "rewards": [reward(r) for r in p.get("rewards") or []],
        "rewards_text": text(p, "rewardsBody"),
        "assets_hidden": bool(p.get("hideAssetsInScope")),
        "assets": [asset(a) for a in p.get("assets") or [] if a.get("url", "").strip()],
        "assets_text": text(p, "assetsBodyV2"),
        "impacts": [{"asset_type": TYPES.get(i["type"], i["type"]), "severity": i["severity"], "title": " ".join(i["title"].split())}
                    for i in p.get("impacts") or []],
        "impacts_text": text(p, "impactsBody"), "prioritized_vulnerabilities": text(p, "prioritizedVulnerabilities"),
        "out_of_scope": {"program_rules": text(p, "outOfScopeAndRules"), "program": text(p, "customOutOfScopeInformation"),
                         "all_programs": text(p, "defaultOutOfScopeGeneral"),
                         "smart_contract": text(p, "defaultOutOfScopeSmartContract"),
                         "blockchain": text(p, "defaultOutOfScopeBlockchain"),
                         "web": text(p, "defaultOutOfScopeWebAndApplications")},
        "prohibited": {"program": p.get("customProhibitedActivities"), "all_programs": text(p, "defaultProhibitedActivities")},
        "feasibility_limitations": text(p, "defaultFeasibilityLimitations"),
        "known_issues": [{"category": TYPES.get(k.get("relatedImpactInScope"), k.get("relatedImpactInScope")),
                          "updated": (k.get("lastUpdatedAt") or "")[:10], "link": k.get("link"), "text": k.get("description")}
                         for k in p.get("knownIssues") or []],
        "audits": [{"auditor": a.get("auditor"), "date": (a.get("date") or "")[:10], "url": a.get("url")} for a in p.get("audits") or []],
    }


def main(argv):
    args = [a for a in argv if not a.startswith("--")]
    if len(args) != 1:
        sys.exit(__doc__)
    snap = store.snapshot()
    if snap is None:
        sys.exit("the store is empty: run capture.py first")
    if args[0] not in snap["programs"]:
        near = [s for s in snap["programs"] if args[0].lower() in s.lower()]
        sys.exit(f"no program {args[0]!r}; similar: {', '.join(near[:10]) or 'none'}")
    man = store.program(snap, args[0])
    entry = store.rebuild(man)
    json.dump(entry if "--raw" in argv else program(entry, snap, man), sys.stdout, indent=2, ensure_ascii=False)
    print()


if __name__ == "__main__":
    main(sys.argv[1:])
