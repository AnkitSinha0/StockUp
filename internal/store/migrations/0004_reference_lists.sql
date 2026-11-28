-- NSE's reference lists, parsed from the newest saved copy of each (raw source
-- 'nse_lists'). They describe the past as NSE records it today, so they are used for
-- identity (which rows belong to one company) and for how a security ended, never as
-- facts a backtest "knew" on a past date.
--
-- These tables are derived: each import replaces a list's rows with those of the
-- newest saved version, recorded in raw_file_id.

-- symbolchange.csv: OLD symbol became NEW from effective_date.
CREATE TABLE symbol_changes (
    old_symbol     TEXT    NOT NULL,
    new_symbol     TEXT    NOT NULL,
    effective_date TEXT    NOT NULL CHECK (date(effective_date) IS effective_date),
    company        TEXT    NOT NULL,
    raw_file_id    INTEGER NOT NULL REFERENCES raw_files(id),
    PRIMARY KEY (old_symbol, new_symbol, effective_date)
) STRICT;
CREATE INDEX symbol_changes_new ON symbol_changes(new_symbol);

-- namechange.csv: the company behind SYMBOL changed its name.
CREATE TABLE name_changes (
    symbol         TEXT    NOT NULL,
    old_name       TEXT    NOT NULL,
    new_name       TEXT    NOT NULL,
    effective_date TEXT    NOT NULL CHECK (date(effective_date) IS effective_date),
    raw_file_id    INTEGER NOT NULL REFERENCES raw_files(id),
    PRIMARY KEY (symbol, effective_date, new_name)
) STRICT;

-- delisted.csv: NSE's list of delisted companies (it stops in Nov 2020).
CREATE TABLE delistings (
    symbol         TEXT    NOT NULL,
    company        TEXT    NOT NULL,
    delisted_date  TEXT    NOT NULL CHECK (date(delisted_date) IS delisted_date),
    kind           TEXT    NOT NULL CHECK (kind IN ('voluntary', 'compulsory', 'liquidation', 'other')),
    kind_text      TEXT    NOT NULL, -- NSE's own words
    raw_file_id    INTEGER NOT NULL REFERENCES raw_files(id),
    PRIMARY KEY (symbol, delisted_date)
) STRICT;

-- EQUITY_L.csv: companies listed today, with face value and listing date.
CREATE TABLE listed_equities (
    symbol           TEXT    PRIMARY KEY,
    company          TEXT    NOT NULL,
    series           TEXT    NOT NULL,
    listing_date     TEXT    NOT NULL CHECK (date(listing_date) IS listing_date),
    isin             TEXT    NOT NULL,
    face_value_paise INTEGER NOT NULL CHECK (face_value_paise > 0),
    paid_up_paise    INTEGER NOT NULL CHECK (paid_up_paise > 0),
    market_lot       INTEGER NOT NULL CHECK (market_lot > 0),
    raw_file_id      INTEGER NOT NULL REFERENCES raw_files(id)
) STRICT;
