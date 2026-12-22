package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/speech"
	"github.com/karma-git/stackbyline/internal/store/db"
	"github.com/karma-git/stackbyline/internal/translation"
)

type track struct {
	Lang    string `json:"lang"`
	Version int    `json:"version"`
	State   string `json:"state"`
	URL     string `json:"url,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (s *server) voiceProfile(lang string) string {
	return digest("elevenlabs/" + speech.Model + "/" + speech.Format + "/" + s.Voices[lang])
}

func (s *server) tracks(ctx context.Context, slug string, uid int64) ([]track, error) {
	var author int64
	var version int
	var english bool
	var source document.Document
	var gitLang string
	err := s.pool.QueryRow(ctx, `SELECT a.author_id,a.version,coalesce(a.english_version=a.version,false),a.title,a.body_md,coalesce(a.git_source->>'language','')
 FROM `+s.articleSource()+` a WHERE a.slug=$1 AND a.status='published'`, slug).Scan(&author, &version, &english, &source.Title, &source.Body, &gitLang)
	if err != nil {
		return nil, err
	}
	items := []track{}
	for _, lang := range []string{"ru", "en"} {
		if lang == "en" && (!english || s.Translator == nil) || s.Voices[lang] == "" {
			continue
		}
		item := track{Lang: lang, Version: version}
		err = s.pool.QueryRow(ctx, `SELECT j.state,j.error,coalesce(t.asset,'')
 FROM articles a JOIN editorial_jobs j ON j.article_id=a.id AND j.version=a.version
 LEFT JOIN speech_tracks t ON t.job_id=j.id
 WHERE a.status='published' AND a.slug=$1 AND a.version=$2 AND j.kind='speech' AND j.lang=$3 AND j.profile=$4`, slug, version, lang, s.voiceProfile(lang)).Scan(&item.State, &item.Error, &item.URL)
		if err == pgx.ErrNoRows {
			item.State = "none"
		} else if err != nil {
			return nil, err
		}
		if item.State == "ready" {
			item.URL = "/audio/" + item.URL
		} else if author != uid || lang == "ru" && gitLang != "ru" && !translation.IsRussian(source) {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *server) listTracks(w http.ResponseWriter, r *http.Request, u db.User) error {
	if s.Speech == nil {
		return missing
	}
	items, err := s.tracks(r.Context(), r.PathValue("slug"), u.ID)
	if err != nil {
		return err
	}
	return reply(w, items)
}

func (s *server) queueSpeech(w http.ResponseWriter, r *http.Request, u db.User) error {
	if s.Speech == nil {
		return missing
	}
	if u.Role == "member" {
		return forbidden
	}
	var in struct {
		Lang    string
		Version int
	}
	if decode(r, &in) != nil || s.Voices[in.Lang] == "" || in.Version < 1 {
		return bad
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var j job
		var english bool
		var source document.Document
		var gitLang string
		err := tx.QueryRow(ctx, `SELECT id,version,coalesce(english_version=version,false),title,body_md,coalesce(git_source->>'language','') FROM `+s.articleSource()+` a
 WHERE author_id=$1 AND slug=$2 AND status='published' FOR UPDATE`, u.ID, r.PathValue("slug")).Scan(&j.Article, &j.Version, &english, &source.Title, &source.Body, &gitLang)
		if err != nil {
			return err
		}
		if in.Version != j.Version {
			return conflict
		}
		if (in.Lang == "en" && (!english || s.Translator == nil)) || (in.Lang == "ru" && gitLang != "ru" && !translation.IsRussian(source)) {
			return problem{422, "Publish this language version before requesting audio"}
		}
		j.Kind, j.Lang, j.Profile = "speech", in.Lang, s.voiceProfile(in.Lang)
		return enqueue(ctx, tx, j)
	})
	return ok(w, err)
}

func (s *server) synthesize(ctx context.Context, id int64, j job) (jobResult, error) {
	if j.Profile != s.voiceProfile(j.Lang) || s.Voices[j.Lang] == "" {
		return jobResult{failure: "Voice profile changed."}, nil
	}
	var d document.Document
	var ref *gitRef
	err := s.pool.QueryRow(ctx, `SELECT a.git_source,CASE WHEN $3='ru' THEN a.title ELSE e.title END,
 CASE WHEN $3='ru' THEN a.body_md ELSE e.body_md END
 FROM articles a `+englishJoin+` WHERE a.id=$1 AND a.version=$2 AND a.status='published'
 AND ($3='ru' OR ($3='en' AND e.version=a.version))`, j.Article, j.Version, j.Lang).Scan(&ref, &d.Title, &d.Body)
	if err == pgx.ErrNoRows {
		return jobResult{failure: "This revision is no longer published."}, nil
	}
	if err != nil {
		return jobResult{}, err
	}
	if ref != nil && j.Lang == "ru" {
		d.Body, err = s.gitBody(ctx, ref)
		if err != nil {
			return jobResult{failure: "Git source unavailable.", retry: true}, nil
		}
	}
	text := speech.Text(d)
	if text == "" || utf8.RuneCountInString(text) > speech.MaxCharacters {
		return jobResult{failure: "Audio requires 1 to 10,000 spoken characters."}, nil
	}
	req, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	audio, err := s.Speech.Synthesize(req, text, j.Lang, s.Voices[j.Lang])
	if err != nil {
		return jobResult{failure: "Speech provider failed. Check the configuration or retry.",
			retry: speech.Retryable(err) || errors.Is(err, context.DeadlineExceeded)}, nil
	}
	if len(audio) == 0 || len(audio) > speech.MaxAudioBytes {
		return jobResult{failure: "Invalid audio response."}, nil
	}
	if err := ctx.Err(); err != nil {
		return jobResult{}, err
	}
	// A late worker must never overwrite different audio from a newer lease.
	asset := digest(fmt.Sprintf("%d/%x", id, sha256.Sum256(audio)))
	if s.store != nil {
		err = s.store.put(ctx, "audio/"+asset+".mp3", "audio/mpeg", audio)
	} else {
		err = writeTrack(s.Media, asset, audio)
	}
	if err != nil {
		return jobResult{failure: "Audio storage unavailable.", retry: true}, nil
	}
	return jobResult{save: func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO speech_tracks(job_id,asset,in_r2) VALUES($1,$2,$3) ON CONFLICT(job_id) DO NOTHING`, id, asset, s.store != nil)
		return err
	}}, nil
}

