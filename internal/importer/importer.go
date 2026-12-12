package importer

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/mstipanov/stremio-jellyfin/internal/cinemeta"
	"github.com/mstipanov/stremio-jellyfin/internal/config"
)

var unsafe = regexp.MustCompile(`[\\/:*?"<>|]+`)

type Summary struct {
	Kind     string   `json:"kind"`
	Seen     int      `json:"seen"`
	Added    int      `json:"added"`
	Existing int      `json:"existing"`
	Episodes int      `json:"episodes"`
	Errors   int      `json:"errors"`
	Duration string   `json:"duration"`
	Warnings []string `json:"warnings,omitempty"`
}

type Importer struct {
	cfg  *config.Config
	cin  *cinemeta.Client
	http *http.Client
}

func New(cfg *config.Config) *Importer {
	return &Importer{
		cfg:  cfg,
		cin:  cinemeta.New(),
		http: &http.Client{Timeout: 30 * time.Second},
	}
}

func (im *Importer) Movies(ctx context.Context) (Summary, error) {
	start := time.Now()
	sum := Summary{Kind: "movies"}
	seen := map[string]bool{}
	for _, cat := range im.cfg.MovieCatalogs {
		if len(seen) >= im.cfg.TargetMovies {
			break
		}
		metas, err := im.cin.Catalog(ctx, "movie", cat, 50)
		if err != nil {
			sum.Errors++
			sum.Warnings = append(sum.Warnings, fmt.Sprintf("%s: %v", cat.Name, err))
			continue
		}
		for _, m := range metas {
			id := m.IMDBID
			if id == "" {
				id = m.ID
			}
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			sum.Seen++
			added, err := im.writeMovie(ctx, id, m)
			if err != nil {
				sum.Errors++
				sum.Warnings = append(sum.Warnings, fmt.Sprintf("%s: %v", id, err))
			} else if added {
				sum.Added++
			} else {
				sum.Existing++
			}
			if len(seen) >= im.cfg.TargetMovies {
				break
			}
		}
	}
	sum.Duration = time.Since(start).Round(time.Second).String()
	return sum, nil
}

