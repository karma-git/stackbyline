package app

import (
	"net/http"
	"strconv"

	"github.com/karma-git/stackbyline/internal/store/db"
)

// Reader exposes a deliberately small projection, shared by guests and members.
// A detail page uses the published HTML even for Git originals. Never return the
// Git reference, private profile data, drafts, editorial jobs or discussions.
type readerArticle struct {
	ID          string       `json:"id"`
	Revision    string       `json:"revision"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Author      string       `json:"author"`
	Tags        []string     `json:"tags"`
	Minutes     int          `json:"minutes"`
	HTML        string       `json:"html,omitempty"`
	Audio       *readerAudio `json:"audio,omitempty"`
}

type readerAudio struct {
	URL      string `json:"url"`
	Language string `json:"language"`
}

func (s *server) reader(w http.ResponseWriter, r *http.Request, _ db.User) error {
	slug := r.PathValue("slug")
	const pageSize = 20
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > 100000 || slug != "" {
			return bad
		}
		offset = n
	}
	// Match the voice and publication checks in audio(). Never synthesize
	// speech or fetch any audio bytes when building a page of results.
	profile := func(lang string) string {
		if s.Speech == nil || s.Voices[lang] == "" || (lang == "en" && s.Translator == nil) {
			return ""
		}
		return s.voiceProfile(lang)
	}
	rows, err := s.pool.Query(r.Context(), `
 SELECT a.slug, a.version::text, a.title, a.description, u.name, a.tags,
 greatest(1,ceil(coalesce((a.git_source->>'length')::int,length(a.body_md))/1100.0))::int,
 CASE WHEN $1<>'' THEN a.body_html ELSE '' END,
 CASE WHEN $1<>'' THEN a.git_source END,
 coalesce(voice.asset,''), coalesce(voice.lang,'')
 FROM (
     SELECT * FROM `+s.articleSource()+` visible WHERE status='published' AND ($1::text='' OR slug=$1)
     ORDER BY published_at DESC,id DESC LIMIT $4 OFFSET $5
 ) a JOIN users u ON a.author_id=u.id
 LEFT JOIN LATERAL (
     SELECT t.asset, j.lang FROM editorial_jobs j JOIN speech_tracks t ON t.job_id=j.id
     WHERE j.article_id=a.id AND j.version=a.version AND j.kind='speech' AND j.state='ready'
     AND ((j.lang='ru' AND $2<>'' AND j.profile=$2)
       OR (j.lang='en' AND a.english_version=a.version AND $3<>'' AND j.profile=$3))
     ORDER BY j.lang DESC LIMIT 1
 ) voice ON true
 ORDER BY a.published_at DESC,a.id DESC`, slug, profile("ru"), profile("en"), pageSize+1, offset)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := make([]readerArticle, 0, pageSize)
	for rows.Next() {
		var a readerArticle
		var ref *gitRef
		var asset, lang string
		if err := rows.Scan(&a.ID, &a.Revision, &a.Title, &a.Description, &a.Author, &a.Tags,
			&a.Minutes, &a.HTML, &ref, &asset, &lang); err != nil {
			return err
		}
		if err := s.checkGitHTML(ref, a.HTML != ""); err != nil {
			return err
		}
		if asset != "" {
			a.Audio = &readerAudio{"/audio/" + asset, lang}
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if slug != "" {
		if len(items) == 0 {
			return missing
		}
		return reply(w, items[0])
	}
	page := object{"version": 1, "title": s.brand.Name, "items": items}
	if len(items) > pageSize {
		page["items"] = items[:pageSize]
		if offset+pageSize <= 100000 {
			page["next"] = offset + pageSize
		}
	}
	return reply(w, page)
}
