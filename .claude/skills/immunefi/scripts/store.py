"""The local store of Immunefi's document, under data/immunefi/ of the
project (gitignored; IMMUNEFI_STORE names another folder).

  raw/<time>.json.gz           the document as fetched, byte for byte
  blobs/<sha256>               one text field, one list, a program's facts
                               or its whole entry; the name is the hash
  manifests/<slug>/<time>.json the map of one program: every field, its
                               status and its blob, by website section
  snapshots/<time>.json        which manifest each program had at a fetch
  runs.jsonl                   one line per run

A blob is written once and never changed. A manifest and a snapshot are
written only when something other than the volatile parts changed.
"""
import gzip, hashlib, json, os, re
from pathlib import Path

ROOT = Path(os.environ.get("IMMUNEFI_STORE") or Path(__file__).resolve().parents[4] / "data" / "immunefi")

# The website's sections in its order, and the document's fields each one
# is built from. Every other field is a fact.
SECTIONS = {
    "information/overview": ["programOverview", "description"],
    "information/rewards": ["rewards", "rewardsBody"],
    "scope/assets": ["assets", "assetsBodyV2"],
    "scope/impacts": ["impacts", "impactsBody", "prioritizedVulnerabilities"],
    "scope/out-of-scope": ["outOfScopeAndRules", "customOutOfScopeInformation", "defaultOutOfScopeGeneral",
                           "defaultOutOfScopeSmartContract", "defaultOutOfScopeBlockchain",
                           "defaultOutOfScopeWebAndApplications"],
    "scope/prohibited": ["customProhibitedActivities", "defaultProhibitedActivities", "defaultFeasibilityLimitations"],
    "resources": ["knownIssues", "audits"],
    "competition": ["boostedIntroStartingIn", "boostedIntroLive", "boostedIntroEvaluating", "boostedIntroFinished",
                    "boostedSummaryReport", "boostedLeaderboard"],
}
FACTS = {"allStarsPool", "ecosystem", "eligibilityCriteria", "endDate", "evaluationEndDate", "features", "githubUrl",
         "hideAssetsInScope", "immunefiStandard", "inviteOnly", "isPaused", "kyc", "language", "launchDate", "logo",
         "maxBounty", "pausedAt", "pausedMessage", "pocPerTypeAndSeverity", "podiumPool", "primaryPaymentWallet",
         "primaryPool", "productType", "programType", "project", "projectType", "responsiblePublicationCategory",
         "rewardsPool", "rewardsToken", "slug", "tenPercentEconomicRule", "websiteUrl"}
MAPPED = {f for fields in SECTIONS.values() for f in fields}
# Changes when nothing else does, and doesn't always change when something
# does: kept in the manifest, left out of the change hash.
VOLATILE = "updatedDate"
SLUG = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]*")


def canon(v):
    return json.dumps(v, sort_keys=True, ensure_ascii=False, separators=(",", ":")).encode("utf-8", "surrogatepass")


def sha(b):
    return hashlib.sha256(b).hexdigest()


def put(b):
    h = sha(b)
    path = ROOT / "blobs" / h
    if not path.exists():
        path.parent.mkdir(parents=True, exist_ok=True)
        tmp = path.with_suffix(".tmp")
        tmp.write_bytes(b)
        tmp.replace(path)
    return h


def get(h):
    return (ROOT / "blobs" / h).read_bytes()


def blank(s):
    return s.strip().lower() in ("", "_blank_")


def stable(entry):
    """The entry without its volatile parts: the update date, and the ids
    of reward rows, which are all reissued when a program is edited."""
    out = {k: v for k, v in entry.items() if k != VOLATILE}
    if isinstance(out.get("rewards"), list):
        out["rewards"] = [{k: v for k, v in r.items() if k != "id"} if isinstance(r, dict) else r for r in out["rewards"]]
    return out


def change_hash(entry):
    return sha(canon(stable(entry)))


def field(entry, name):
    if name not in entry:
        return {"field": name, "status": "missing"}
    v = entry[name]
    if v is None:
        return {"field": name, "status": "absent"}
    if isinstance(v, str):
        b = v.encode("utf-8", "surrogatepass")
        return {"field": name, "status": "blank" if blank(v) else "text", "kind": "text", "bytes": len(b), "sha256": put(b)}
    b = canon(v)
    out = {"field": name, "status": "empty" if v in ([], {}) else "list" if isinstance(v, list) else "value",
           "kind": "json", "bytes": len(b), "sha256": put(b)}
    if isinstance(v, list):
        out["items"] = len(v)
    return out


def manifest(entry, fetched_at):
    """Store the entry's blobs and return its manifest."""
    facts = {k: v for k, v in entry.items() if k not in MAPPED and k != VOLATILE}
    return {
        "slug": entry["slug"], "fetched_at": fetched_at, "change_hash": change_hash(entry),
        "volatile": {VOLATILE: entry[VOLATILE]} if VOLATILE in entry else {},
        "entry": put(canon(entry)),
        "facts": {"kind": "json", "keys": len(facts), "sha256": put(canon(facts))},
        "unmapped": sorted(set(facts) - FACTS),
        "sections": {name: [field(entry, f) for f in fields] for name, fields in SECTIONS.items()},
    }


def rebuild(man):
    """The program's entry, from its manifest and blobs."""
    entry = json.loads(get(man["facts"]["sha256"])) | man["volatile"]
    for fields in man["sections"].values():
        for f in fields:
            if f["status"] == "missing":
                continue
            if f["status"] == "absent":
                entry[f["field"]] = None
            elif f["kind"] == "text":
                entry[f["field"]] = get(f["sha256"]).decode("utf-8", "surrogatepass")
            else:
                entry[f["field"]] = json.loads(get(f["sha256"]))
    return entry


def snapshots():
    return sorted(p.stem for p in (ROOT / "snapshots").glob("*.json"))


def snapshot(name=None):
    """The named snapshot, or the latest; None when there is none."""
    names = snapshots()
    if not names:
        return None
    return json.loads((ROOT / "snapshots" / f"{name or names[-1]}.json").read_text())


def program(snap, slug):
    return json.loads((ROOT / "manifests" / slug / f"{snap['programs'][slug]['manifest']}.json").read_text())


def raw_document(snap):
    return json.loads(gzip.decompress((ROOT / snap["document"]).read_bytes()))


def last_run():
    """When the document was last read, changed or not."""
    return json.loads((ROOT / "runs.jsonl").read_text().splitlines()[-1])["at"]
