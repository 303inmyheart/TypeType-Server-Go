package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// FirstServiceID is the first id given to a plugin service; built-in services stay below it.
const FirstServiceID = 1000

const (
	TierOfficial  = "official"
	TierCommunity = "community"
	TierLocal     = "local"
)

// Build is one stored version of a plugin: its code and where it came from.
type Build struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Commit  string `json:"commit"`
	wasm    []byte
}

type record struct {
	ID         string
	ServiceID  int
	Tier       string
	SourceURL  string
	Repository string
	Attested   bool
	Current    Build
	Previous   *Build
	Enabled    bool
	Quarantine bool
	Policy     Policy
	Settings   map[string]any
	LastError  string
	Installed  int64
	Updated    int64
}

type store struct{ db *pgxpool.Pool }

// serviceID returns the plugin's service id, allocating one the first time. Ids are never reused, so links and
// history that name a service keep pointing at the same plugin across reinstalls.
func (s *store) serviceID(ctx context.Context, id string) (int, error) {
	var sid int
	err := s.db.QueryRow(ctx, `INSERT INTO plugin_service_ids (plugin_id, service_id)
SELECT $1, GREATEST($2 - 1, COALESCE(MAX(service_id), 0)) + 1 FROM plugin_service_ids
ON CONFLICT (plugin_id) DO UPDATE SET plugin_id = EXCLUDED.plugin_id RETURNING service_id`, id, FirstServiceID).Scan(&sid)
	return sid, err
}

const recordColumns = `p.id, s.service_id, p.tier, p.source_url, p.repository, p.attested, p.version, p.sha256, p.commit_sha, p.wasm,
p.previous_version, p.previous_sha256, p.previous_commit_sha, p.previous_wasm, p.enabled, p.quarantined, p.approved_policy,
p.settings, p.last_error, p.installed_at, p.updated_at`

func scanRecord(row pgx.Row) (*record, error) {
	r := &record{}
	var pv, ps, pc *string
	var pw []byte
	var policy, settings []byte
	err := row.Scan(&r.ID, &r.ServiceID, &r.Tier, &r.SourceURL, &r.Repository, &r.Attested, &r.Current.Version, &r.Current.SHA256,
		&r.Current.Commit, &r.Current.wasm, &pv, &ps, &pc, &pw, &r.Enabled, &r.Quarantine, &policy, &settings, &r.LastError,
		&r.Installed, &r.Updated)
	if err != nil {
		return nil, err
	}
	if pv != nil && ps != nil && len(pw) > 0 {
		r.Previous = &Build{Version: *pv, SHA256: *ps, wasm: pw}
		if pc != nil {
			r.Previous.Commit = *pc
		}
	}
	json.Unmarshal(policy, &r.Policy)
	if json.Unmarshal(settings, &r.Settings) != nil || r.Settings == nil {
		r.Settings = map[string]any{}
	}
	return r, nil
}

