-- Index history from files the user downloads from niftyindices.com (one year per
-- file; its data feed needs a login, so stockUp doesn't fetch it). Each file is copied
-- into the raw store first (source 'niftyindices'); this table is rebuilt from those.
--   price:            the price index (file "..._Historical_PR_...", open/high/low/close)
--   total_return:     TRI, dividends reinvested (file "..._Historical_TR_...")
--   net_total_return: TRI after dividend tax (same TR file)
-- See Market/Lesson14.
CREATE TABLE index_history (
    name        TEXT    NOT NULL,             -- as in the file, e.g. "NIFTY 50"
    series      TEXT    NOT NULL CHECK (series IN ('price', 'total_return', 'net_total_return')),
    trade_date  TEXT    NOT NULL CHECK (date(trade_date) IS trade_date),
    open        REAL,
    high        REAL,
    low         REAL,
    close       REAL    NOT NULL CHECK (close > 0),
    raw_file_id INTEGER NOT NULL REFERENCES raw_files(id),
    PRIMARY KEY (name, series, trade_date)
) STRICT;
