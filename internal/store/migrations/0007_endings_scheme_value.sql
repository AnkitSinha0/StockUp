-- How each security that stopped trading ended (package endings), and what a holder
-- is assumed to have received. Derived; rebuilt as a whole by `stockup endings build`.
-- See Market/Lesson15.
CREATE TABLE security_endings (
    security_id     INTEGER PRIMARY KEY REFERENCES securities(security_id),
    last_trade_date TEXT    NOT NULL CHECK (date(last_trade_date) IS last_trade_date),
    last_close      REAL    NOT NULL CHECK (last_close > 0),
    last_symbol     TEXT    NOT NULL,
    kind            TEXT    NOT NULL CHECK (kind IN ('delisted_voluntary', 'delisted_compulsory', 'liquidated',
                        'merged', 'relisted', 'suspended', 'unexplained')),
    -- What a holder got, as a share of the last close: 1 = the last price, 0 = nothing.
    terminal_ratio  REAL    NOT NULL CHECK (terminal_ratio >= 0),
    event_date      TEXT    CHECK (event_date IS NULL OR date(event_date) IS event_date), -- delisting date, scheme ex-date, relisting
    successor_id    INTEGER REFERENCES securities(security_id),                            -- relisted under a new symbol
    evidence        TEXT    NOT NULL                                                       -- where the verdict came from, in words
) STRICT;

-- adjustments gains check_status 'scheme_value': a demerger-style scheme whose ex-date
-- open fell sharply. The holder received shares of the spun-off company, valued (the
-- usual market approximation) at the price drop, so the day is treated as value-neutral.
-- SQLite can't change a CHECK in place; the table is derived and rebuilt by
-- `stockup returns build`, so it is recreated empty.
DROP TABLE adjustments;
CREATE TABLE adjustments (
    security_id      INTEGER NOT NULL REFERENCES securities(security_id),
    ex_date          TEXT    NOT NULL CHECK (date(ex_date) IS ex_date),
    -- Multiplier on the number of shares held: 2.0 after a 1:1 bonus, 5.0 after a ₹10 → ₹2
    -- split, 0.1 after a ₹1 → ₹10 consolidation, 1.0 when only a dividend.
    share_factor     REAL    NOT NULL CHECK (share_factor > 0),
    -- Cash per share held before the ex-date. NULL with dividend_unknown = 1 when a
    -- dividend was announced without an amount.
    dividend_paise   INTEGER CHECK (dividend_paise IS NULL OR dividend_paise > 0),
    dividend_unknown INTEGER NOT NULL CHECK (dividend_unknown IN (0, 1)),
    -- Action kinds announced that day but not adjusted for (rights, scheme), comma list.
    unadjusted       TEXT,
    source           TEXT    NOT NULL CHECK (source IN ('notice', 'inferred')),
    -- Did the price move as the share factor says? (open on the ex-date ÷ previous close)
    --   confirmed: yes; exchange_flag: NSE's own ex-bonus flag (XB...) on that day says
    --   so, whatever the price did; mismatch: it moved as if nothing happened (not
    --   applied); ambiguous: too small a factor to tell; no_price: no trade around the
    --   date; not_checked: share factor 1; scheme_value: see above.
    check_status     TEXT    NOT NULL CHECK (check_status IN ('confirmed', 'exchange_flag', 'scheme_value', 'mismatch', 'ambiguous', 'no_price', 'not_checked')),
    observed_ratio   REAL,
    applied          INTEGER NOT NULL CHECK (applied IN (0, 1)),
    available_at     INTEGER NOT NULL, -- when the market could know (the notice's, or the ex-date's close if inferred)
    PRIMARY KEY (security_id, ex_date)
) STRICT;
