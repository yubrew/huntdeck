#!/usr/bin/env python3
"""Print one Immunefi program as JSON, with nothing dropped.

usage: immunefi.py SLUG [--raw] [--file DOCUMENT]

Reads Immunefi's public document (one request, cached for an hour in
~/.cache/immunefi/). Prints the program's facts, full reward table, assets
with contract address and chain, impacts, known issues and audits. --raw
prints the program's object exactly as the document has it.
"""
import json, os, re, sys, time, urllib.request
from urllib.parse import urlparse

URL = "https://immunefi.com/public-api/bounties.json"
CACHE = os.path.expanduser("~/.cache/immunefi/bounties.json")
TYPES = {"smart_contract": "Smart Contract", "blockchain_dlt": "Blockchain/DLT",
         "websites_and_applications": "Websites and Applications"}
# Explorer host -> chain. An explorer missing here is reported by its host.
CHAINS = {"etherscan.io": "ethereum", "optimistic.etherscan.io": "optimism", "arbiscan.io": "arbitrum",
          "polygonscan.com": "polygon", "basescan.org": "base", "bscscan.com": "bsc", "snowtrace.io": "avalanche",
          "snowscan.xyz": "avalanche", "gnosisscan.io": "gnosis", "explorer.zksync.io": "zksync",
          "scrollscan.com": "scroll", "lineascan.build": "linea", "sonicscan.org": "sonic", "celoscan.io": "celo",
          "ftmscan.com": "fantom", "berascan.com": "berachain", "sepolia.etherscan.io": "ethereum-sepolia"}
ADDRESS = re.compile(r"/(?:address|token)/(0x[0-9a-fA-F]{40})(?:[/#?]|$)")


def document(path):
    if path:
        return json.load(open(path))
    if not os.path.exists(CACHE) or time.time() - os.path.getmtime(CACHE) > 3600:
        os.makedirs(os.path.dirname(CACHE), exist_ok=True)
        req = urllib.request.Request(URL, headers={"Accept": "application/json", "User-Agent": "immunefi-skill"})
        with urllib.request.urlopen(req, timeout=120) as res, open(CACHE, "wb") as out:
            out.write(res.read())
    return json.load(open(CACHE))


def asset(a):
    out = {"type": TYPES.get(a["type"], a["type"]), "url": a["url"].strip(), "name": a.get("description") or "",
           "added": (a.get("addedAt") or "")[:10], "primacy_of_impact": bool(a.get("isPrimacyOfImpact"))}
    u = urlparse(out["url"])
    host = (u.hostname or "").removeprefix("www.")
    if m := ADDRESS.search(u.path):
        out["contract"] = {"chain": CHAINS.get(host, host), "address": m[1]}
    elif host in ("github.com", "gitlab.com") and u.path.count("/") >= 2:
        parts = u.path.strip("/").split("/")
        out["repo"] = {"owner": parts[0], "name": parts[1]}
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


def program(p):
    kind = "audit-competition" if {"Boost", "Attackathon"} & set(p["features"]) else "bug-bounty"
    return {
        "name": p["project"], "slug": p["slug"], "url": f"https://immunefi.com/{kind}/{p['slug']}/",
        "max_bounty": p.get("maxBounty"), "pool": p.get("rewardsPool") or None, "paid_in": p.get("rewardsToken"),
        "kyc": p.get("kyc"), "invite_only": p.get("inviteOnly"), "paused": p.get("isPaused"),
        "launched": (p.get("launchDate") or "")[:10], "updated": (p.get("updatedDate") or "")[:10],
        "ends": (p.get("endDate") or "")[:10] or None,
        "tags": {"ecosystem": p.get("ecosystem"), "project": p.get("projectType"), "product": p.get("productType"),
                 "language": p.get("language")},
        "website": p.get("websiteUrl"), "codebase": p.get("githubUrl"),
        "responsible_publication": p.get("responsiblePublicationCategory"),
        "poc_required": p.get("pocPerTypeAndSeverity"), "eligibility": p.get("eligibilityCriteria"),
        "rewards": [reward(r) for r in p.get("rewards") or []],
        "assets_hidden": bool(p.get("hideAssetsInScope")),
        "assets": [asset(a) for a in p.get("assets") or [] if a.get("url", "").strip()],
        "impacts": [{"asset_type": TYPES.get(i["type"], i["type"]), "severity": i["severity"], "title": " ".join(i["title"].split())}
                    for i in p.get("impacts") or []],
        "known_issues": [{"category": TYPES.get(k.get("relatedImpactInScope"), k.get("relatedImpactInScope")),
                          "updated": (k.get("lastUpdatedAt") or "")[:10], "link": k.get("link"), "text": k.get("description")}
                         for k in p.get("knownIssues") or []],
        "audits": [{"auditor": a.get("auditor"), "date": (a.get("date") or "")[:10], "url": a.get("url")} for a in p.get("audits") or []],
        "out_of_scope_program": p.get("customOutOfScopeInformation"), "prohibited_program": p.get("customProhibitedActivities"),
    }


def main(argv):
    args = [a for a in argv if not a.startswith("--")]
    path = argv[argv.index("--file") + 1] if "--file" in argv else None
    if path in args:
        args.remove(path)
    if len(args) != 1:
        sys.exit(__doc__)
    doc = document(path)
    match = [p for p in doc if p["slug"] == args[0]]
    if not match:
        near = [p["slug"] for p in doc if args[0].lower() in p["slug"].lower() or args[0].lower() in p["project"].lower()]
        sys.exit(f"no program {args[0]!r}; similar: {', '.join(near[:10]) or 'none'}")
    json.dump(match[0] if "--raw" in argv else program(match[0]), sys.stdout, indent=2, ensure_ascii=False)
    print()


if __name__ == "__main__":
    main(sys.argv[1:])
