package filingsync

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/resultlist"
)

// Ingest rebuilds everything from the raw store without downloading: every stored list
// version (oldest first, so each filing keeps the row NSE first showed), every stored XBRL
// file not yet parsed by the current parser, and the security of filings still unmatched
// (a company's filing can precede its first trading day).
func (s *Syncer) Ingest(ctx context.Context, sum *Summary) error {
	lists, err := s.rawFiles(ctx, ListSource, false)
	if err != nil {
		return err
	}
	for _, id := range lists {
		f, body, err := s.Raw.Read(ctx, id)
		if err != nil {
			return err
		}
		j, err := jobFromKey(f.Key)
		if err != nil {
			return fmt.Errorf("%s: %w", f.RelPath, err)
		}
		n, err := s.ingestList(ctx, j, f, body)
		if err != nil {
			return err
		}
		sum.ListRows += n
	}
	if n, err := s.ResolveMissing(ctx); err != nil {
		return err
	} else if n > 0 {
		s.log("matched %d more filing(s) to a security", n)
	}

	docs, err := s.rawFiles(ctx, DocSource, true)
	if err != nil {
		return err
	}
	for i, id := range docs {
		if ctx.Err() != nil {
			sum.StoppedFor = "interrupted"
			return nil
		}
		var v sql.NullInt64
		err := s.DB.QueryRowContext(ctx, `SELECT parser_version FROM xbrl_parses WHERE raw_file_id = ?`, id).Scan(&v)
		if err == nil && v.Int64 == ParserVersion {
			continue
		}
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		f, body, err := s.Raw.Read(ctx, id)
		if err != nil {
			return err
		}
		if err := s.markDoc(ctx, pendingDoc{name: f.Key, url: f.URL}, "ok", f.ID); err != nil {
			return err
		}
		if err := s.parse(ctx, f, f.Key, body, sum); err != nil {
			return err
		}
		if (i+1)%2000 == 0 {
			s.log("  parsed %d of %d stored files", i+1, len(docs))
		}
	}
	return nil
}

// rawFiles lists a source's raw file ids in id order; latestOnly keeps each key's newest
// version.
func (s *Syncer) rawFiles(ctx context.Context, source string, latestOnly bool) ([]int64, error) {
	q := `SELECT id FROM raw_files WHERE source = ? ORDER BY id`
	if latestOnly {
		q = `SELECT MAX(id) FROM raw_files WHERE source = ? GROUP BY logical_key ORDER BY MAX(id)`
	}
	rows, err := s.DB.QueryContext(ctx, q, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ResolveMissing tries again to match unmatched filings to a security.
func (s *Syncer) ResolveMissing(ctx context.Context) (int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, symbol, COALESCE(isin, ''), period_to, available_at
		FROM result_filings WHERE security_id IS NULL`)
	if err != nil {
		return 0, err
	}
	type todo struct {
		id   int64
		row  resultlist.Row
		hasT bool
	}
	var list []todo
	for rows.Next() {
		var t todo
		var avail sql.NullInt64
		if err := rows.Scan(&t.id, &t.row.Symbol, &t.row.ISIN, &t.row.To, &avail); err != nil {
			rows.Close()
			return 0, err
		}
		if avail.Valid {
			t.row.Broadcast = pit.FromUnix(avail.Int64)
		}
		list = append(list, t)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	n := 0
	for _, t := range list {
		sec, by, err := resolve(ctx, s.DB, t.row)
		if err != nil {
			return n, err
		}
		if sec == nil {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE result_filings SET security_id = ?, resolved_by = ? WHERE id = ?`, sec, by, t.id); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// jobFromKey reverses ListJob.Key.
func jobFromKey(key string) (ListJob, error) {
	if m, ok := strings.CutPrefix(key, "integrated_"); ok {
		return ListJob{resultlist.Integrated, resultlist.IntegratedList, m}, validMonth(m)
	}
	if rest, ok := strings.CutPrefix(key, "results_"); ok {
		i := strings.LastIndex(rest, "_")
		if i > 0 {
			return ListJob{resultlist.Results, rest[:i], rest[i+1:]}, validMonth(rest[i+1:])
		}
	}
	return ListJob{}, fmt.Errorf("list key %q is not results_<period>_<YYYY-MM> or integrated_<YYYY-MM>", key)
}

func validMonth(m string) error {
	if _, err := time.Parse("2006-01", m); err != nil || len(m) != 7 {
		return fmt.Errorf("month %q is not YYYY-MM", m)
	}
	return nil
}
