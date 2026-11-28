-- What's inside the daily PR bundles. All derived from the raw store (package
-- actions), so these tables can be emptied and re-ingested, e.g. after a price
-- rebuild gives securities new ids.

-- One row per ingested bundle.
CREATE TABLE bundle_files (
    raw_file_id         INTEGER PRIMARY KEY REFERENCES raw_files(id),
    trade_date          TEXT    NOT NULL CHECK (date(trade_date) IS trade_date),
    parser_version      INTEGER NOT NULL,
    available_at        INTEGER NOT NULL,          -- when the bundle was public (Unix UTC)
    available_estimated INTEGER NOT NULL CHECK (available_estimated IN (0, 1)),
    notices             INTEGER NOT NULL,          -- bc rows in kept series with an ex-date
    index_rows          INTEGER NOT NULL,
    flags               INTEGER NOT NULL,
    bad_rows            INTEGER NOT NULL,
    ingested_at         INTEGER NOT NULL
) STRICT;
CREATE INDEX bundle_files_date ON bundle_files(trade_date);

-- A corporate-action notice: NSE's purpose text for one symbol and ex-date. The same
-- notice appears in the bc file for many days; first_seen is the first bundle that
-- listed it, so available_at is when the market could know it. If NSE reworded the
-- text later, that is a separate notice for the same ex-date.
CREATE TABLE corp_notices (
    notice_id         INTEGER PRIMARY KEY,
    symbol            TEXT    NOT NULL,
    ex_date           TEXT    NOT NULL CHECK (date(ex_date) IS ex_date),
    purpose           TEXT    NOT NULL,          -- upper case, single spaces
    security_id       INTEGER REFERENCES securities(security_id), -- NULL: symbol not in the price data that day
    record_date       TEXT    CHECK (record_date IS NULL OR date(record_date) IS record_date),
    first_seen        TEXT    NOT NULL CHECK (date(first_seen) IS first_seen),
    first_raw_file_id INTEGER NOT NULL REFERENCES raw_files(id),
    available_at      INTEGER NOT NULL,
    last_seen         TEXT    NOT NULL CHECK (date(last_seen) IS last_seen),
    UNIQUE (symbol, ex_date, purpose)
) STRICT;
CREATE INDEX corp_notices_security ON corp_notices(security_id, ex_date);

-- Actions parsed from a notice's purpose (package corpact). kind 'unparsed' keeps a
-- part no rule understood, for review. Amounts and face values in paise; NULL = not
-- stated.
CREATE TABLE corp_actions (
    notice_id      INTEGER NOT NULL REFERENCES corp_notices(notice_id),
    seq            INTEGER NOT NULL,
    kind           TEXT    NOT NULL CHECK (kind IN ('dividend', 'bonus', 'split', 'consolidation', 'rights', 'scheme', 'unparsed')),
    amount_paise   INTEGER CHECK (amount_paise IS NULL OR amount_paise > 0),
    new_shares     INTEGER CHECK (new_shares IS NULL OR new_shares > 0),
    held_shares    INTEGER CHECK (held_shares IS NULL OR held_shares > 0),
    from_fv_paise  INTEGER CHECK (from_fv_paise IS NULL OR from_fv_paise > 0),
    to_fv_paise    INTEGER CHECK (to_fv_paise IS NULL OR to_fv_paise > 0),
    premium_paise  INTEGER CHECK (premium_paise IS NULL OR premium_paise >= 0),
    part           TEXT    NOT NULL,
    parser_version INTEGER NOT NULL,
    PRIMARY KEY (notice_id, seq)
) STRICT;

-- The pd file's CORP_IND on a security's row: that day is an ex-date (XD dividend, XB
-- bonus, XR rights, XO other, combinations like XDB). The exchange's own confirmation.
CREATE TABLE ex_flags (
    security_id INTEGER NOT NULL REFERENCES securities(security_id),
    trade_date  TEXT    NOT NULL CHECK (date(trade_date) IS trade_date),
    flag        TEXT    NOT NULL,
    raw_file_id INTEGER NOT NULL REFERENCES raw_files(id),
    PRIMARY KEY (security_id, trade_date)
) STRICT;

-- Index closes from the pd file, under the name NSE printed that day ("S&P CNX Nifty"
-- in 2010, "Nifty 50" later). config indices.aliases joins renamed names.
CREATE TABLE index_daily (
    name         TEXT    NOT NULL,
    trade_date   TEXT    NOT NULL CHECK (date(trade_date) IS trade_date),
    prev_close   REAL,
    open         REAL,
    high         REAL,
    low          REAL,
    close        REAL    NOT NULL CHECK (close > 0),
    raw_file_id  INTEGER NOT NULL REFERENCES raw_files(id),
    available_at INTEGER NOT NULL,
    PRIMARY KEY (name, trade_date)
) STRICT;
