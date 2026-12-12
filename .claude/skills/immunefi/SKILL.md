---
name: immunefi
description: Read an Immunefi bug bounty or audit competition completely, straight from Immunefi's public program document, with nothing dropped - the full reward table per severity (ranges, flat amounts, percent of funds affected, primacy of rules or impact), last updated date, tags, website and codebase links, known issues with category and date, audits, and every asset with its contract address and chain or its repository. Use this whenever the user asks about an Immunefi program, its scope, rewards, contracts or known issues, wants to compare a program with Immunefi's website or with what HuntDeck stored, or wants a list of in-scope contract addresses, even if they only give a program name or an immunefi.com link.
---

# Immunefi program reader

Immunefi publishes every program in one JSON document. HuntDeck's import
keeps the essentials but flattens or drops detail (flat reward rows, the
percent-of-funds rule, primacy, last updated, tags, links, known-issue
dates, contract addresses). This skill reads the document directly so
none of that is lost.

## How to use it

Run the script with the program's slug (the last part of its
immunefi.com address; a name works too, and a miss lists similar slugs):

```sh
python3 scripts/immunefi.py maple          # everything, as JSON
python3 scripts/immunefi.py maple --raw    # the program's object, untouched
```

It makes at most one request an hour (the document is cached in
`~/.cache/immunefi/`), so several programs in a row cost one request. The
user needs Immunefi's consent for automated access; `--file PATH` reads a
saved copy instead and makes no request.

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
5. The program's own out-of-scope and prohibited items.

For long lists (over about 15 assets) show the first few and offer the
rest, or write them to a file if the user wants to work with them.

Use `--raw` when the user wants the long texts (overview, reward text,
Immunefi's standard out-of-scope lists) or doubts a derived field: the raw
object is the source of truth.

## Limits to say out loud

- Total paid, median resolution time, vault balance and the Resources
  page's documentation links are on the website only, not in the
  document.
- `chain` comes from the block explorer's host; an explorer the script
  doesn't know is reported by its host name. Only EVM addresses are
  extracted.
- `assets_hidden: true` means the program doesn't publish its assets.
