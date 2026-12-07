---
name: google-dork-pii
description: Use when an authorized target's Google-indexed public documents must be checked for exposed lists of Vietnamese phone numbers or CCCD/CMND citizen IDs — take the candidate URLs from `google-dork`, triage each document read-only, and report only aggregate, redacted evidence.
---

# Google Dork → PII exposure confirmation

Find documents that Google has indexed on an **authorized** domain, then decide
which ones actually expose a *list of people* (phone numbers and/or CCCD/CMND)
rather than merely mentioning those words.

This skill is a **defensive reporting** workflow. The output is a short list of
URLs with counts and a verdict, so the data owner can remove or restrict the
documents. It is **not** a data-extraction or people-search tool.

---


Place in the leak-search chain (shared rules with `google-dork` and `self-exposure-audit`):

1. `google-dork` finds candidate URLs by **manual review or the `web_search` tool**
   and writes `candidate-urls.csv`.
2. `self-exposure-audit` is metadata-only (filename and `HEAD`).
3. **This skill** is the optional **content-confirmation** step for the same
   authorized domain and needs written authorization for content checks. It may
   download a document anonymously, but only to count matches in memory; it never
   stores a value or a body. Do not run it on a domain the other skills would
   reject.

---

## Hard boundaries

| Allowed | Prohibited |
|---|---|
| Candidate URLs from `google-dork` (manual review or `web_search`) on the authorized domain | Scripted or automated querying of Google (violates the provider's terms), dorking third-party domains |
| Anonymous `GET` of a result to confirm it is public | Auth bypass, cookies/tokens from the target, credential use |
| In-memory text extraction and **counts** | Writing document bodies, full numbers, names, or addresses to disk/chat/report |
| Masked samples (`09xxxxxx67`, `096xxxxxx234`) | Reproducing any full phone/CCCD/CMND value |
| Stopping at `401/403/429` | Evading WAF, rotating proxies to defeat a block, bulk crawling |
| Manual/authorized OCR of a scanned PDF | Automated OCR at scale or building a PII database |

Rate-limit: keep the scanner delay ≥1 s per document. If the target blocks you
(`401/403/429`) or a search engine shows a CAPTCHA, stop and report the block.

---

## Step 1 — Create the output directory

Write every artifact under the **task working directory**, never into this
skill's `scripts/` directory:

```bash
OUT="recon/gdork-pii-$(date +%Y%m%d-%H%M%S)"
mkdir -p "$OUT"
echo "$OUT"
```

Scripts live in `${SKILL_DIR}/scripts/` (the loader expands `${SKILL_DIR}` to the
absolute skill path). Run them directly; do not modify them.

---

## Step 2 — Collect candidate URLs (manual, no automated Google)

Use the `google-dork` skill. Build the scoped queries, then review them yourself in
a browser or with the `web_search` tool. Do **not** script Google.

```bash
python "${SKILL_DIR}/../google-dork/scripts/build_dorks.py" example.gov.vn --category docs
```

An identity-keyword query is allowed here only because the domain is authorized
and the aim is to locate files for the data owner:

```text
site:example.gov.vn ("CCCD" OR "số điện thoại" OR "SĐT") filetype:pdf
```

Record every in-scope result that answers `200` to a read-only `HEAD` in
`$OUT/candidates.csv`:

```csv
title,url
Danh sach (example),https://example.gov.vn/files/list.pdf
```

(If `google-dork` already wrote `candidate-urls.csv`, copy it to `$OUT/candidates.csv`.)
**Do not** open result URLs in the chat or paste document bodies into context.

If there are zero in-scope results, record that negative result and stop; do not
broaden to other domains.

---

## Step 3 — Triage the documents (read-only, redacted)

```bash
python "${SKILL_DIR}/scripts/doc_pii_scan.py" \
  --authorization "PO-2026-014" \
  --input "$OUT/candidates.csv" \
  --site example.gov.vn \
  --max-bytes 20000000 --delay 1.0 \
  --out-dir "$OUT"
```

Outputs:

- `$OUT/pii-scan.json` — per-document aggregate evidence (read this).
- `$OUT/pii-scan.md` — the same, sorted by score, for the report.
- No response body is saved; full PII values are never emitted.

### Step 3b — Sensitivity assessment (severity + priority)

Turn the counts into a risk judgement for the data owner:

```bash
python "${SKILL_DIR}/scripts/pii_assess.py" \
  --input "$OUT/pii-scan.json" \
  --out "$OUT/pii-assessment.md" \
  --json "$OUT/pii-assessment.json"
```

Outputs `pii-assessment.md` and `pii-assessment.json` with one row per document:

| Level | Typical case |
|---|---|
| **Critical** | ≥10 distinct CCCD/CMND in a list, publicly readable |
| **High** | ≥3 IDs with list/identity context, or ≥1 ID with list context, or ≥10 phones + names/addresses |
| **Medium** | contact/identity data with list structure or limited context |
| **Review** | scanned/image PDF (no text layer) — needs authorized manual review |
| **Low** | 1–2 incidental contact details, no list/identity |
| **Info** | no PII counted, or not publicly readable |

The assessment is deterministic triage, not a legal PII classification. It never
prints values; it uses only `pii-scan.json` counts/labels/structure. Use it as the
input to the analyst verdict in Step 4 and to the remediation priority in Step 6.

The scanner only performs anonymous `GET`, blocks cross-host redirects outside
`--site`, and stops reading at `--max-bytes`. `401/403` → `blocked`; do not retry
with credentials.

### What the JSON gives you

Per document:

| Field | Meaning |
|---|---|
| `kind` | `pdf`, `html`, `csv`, `xlsx`, `docx`, `text`, `binary` |
| `pages`, `text_chars`, `note` | extraction coverage; `no_text` usually means a scanned PDF |
| `counts` / `distinct` | occurrences and distinct values: `vn_phone`, `cccd_12_valid`, `cmnd_9_digit`, `email` |
| `labels` | hits for `phone`, `cccd`, `name`, `address`, `table` labels |
| `structure.lines_with_multiple_pii` | lines carrying ≥2 PII values (table/list shape) |
| `structure.lines_with_label_and_pii` | label + value on the same line |
| `structure.distinct_pii_per_1k_chars` | density |
| `score` / `verdict_hint` / `confidence_hint` | deterministic hint, not the final answer |
| `masked_samples` | at most 3 masked shapes per type; never full values |

Only CCCD-shaped 12-digit numbers that pass the province/century check are
counted in `cccd_12_valid`; random 12-digit account numbers are excluded.

---

## Step 4 — LLM judgment (the decision)

You are the analyst. Read `pii-scan.json` and decide per URL. Do **not** fetch the
document again and do **not** ask for the raw text.

| Final verdict | Criteria (all observed from the JSON) |
|---|---|
| **confirmed_list** | `distinct.cccd_12_valid ≥ 3` **or** `distinct.vn_phone ≥ 5`; **and** a matching label (`labels.cccd` or `labels.phone`); **and** list structure (`lines_with_multiple_pii ≥ 2` or `labels.table ≥ 1`); not `no_text` |
| **probable_list** | counts meet the threshold but structure/labels are weak, **or** `verdict_hint` is `likely_list` while one signal is missing |
| **single_record** | one person's ID/contact detail (≤1 CCCD, ≤2 phones, no multi-value lines) — not a list |
| **incidental_contact** | 1–2 phones, no CCCD, no multi-value lines — ordinary contact info |
| **mention_only** | the terms appear but no repeated values (policy text, forms, guides) |
| **needs_manual_review** | `no_text` (scanned PDF), legacy `.doc/.xls`, truncated download, or extraction note |
| **not_exposed** | `blocked` (401/403/429), 404, out of scope, or not a document |

Rules:

- Prefer `possible` over `confirmed` when the evidence is a single page or a
  single signal. Never invent values you did not see counted.
- `mention_only` and `incidental_contact` are **not** findings.
- If a document is `needs_manual_review`, say so and recommend an authorized
  manual check; do not OCR it yourself unless the data owner approved it.
- Keep the user's language (Vietnamese) in the final summary.

---

## Step 5 — Record evidence in the graph

For every **confirmed_list** / **probable_list** URL:

1. Register the document as an endpoint asset (batch them):
   ```json
   {"assets":[{"type":"endpoint","url":"https://.../file.pdf","method":"GET",
     "status_code":200,"description":"Public document with exposed PII list"}]}
   ```
2. Record one fact per document (or one consolidated fact if many):
   ```json
   {"summary":"Public PDF on <host> exposes a list of phone numbers and CCCD numbers",
    "detail":"phone_distinct=12, cccd_valid_distinct=9, score=12, verdict=confirmed_list; values not retained",
    "evidence":"doc_pii_scan.py: verdict_hint=likely_list score=12 labels.cccd=4 lines_with_multiple_pii=14",
    "confidence":"observed"}
   ```

Never put a full number, name, or address in `detail`/`evidence`.

---

## Step 6 — Report to the data owner

Create `$OUT/pii-exposure.md` (or a section in the task report) with:

1. **Scope & authorization** — domain, date, authorization reference.
2. **Method** — dork query, number of results, anonymous GET only, redaction policy.
3. **Confirmed exposures** — table: URL, type, pages, distinct phone count,
   valid CCCD count, list-shape evidence, final verdict, confidence.
4. **Not findings** — mention-only / incidental / blocked / needs manual review.
5. **Impact** — explain that a name+phone+CCCD list enables identity fraud,
   account takeover and targeted scams; do **not** enumerate the values.
6. **Remediation** — remove or move behind auth, block the path/extension,
   `X-Robots-Tag: noindex`, Search Console removal, CDN purge, then re-verify
   with `HEAD` (expect 401/403/404).
7. **Limits** — scanned PDFs, truncated files, Google coverage, no OCR.

Publish with the `recon-report` skill to **Tasks → Reports** (`reports/` +
`reports/sync_web.py`) and give the user the absolute path.

---

## Dependencies and troubleshooting

```bash
python -c "import pypdf; print('ok')" || python -m pip install --user pypdf
```

| Symptom | Action |
|---|---|
| `unsupported: pypdf not installed` | install `pypdf`; DOCX/XLSX/HTML/CSV/TXT work without it |
| PDFs come back with `no_text` | scanned/image PDF; recommend authorized manual review, do not bulk OCR |
| `blocked` with HTTP 401/403/429 | protected or rate-limited; stop, do not retry with credentials |
| `private/loopback host blocked` | only for an authorized internal target: add `--allow-private` |
| Huge/slow document | lower `--max-bytes`; `truncated: true` is reported and the verdict stays conservative |

## Final check

- [ ] Authorization reference recorded; the domain is in task scope.
- [ ] Candidates came from `google-dork` (manual or `web_search`); no automated Google querying; no other domains.
- [ ] Every download was anonymous `GET`; `401/403/429` was not bypassed.
- [ ] No document body and no full PII value in files, facts, or chat.
- [ ] `pii-assessment.md` exists and its Critical/High rows are prioritised.
- [ ] Each URL has a final verdict and a confidence; hints are not blindly copied.
- [ ] Confirmed/probable URLs are registered as assets with a fact.
- [ ] Remediation and re-verification steps are in the report.
