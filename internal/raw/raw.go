// Package raw keeps every downloaded file exactly as received and registers it.
//
// Rules:
//   - A saved file is never modified, moved or deleted by stockUp. Files are written
//     once, made read-only, and their sha256 is recorded in raw_files.
//   - Bytes are stored as received. Nothing converts line endings or encodings on the
//     way in (a CRLF→LF "cleanup" would change the hash and the evidence).
//   - The same bytes for the same (source, key) are stored once. Different bytes for a
//     key that already exists (e.g. a corrected bhavcopy) become the next version; the
//     old version stays.
package raw

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var (
	sourceRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	keyRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	extRe    = regexp.MustCompile(`^(\.[a-z0-9]{1,8})*$`)
)

// Store saves files under Dir and registers them in DB.
type Store struct {
	Dir string
	DB  *sql.DB
	Now func() time.Time
}

// File is one registered raw file.
type File struct {
	ID        int64
	Source    string
	Key       string
	Version   int
	URL       string
	RelPath   string // relative to Store.Dir, forward slashes
	SHA256    string
	Size      int64
	FetchedAt time.Time
	Duplicate bool // Save only: these exact bytes were already stored
}

// Save stores body as the newest version of (source, key) unless identical bytes are
// already stored for that key, in which case the existing file is returned.
// ext is the file extension including the dot, e.g. ".csv" or ".zip".
func (s *Store) Save(ctx context.Context, source, key, url, ext string, body []byte) (File, error) {
	if !sourceRe.MatchString(source) {
		return File{}, fmt.Errorf("raw source %q: want lowercase letters, digits, underscores", source)
	}
	if !keyRe.MatchString(key) || len(key) > 100 {
		return File{}, fmt.Errorf("raw key %q: want letters, digits, '.', '_' or '-' (no slashes)", key)
	}
	if !extRe.MatchString(ext) {
		return File{}, fmt.Errorf("raw ext %q: want e.g. .csv or .csv.zip", ext)
	}
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])

	if f, err := s.byHash(ctx, source, key, hash); err == nil {
		f.Duplicate = true
		return f, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return File{}, err
	}

	var version int
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(version), 0) + 1 FROM raw_files WHERE source = ? AND logical_key = ?`,
		source, key).Scan(&version); err != nil {
		return File{}, err
	}
	rel := fmt.Sprintf("%s/%s/v%03d-%s%s", source, key, version, hash[:12], ext)
	abs := filepath.Join(s.Dir, filepath.FromSlash(rel))
	if err := writeOnce(abs, body); err != nil {
		return File{}, err
	}

	now := s.now()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO raw_files
		(source, logical_key, version, url, rel_path, sha256, size_bytes, fetched_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		source, key, version, nullable(url), rel, hash, len(body), now.Unix())
	if err != nil {
		// The file is on disk but unregistered. Leave it: deleting evidence is worse than
		// an orphan, and Verify reports orphans.
		return File{}, fmt.Errorf("register %s: %w", rel, err)
	}
	id, _ := res.LastInsertId()
	return File{ID: id, Source: source, Key: key, Version: version, URL: url, RelPath: rel,
		SHA256: hash, Size: int64(len(body)), FetchedAt: time.Unix(now.Unix(), 0).UTC()}, nil
}

// writeOnce writes to a .part file, flushes it to disk, then renames it into place.
// It refuses to replace an existing file (os.Rename on Windows would overwrite it).
func writeOnce(abs string, body []byte) error {
	if _, err := os.Stat(abs); err == nil {
		return fmt.Errorf("raw file %s already exists; refusing to overwrite", abs)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	part := abs + ".part"
	_ = os.Remove(part) // a leftover from a crash is incomplete by definition
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(body); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(part, abs); err != nil {
		return err
	}
	// Read-only: on Windows this sets the read-only attribute, so an editor or a stray
	// script can't silently change the evidence.
	return os.Chmod(abs, 0o444)
}

func (s *Store) byHash(ctx context.Context, source, key, hash string) (File, error) {
	var f File
	var url sql.NullString
	var fetched int64
	err := s.DB.QueryRowContext(ctx, `SELECT id, version, url, rel_path, size_bytes, fetched_at
		FROM raw_files WHERE source = ? AND logical_key = ? AND sha256 = ?`, source, key, hash).
		Scan(&f.ID, &f.Version, &url, &f.RelPath, &f.Size, &fetched)
	if err != nil {
		return File{}, err
	}
	f.Source, f.Key, f.SHA256, f.URL = source, key, hash, url.String
	f.FetchedAt = time.Unix(fetched, 0).UTC()
	return f, nil
}

// Latest returns the newest stored version of (source, key) and its bytes, re-checked
// against the recorded hash. ok is false if nothing is stored for that key.
func (s *Store) Latest(ctx context.Context, source, key string) (f File, body []byte, ok bool, err error) {
	var url sql.NullString
	var fetched int64
	err = s.DB.QueryRowContext(ctx, `SELECT id, version, url, rel_path, sha256, size_bytes, fetched_at
		FROM raw_files WHERE source = ? AND logical_key = ? ORDER BY version DESC LIMIT 1`, source, key).
		Scan(&f.ID, &f.Version, &url, &f.RelPath, &f.SHA256, &f.Size, &fetched)
	if errors.Is(err, sql.ErrNoRows) {
		return File{}, nil, false, nil
	}
	if err != nil {
		return File{}, nil, false, err
	}
	f.Source, f.Key, f.URL, f.FetchedAt = source, key, url.String, time.Unix(fetched, 0).UTC()
	body, err = os.ReadFile(filepath.Join(s.Dir, filepath.FromSlash(f.RelPath)))
	if err != nil {
		return File{}, nil, false, fmt.Errorf("raw file %s: %w", f.RelPath, err)
	}
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != f.SHA256 {
		return File{}, nil, false, fmt.Errorf("raw file %s changed on disk since it was saved; run `stockup raw verify`", f.RelPath)
	}
	return f, body, true, nil
}

// Read returns a registered file by id and its bytes, re-checked against the recorded hash.
func (s *Store) Read(ctx context.Context, id int64) (File, []byte, error) {
	var f File
	var url sql.NullString
	var fetched int64
	err := s.DB.QueryRowContext(ctx, `SELECT id, source, logical_key, version, url, rel_path, sha256, size_bytes, fetched_at
		FROM raw_files WHERE id = ?`, id).
		Scan(&f.ID, &f.Source, &f.Key, &f.Version, &url, &f.RelPath, &f.SHA256, &f.Size, &fetched)
	if err != nil {
		return File{}, nil, fmt.Errorf("raw file %d: %w", id, err)
	}
	f.URL, f.FetchedAt = url.String, time.Unix(fetched, 0).UTC()
	body, err := os.ReadFile(filepath.Join(s.Dir, filepath.FromSlash(f.RelPath)))
	if err != nil {
		return File{}, nil, fmt.Errorf("raw file %s: %w", f.RelPath, err)
	}
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != f.SHA256 {
		return File{}, nil, fmt.Errorf("raw file %s changed on disk since it was saved; run `stockup raw verify`", f.RelPath)
	}
	return f, body, nil
}

// Problem is one integrity failure found by Verify.
type Problem struct {
	RelPath string
	Issue   string
}

// Verify re-hashes every registered file and lists files on disk that aren't
// registered. A clean store returns no problems.
func (s *Store) Verify(ctx context.Context) (checked int, problems []Problem, err error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT rel_path, sha256, size_bytes FROM raw_files ORDER BY id`)
	if err != nil {
		return 0, nil, err
	}
	registered := map[string]bool{}
	type rec struct {
		rel, hash string
		size      int64
	}
	var recs []rec
	for rows.Next() {
		var r rec
		if err := rows.Scan(&r.rel, &r.hash, &r.size); err != nil {
			rows.Close()
			return 0, nil, err
		}
		recs = append(recs, r)
		registered[r.rel] = true
	}
	if err := rows.Close(); err != nil {
		return 0, nil, err
	}

	for _, r := range recs {
		checked++
		got, size, err := hashFile(filepath.Join(s.Dir, filepath.FromSlash(r.rel)))
		switch {
		case errors.Is(err, os.ErrNotExist):
			problems = append(problems, Problem{r.rel, "registered but missing on disk"})
		case err != nil:
			problems = append(problems, Problem{r.rel, err.Error()})
		case got != r.hash || size != r.size:
			problems = append(problems, Problem{r.rel, fmt.Sprintf("content changed: sha256 %s… now, %s… when saved", got[:12], r.hash[:12])})
		}
	}

	if _, statErr := os.Stat(s.Dir); errors.Is(statErr, os.ErrNotExist) {
		return checked, problems, nil
	}
	err = filepath.WalkDir(s.Dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(s.Dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !registered[rel] {
			problems = append(problems, Problem{rel, "on disk but not registered (orphan or partial download)"})
		}
		return nil
	})
	return checked, problems, err
}

func hashFile(p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
