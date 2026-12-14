#!/usr/bin/env python3
"""Check the local store, one step at a time.

usage: check.py

1. blobs      each blob's content has the hash its name says
2. rebuild    each program, rebuilt from its manifest and blobs, equals
              the entry stored whole, and equals the raw document's entry
              but for the volatile parts
3. coverage   each field of each program is in a section or a known fact
4. convert    immunefi.py's output has every row of every list, every
              text whole, and a competition's texts and leaderboard

Exits 1 when a step fails.
"""
import sys
sys.dont_write_bytecode = True
import json

import immunefi, store

TEXTS = {"overview": "programOverview", "rewards_text": "rewardsBody", "assets_text": "assetsBodyV2",
         "impacts_text": "impactsBody", "prioritized_vulnerabilities": "prioritizedVulnerabilities",
         "feasibility_limitations": "defaultFeasibilityLimitations"}
NESTED = {("out_of_scope", "program_rules"): "outOfScopeAndRules", ("out_of_scope", "program"): "customOutOfScopeInformation",
          ("out_of_scope", "all_programs"): "defaultOutOfScopeGeneral",
          ("out_of_scope", "smart_contract"): "defaultOutOfScopeSmartContract",
          ("out_of_scope", "blockchain"): "defaultOutOfScopeBlockchain",
          ("out_of_scope", "web"): "defaultOutOfScopeWebAndApplications",
          ("prohibited", "all_programs"): "defaultProhibitedActivities"}
LISTS = {"rewards": "rewards", "impacts": "impacts", "known_issues": "knownIssues", "audits": "audits"}


def convert(raw, snap, man):
    """What immunefi.py's output lacks of the raw entry."""
    try:
        out = immunefi.program(raw, snap, man)
    except Exception as err:  # any crash is a failure of this step
        return [f"crashed: {err!r}"]
    said = lambda name: raw[name] if isinstance(raw.get(name), str) and not store.blank(raw[name]) else None
    bad = [k for k, name in TEXTS.items() if out[k] != said(name)]
    bad += [".".join(k) for k, name in NESTED.items() if out[k[0]][k[1]] != said(name)]
    bad += [k for k, name in LISTS.items() if len(out[k]) != len(raw.get(name) or [])]
    comp, intro = out["competition"], {"starting_in": "boostedIntroStartingIn", "live": "boostedIntroLive",
                                       "evaluating": "boostedIntroEvaluating", "finished": "boostedIntroFinished"}
    if comp is None:
        bad += [name for name in (*intro.values(), "boostedSummaryReport", "boostedLeaderboard", "endDate") if said(name) or raw.get(name)]
    else:
        bad += [f"competition.intro.{k}" for k, name in intro.items() if comp["intro"][k] != said(name)]
        if comp["summary_report"] != said("boostedSummaryReport") or comp["leaderboard"] != (raw.get("boostedLeaderboard") or []):
            bad.append("competition")
    if len(out["assets"]) != sum(1 for a in raw.get("assets") or [] if a.get("url", "").strip()):
        bad.append("assets")
    return bad


def main():
    snap = store.snapshot()
    if snap is None:
        sys.exit("the store is empty: run capture.py first")
    fails = {"blobs": [], "rebuild": [], "coverage": [], "convert": []}
    blobs = list((store.ROOT / "blobs").iterdir())
    fails["blobs"] = [p.name for p in blobs if store.sha(p.read_bytes()) != p.name]

    document = {p["slug"]: p for p in store.raw_document(snap)}
    for slug in snap["programs"]:
        man = store.program(snap, slug)
        try:
            entry = store.rebuild(man)
        except (OSError, ValueError) as err:  # a blob lost or damaged
            fails["rebuild"].append(f"{slug}: {err!r}"[:160])
            continue
        if entry != json.loads(store.get(man["entry"])) or store.stable(entry) != store.stable(document.get(slug, {})):
            fails["rebuild"].append(slug)
        if man["unmapped"] or any(f["status"] == "missing" for fields in man["sections"].values() for f in fields):
            fails["coverage"].append(f"{slug}: {', '.join(man['unmapped']) or 'a section field is missing'}")
        if bad := convert(document.get(slug, entry), snap, man):
            fails["convert"].append(f"{slug}: {', '.join(bad)}")
    if set(document) != set(snap["programs"]):
        fails["rebuild"].append("the snapshot's programs are not the document's")

    print(f"snapshot {snap['fetched_at']}: {len(snap['programs'])} programs, {len(blobs)} blobs")
    for step, bad in fails.items():
        print(f"{step:9} {'ok' if not bad else f'FAILED ({len(bad)})'}")
        for line in bad[:20]:
            print(f"   {line}")
    sys.exit(1 if any(fails.values()) else 0)


if __name__ == "__main__":
    main()
