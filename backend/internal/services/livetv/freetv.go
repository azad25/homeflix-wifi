package livetv

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// InternationalCountry groups channels made for everyone rather than one
// country (world news, business, weather...). It is picked like a country in
// Settings > Live TV.
const InternationalCountry = "INT"

// FreeTVPlaylist is the Free-TV/IPTV playlist: a hand-curated list of
// channels that are free for everyone (over the air in their country, or
// free on the internet such as Pluto TV, Samsung TV Plus or Plex). Paid,
// adult, religious and political channels are not accepted there.
var FreeTVPlaylist = "https://raw.githubusercontent.com/Free-TV/IPTV/master/playlist.m3u8"

// m3uEntry is one #EXTINF + URL pair of an extended M3U playlist.
type m3uEntry struct {
	Name      string
	Attrs     map[string]string // lower-case keys: tvg-id, tvg-logo, tvg-country, group-title...
	URL       string
	UserAgent string
	Referrer  string
}

// parseM3UEntries reads every channel line of an extended M3U playlist.
func parseM3UEntries(r io.Reader) []m3uEntry {
	var out []m3uEntry
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	var pending *m3uEntry
	var ua, ref string
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "#EXTINF"):
			attrs := map[string]string{}
			head := line
			name := ""
			// The name follows the last comma outside the quoted attributes.
			if i := strings.LastIndex(line, `"`); i >= 0 {
				if j := strings.Index(line[i:], ","); j >= 0 {
					head, name = line[:i+j], line[i+j+1:]
				}
			} else if i := strings.Index(line, ","); i >= 0 {
				head, name = line[:i], line[i+1:]
			}
			for _, m := range attrRe.FindAllStringSubmatch(head, -1) {
				attrs[strings.ToLower(m[1])] = m[2]
			}
			pending = &m3uEntry{Name: strings.TrimSpace(name), Attrs: attrs}
		case strings.HasPrefix(line, "#EXTVLCOPT:http-user-agent="):
			ua = strings.TrimPrefix(line, "#EXTVLCOPT:http-user-agent=")
		case strings.HasPrefix(line, "#EXTVLCOPT:http-referrer="):
			ref = strings.TrimPrefix(line, "#EXTVLCOPT:http-referrer=")
		case line == "" || strings.HasPrefix(line, "#"):
		default:
			if pending == nil {
				continue
			}
			pending.URL, pending.UserAgent, pending.Referrer = line, ua, ref
			out = append(out, *pending)
			pending, ua, ref = nil, "", ""
		}
	}
	return out
}

func fetchM3UEntries(ctx context.Context, client *http.Client, url string) ([]m3uEntry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "HomeFlix-Server")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return parseM3UEntries(io.LimitReader(resp.Body, 16<<20)), nil
}

var (
	// Free-TV marks: Ⓖ geo-blocked, Ⓢ not HD, Ⓨ YouTube, Ⓣ Twitch.
	freeTVMarks = strings.NewReplacer("Ⓖ", "", "Ⓢ", "", "Ⓨ", "", "Ⓣ", "")
	reTvgID     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]*\.[a-z]{2,3}(@[A-Za-z0-9_-]+)?$`)
	reYTURL     = regexp.MustCompile(`^https?://(?:www\.|m\.)?youtube\.com/(@[A-Za-z0-9._-]{3,60}|channel/UC[A-Za-z0-9_-]{22})(?:/live)?/?$`)
)

// freeTVStream turns a playlist URL into a stream. Twitch, YouTube video
// links and anything that isn't plain HTTP(S) are not playable here.
func freeTVStream(e m3uEntry) (Stream, bool) {
	u := strings.TrimSpace(e.URL)
	if m := reYTURL.FindStringSubmatch(u); m != nil {
		return youtubeStream(strings.TrimPrefix(m[1], "channel/")), true
	}
	low := strings.ToLower(u)
	if !supportedScheme.MatchString(u) || strings.Contains(low, "youtube.com/") || strings.Contains(low, "youtu.be/") ||
		strings.Contains(low, "twitch.tv/") || strings.Contains(low, "dailymotion.com/") {
		return Stream{}, false
	}
	return Stream{URL: u, UserAgent: e.UserAgent, Referrer: e.Referrer}, true
}

