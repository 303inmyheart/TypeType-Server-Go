package plugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Icon is the catalog icon an index pins for a plugin, at the commit of its newest release.
type Icon struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

const (
	maxIconBytes  = 64 << 10
	minIconSide   = 64
	maxIconSide   = 512
	maxIconCached = 256
)

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// checkIcon accepts what the index accepts: a square PNG, 64 to 512 pixels wide, at most 64 KiB. SVG never passes,
// because it can carry scripts.
func checkIcon(b []byte) error {
	if len(b) > maxIconBytes || len(b) < 24 || !bytes.HasPrefix(b, pngSignature) || string(b[12:16]) != "IHDR" {
		return errors.New("the icon is not a PNG of at most 64 KiB")
	}
	w, h := binary.BigEndian.Uint32(b[16:20]), binary.BigEndian.Uint32(b[20:24])
	if w != h || w < minIconSide || w > maxIconSide {
		return fmt.Errorf("the icon is %dx%d, not a square of %d to %d pixels", w, h, minIconSide, maxIconSide)
	}
	return nil
}

// icon downloads an index icon once and keeps it by hash; a file that changed since the index pinned it is refused.
func (c *catalog) icon(ctx context.Context, ic *Icon) ([]byte, error) {
	if ic == nil {
		return nil, nil
	}
	if !strings.HasPrefix(ic.URL, "https://") {
		return nil, errors.New("icon must be served over https")
	}
	key := strings.ToLower(ic.SHA256)
	c.mu.Lock()
	b, ok := c.icons[key]
	c.mu.Unlock()
	if ok {
		return b, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ic.URL, nil)
	res, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("icon answered %d", res.StatusCode)
	}
	b, err = io.ReadAll(io.LimitReader(res.Body, maxIconBytes+1))
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != key {
		return nil, errors.New("icon sha256 does not match the index")
	}
	if err := checkIcon(b); err != nil {
		return nil, err
	}
	c.mu.Lock()
	if len(c.icons) >= maxIconCached {
		clear(c.icons)
	}
	c.icons[key] = b
	c.mu.Unlock()
	return b, nil
}

// IconVersion names the icon of an installed plugin service, or is empty when it has none.
func (m *Manager) IconVersion(serviceID int) string {
	if m == nil {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.icons[serviceID]
}

// Icon returns the stored icon of an installed plugin service.
func (m *Manager) Icon(ctx context.Context, serviceID int) ([]byte, error) {
	if m == nil || m.st.db == nil {
		return nil, nil
	}
	var b []byte
	err := m.st.db.QueryRow(ctx, `SELECT p.icon FROM plugins p JOIN plugin_service_ids s ON s.plugin_id = p.id
WHERE s.service_id = $1 AND p.icon IS NOT NULL`, serviceID).Scan(&b)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

func (m *Manager) storeIcon(ctx context.Context, id string, e *Entry) {
	b, err := m.cat.icon(ctx, e.Icon)
	if err != nil {
		m.log.Warn("plugin_icon", "plugin", id, "err", err)
	}
	if _, err := m.st.db.Exec(ctx, "UPDATE plugins SET icon = $2 WHERE id = $1", id, b); err != nil {
		m.log.Warn("plugin_icon", "plugin", id, "err", err)
	}
	m.loadIcons(ctx)
}

func (m *Manager) loadIcons(ctx context.Context) {
	rows, err := m.st.db.Query(ctx, `SELECT s.service_id, encode(sha256(p.icon), 'hex') FROM plugins p
JOIN plugin_service_ids s ON s.plugin_id = p.id WHERE p.icon IS NOT NULL`)
	if err != nil {
		m.log.Warn("plugin_icons", "err", err)
		return
	}
	defer rows.Close()
	icons := map[int]string{}
	for rows.Next() {
		var sid int
		var sum string
		if rows.Scan(&sid, &sum) == nil {
			icons[sid] = sum[:16]
		}
	}
	m.mu.Lock()
	m.icons = icons
	m.mu.Unlock()
}

// IconPath is where the apps load an installed plugin icon from; the version makes it safe to cache for good.
func IconPath(serviceID int, version string) string {
	if version == "" {
		return ""
	}
	return fmt.Sprintf("/plugins/icons/%d?v=%s", serviceID, version)
}

// inlineIcons puts each catalog icon in the answer itself, so the admin's browser never contacts the index host.
func (m *Manager) inlineIcons(ctx context.Context, entries []CatalogEntry) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i := range entries {
		if entries[i].Icon == nil {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func(e *CatalogEntry) {
			defer func() { <-slots; wg.Done() }()
			b, err := m.cat.icon(ctx, e.Icon)
			if err != nil || b == nil {
				return
			}
			e.IconData = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
		}(&entries[i])
	}
	wg.Wait()
}
