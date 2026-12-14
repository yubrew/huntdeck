#!/usr/bin/env python3
"""Fetch Immunefi's document into the local store and say what changed.

usage: capture.py [--file DOCUMENT] [--at TIME]
       capture.py --last

One request per run, and none within an hour of the last one. --file
reads a saved copy instead; --at gives the time it was fetched
(2026-01-31T120000Z) when that wasn't now. --last prints the change
report of the latest snapshot again.

A run that finds nothing changed but update dates writes one line to the
run log and nothing else.
"""
import sys
sys.dont_write_bytecode = True
import calendar, difflib, gzip, json, time, urllib.request

import store

URL = "https://immunefi.com/public-api/bounties.json"
STAMP = "%Y-%m-%dT%H%M%SZ"
LABEL = ("assetType", "type", "severity", "auditor", "title", "description", "url", "link")


def fetch():
    log = store.ROOT / "runs.jsonl"
    runs = [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []
    if last := [r["at"] for r in runs if r.get("source") == "download"]:
        if time.time() - calendar.timegm(time.strptime(last[-1], STAMP)) < 3600:
            sys.exit(f"the document was fetched at {last[-1]}, under an hour ago")
    req = urllib.request.Request(URL, headers={"Accept": "application/json", "User-Agent": "immunefi-skill"})
    with urllib.request.urlopen(req, timeout=120) as res:
        return res.read()


def label(item):
    if not isinstance(item, dict):
        return str(item)[:140]
    return " | ".join(" ".join(str(item[k]).split()) for k in LABEL if item.get(k))[:140]


def field_changes(name, old, new):
    """Lines saying how one field changed."""
    if isinstance(old, list) and isinstance(new, list):
        a, b = {store.canon(i): i for i in old}, {store.canon(i): i for i in new}
        lines = [f"  {name}: {len(old)} -> {len(new)} items"]
        lines += [f"    - {label(a[k])}" for k in a if k not in b] + [f"    + {label(b[k])}" for k in b if k not in a]
        return lines if len(lines) > 1 else [f"  {name}: same items, new order"]
    if isinstance(old, str) and isinstance(new, str):
        diff = list(difflib.unified_diff(old.splitlines(), new.splitlines(), lineterm="", n=0))[2:]
        lines = [f"  {name}: text changed, {len(old)} -> {len(new)} characters"] + [f"    {d[:140]}" for d in diff[:12]]
        return lines + ([f"    ... {len(diff) - 12} more lines"] if len(diff) > 12 else [])
    return [f"  {name}: {json.dumps(old, ensure_ascii=False)[:70]} -> {json.dumps(new, ensure_ascii=False)[:70]}"]


def report(old, new):
    """What changed from one snapshot to the next."""
    if old is None:
        return [f"first capture: {len(new['programs'])} programs"]
    lines = [f"{old['fetched_at']} -> {new['fetched_at']}"]
    lines += [f"added: {s}" for s in sorted(new["programs"].keys() - old["programs"].keys())]
    lines += [f"removed: {s}" for s in sorted(old["programs"].keys() - new["programs"].keys())]
    for slug in sorted(new["programs"].keys() & old["programs"].keys()):
        if new["programs"][slug] == old["programs"][slug]:
            continue
        a = store.stable(store.rebuild(store.program(old, slug)))
        b = store.stable(store.rebuild(store.program(new, slug)))
        lines.append(f"changed: {slug}")
        order = [f for fields in store.SECTIONS.values() for f in fields]
        for name in order + sorted((set(a) | set(b)) - set(order)):
            if a.get(name) != b.get(name):
                lines += field_changes(name, a.get(name), b.get(name))
    return lines


def capture(body, at, source):
    doc = json.loads(body)
    if not isinstance(doc, list) or not doc:
        sys.exit("the document is not a list of programs")
    slugs = [p["slug"] for p in doc]
    if bad := [s for s in slugs if not store.SLUG.fullmatch(s)]:
        sys.exit(f"slugs that can't name a folder: {bad}")
    if len({s.lower() for s in slugs}) != len(slugs):
        sys.exit("two programs share a slug")
    prev = store.snapshot()
    if prev and at <= prev["fetched_at"]:
        sys.exit(f"the store already has a snapshot at {prev['fetched_at']}, not before {at}")

    programs, unmapped = {}, set()
    for entry in doc:
        slug, h = entry["slug"], store.change_hash(entry)
        if prev and prev["programs"].get(slug, {}).get("change_hash") == h:
            programs[slug] = prev["programs"][slug]
            continue
        man = store.manifest(entry, at)
        unmapped |= set(man["unmapped"])
        path = store.ROOT / "manifests" / slug / f"{at}.json"
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(json.dumps(man, indent=1))
        programs[slug] = {"manifest": at, "change_hash": h}

    run = {"at": at, "source": source, "document_sha256": store.sha(body), "programs": len(doc), "snapshot": prev and prev["fetched_at"]}
    lines = ["no change"]
    if not prev or programs != prev["programs"]:
        snap = {"fetched_at": at, "document": f"raw/{at}.json.gz", "document_sha256": run["document_sha256"], "programs": programs}
        for path, data in ((store.ROOT / snap["document"], gzip.compress(body, mtime=0)),
                           (store.ROOT / "snapshots" / f"{at}.json", json.dumps(snap, indent=1).encode())):
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(data)
        run["snapshot"] = at
        lines = report(prev, snap)
    with open(store.ROOT / "runs.jsonl", "a") as log:
        log.write(json.dumps(run) + "\n")
    if unmapped:
        lines.append(f"fields this skill doesn't know yet (kept with the facts): {', '.join(sorted(unmapped))}")
    return lines


def main(argv):
    opt = lambda name: argv[argv.index(name) + 1] if name in argv else None
    if "--help" in argv or "-h" in argv:
        sys.exit(__doc__)
    if "--last" in argv:
        names = store.snapshots()
        if not names:
            sys.exit("the store is empty: run capture.py first")
        lines = report(store.snapshot(names[-2]) if len(names) > 1 else None, store.snapshot(names[-1]))
    else:
        path = opt("--file")
        body = open(path, "rb").read() if path else fetch()
        at = opt("--at") or time.strftime(STAMP, time.gmtime())
        try:
            time.strptime(at, STAMP)
        except ValueError:
            sys.exit(f"--at {at!r} is not a time like 2026-01-31T120000Z")
        lines = capture(body, at, "file" if path else "download")
    print("\n".join(lines))


if __name__ == "__main__":
    main(sys.argv[1:])
