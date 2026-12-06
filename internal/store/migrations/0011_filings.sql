-- 0011 company results filings (Phase 3). See Market/Lesson09 and DECISIONS.md.
--
-- Three layers, each rebuildable from the one before it:
--   1. result_lists / result_filings: NSE's monthly lists of results filings. They say who
--      filed what, and WHEN it became public (the broadcast time = available_at).
--   2. xbrl_docs: one row per XBRL file a list points at, and whether it was downloaded.
--   3. xbrl_parses / xbrl_facts: the numbers inside each downloaded file.
-- The files themselves live in the raw store (sources nse_results_list and nse_xbrl), so a
-- parser fix re-reads them; nothing is downloaded twice.

-- Which month lists have been read. 'complete' = fetched long enough after the month ended
-- (filings.relist_days) that no more rows will appear; incomplete months are fetched again.
CREATE TABLE result_lists (
    api         TEXT    NOT NULL CHECK (api IN ('results', 'integrated')),
    list_period TEXT    NOT NULL CHECK (list_period IN ('Quarterly', 'Annual', 'Half-Yearly', 'All')),
    month       TEXT    NOT NULL CHECK (date(month || '-01') IS month || '-01'),
    raw_file_id INTEGER NOT NULL REFERENCES raw_files(id),
    rows        INTEGER NOT NULL CHECK (rows >= 0),
    complete    INTEGER NOT NULL CHECK (complete IN (0, 1)),
    fetched_at  INTEGER NOT NULL CHECK (fetched_at > 0),
    PRIMARY KEY (api, list_period, month)
) STRICT;

-- One row per filing in a list. A filing seen again in a later fetch of the same month keeps
-- its first row (the row is evidence of what NSE said then).
CREATE TABLE result_filings (
    id            INTEGER PRIMARY KEY,
    api           TEXT    NOT NULL CHECK (api IN ('results', 'integrated')),
    list_period   TEXT    NOT NULL,
    seq           TEXT    NOT NULL,
    view          TEXT    NOT NULL CHECK (view IN ('consolidated', 'standalone', 'unknown')),
    symbol        TEXT    NOT NULL,
    isin          TEXT,
    company       TEXT,
    period_from   TEXT    CHECK (period_from IS NULL OR date(period_from) IS period_from),
    period_to     TEXT    NOT NULL CHECK (date(period_to) IS period_to),
    audited       TEXT,
    cumulative    TEXT,
    kind          TEXT,                       -- integrated: Original / Revision / New
    bank          INTEGER NOT NULL CHECK (bank IN (0, 1)),
    has_result    INTEGER NOT NULL CHECK (has_result IN (0, 1)),
    -- When the public could first see it. Broadcast time if NSE gives one; otherwise the
    -- filing time, flagged as estimated. NULL only if the row has no time at all.
    available_at  INTEGER CHECK (available_at IS NULL OR available_at > 0),
    available_est INTEGER NOT NULL CHECK (available_est IN (0, 1)),
    xbrl_name     TEXT,                       -- file name without .xml; NULL = no XBRL file
    xbrl_url      TEXT,
    list_file_id  INTEGER NOT NULL REFERENCES raw_files(id),
    -- The stock this filing belongs to, resolved by ISIN then symbol on the period-end and
    -- available dates (resolved_by says which). NULL = not matched to any security.
    security_id   INTEGER REFERENCES securities(security_id),
    resolved_by   TEXT,
    ingested_at   INTEGER NOT NULL CHECK (ingested_at > 0),
    CHECK ((xbrl_name IS NULL) = (xbrl_url IS NULL)),
    UNIQUE (api, list_period, seq, view)
) STRICT;

CREATE INDEX result_filings_by_xbrl ON result_filings (xbrl_name);
CREATE INDEX result_filings_by_security ON result_filings (security_id, period_to);
CREATE INDEX result_filings_by_symbol ON result_filings (symbol, period_to);

-- One row per XBRL file once a download was tried. 'not_found': NSE's archive answered 404;
-- 'not_xbrl': the bytes weren't XBRL (kept out of the raw store); 'bad_link': the link is
-- not https on an allowed archive host under /corporate/, so it was never requested.
CREATE TABLE xbrl_docs (
    name        TEXT    PRIMARY KEY,
    url         TEXT    NOT NULL,
    status      TEXT    NOT NULL CHECK (status IN ('ok', 'not_found', 'not_xbrl', 'bad_link')),
    raw_file_id INTEGER REFERENCES raw_files(id),
    checked_at  INTEGER NOT NULL CHECK (checked_at > 0),
    CHECK ((status = 'ok') = (raw_file_id IS NOT NULL))
) STRICT;

-- What the parser made of each stored file. Replaced (with its facts) when parser_version
-- changes, so the table always reflects the current parser.
CREATE TABLE xbrl_parses (
    id             INTEGER PRIMARY KEY,
    raw_file_id    INTEGER NOT NULL UNIQUE REFERENCES raw_files(id),
    doc_name       TEXT    NOT NULL REFERENCES xbrl_docs(name),
    parser_version INTEGER NOT NULL CHECK (parser_version >= 1),
    status         TEXT    NOT NULL CHECK (status IN ('ok', 'failed')),
    error          TEXT,
    taxonomy       TEXT,
    entity_scheme  TEXT,
    entity         TEXT,
    view           TEXT,                      -- as the document states it
    period_start   TEXT,                      -- the document's own reporting period
    period_end     TEXT,
    facts          INTEGER NOT NULL CHECK (facts >= 0),
    repairs        TEXT,                      -- one line per repaired context
    skipped        TEXT,                      -- one line per skipped fact
    ingested_at    INTEGER NOT NULL CHECK (ingested_at > 0),
    CHECK ((status = 'failed') = (error IS NOT NULL))
) STRICT;

-- Element names repeat in every file; storing each once keeps xbrl_facts small.
CREATE TABLE xbrl_elements (
    id   INTEGER PRIMARY KEY,
    name TEXT    NOT NULL UNIQUE
) STRICT;

-- The company's headline numbers (no segment or breakdown dimension), as filed, in the
-- filing's unit (rupees, shares, rupees per share...). A number the company didn't report has
-- no row: absence means "not reported", never zero.
CREATE TABLE xbrl_facts (
    parse_id     INTEGER NOT NULL REFERENCES xbrl_parses(id) ON DELETE CASCADE,
    element_id   INTEGER NOT NULL REFERENCES xbrl_elements(id),
    period_start TEXT,                        -- set for flows (a span of dates)
    period_end   TEXT    NOT NULL,            -- the span's end, or the day of a level
    is_instant   INTEGER NOT NULL CHECK (is_instant IN (0, 1)),
    unit         TEXT    NOT NULL,
    decimals     TEXT,
    value        REAL    NOT NULL,
    CHECK ((is_instant = 1) = (period_start IS NULL))
) STRICT;

CREATE INDEX xbrl_facts_by_parse ON xbrl_facts (parse_id, element_id);
