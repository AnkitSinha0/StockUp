-- NSE's daily "PR" bundle: one zip per trading day with corporate actions, index
-- closes, per-stock flags and market caps. This table only records which trading days
-- have been downloaded; what's inside is parsed from the raw store by later steps, so a
-- parser fix never needs a re-download.
--
-- The trading calendar comes from bhavcopy_days (status 'ok'), so no request is spent
-- on a holiday. 'no_file' here means NSE's archive has no bundle for a day that did
-- trade: a real gap, kept visible rather than hidden.

CREATE TABLE bundle_days (
    trade_date  TEXT    PRIMARY KEY CHECK (date(trade_date) IS trade_date),
    status      TEXT    NOT NULL CHECK (status IN ('ok', 'no_file')),
    raw_file_id INTEGER REFERENCES raw_files(id),
    checked_at  INTEGER NOT NULL CHECK (checked_at > 0),
    CHECK ((status = 'ok') = (raw_file_id IS NOT NULL))
) STRICT;
