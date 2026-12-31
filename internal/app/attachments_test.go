package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/karma-git/stackbyline/internal/document"
)

type memoryBucket map[string][]byte

func (m memoryBucket) put(_ context.Context, k, _ string, b []byte) error       { m[k] = b; return nil }
func (m memoryBucket) get(_ context.Context, k string, _ int64) ([]byte, error) { return m[k], nil }
func (m memoryBucket) remove(_ context.Context, k string) error                 { delete(m, k); return nil }

func TestAttachments(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	bucket := memoryBucket{}
	cfg := Config{Public: true, Origin: "https://site.test", Media: t.TempDir(), store: bucket, AuthorQuota: 100, MediaQuota: 150}
	h, err := New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	anon := client{h, nil}
	users := map[string]client{}
	for _, role := range []string{"member", "author", "admin"} {
		var id int64
		if e := pool.QueryRow(ctx, "INSERT INTO users(name,role) VALUES($1,$1) RETURNING id", role).Scan(&id); e != nil {
			t.Fatal(e)
		}
		if _, e := pool.Exec(ctx, "INSERT INTO sessions(hash,user_id) VALUES($1,$2)", digest(role), id); e != nil {
			t.Fatal(e)
		}
		users[role] = client{h, &http.Cookie{Name: "session", Value: role}}
	}
	pdf := []byte("%PDF-1.7\nstartxref\n32\n%%EOF")
	anon.call(t, "POST", "/api/media", pdf, 401)
	users["member"].call(t, "POST", "/api/media", pdf, 403)
	owner := users["author"]
	var a struct{ URL, Mime string }
	if err = json.Unmarshal([]byte(owner.call(t, "POST", "/api/media", pdf, 200)), &a); err != nil || a.Mime != "application/pdf" {
		t.Fatal(err, a)
	}
	if len(bucket) != 1 {
		t.Fatal("expected exactly one private object")
	}
	anon.call(t, "GET", a.URL, nil, 404)
	users["admin"].call(t, "GET", a.URL, nil, 404)
	owner.call(t, "GET", a.URL, nil, 200)
	doc := submission{Status: "draft", Document: document.Document{Metadata: document.Metadata{Title: "Attachment"}, Body: "[PDF](" + a.URL + ")"}}
	s := server{pool: pool}
	if _, err = s.persist(ctx, 3, "", doc); err == nil {
		t.Fatal("other author linked private file")
	}
	article, err := s.persist(ctx, 2, "", doc)
	if err != nil {
		t.Fatal(err)
	}
	anon.call(t, "GET", a.URL, nil, 404)
	doc.Status = "published"
	doc.Version = article.Version
	article, err = s.persist(ctx, 2, article.Slug, doc)
	if err != nil {
		t.Fatal(err)
	}
	w := anon.send("GET", a.URL, nil)
	if w.Code != 200 || !bytes.Equal(pdf, w.Body.Bytes()) || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") || w.Header().Get("Cloudflare-CDN-Cache-Control") == "" {
		t.Fatal(w.Code, w.Header())
	}
	req := httptest.NewRequest("GET", a.URL, nil)
	req.Header.Set("Range", "bytes=1-3")
	partial := httptest.NewRecorder()
	h.ServeHTTP(partial, req)
	if partial.Code != 206 || partial.Body.String() != "PDF" || partial.Header().Get("Content-Range") != fmt.Sprintf("bytes 1-3/%d", len(pdf)) {
		t.Fatalf("unexpected attachment range: %d %q", partial.Code, partial.Body)
	}
	doc.Status = "draft"
	doc.Version = article.Version
	if _, err = s.persist(ctx, 2, article.Slug, doc); err != nil {
		t.Fatal(err)
	}
	anon.call(t, "GET", a.URL, nil, 404)
	owner.call(t, "POST", "/api/media", bytes.ReplaceAll(pdf, []byte("32"), bytes.Repeat([]byte("3"), 60)), 413)
	if len(bucket) != 1 {
		t.Fatal("over-quota upload wrote to R2")
	}
	users["admin"].call(t, "POST", "/api/media", pdf, 200)
}
func TestValidateAttachments(t *testing.T) {
	frame := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black, color.White})
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{1, 1}}); err != nil {
		t.Fatal(err)
	}
	if mime, e := attachmentType(b.Bytes()); e != nil || mime != "image/gif" {
		t.Fatal(e)
	}
	for _, v := range [][]byte{b.Bytes()[:b.Len()-2], []byte("%PDF-1.5\ninvalid"), []byte("<svg/>")} {
		if _, e := attachmentType(v); e == nil {
			t.Fatal("invalid content accepted")
		}
	}
}
func TestTunnelLimits(t *testing.T) {
	g := newTunnelLimits()
	r := httptest.NewRequest("GET", "/auth/google/login", nil)
	if g.allow(r) {
		t.Fatal("no trusted IP")
	}
	r.Header.Set("CF-Connecting-IP", "192.0.2.1")
	for i := 0; i < 12; i++ {
		if !g.allow(r) {
			t.Fatal(i)
		}
	}
	if g.allow(r) {
		t.Fatal("expected throttle")
	}
	r.Header.Set("CF-Connecting-IP", "192.0.2.2")
	if !g.allow(r) {
		t.Fatal("separate IP")
	}
}

func TestR2PrivateObject(t *testing.T) {
	t.Setenv("R2_ACCOUNT_ID", strings.Repeat("a", 32))
	t.Setenv("R2_PRIVATE_BUCKET", "test-private")
	t.Setenv("R2_ACCESS_KEY_ID", "fixture")
	t.Setenv("R2_SECRET_ACCESS_KEY", "fixture")
	backend, err := loadR2(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	bucket := backend.(*r2Store)
	var stored []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/test-private/media/sample" || !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") || r.Header.Get("x-amz-acl") != "" {
			t.Error("unexpected S3 request")
			w.WriteHeader(403)
			return
		}
		switch r.Method {
		case "PUT":
			stored, _ = io.ReadAll(r.Body)
		case "GET":
			_, _ = w.Write(stored)
		case "DELETE":
			stored = nil
			w.WriteHeader(204)
		default:
			t.Error("unexpected S3 method")
		}
	}))
	defer srv.Close()
	bucket.client = s3.New(bucket.client.Options(), func(o *s3.Options) { o.BaseEndpoint = &srv.URL })
	ctx := context.Background()
	if err = bucket.put(ctx, "media/sample", "application/pdf", []byte("sample")); err != nil {
		t.Fatal(err)
	}
	if _, err = bucket.get(ctx, "media/sample", 5); err == nil {
		t.Fatal("oversize accepted")
	}
	if b, e := bucket.get(ctx, "media/sample", 6); e != nil || string(b) != "sample" {
		t.Fatal(e)
	}
	if err = bucket.remove(ctx, "media/sample"); err != nil || stored != nil {
		t.Fatal(err)
	}
}
