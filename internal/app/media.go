package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	_ "github.com/gen2brain/avif"
	"github.com/jackc/pgx/v5"
	"github.com/karma-git/stackbyline/internal/store/db"
	_ "golang.org/x/image/webp"
)

const (
	imageLimit      = 10 << 20
	gifLimit        = 20 << 20
	attachmentLimit = 25 << 20
)

var assetName = regexp.MustCompile("^[0-9a-f]{64}$")
var pdfHeader = regexp.MustCompile(`^%PDF-(1\.[0-7]|2\.0)[\r\n]`)

// Bound all GIF frames before decoding. image.Decode only validates the first.
func boundedGIF(b []byte) bool {
	if len(b) < 13 {
		return false
	}
	table := func(packed byte) int {
		if packed&0x80 == 0 {
			return 0
		}
		return 6 << uint(packed&7)
	}
	i := 13 + table(b[10])
	frames := 0
	var pixels int64
	for i < len(b) {
		switch b[i] {
		case 0x3b:
			return frames > 0 && i == len(b)-1
		case 0x21:
			i += 2
		case 0x2c:
			if len(b)-i < 11 {
				return false
			}
			frames++
			pixels += int64(binary.LittleEndian.Uint16(b[i+5:])) * int64(binary.LittleEndian.Uint16(b[i+7:]))
			if frames > 200 || pixels > 40000000 {
				return false
			}
			i += 11 + table(b[i+9])
		default:
			return false
		}
		for {
			if i >= len(b) {
				return false
			}
			n := int(b[i])
			i += 1 + n
			if n == 0 {
				break
			}
		}
	}
	return false
}

func attachmentType(b []byte) (string, error) {
	tooBig := problem{413, "Maximum size is 10 MiB for images, 20 MiB for GIFs and 25 MiB for PDFs"}
	if len(b) > attachmentLimit {
		return "", tooBig
	}
	if pdfHeader.Match(b) {
		if !bytes.HasSuffix(bytes.TrimSpace(b), []byte("%%EOF")) || !bytes.Contains(b, []byte("startxref")) {
			return "", bad
		}
		return "application/pdf", nil
	}
	if len(b) > gifLimit || (len(b) > imageLimit && !bytes.HasPrefix(b, []byte("GIF8"))) {
		return "", tooBig
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 16000000 {
		return "", problem{415, "Use PNG, JPEG, WebP, AVIF or GIF up to 16 megapixels, or a PDF"}
	}
	switch format {
	case "gif":
		if !boundedGIF(b) {
			return "", problem{415, "Invalid GIF or animation exceeds 200 frames or 40 megapixels total"}
		}
		_, err = gif.DecodeAll(bytes.NewReader(b))
	case "jpeg", "png", "webp", "avif":
		_, _, err = image.Decode(bytes.NewReader(b))
	default:
		return "", problem{415, "Unsupported file type"}
	}
	if err != nil {
		return "", bad
	}
	return "image/" + format, nil
}

func (s *server) upload(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.ID == 0 || (u.Role != "author" && u.Role != "admin") {
		return forbidden
	}
	if r.ContentLength > attachmentLimit {
		return problem{413, "File exceeds 25 MiB"}
	}
	// Bound concurrent decodes on small hosts. Never queue large bodies in memory.
	select {
	case s.uploads <- struct{}{}:
		defer func() { <-s.uploads }()
	default:
		return problem{429, "Upload busy. Try again shortly."}
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, attachmentLimit+1))
	if err != nil {
		return bad
	}
	mime, err := attachmentType(b)
	if err != nil {
		return err
	}
	key := token()
	path := filepath.Join(s.Media, key)
	stored := false
	err = pgx.BeginFunc(r.Context(), s.pool, func(tx pgx.Tx) error {
		ctx := r.Context()
		if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(764923019)"); e != nil {
			return e
		}
		if s.MediaQuota > 0 || s.AuthorQuota > 0 {
			var total, personal int64
			if e := tx.QueryRow(ctx, "SELECT coalesce(sum(bytes),0),coalesce(sum(bytes) FILTER(WHERE owner_id=$1),0) FROM assets", u.ID).Scan(&total, &personal); e != nil {
				return e
			}
			if (s.MediaQuota > 0 && total+int64(len(b)) > s.MediaQuota) || (s.AuthorQuota > 0 && personal+int64(len(b)) > s.AuthorQuota) {
				return problem{413, "Storage quota reached"}
			}
		}
		if _, e := tx.Exec(ctx, "INSERT INTO assets(id,owner_id,mime,bytes,in_r2) VALUES ($1,$2,$3,$4,$5)", key, u.ID, mime, len(b), s.store != nil); e != nil {
			return e
		}
		var e error
		if s.store != nil {
			e = s.store.put(ctx, "media/"+key, mime, b)
		} else {
			e = os.WriteFile(path, b, 0600)
		}
		stored = e == nil
		return e
	})
	if err != nil {
		if stored && err == pgx.ErrTxCommitRollback {
			if s.store != nil {
				_ = s.store.remove(context.Background(), "media/"+key)
			} else {
				_ = os.Remove(path)
			}
		}
		return err
	}
	return reply(w, object{"url": "/media/" + key, "mime": mime})
}

func (s *server) media(w http.ResponseWriter, r *http.Request, u db.User) error {
	key := r.PathValue("asset")
	if !assetName.MatchString(key) {
		return missing
	}
	var mime string
	var remote, published, owner bool
	err := s.pool.QueryRow(r.Context(), `SELECT mime,in_r2,owner_id=$2,
 EXISTS (SELECT FROM article_assets aa JOIN `+s.articleSource()+` a ON a.id=aa.article_id
 WHERE aa.asset_id=$1 AND a.status='published') FROM assets WHERE id=$1`, key, u.ID).Scan(&mime, &remote, &owner, &published)
	if err != nil {
		return err
	}
	if !owner && !published {
		return missing
	}
	var data []byte
	if remote {
		select {
		case s.downloads <- struct{}{}:
			defer func() { <-s.downloads }()
		case <-r.Context().Done():
			return problem{503, "Download busy"}
		}
		if s.store == nil {
			return problem{503, "Attachment storage unavailable"}
		}
		data, err = s.store.get(r.Context(), "media/"+key, attachmentLimit)
		if err != nil {
			return err
		}
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	if mime == "application/pdf" {
		w.Header().Set("Content-Disposition", `attachment; filename="attachment.pdf"`)
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	}
	if published && s.Public && remote {
		w.Header().Set("Cache-Control", "public, max-age=0, must-revalidate")
		w.Header().Set("Cloudflare-CDN-Cache-Control", "public, max-age=60, must-revalidate")
	}
	if remote {
		http.ServeContent(w, r, key, time.Time{}, bytes.NewReader(data))
	} else {
		http.ServeFile(w, r, filepath.Join(s.Media, key))
	}
	return nil
}
