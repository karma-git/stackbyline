package app

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	"github.com/karma-git/engineering-community/internal/store/db"
)

const imageLimit = 5 << 20

var assetName = regexp.MustCompile("^[0-9a-f]{64}$")

func (s *server) upload(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.Role == "member" {
		return forbidden
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, imageLimit+1))
	if err != nil || len(b) > imageLimit {
		return problem{413, "Images must be at most 5 MiB"}
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || (format != "jpeg" && format != "png") || int64(cfg.Width)*int64(cfg.Height) > 16000000 {
		return problem{415, "Use PNG or JPEG up to 16 megapixels"}
	}
	if _, _, err = image.Decode(bytes.NewReader(b)); err != nil {
		return bad
	}
	key := token()
	path := filepath.Join(s.Media, key)
	if err = os.WriteFile(path, b, 0600); err != nil {
		return err
	}
	if _, err = s.pool.Exec(r.Context(), "INSERT INTO assets(id,owner_id,mime) VALUES ($1,$2,$3)", key, u.ID, "image/"+format); err != nil {
		os.Remove(path)
		return err
	}
	return reply(w, object{"url": "/media/" + key})
}

func (s *server) media(w http.ResponseWriter, r *http.Request, u db.User) error {
	key := r.PathValue("asset")
	if !assetName.MatchString(key) {
		return missing
	}
	var mime string
	err := s.pool.QueryRow(r.Context(), `SELECT mime FROM assets WHERE id=$1 AND
 (owner_id=$2 OR EXISTS (SELECT FROM article_assets aa JOIN articles a ON a.id=aa.article_id
 WHERE aa.asset_id=$1 AND a.status='published'))`, key, u.ID).Scan(&mime)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	http.ServeFile(w, r, filepath.Join(s.Media, key))
	return nil
}
