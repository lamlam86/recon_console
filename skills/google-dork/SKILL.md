---
name: google-dork
description: Use when building and reviewing site-scoped Google dorks for an authorized domain to find publicly indexed documents, configs, backups, admin panels and API docs (manual review, no scraping, no PII harvesting).
---

# Google Dork Recon

Build targeted search queries for an **authorized** domain and review the indexed
results for attack-surface exposure.

## Boundaries

- Scope: only the authorized root domain and its subdomains.
- **Manual review** in a browser (or the `web_search` tool). Do not scrape Google
  or bypass CAPTCHA; automated querying violates the search provider's terms.
- Read-only: review titles/snippets/URLs, then verify with `HEAD`/small `GET`.
- **No PII harvesting.** Never build dorks to collect personal data about people
  (national IDs, phone lists, HR or contract files, customer data) or to look up an
  individual. If asked, refuse. The one allowed case is an **authorized domain whose
  owner wants its own exposed documents found**: use the metadata-only
  `self-exposure-audit`, and only with written authorization hand the candidate
  URLs to `google-dork-pii` (see Step 3.1). Values are never recorded.
- This skill never downloads or opens documents. Content checks happen only in
  `google-dork-pii`, anonymously, in memory, and never stored.
- Do not use credentials or bypass authentication.
- Redact secrets in notes/screenshots; report location and type only.
- Stop at `401/403/429` or a CAPTCHA; do not retry, rotate proxies or evade.

## Step 1 — Scope

List the authorized root and known subdomains. Every query must include
`site:<domain>` or `site:*. <domain>` so results stay in scope.

## Step 2 — Query categories

| Goal | Example query |
|---|---|
| Indexed documents | `site:example.com filetype:pdf` |
| Office/spreadsheet | `site:example.com (filetype:docx OR filetype:xlsx OR filetype:pptx)` |
| Data/export files | `site:example.com (filetype:csv OR filetype:txt OR filetype:json)` |
| Config / env | `site:example.com (inurl:.env OR inurl:config OR inurl:settings)` |
| Backups / dumps | `site:example.com (ext:bak OR ext:old OR ext:zip OR ext:sql OR ext:log)` |
| VCS metadata | `site:example.com (inurl:.git OR inurl:.svn)` |
| Directory listing | `site:example.com intitle:"index of"` |
| Admin / login | `site:example.com (inurl:admin OR inurl:login OR inurl:dashboard)` |
| API docs | `site:example.com (inurl:swagger OR inurl:api-docs OR inurl:openapi)` |
| Debug / errors | `site:example.com (inurl:debug OR inurl:phpinfo OR intext:"stack trace")` |
| Subdomains | `site:*.example.com -www` |
| Archive copies | `site:example.com` plus the Wayback/URLScan steps from `archive-recon` |

## Step 3 — Review results

For each result record: query, URL, title/snippet, file type, indexed date if
shown, and whether it is still live. Do **not** open or download the document.

Verify live exposure with a read-only `HEAD` (or `GET` with a small range):

- `200` + expected content-type → public; report.
- `401/403` → protected; stop.
- `404` → stale index; note for removal.
- Redirect → check the target stays in scope.

Feed confirmed URLs to `exposure-recon` and `exposure-assessment`.

## Step 3.1 — Hand-off to the other leak skills

Write every in-scope URL that answered `200` to `candidate-urls.csv` in the task
working directory (header `title,url`; no snippets that contain personal data).

| Next step | When | Skill |
|---|---|---|
| Classify by filename, check reachability and indexing | Always, own/authorized domain | `self-exposure-audit` |
| Confirm whether a document exposes a list of people (counts only) | Documents (pdf/doc/xls/csv/txt) **and** written authorization for content checks | `google-dork-pii` (input: `candidate-urls.csv`) |
| Score severity and priority | After any confirmed exposure | `exposure-assessment` |

## Step 4 — Triage and report

| Severity | Example |
|---|---|
| High | Anonymous access to backups, configs, source archives |
| Medium | Internal docs, export files, admin/API documentation |
| Low | Public docs that only aid fingerprinting |
| Info | Stale indexed URL that now 404s |

Report per finding: URL, type, why it matters, remediation (remove file, block
path, `X-Robots-Tag: noindex`, Search Console removal), and whether it was
downloaded (it was not).

## Step 4.1 — Save results for the report

Always write `google-dork-results.json` in the task working directory so the
`recon-report` skill can publish a **Google dork / search-engine exposure**
subsection in §7:

```json
{
  "engine": "Google",
  "queries": [
    {
      "query": "site:example.com filetype:pdf",
      "engine": "Google",
      "results": 12,
      "in_scope": 2,
      "verification": "HEAD 200 on both URLs",
      "status": "2 confirmed public PDFs",
      "note": "titles/snippets reviewed only"
    }
  ],
  "findings": [
    {
      "query": "site:example.com filetype:pdf",
      "url": "https://example.com/docs/example.pdf",
      "type": "PDF",
      "verification": "HEAD 200, application/pdf",
      "status": "confirmed",
      "note": "location only; not downloaded"
    }
  ],
  "notes": [
    "Three queries returned unrelated out-of-scope results; those categories are inconclusive, not clean."
  ]
}
```

Rules:
- Only in-scope URLs go in `findings`; count noise in `results`/`in_scope`.
- Record every query, including zero-result ones.
- If the engine ignored `site:` or returned unrelated results, say so in `notes`.

## Step 5 — Removal

1. Remove/block the file at the edge.
2. Add `X-Robots-Tag: noindex` and a `robots.txt` rule.
3. Request removal in Google Search Console / Bing Webmaster.
4. Re-check the URL with `HEAD` and re-run the query after 24–72h.

## Pitfalls

- Running queries without `site:` (unscoped results).
- Scraping Google programmatically.
- Opening/downloading sensitive documents here (content checks belong to `google-dork-pii`).
- Treating an indexed snippet as proof of current exposure.
- Searching for personal data about people (prohibited).

## Checklist

- [ ] Every query is scoped to the authorized domain.
- [ ] Manual review (or `web_search`) only; no scraping.
- [ ] No PII queries about individuals; secrets redacted.
- [ ] Live status verified with read-only requests.
- [ ] `candidate-urls.csv` written for the next skill; `google-dork-results.json` written for the report.
- [ ] Findings and removal steps recorded.
