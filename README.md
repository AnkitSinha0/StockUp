# StockUp

A long-term stock-selection engine for NSE stocks, written in Go. In order, it:
- refuses likely losers (governance, accounting and distress red flags);
- ranks the rest on value, quality, momentum and low volatility;
- proves itself on a fake-money paper ledger before any real money.

Every fact is stored point-in-time: what it describes, and when the public could first know it. Backtests therefore can't see the future, and delisted companies stay in the data.

- What it builds and the lines it doesn't cross: [SPEC.md](SPEC.md).
- Build plan: [CLAUDE.md](CLAUDE.md).
- Why each design choice was made: [DECISIONS.md](DECISIONS.md).
- Stock-market lessons and glossary: [Market/](Market/).

```
go build -o bin/stockup ./cmd/stockup
./bin/stockup config check
./bin/stockup migrate
```

**Status:** Phase 0 (foundation) done. Next: NSE daily price files.

**Not investment advice.** This repository contains code and methodology only. It publishes no stock recommendations and no exchange data.
