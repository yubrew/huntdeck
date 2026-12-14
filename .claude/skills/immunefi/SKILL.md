---
name: immunefi
description: Read an Immunefi bug bounty or audit competition completely, straight from Immunefi's public program document, with nothing dropped - the full reward table per severity (ranges, flat amounts, percent of funds affected, primacy of rules or impact), last updated date, tags, website and codebase links, known issues with category and date, audits, and every asset with its contract address and chain or its repository. Use this whenever the user asks about an Immunefi program, its scope, rewards, contracts or known issues, wants to compare a program with Immunefi's website or with what HuntDeck stored, wants a list of in-scope contract addresses, or asks what changed on Immunefi since the last look, even if they only give a program name or an immunefi.com link. It keeps the document in a local store (raw copy, content-addressed blobs, a manifest per program), so every text is whole and traceable.
---

# Immunefi program reader

Immunefi publishes every program in one JSON document. HuntDeck's import
keeps the essentials but flattens or drops detail (flat reward rows, the
percent-of-funds rule, primacy, last updated, tags, links, known-issue
dates, contract addresses, which text is which). This skill keeps the
document whole in a local store and reads programs from it, so none of
that is lost and every text can be traced back to its source.

## How to use it

```sh
python3 scripts/capture.py               # fetch the document into the store; says what changed
python3 scripts/immunefi.py acme         # one program, everything, as JSON
python3 scripts/immunefi.py acme --raw   # the program's entry, untouched
python3 scripts/capture.py --last        # the latest change report again
python3 scripts/check.py                 # prove the store is whole
```

`acme` stands for the program's slug: the last part of its immunefi.com
address. A miss lists similar slugs.

`capture.py` is the only script that makes a request: one per run, and it
refuses within an hour of the last. The user needs Immunefi's consent for
automated access; `--file PATH` (with `--at TIME` for when it was
fetched) loads a saved copy instead. Run it when the user wants fresh
data or asks what changed; `immunefi.py` says when the document was last
read (`fetched`) and since when this program has been the same
(`unchanged_since`).

## The store

It is in `data/immunefi/` of the project, which git ignores: it holds
real program data and is never committed.

| Part | What it is | Written |
|---|---|---|
| `raw/<time>.json.gz` | The document as fetched, byte for byte | When a program changed |
| `blobs/<sha256>` | One text field, one list, a program's facts, or its whole entry; the name is the hash of the content | When the content is new |
| `manifests/<slug>/<time>.json` | The map of one program: each field by website section, its status (text, list, blank, empty, absent) and its blob | When that program changed |
| `snapshots/<time>.json` | Which manifest each program had at that fetch | When a program changed, came or went |
| `runs.jsonl` | One line per run | Every run |

To point at a text, give its blob hash (from the manifest): the content
under a hash never changes. An update date alone, or reward rows that
only got new ids, are not a change. A field the skill doesn't know is
kept with the facts and named in the run's output: add it to `SECTIONS`
or `FACTS` in `scripts/store.py`.

Run `check.py` after changing a script, or when a result is doubted. It
checks each step on its own: blob contents against their names, every
program rebuilt from manifest and blobs against the raw document, every
field mapped, and the converted output against the raw entry (every list
row, every text whole).

## Reporting

Report from the script's output, not from memory. Lead with what the user
asked for; when they want the whole program, give:

1. **Facts**: name, link, max bounty (or pool), paid in, KYC, launched,
   last updated, tags, website and codebase.
2. **Rewards**: one table row per reward row. A row is a range (`min` to
   `max`), a flat amount (`fixed`) or up to `max`; show
   `percent_of_funds_affected` and `primacy` beside it. Don't collapse the
   table into one range: that is the loss this skill exists to avoid.
3. **Assets**: the count by type, then the list. For contracts give chain
   and address; for repositories owner/name with ref and path, and say
   when a ref is not pinned to a commit (the code can change under it).
4. **Impacts** by severity, **known issues** (category, date, link) and
   **audits**.
5. **Out of scope and prohibited**: the program's own rules first
   (`out_of_scope.program_rules`, `out_of_scope.program`,
   `prohibited.program`), then Immunefi's standard lists, which most
   programs share.

6. For a competition (`kind: audit-competition`, or any program with a
   `competition` block): when it ends and when evaluation ends, the pools,
   the intro text for its current phase, the summary report link and the
   leaderboard. A bug bounty has `competition: null`.

The texts (`overview`, `rewards_text`, `assets_text`, `impacts_text`,
the out-of-scope texts) are whole and in Immunefi's Markdown. Quote
them; don't paraphrase a rule the user will rely on. `null` means the
program says nothing there, which is itself worth saying for asset notes
and impact definitions.

For long lists (over about 15 assets) show the first few and offer the
rest, or write them to a file if the user wants to work with them.

Use `--raw` when the user doubts a derived field: the raw entry is the
source of truth.

## Limits to say out loud

- Total paid, median resolution time, vault balance and the Resources
  page's documentation links are on the website only, not in the
  document.
- A repository link that names only an organisation has `repo.name: null`.
- `chain` comes from the block explorer's host; an explorer the script
  doesn't know is reported by its host name. Only EVM addresses are
  extracted.
- A few older time-limited programs carry a `competition` block without
  being marked as competitions; their `url` may not be the page
  Immunefi serves them on.
- `assets_hidden: true` means the program doesn't publish its assets.