func (im *Importer) Series(ctx context.Context) (Summary, error) {
	start := time.Now()
	sum := Summary{Kind: "shows"}
	ids := []string{}
	seen := map[string]bool{}
	for _, id := range im.cfg.SeriesIDs {
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, cat := range im.cfg.SeriesCatalogs {
		if len(ids) >= im.cfg.TargetSeries {
			break
		}
		metas, err := im.cin.Catalog(ctx, "series", cat, 50)
		if err != nil {
			sum.Errors++
			sum.Warnings = append(sum.Warnings, fmt.Sprintf("%s: %v", cat.Name, err))
			continue
		}
		for _, m := range metas {
			id := m.IMDBID
			if id == "" {
				id = m.ID
			}
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
			if len(ids) >= im.cfg.TargetSeries {
				break
			}
		}
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		sum.Seen++
		meta, err := im.cin.Meta(ctx, "series", id)
		if err != nil {
			sum.Errors++
			sum.Warnings = append(sum.Warnings, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		added, eps, err := im.writeShow(ctx, id, meta)
		if err != nil {
			sum.Errors++
			sum.Warnings = append(sum.Warnings, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		if added {
			sum.Added++
		} else {
			sum.Existing++
		}
		sum.Episodes += eps
	}
	sum.Duration = time.Since(start).Round(time.Second).String()
	return sum, nil
}

func (im *Importer) writeMovie(ctx context.Context, id string, m cinemeta.Meta) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	title := cleanName(m.Name)
	if title == "" {
		title = id
	}
	year := yearOf(m.ReleaseInfo)
	dirName := title
	if year != "" {
		dirName += " (" + year + ")"
	}
	dir := filepath.Join(im.cfg.MovieDir(), cleanName(dirName))
	if err := os.MkdirAll(dir, 0755); err != nil {
		return false, err
	}
	strm := filepath.Join(dir, cleanName(dirName)+".strm")
	url := im.playURL("movie", id)
	added, err := writeIfChanged(strm, url+"\n")
	if err != nil {
		return false, err
	}
	nfo := filepath.Join(dir, cleanName(dirName)+".nfo")
	xml := fmt.Sprintf("<movie>\n  <title>%s</title>\n  <year>%s</year>\n  <plot>%s</plot>\n  <uniqueid type=\"imdb\" default=\"true\">%s</uniqueid>\n</movie>\n",
		xmlEscape(m.Name), xmlEscape(year), xmlEscape(m.Description), xmlEscape(id))
	_, _ = writeIfChanged(nfo, xml)
	if im.cfg.Images {
		im.downloadImage(ctx, imagePoster(m), filepath.Join(dir, "poster.jpg"))
		im.downloadImage(ctx, imageFanart(m), filepath.Join(dir, "fanart.jpg"))
	}
	return added, nil
}

func (im *Importer) writeShow(ctx context.Context, id string, m *cinemeta.Meta) (bool, int, error) {
	if err := ctx.Err(); err != nil {
		return false, 0, err
	}
	title := cleanName(m.Name)
	if title == "" {
		title = id
	}
	year := yearOf(m.ReleaseInfo)
	dirName := title
	if year != "" {
		dirName += " (" + year + ")"
	}
	showDir := filepath.Join(im.cfg.ShowDir(), cleanName(dirName))
	if err := os.MkdirAll(showDir, 0755); err != nil {
		return false, 0, err
	}
	addedAny := false
	episodes := 0
	for _, v := range m.Videos {
		if v.Season < 0 || v.Number <= 0 {
			continue
		}
		epTitle := cleanName(v.Name)
		if epTitle == "" {
			epTitle = fmt.Sprintf("Episode %d", v.Number)
		}
		seasonDir := filepath.Join(showDir, fmt.Sprintf("Season %02d", v.Season))
		if err := os.MkdirAll(seasonDir, 0755); err != nil {
			return addedAny, episodes, err
		}
		stem := fmt.Sprintf("%s - S%02dE%02d - %s", cleanName(dirName), v.Season, v.Number, epTitle)
		strm := filepath.Join(seasonDir, stem+".strm")
		url := im.playURL("series", fmt.Sprintf("%s/%d/%d", id, v.Season, v.Number))
		a, err := writeIfChanged(strm, url+"\n")
		if err != nil {
			return addedAny, episodes, err
		}
		addedAny = addedAny || a
		episodes++
		nfo := filepath.Join(seasonDir, stem+".nfo")
		xml := fmt.Sprintf("<episodedetails>\n  <title>%s</title>\n  <season>%d</season>\n  <episode>%d</episode>\n  <plot>%s</plot>\n</episodedetails>\n",
			xmlEscape(v.Name), v.Season, v.Number, xmlEscape(v.Overview))
		_, _ = writeIfChanged(nfo, xml)
	}
	if im.cfg.Images {
		im.downloadImage(ctx, imagePoster(*m), filepath.Join(showDir, "poster.jpg"))
		im.downloadImage(ctx, imageFanart(*m), filepath.Join(showDir, "fanart.jpg"))
	}
	return addedAny, episodes, nil
}

func (im *Importer) playURL(typ, rest string) string {
	base := strings.TrimRight(im.cfg.BridgeBaseURL, "/")
	if typ == "movie" {
		return base + "/play/movie/" + rest
	}
	return base + "/play/series/" + rest
}

func (im *Importer) downloadImage(ctx context.Context, raw, dest string) {
	if raw == "" {
		return
	}
	if st, err := os.Stat(dest); err == nil && st.Size() > 1024 {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", "stremio-jellyfin/"+config.Version)
	resp, err := im.http.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	tmp := dest + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return
	}
	_, err = io.Copy(f, io.LimitReader(resp.Body, 8<<20))
	f.Close()
	if err != nil {
		os.Remove(tmp)
		return
	}
	_ = os.Remove(dest)
	_ = os.Rename(tmp, dest)
}

func imagePoster(m cinemeta.Meta) string {
	if m.Poster != "" {
		return m.Poster
	}
	return "https://live.metahub.space/poster/small/" + m.ID + "/img"
}

func imageFanart(m cinemeta.Meta) string {
	if m.Background != "" {
		return m.Background
	}
	return "https://live.metahub.space/background/medium/" + m.ID + "/img"
}

func writeIfChanged(path, content string) (bool, error) {
	if b, err := os.ReadFile(path); err == nil && string(b) == content {
		return false, nil
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return false, err
	}
	return true, nil
}

func cleanName(s string) string {
	// Match the Python importer on macOS/Linux so the existing library does
	// not get duplicate folders. Only Windows needs the broader character
	// replacement for its reserved filename characters.
	if runtime.GOOS == "windows" {
		s = unsafe.ReplaceAllString(s, " ")
	}
	s = strings.ReplaceAll(s, "/", " - ")
	s = strings.ReplaceAll(s, ":", " - ")
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimSpace(s)
}

func yearOf(release string) string {
	re := regexp.MustCompile(`\b(19|20)\d{2}\b`)
	return re.FindString(release)
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return r.Replace(s)
}

func (s Summary) String() string {
	return fmt.Sprintf("%s: seen=%d added=%d existing=%d episodes=%d errors=%d (%s)", s.Kind, s.Seen, s.Added, s.Existing, s.Episodes, s.Errors, s.Duration)
}

func (im *Importer) Counts() (movies, shows, episodes int) {
	_ = filepath.WalkDir(im.cfg.MovieDir(), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".strm") {
			movies++
		}
		return nil
	})
	_ = filepath.WalkDir(im.cfg.ShowDir(), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".strm") {
			episodes++
		}
		return nil
	})
	entries, _ := os.ReadDir(im.cfg.ShowDir())
	for _, e := range entries {
		if e.IsDir() {
			shows++
		}
	}
	return
}