func (s *store) all(ctx context.Context) ([]*record, error) {
	rows, err := s.db.Query(ctx, "SELECT "+recordColumns+" FROM plugins p JOIN plugin_service_ids s ON s.plugin_id = p.id ORDER BY p.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*record
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *store) get(ctx context.Context, id string) (*record, error) {
	r, err := scanRecord(s.db.QueryRow(ctx, "SELECT "+recordColumns+" FROM plugins p JOIN plugin_service_ids s ON s.plugin_id = p.id WHERE p.id = $1", id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// save writes the whole record; the previous build is kept as given.
func (s *store) save(ctx context.Context, r *record) error {
	policy, _ := json.Marshal(r.Policy)
	settings, _ := json.Marshal(r.Settings)
	var pv, ps, pc *string
	var pw []byte
	if r.Previous != nil {
		pv, ps, pc, pw = &r.Previous.Version, &r.Previous.SHA256, &r.Previous.Commit, r.Previous.wasm
	}
	r.Updated = time.Now().UnixMilli()
	if r.Installed == 0 {
		r.Installed = r.Updated
	}
	_, err := s.db.Exec(ctx, `INSERT INTO plugins (id, tier, source_url, repository, attested, version, sha256, commit_sha, wasm,
previous_version, previous_sha256, previous_commit_sha, previous_wasm, enabled, quarantined, approved_policy, settings, last_error,
installed_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
ON CONFLICT (id) DO UPDATE SET tier = $2, source_url = $3, repository = $4, attested = $5, version = $6, sha256 = $7,
commit_sha = $8, wasm = $9, previous_version = $10, previous_sha256 = $11, previous_commit_sha = $12, previous_wasm = $13,
enabled = $14, quarantined = $15, approved_policy = $16, settings = $17, last_error = $18, updated_at = $20`,
		r.ID, r.Tier, r.SourceURL, r.Repository, r.Attested, r.Current.Version, r.Current.SHA256, r.Current.Commit, r.Current.wasm,
		pv, ps, pc, pw, r.Enabled, r.Quarantine, policy, settings, r.LastError, r.Installed, r.Updated)
	return err
}

func (s *store) setState(ctx context.Context, id string, enabled, quarantined bool, lastError string) error {
	_, err := s.db.Exec(ctx, "UPDATE plugins SET enabled = $2, quarantined = $3, last_error = $4, updated_at = $5 WHERE id = $1",
		id, enabled, quarantined, lastError, time.Now().UnixMilli())
	return err
}

func (s *store) remove(ctx context.Context, id string) error {
	_, err := s.db.Exec(ctx, "DELETE FROM plugins WHERE id = $1", id)
	return err
}

// Source is an index the server reads plugins from.
type Source struct {
	URL          string `json:"url"`
	Tier         string `json:"tier"`
	Enabled      bool   `json:"enabled"`
	Acknowledged *int64 `json:"acknowledgedAt"`
}

func (s *store) seedSources(ctx context.Context, official, community string) error {
	for _, src := range []Source{{URL: official, Tier: TierOfficial, Enabled: true}, {URL: community, Tier: TierCommunity}} {
		if src.URL == "" {
			continue
		}
		if _, err := s.db.Exec(ctx, "INSERT INTO plugin_sources (url, tier, enabled) VALUES ($1, $2, $3) ON CONFLICT (url) DO NOTHING",
			src.URL, src.Tier, src.Enabled); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) sources(ctx context.Context) ([]Source, error) {
	rows, err := s.db.Query(ctx, "SELECT url, tier, enabled, acknowledged_at FROM plugin_sources ORDER BY tier DESC, url")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Source{}
	for rows.Next() {
		var src Source
		if err := rows.Scan(&src.URL, &src.Tier, &src.Enabled, &src.Acknowledged); err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

func (s *store) setSource(ctx context.Context, url string, enabled bool) error {
	q := "UPDATE plugin_sources SET enabled = $2 WHERE url = $1"
	if enabled {
		q = "UPDATE plugin_sources SET enabled = $2, acknowledged_at = COALESCE(acknowledged_at, $3) WHERE url = $1"
		_, err := s.db.Exec(ctx, q, url, enabled, time.Now().UnixMilli())
		return err
	}
	_, err := s.db.Exec(ctx, q, url, enabled)
	return err
}

// systemOn reads the server-wide plugin switch; a server that never turned plugins on has no row and keeps them off.
func (s *store) systemOn(ctx context.Context) (bool, error) {
	var on bool
	err := s.db.QueryRow(ctx, "SELECT enabled FROM plugin_system WHERE id = 1").Scan(&on)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return on, err
}

func (s *store) setSystem(ctx context.Context, on bool) error {
	_, err := s.db.Exec(ctx, `INSERT INTO plugin_system (id, enabled, changed_at) VALUES (1, $1, $2)
ON CONFLICT (id) DO UPDATE SET enabled = EXCLUDED.enabled, changed_at = EXCLUDED.changed_at`, on, time.Now().UnixMilli())
	return err
}
