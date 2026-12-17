package app

import (
	"context"
	_ "embed"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/karma-git/engineering-community/internal/store/db"
)

// Bind each database to one audience and IdP, including databases restored from backup.
func (s *server) bind(ctx context.Context) error {
	mode, issuer := "corporate", s.Issuer
	if s.Demo {
		mode, issuer = "demo", "demo"
	} else if s.Public {
		mode = "public"
	}
	if _, err := s.pool.Exec(ctx, "INSERT INTO installation(mode,issuer) VALUES($1,$2) ON CONFLICT DO NOTHING", mode, issuer); err != nil {
		return err
	}
	var storedMode, storedIssuer string
	if err := s.pool.QueryRow(ctx, "SELECT mode,issuer FROM installation").Scan(&storedMode, &storedIssuer); err != nil {
		return err
	}
	if mode != storedMode || issuer != storedIssuer {
		return errors.New("instance audience or OIDC issuer mismatch: use a dedicated database")
	}
	return nil
}

// Fixed-window budget shared by the public UI and API across all sessions.
func (s *server) limit(ctx context.Context, uid int64) error {
	var n int
	err := s.pool.QueryRow(ctx, `INSERT INTO post_limits VALUES($1,date_trunc('minute',now()),1)
 ON CONFLICT (user_id) DO UPDATE SET window_start=excluded.window_start, requests=
 CASE WHEN post_limits.window_start=excluded.window_start THEN post_limits.requests+1 ELSE 1 END RETURNING requests`, uid).Scan(&n)
	if err != nil {
		return err
	}
	if n > 60 {
		return problem{429, "Too many requests. Try again in a minute."}
	}
	return nil
}

//go:embed public.html
var publicHTML string
var publicPage = template.Must(template.New("public").Parse(publicHTML))

type post struct {
	Title, Description, Author, URL string
	Published                       time.Time
	Body                            template.HTML
}

func (s *server) published(r *http.Request) ([]post, error) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	slug := r.PathValue("slug")
	if slug != "" {
		q = ""
	}
	if len(q) > 256 {
		return nil, bad
	}
	rows, err := s.pool.Query(r.Context(), `SELECT title,description,u.name,slug,published_at,
 CASE WHEN $1::text<>'' THEN body_html ELSE '' END
 FROM articles a JOIN users u ON a.author_id=u.id WHERE a.status='published'
 AND ($1='' OR slug=$1) AND ($2::text='' OR search @@ websearch_to_tsquery('simple',$2))
 ORDER BY published_at DESC,a.id DESC LIMIT 21 OFFSET $3`, slug, q, publicOffset(r))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []post
	for rows.Next() {
		var p post
		var body, key string
		if err := rows.Scan(&p.Title, &p.Description, &p.Author, &key, &p.Published, &body); err != nil {
			return nil, err
		}
		p.URL = s.Origin + "/article/" + key
		// Only the sanitized Goldmark output from persist() is trusted as HTML.
		p.Body = template.HTML(body)
		items = append(items, p)
	}
	return items, rows.Err()
}
func publicOffset(r *http.Request) int64 {
	if r.PathValue("slug") != "" {
		return 0
	}
	return max(0, min(number(r.URL.Query().Get("offset")), 100000))
}
func (s *server) publicView(index []byte) endpoint {
	return func(w http.ResponseWriter, r *http.Request, u db.User) error {
		if u.ID != 0 {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, err := w.Write(index)
			return err
		}
		items, err := s.published(r)
		if err != nil {
			return err
		}
		model := object{"Privacy": s.PrivacyFile != "", "Home": s.Origin, "Title": "Engineering articles", "URL": s.Origin + "/", "Search": r.URL.Query().Get("q")}
		if r.PathValue("slug") != "" {
			if len(items) == 0 {
				return missing
			}
			p := items[0]
			model["Article"], model["Title"], model["URL"], model["Description"] = p, p.Title, p.URL, p.Description
		} else {
			if len(items) > 20 {
				model["Next"] = fmt.Sprintf("/?offset=%d&q=%s", publicOffset(r)+20, url.QueryEscape(r.URL.Query().Get("q")))
				items = items[:20]
			}
			model["Articles"] = items
		}
		w.Header().Del("X-Robots-Tag")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Vary", "Cookie")
		return publicPage.Execute(w, model)
	}
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	Date        string `xml:"pubDate"`
}
type channel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}
type rssFeed struct {
	XMLName xml.Name `xml:"rss"`
	Version string   `xml:"version,attr"`
	Channel channel  `xml:"channel"`
}

func (s *server) rss(w http.ResponseWriter, r *http.Request, _ db.User) error {
	items, err := s.published(r)
	if err != nil {
		return err
	}
	f := rssFeed{Version: "2.0", Channel: channel{Title: "Relay", Link: s.Origin, Description: "Engineering articles"}}
	for _, p := range items[:min(len(items), 20)] {
		f.Channel.Items = append(f.Channel.Items, rssItem{p.Title, p.URL, p.Description, p.Published.UTC().Format(time.RFC1123Z)})
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Del("X-Robots-Tag")
	return xml.NewEncoder(w).Encode(f)
}
