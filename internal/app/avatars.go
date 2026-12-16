package app

import (
	"bytes"
	"image/jpeg"
	"io"
	"net/http"

	"github.com/karma-git/engineering-community/internal/store/db"
)

const avatarLimit = 128 << 10
const avatarSize = 160

// Only the selected, cropped picture reaches Relay. Never store an email or a Gravatar hash.
func (s *server) editAvatar(w http.ResponseWriter, r *http.Request, u db.User) error {
	if r.Method == http.MethodDelete {
		_, err := s.pool.Exec(r.Context(), "DELETE FROM avatars WHERE user_id=$1", u.ID)
		return ok(w, err)
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, avatarLimit+1))
	if err != nil || len(body) > avatarLimit {
		return problem{413, "Profile pictures must be at most 128 KiB"}
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(body))
	if err != nil || cfg.Width != avatarSize || cfg.Height != avatarSize {
		return problem{415, "Use a 160 × 160 JPEG profile picture"}
	}
	img, err := jpeg.Decode(bytes.NewReader(body))
	if err != nil {
		return bad
	}
	// Strip metadata and trailing data, including for non-browser clients.
	var clean bytes.Buffer
	if err := jpeg.Encode(&clean, img, &jpeg.Options{Quality: 92}); err != nil {
		return err
	}
	_, err = s.pool.Exec(r.Context(), `INSERT INTO avatars(user_id,path,jpeg) VALUES ($1,$2,$3)
	 ON CONFLICT (user_id) DO UPDATE SET path=excluded.path,jpeg=excluded.jpeg`,
		u.ID, "/api/avatars/"+token(), clean.Bytes())
	return ok(w, err)
}

func (s *server) avatar(w http.ResponseWriter, r *http.Request, _ db.User) error {
	if !assetName.MatchString(r.PathValue("asset")) {
		return missing
	}
	var data []byte
	if err := s.pool.QueryRow(r.Context(), "SELECT jpeg FROM avatars WHERE path=$1", r.URL.Path).Scan(&data); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	_, err := w.Write(data)
	return err
}
