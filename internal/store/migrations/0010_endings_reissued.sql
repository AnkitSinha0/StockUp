-- security_endings gains two kinds for a company that reappears under a new ISIN of
-- the same issuer (a consolidation or capital reduction with a trading pause):
--   reissued          the price confirms a plain share-count change: the holder's money
--                     carried over, as at the last price;
--   reissued_unvalued the new line's price fits no plain change (often an insolvency
--                     restructuring that wiped out old holders): valued per config.
-- SQLite can't change a CHECK in place; the table is derived and rebuilt by
-- `stockup endings build`, so it is recreated empty.
DROP TABLE security_endings;
CREATE TABLE security_endings (
    security_id     INTEGER PRIMARY KEY REFERENCES securities(security_id),
    last_trade_date TEXT    NOT NULL CHECK (date(last_trade_date) IS last_trade_date),
    last_close      REAL    NOT NULL CHECK (last_close > 0),
    last_symbol     TEXT    NOT NULL,
    kind            TEXT    NOT NULL CHECK (kind IN ('delisted_voluntary', 'delisted_compulsory', 'liquidated',
                        'merged', 'relisted', 'reissued', 'reissued_unvalued', 'suspended', 'unexplained')),
    -- What a holder got, as a share of the last close: 1 = the last price, 0 = nothing.
    terminal_ratio  REAL    NOT NULL CHECK (terminal_ratio >= 0),
    event_date      TEXT    CHECK (event_date IS NULL OR date(event_date) IS event_date), -- delisting date, scheme ex-date, relisting
    successor_id    INTEGER REFERENCES securities(security_id),                            -- relisted or reissued as this security
    evidence        TEXT    NOT NULL                                                       -- where the verdict came from, in words
) STRICT;
