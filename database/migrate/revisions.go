package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	atlas "ariga.io/atlas/sql/migrate"
)

// This is storage for Atlas's public RevisionReadWriter contract, not a migration
// engine. Atlas owns version ordering, checksums, partial hashes and execution.
type queryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}
type revisions struct {
	q     queryer
	table string
	dir   atlas.Dir
}

var _ atlas.RevisionReadWriter = revisions{}

func (r revisions) Ident() *atlas.TableIdent {
	return &atlas.TableIdent{Name: r.table, Schema: "public"}
}
func (r revisions) ensure(ctx context.Context) error {
	_, e := r.q.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS public.`+r.table+` (version TEXT COLLATE "C" PRIMARY KEY, revision JSONB NOT NULL)`)
	return e
}
func (r revisions) ReadRevisions(ctx context.Context) ([]*atlas.Revision, error) {
	rows, e := r.q.QueryContext(ctx, `SELECT revision FROM public.`+r.table+` ORDER BY version`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []*atlas.Revision{}
	for rows.Next() {
		var b []byte
		var revision atlas.Revision
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		if e = decodeRevision(b, &revision); e != nil {
			return nil, e
		}
		if r.dir != nil {
			files, _ := r.dir.Files()
			sum, e := r.dir.Checksum()
			if e != nil {
				return nil, e
			}
			matched := false
			for _, file := range files {
				if file.Version() == revision.Version {
					hash, e := sum.SumByName(file.Name())
					if e != nil || hash != revision.Hash {
						return nil, ErrIntegrity
					}
					matched = true
				}
			}
			if !matched {
				return nil, ErrIntegrity
			}
		}
		out = append(out, &revision)
	}
	return out, rows.Err()
}

// Revision.Hash has json:"-" upstream; keep it explicitly alongside the native
// record so Atlas can check the applied file's checksum on subsequent runs.
type persistedRevision struct {
	*atlas.Revision
	Type          uint
	Hash          string
	PartialHashes []string
}

func decodeRevision(b []byte, revision *atlas.Revision) error {
	var stored persistedRevision
	if e := json.Unmarshal(b, &stored); e != nil {
		return e
	}
	if stored.Revision == nil {
		return errors.New("migrate: malformed revision")
	}
	*revision = *stored.Revision
	revision.Hash = stored.Hash
	revision.PartialHashes = stored.PartialHashes
	revision.Type = atlas.RevisionType(stored.Type)
	return nil
}
func (r revisions) ReadRevision(ctx context.Context, version string) (*atlas.Revision, error) {
	var b []byte
	e := r.q.QueryRowContext(ctx, `SELECT revision FROM public.`+r.table+` WHERE version=$1`, version).Scan(&b)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, atlas.ErrRevisionNotExist
	}
	if e != nil {
		return nil, e
	}
	var revision atlas.Revision
	e = decodeRevision(b, &revision)
	return &revision, e
}
func (r revisions) WriteRevision(ctx context.Context, revision *atlas.Revision) error {
	if revision.Hash == "" && r.dir != nil {
		files, _ := r.dir.Files()
		sum, e := r.dir.Checksum()
		if e != nil {
			return e
		}
		for _, file := range files {
			if file.Version() == revision.Version {
				revision.Hash, e = sum.SumByName(file.Name())
				if e != nil {
					return e
				}
			}
		}
	}
	b, e := json.Marshal(persistedRevision{revision, uint(revision.Type), revision.Hash, revision.PartialHashes})
	if e != nil {
		return e
	}
	_, e = r.q.ExecContext(ctx, `INSERT INTO public.`+r.table+`(version,revision) VALUES($1,$2) ON CONFLICT(version) DO UPDATE SET revision=EXCLUDED.revision`, revision.Version, b)
	return e
}
func (r revisions) DeleteRevision(ctx context.Context, version string) error {
	_, e := r.q.ExecContext(ctx, `DELETE FROM public.`+r.table+` WHERE version=$1`, version)
	return e
}
