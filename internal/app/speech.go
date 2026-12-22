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
	rows, err := s.pool.Query(ctx, `SELECT v.lang,a.version,coalesce(j.state,'none'),coalesce(j.error,''),coalesce(t.asset,''),a.author_id
 FROM `+s.articleSource()+` a `+s.publishedTranslation()+` AND e.version=a.version
 CROSS JOIN LATERAL (VALUES (a.language,NULL::bigint),(e.language,e.id)) v(lang,candidate)
 LEFT JOIN editorial_jobs j ON j.article_id=a.id AND j.version=a.version AND j.kind='speech'
 AND j.lang=v.lang AND j.translation_id IS NOT DISTINCT FROM v.candidate
 AND j.profile=CASE v.lang WHEN 'ru' THEN $2::text ELSE $3::text END
 LEFT JOIN speech_tracks t ON t.job_id=j.id
 WHERE a.status='published' AND a.slug=$1 AND v.lang IS NOT NULL
 ORDER BY v.candidate NULLS FIRST`, slug, s.voiceProfile("ru"), s.voiceProfile("en"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []track{}
	found := false
	for rows.Next() {
		found = true
		var item track
		var author int64
		if err := rows.Scan(&item.Lang, &item.Version, &item.State, &item.Error, &item.URL, &author); err != nil {
			return nil, err
		}
		if s.Voices[item.Lang] == "" {
			continue
		}
		if item.State == "ready" {
			item.URL = "/audio/" + item.URL
		} else if author != uid {
			continue
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, missing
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
		var source, target string
		err := tx.QueryRow(ctx, `SELECT a.id,a.version,a.language,coalesce(e.id,0),coalesce(e.language,'')
 FROM `+s.articleSource()+` a `+s.publishedTranslation()+` AND e.version=a.version
 WHERE a.author_id=$1 AND a.slug=$2 AND a.status='published' FOR UPDATE OF a`, u.ID, r.PathValue("slug")).Scan(&j.Article, &j.Version, &source, &j.TranslationID, &target)
		if err != nil {
			return err
		}
		if in.Version != j.Version {
			return conflict
		}
		if in.Lang == source {
			j.TranslationID = 0
		} else if in.Lang != target {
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
	err := s.pool.QueryRow(ctx, `SELECT CASE WHEN $4::bigint=0 THEN a.git_source END,
 coalesce(e.title,a.title),coalesce(e.body_md,a.body_md)
 FROM `+s.articleSource()+` a `+s.publishedTranslation()+` AND e.id=$4 AND e.version=a.version
 WHERE a.id=$1 AND a.version=$2 AND a.status='published'
 AND (($4=0 AND $3=a.language) OR ($4=e.id AND $3=e.language))`, j.Article, j.Version, j.Lang, j.TranslationID).Scan(&ref, &d.Title, &d.Body)
	if err == pgx.ErrNoRows {
		return jobResult{failure: "This revision is no longer published."}, nil
	}
	if err != nil {
		return jobResult{}, err
	}
	if ref != nil {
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
 JOIN editorial_jobs j ON j.id=t.job_id JOIN `+s.articleSource()+` a ON a.id=j.article_id `+s.publishedTranslation()+`
 WHERE t.asset=$1 AND j.kind='speech' AND j.state='ready' AND a.status='published' AND j.version=a.version
 AND ((j.translation_id IS NULL AND j.lang=a.language)
   OR (j.translation_id=e.id AND e.version=a.version AND e.language=j.lang))`, asset).Scan(&lang, &profile, &remote)
	if err != nil {
		return err
	}
	if s.Voices[lang] == "" || s.voiceProfile(lang) != profile {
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
