-- 0002 prices: daily price files (bhavcopies), the prices in them, and what kind of
-- instrument each security is.

-- What a security is, read from its ISIN: INE…01… = company shares, INE…20… = rights
-- entitlements (short-lived rights to buy new shares, traded in series EQ), INF = funds
-- and ETFs, IN9 = partly paid. 'unknown' until an ISIN is seen (legacy files before
-- ~2011).
ALTER TABLE securities ADD COLUMN kind TEXT NOT NULL DEFAULT 'unknown'
    CHECK (kind IN ('equity', 'rights', 'fund', 'partly_paid', 'other', 'unknown'));

-- Rule 1 of 0001 ("one label belongs to one security at a time") is wrong for company
-- names: two different instruments can carry the same name (e.g. fully and partly paid
-- shares). Names keep rule 2 (one name per security at a time).
DROP TRIGGER security_identifiers_no_overlap_insert;
CREATE TRIGGER security_identifiers_no_overlap_insert BEFORE INSERT ON security_identifiers
WHEN EXISTS (
    SELECT 1 FROM security_identifiers s
    WHERE s.kind = NEW.kind
      AND ((NEW.kind <> 'name' AND s.value = NEW.value) OR s.security_id = NEW.security_id)
      AND s.valid_from < COALESCE(NEW.valid_to, '9999-12-31')
      AND NEW.valid_from < COALESCE(s.valid_to, '9999-12-31')
)
BEGIN SELECT RAISE(ABORT, 'identifier_overlap'); END;

-- One row per bhavcopy file read into the database. A corrected file for the same day
-- is a new raw file and a new row here; the old one stays.
CREATE TABLE price_files (
    raw_file_id         INTEGER PRIMARY KEY REFERENCES raw_files(id),
    trade_date          TEXT    NOT NULL CHECK (date(trade_date) IS trade_date),
    format              TEXT    NOT NULL CHECK (format IN ('legacy', 'udiff')),
    parser_version      INTEGER NOT NULL CHECK (parser_version >= 1),
    available_at        INTEGER NOT NULL CHECK (available_at > 0),
    available_estimated INTEGER NOT NULL CHECK (available_estimated IN (0, 1)),
    rows_total          INTEGER NOT NULL CHECK (rows_total >= 0),
    rows_kept           INTEGER NOT NULL CHECK (rows_kept >= 0),
    rows_bad_kept       INTEGER NOT NULL CHECK (rows_bad_kept >= 0),
    ingested_at         INTEGER NOT NULL CHECK (ingested_at > 0)
) STRICT;

CREATE INDEX price_files_by_date ON price_files (trade_date);

-- Raw, unadjusted prices exactly as NSE published them (Market/Lesson13). Splits,
-- bonuses and dividends are applied later as separate factors; these rows never change.
CREATE TABLE prices_daily (
    security_id  INTEGER NOT NULL REFERENCES securities(security_id),
    trade_date   TEXT    NOT NULL CHECK (date(trade_date) IS trade_date),
    raw_file_id  INTEGER NOT NULL REFERENCES price_files(raw_file_id),
    series       TEXT    NOT NULL CHECK (length(series) = 2),
    open         REAL    NOT NULL CHECK (open > 0),
    high         REAL    NOT NULL CHECK (high > 0),
    low          REAL    NOT NULL CHECK (low > 0),
    close        REAL    NOT NULL CHECK (close > 0),
    last         REAL,
    prev_close   REAL,
    volume       INTEGER NOT NULL CHECK (volume >= 0),
    turnover     REAL    NOT NULL CHECK (turnover >= 0),  -- ₹ traded
    trades       INTEGER CHECK (trades IS NULL OR trades >= 0),
    available_at INTEGER NOT NULL CHECK (available_at > 0),
    PRIMARY KEY (security_id, trade_date, raw_file_id),
    CHECK (high >= low)
) STRICT;

CREATE INDEX prices_daily_by_date ON prices_daily (trade_date);

CREATE TRIGGER prices_daily_no_update BEFORE UPDATE ON prices_daily
BEGIN SELECT RAISE(ABORT, 'prices_daily rows are immutable'); END;

CREATE TRIGGER prices_daily_no_delete BEFORE DELETE ON prices_daily
BEGIN SELECT RAISE(ABORT, 'prices_daily rows are immutable'); END;

-- Which calendar days have been checked: 'ok' (file read) or 'no_file' (NSE has no
-- file: a holiday or weekend). Days not listed haven't been checked yet.
CREATE TABLE bhavcopy_days (
    trade_date  TEXT    PRIMARY KEY CHECK (date(trade_date) IS trade_date),
    status      TEXT    NOT NULL CHECK (status IN ('ok', 'no_file')),
    raw_file_id INTEGER REFERENCES raw_files(id),
    checked_at  INTEGER NOT NULL CHECK (checked_at > 0),
    CHECK ((status = 'ok') = (raw_file_id IS NOT NULL))
) STRICT;