// freeTVCategory guesses a category from a thematic group ("News (AR)",
// "Business"...); country groups give "general".
func freeTVCategory(group string) string {
	g := strings.ToLower(group)
	for _, k := range []struct{ word, cat string }{
		{"news", "news"}, {"business", "business"}, {"weather", "weather"}, {"music", "music"},
		{"sport", "sports"}, {"kids", "kids"}, {"documentar", "documentary"}, {"movie", "movies"},
		{"comedy", "comedy"}, {"cooking", "cooking"}, {"food", "cooking"}, {"travel", "travel"},
	} {
		if strings.Contains(g, k.word) {
			return k.cat
		}
	}
	return "general"
}

// freeTVCountryFromID: entries without tvg-country. Thematic groups ("News",
// "Weather"...) are made for everyone; a country group ("Lebanon") takes the
// country from the channel id ("MTVLebanon.lb").
func freeTVCountryFromID(group, id string) string {
	if freeTVCategory(group) == "general" && id != "" {
		base := id
		if i := strings.Index(base, "@"); i >= 0 {
			base = base[:i]
		}
		if i := strings.LastIndex(base, "."); i >= 0 && len(base)-i-1 == 2 {
			cc := strings.ToUpper(base[i+1:])
			if cc == "UK" {
				cc = "GB"
			}
			return cc
		}
	}
	return InternationalCountry
}

// mergeFreeTV adds the Free-TV playlist to the lineup: its streams become
// extra sources of channels already listed by iptv-org (same channel id, or
// same country and name) and the rest become channels of their own.
// Only the selected countries (InternationalCountry for channels made for
// everyone) and categories are kept; on-demand (VOD) groups are skipped.
func mergeFreeTV(cat *Catalog, entries []m3uEntry, raw map[string]rawChannel, countries, excluded map[string]bool) {
	byID := map[string]*Channel{}
	byName := map[string]*Channel{}
	for _, c := range cat.Channels {
		byID[c.ID] = c
		byName[c.Country+"|"+normName(c.Name)] = c
	}
	for _, e := range entries {
		group := e.Attrs["group-title"]
		if strings.HasPrefix(strings.ToUpper(group), "VOD") {
			continue
		}
		st, ok := freeTVStream(e)
		if !ok {
			continue
		}
		name := strings.TrimSpace(freeTVMarks.Replace(e.Name))
		if name == "" {
			continue
		}
		id := strings.TrimSpace(e.Attrs["tvg-id"])
		if !reTvgID.MatchString(id) {
			id = ""
		}
		// Already in the lineup under its iptv-org id: one more source.
		ch := byID[id]
		if ch == nil || id == "" {
			country := strings.ToUpper(strings.TrimSpace(e.Attrs["tvg-country"]))
			if country == "UK" {
				country = "GB"
			}
			if country == "" {
				country = freeTVCountryFromID(group, id)
			}
			if !countries[country] {
				continue
			}
			cats := []string{freeTVCategory(group)}
			if rc, ok := raw[id]; ok && id != "" {
				// iptv-org knows this channel: its adult/closed flags and
				// categories decide, as for the main list.
				if rc.IsNSFW || rc.Closed != nil {
					continue
				}
				if len(rc.Categories) > 0 {
					cats = rc.Categories
				}
			}
			skip := false
			for _, c := range cats {
				if c == "xxx" || excluded[strings.ToLower(c)] {
					skip = true
				}
			}
			if skip {
				continue
			}
			key := country + "|" + normName(name)
			ch = byName[key]
			if ch == nil {
				cid := id
				if cid == "" {
					h := sha1.Sum([]byte(strings.ToLower(key)))
					cid = "freetv-" + hex.EncodeToString(h[:6])
				}
				if byID[cid] != nil {
					continue
				}
				ch = &Channel{ID: cid, Name: name, Country: country, Categories: cats}
				cat.Channels = append(cat.Channels, ch)
				byID[cid] = ch
				byName[key] = ch
			}
		}
		if ch.Logo == "" {
			ch.Logo = e.Attrs["tvg-logo"]
		}
		dup := false
		for _, s := range ch.Streams {
			if s.URL == st.URL {
				dup = true
			}
		}
		if !dup {
			ch.Streams = append(ch.Streams, st)
		}
	}
}
