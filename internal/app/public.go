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

	"github.com/karma-git/stackbyline/internal/store/db"
)

// Bind each database to one audience and its configured issuers, including databases restored from backup.
func (s *server) bind(ctx context.Context) error {
	mode, issuer := "corporate", s.Issuer
	if s.Demo {
		mode, issuer = "demo", "demo"
	} else if s.publicInstance() {
		mode = "public"
	}
	if s.DexMigrationIssuer != "" {
		var matches bool
		if err := s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM installation WHERE mode='public' AND issuer=$1)", s.DexMigrationIssuer).Scan(&matches); err != nil {
			return err
		}
		if !matches {
			return errors.New("DEX_MIGRATION_ISSUER does not match the installed public issuer")
		}
	}
	// Pin each configurable issuer on first use. Disabling a provider must
	// neither erase its binding nor prevent a subsequent restart.
	result, err := s.pool.Exec(ctx, `INSERT INTO installation(mode,issuer,okta_issuer) VALUES($1,$2,$3)
 ON CONFLICT (singleton) DO UPDATE SET
 issuer=COALESCE(NULLIF(installation.issuer,''),excluded.issuer),
 okta_issuer=COALESCE(NULLIF(installation.okta_issuer,''),excluded.okta_issuer)
 WHERE installation.mode=excluded.mode
 AND (installation.issuer='' OR excluded.issuer='' OR installation.issuer=excluded.issuer)
 AND (installation.okta_issuer='' OR excluded.okta_issuer='' OR installation.okta_issuer=excluded.okta_issuer)`, mode, issuer, s.OktaIssuer)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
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
	Language, Target                string
	Stale                           bool
	OriginalURL                     string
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
	lang := r.URL.Query().Get("lang")
	if !validLanguage(lang) || len(q) > 256 {
		return nil, bad
	}
	rows, err := s.pool.Query(r.Context(), `SELECT a.title,a.description,u.name,a.slug,a.published_at,
 CASE WHEN $1::text<>'' THEN a.git_source END,CASE WHEN $1<>'' THEN a.body_html ELSE '' END,
 coalesce(e.title,''),coalesce(e.description,''),CASE WHEN $1<>'' THEN coalesce(e.body_html,'') ELSE '' END,
 a.language,coalesce(e.language,''),coalesce(e.version<>a.version,false),a.search @@ websearch_to_tsquery('simple',$2),
 coalesce(e.search @@ websearch_to_tsquery('simple',$2),false)
 FROM `+s.articleSource()+` a JOIN users u ON a.author_id=u.id `+s.publishedTranslation()+` WHERE a.status='published'
 AND ($1='' OR a.slug=$1) AND ($2::text='' OR a.search @@ websearch_to_tsquery('simple',$2)
 OR e.search @@ websearch_to_tsquery('simple',$2))
 ORDER BY a.published_at DESC,a.id DESC LIMIT 21 OFFSET $3`, slug, q, publicOffset(r))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []post
	for rows.Next() {
		var p post
		var body, key, translatedTitle, translatedDesc, translatedBody string
		var originalMatch, translatedMatch bool
		var ref *gitRef
		if err := rows.Scan(&p.Title, &p.Description, &p.Author, &key, &p.Published, &ref, &body, &translatedTitle, &translatedDesc, &translatedBody, &p.Language, &p.Target, &p.Stale, &originalMatch, &translatedMatch); err != nil {
			return nil, err
		}
		p.OriginalURL = s.Origin + "/article/" + key
		p.URL = p.OriginalURL
		if p.Target != "" && ((lang == p.Target && (q == "" || translatedMatch)) || (q != "" && !originalMatch)) {
			p.Title, p.Description, body = translatedTitle, translatedDesc, translatedBody
			p.Language = p.Target
			p.URL += "?lang=" + p.Language
		} else if err := s.checkGitHTML(ref, body != ""); err != nil {
			return nil, err
		}
		// Both sources use document.Render at publication.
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

// Keep the full set of provider links off article and search pages.
func (s *server) accessPage(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.ID != 0 || len(s.logins) == 0 {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return nil
	}
	signup := r.URL.Path == "/sign-up"
	title, other := "Sign in", "/sign-up"
	if signup {
		title, other = "Sign up", "/sign-in"
	}
	params := url.Values{}
	if target := r.URL.Query().Get("return_to"); s.allowAuthorDestination(target) {
		params.Set("return_to", target)
		other += "?" + params.Encode()
	}
	if signup {
		params.Set("intent", "signup")
	}
	type option struct{ Path, Label, Href string }
	var links []option
	for _, login := range s.logins {
		href := login.Path
		if len(params) != 0 {
			href += "?" + params.Encode()
		}
		links = append(links, option{login.Path, login.Label, href})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	return publicPage.Execute(w, object{
		"Title": title, "Brand": s.brand, "Privacy": s.PrivacyFile != "",
		"Comments": s.Comments, "Access": true, "Signup": signup, "Other": other, "Logins": links,
		"Unknown": signup && r.URL.Query().Get("new") == "1",
	})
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
		model := object{"Translations": s.translationsEnabled(), "Lang": r.URL.Query().Get("lang"), "CanLogin": len(s.logins) > 0, "Privacy": s.PrivacyFile != "", "Brand": s.brand, "Home": s.Origin, "Title": "Engineering articles", "URL": s.Origin + "/", "Search": r.URL.Query().Get("q")}
		if r.PathValue("slug") != "" {
			if len(items) == 0 {
				return missing
			}
			p := items[0]
			if s.Speech != nil {
				if tracks, err := s.tracks(r.Context(), r.PathValue("slug"), 0); err == nil && len(tracks) > 0 {
					if len(tracks) == 2 && tracks[1].Lang == p.Language {
						tracks[0], tracks[1] = tracks[1], tracks[0]
					}
					model["Tracks"] = tracks
				}
			}
			model["Article"], model["Title"], model["URL"], model["Description"] = p, p.Title, p.URL, p.Description
		} else {
			if len(items) > 20 {
				model["Next"] = fmt.Sprintf("/?offset=%d&q=%s&lang=%s", publicOffset(r)+20, url.QueryEscape(r.URL.Query().Get("q")), url.QueryEscape(r.URL.Query().Get("lang")))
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
	f := rssFeed{Version: "2.0", Channel: channel{Title: s.brand.Name, Link: s.Origin, Description: "Engineering articles"}}
	for _, p := range items[:min(len(items), 20)] {
		f.Channel.Items = append(f.Channel.Items, rssItem{p.Title, p.URL, p.Description, p.Published.UTC().Format(time.RFC1123Z)})
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Del("X-Robots-Tag")
	return xml.NewEncoder(w).Encode(f)
}
