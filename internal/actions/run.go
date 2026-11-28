package actions

import (
	"context"
	"fmt"
	"strings"

	"github.com/AnkitSinha0/stockup/internal/bundle"
	"github.com/AnkitSinha0/stockup/internal/bundlesync"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/raw"
)

// Summary of one IngestPending run.
type Summary struct {
	Bundles, Notices, NewNotices, Unresolved, Unparsed, IndexRows, Flags, Bad, Estimated int
	EmptyMembers                                                                         int // 0-byte bc/pd files
}

// IngestPending ingests every downloaded bundle not ingested yet, oldest first, reading
// from the raw store. Bundles newer than the newest stored price day are left for later,
// since their symbols can't be resolved yet.
func (in *Ingester) IngestPending(ctx context.Context, rs *raw.Store, log func(string, ...any)) (Summary, error) {
	var sum Summary
	rows, err := in.DB.QueryContext(ctx, `SELECT d.trade_date FROM bundle_days d
		WHERE d.status = 'ok'
		  AND d.trade_date <= (SELECT MAX(trade_date) FROM price_files)
		  AND d.trade_date > COALESCE((SELECT MAX(trade_date) FROM bundle_files), '')
		ORDER BY d.trade_date`)
	if err != nil {
		return sum, err
	}
	var days []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			rows.Close()
			return sum, err
		}
		days = append(days, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return sum, err
	}
	for _, d := range days {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		f, body, ok, err := rs.Latest(ctx, bundlesync.Source, d)
		if err != nil {
			return sum, err
		}
		if !ok {
			return sum, fmt.Errorf("bundle %s is marked downloaded but isn't in the raw store", d)
		}
		b, err := bundle.Open(body, pit.MustDate(d))
		if err != nil {
			return sum, fmt.Errorf("%s (%s): %w", d, f.RelPath, err)
		}
		res, err := in.Ingest(ctx, f.ID, b)
		if err != nil {
			return sum, err
		}
		if res.Already {
			continue
		}
		sum.Bundles++
		sum.Notices += res.Notices
		sum.NewNotices += res.NewNotices
		sum.Unresolved += res.Unresolved
		sum.Unparsed += res.Unparsed
		sum.IndexRows += res.IndexRows
		sum.Flags += res.Flags
		sum.Bad += res.Bad
		if res.Estimated {
			sum.Estimated++
		}
		sum.EmptyMembers += len(res.Empty)
		if log != nil && (res.Unparsed > 0 || res.Bad > 0 || res.Estimated || len(res.Empty) > 0) {
			note := ""
			if res.Estimated {
				note = " (publish time estimated)"
			}
			if len(res.Empty) > 0 {
				note += fmt.Sprintf(" (empty file: %s)", strings.Join(res.Empty, ", "))
			}
			log("%s  %d new notice(s), %d unparsed, %d bad row(s)%s", d, res.NewNotices, res.Unparsed, res.Bad, note)
		}
	}
	return sum, nil
}