func writeTrack(dir, asset string, mp3 []byte) error {
	f, err := os.CreateTemp(dir, ".speech-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(mp3); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, asset+".mp3"))
}

// Recheck the live publication and voice profile on every request, including ranges.
func (s *server) audio(w http.ResponseWriter, r *http.Request, _ db.User) error {
	asset := r.PathValue("asset")
	if s.Speech == nil || !assetName.MatchString(asset) {
		return missing
	}
	var lang, profile string
	var remote bool
	err := s.pool.QueryRow(r.Context(), `SELECT j.lang,j.profile,t.in_r2 FROM speech_tracks t
 JOIN editorial_jobs j ON j.id=t.job_id JOIN `+s.articleSource()+` a ON a.id=j.article_id
 WHERE t.asset=$1 AND j.kind='speech' AND j.state='ready' AND a.status='published' AND j.version=a.version
 AND (j.lang='ru' OR (j.lang='en' AND a.english_version=j.version))`, asset).Scan(&lang, &profile, &remote)
	if err != nil {
		return err
	}
	if (lang == "en" && s.Translator == nil) || s.Voices[lang] == "" || s.voiceProfile(lang) != profile {
		return missing
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	if remote {
		select {
		case s.downloads <- struct{}{}:
			defer func() { <-s.downloads }()
		case <-r.Context().Done():
			return problem{503, "Download busy"}
		}
		if s.store == nil {
			return problem{503, "Audio storage unavailable"}
		}
		data, e := s.store.get(r.Context(), "audio/"+asset+".mp3", speech.MaxAudioBytes)
		if e != nil {
			return e
		}
		http.ServeContent(w, r, asset+".mp3", time.Time{}, bytes.NewReader(data))
	} else {
		http.ServeFile(w, r, filepath.Join(s.Media, asset+".mp3"))
	}
	return nil
}
