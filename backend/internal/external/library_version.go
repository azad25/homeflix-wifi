package external

import (
	"fmt"
	"hash/fnv"
)

// LibraryVersion fingerprints what TVs can browse from the ISP catalog:
// titles (added or removed), matched artwork and details, and which sources
// are on and shown on TVs. Set by RegisterTV; nil when ISP storage is off.
// The server folds it into GET /api/library/version, so idle TVs rebuild
// their rows only when something changed.
var LibraryVersion func() string

func (s *service) libraryVersion() string {
	h := fnv.New64a()
	var n, last, art int64
	if row := s.db.Raw("SELECT COUNT(*), coalesce(MAX(id),0) FROM external_titles").Row(); row.Scan(&n, &last) == nil {
		fmt.Fprintf(h, "t:%d:%d;", n, last)
	}
	if row := s.db.Raw("SELECT COUNT(*), coalesce(SUM(length(coalesce(poster,''))+length(coalesce(backdrop,''))+length(coalesce(logo,''))+length(coalesce(overview,''))),0) FROM external_metadata").Row(); row.Scan(&n, &art) == nil {
		fmt.Fprintf(h, "m:%d:%d;", n, art)
	}
	var sources []Source
	if s.db.Find(&sources).Error == nil {
		for _, src := range sources {
			fmt.Fprintf(h, "s:%d:%t:%t:%+v;", src.ID, src.Enabled, src.Offline, src.Visibility)
		}
	}
	return fmt.Sprintf("%016x", h.Sum64())
}
