package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	apps3 "github.com/karma-git/appkit-go/appkit/s3"
)

// Compare the published client with the production adapter using only synthetic
// credentials and a loopback S3 endpoint.
func TestR2AppKit(t *testing.T) {
	for _, kv := range os.Environ() {
		if key, _, _ := strings.Cut(kv, "="); strings.HasPrefix(key, "AWS_") {
			t.Setenv(key, "")
		}
	}
	t.Setenv("AWS_CONFIG_FILE", os.DevNull)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", os.DevNull)
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	env := environment{
		"R2_ACCOUNT_ID": strings.Repeat("a", 32), "R2_PRIVATE_BUCKET": "test-private",
		"R2_ACCESS_KEY_ID": "fixture", "R2_SECRET_ACCESS_KEY": "fixture",
	}
	load := func() *r2Store {
		t.Helper()
		store, err := loadR2(func(k string) string { return env[k] })
		if err != nil {
			t.Fatal(err)
		}
		return store.(*r2Store)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/test-private/") || !strings.Contains(r.Header.Get("Authorization"), "/auto/s3/aws4_request") {
			t.Error("expected a signed path-style request in region auto")
		}
		for name := range r.Header {
			if strings.HasPrefix(name, "X-Amz-Checksum-") || name == "X-Amz-Sdk-Checksum-Algorithm" || name == "X-Amz-Acl" {
				t.Errorf("unexpected optional S3 header %s", name)
			}
		}
		switch r.URL.Path {
		case "/test-private/unknown":
			w.(http.Flusher).Flush() // chunked, with no Content-Length
			io.WriteString(w, "data")
		case "/test-private/empty":
			w.Header().Set("Content-Length", "0")
		case "/test-private/slow":
			w.Header().Set("Content-Length", "4")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "/test-private/redirect":
			http.Redirect(w, r, "/test-private/forbidden", http.StatusTemporaryRedirect)
		case "/test-private/sample":
			switch r.Method {
			case "PUT":
				b, err := io.ReadAll(r.Body)
				if err != nil || string(b) != "data" || r.Header.Get("Content-Type") != "application/pdf" {
					t.Error("unexpected upload")
				}
			case "GET":
				http.ServeContent(w, r, "sample", time.Time{}, strings.NewReader("data"))
			case "DELETE":
				w.WriteHeader(204)
			default:
				t.Errorf("unexpected method %s", r.Method)
			}
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
			w.WriteHeader(403)
		}
	}))
	defer srv.Close()

	current := load()
	opts := current.client.Options()
	transport := *opts.HTTPClient.(*http.Client)
	if transport.Timeout != 15*time.Second {
		t.Fatalf("unexpected R2 timeout %s", transport.Timeout)
	}
	transport.Timeout = 500 * time.Millisecond // exercise the same policy with a shorter deadline
	opts.BaseEndpoint, opts.HTTPClient = &srv.URL, &transport
	current.client = s3.New(opts)
	cfg := apps3.Config{
		Endpoint: srv.URL, Region: "auto", Bucket: current.bucket, UsePathStyle: true,
		AccessKeyID: env["R2_ACCESS_KEY_ID"], SecretAccessKey: env["R2_SECRET_ACCESS_KEY"],
		PresignTTL: time.Minute, HTTPClient: &transport,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	ctx := t.Context()
	candidate, err := apps3.NewClient(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for name, store := range map[string]objectStore{"current": current, "appkit": appKitBucket{candidate}} {
		t.Run(name, func(t *testing.T) {
			if err := store.put(ctx, "sample", "application/pdf", []byte("data")); err != nil {
				t.Fatal(err)
			}
			for key, limit := range map[string]int64{"unknown": 4, "redirect": 100, "sample": 3} {
				if _, err := store.get(ctx, key, limit); err == nil {
					t.Errorf("accepted %s", key)
				}
			}
			if b, err := store.get(ctx, "empty", 0); err != nil || len(b) != 0 {
				t.Errorf("empty object: %v", err)
			}
			data, err := store.get(ctx, "sample", 4)
			if err != nil || string(data) != "data" {
				t.Fatalf("bounded read: %q, %v", data, err)
			}
			// Media and speech serve ranges locally after a bounded object read.
			r := httptest.NewRequest("GET", "/media/sample", nil)
			r.Header.Set("Range", "bytes=1-2")
			w := httptest.NewRecorder()
			http.ServeContent(w, r, "sample", time.Time{}, bytes.NewReader(data))
			if w.Code != 206 || w.Body.String() != "at" || w.Header().Get("Content-Range") != "bytes 1-2/4" {
				t.Errorf("unexpected range: %d %q", w.Code, w.Body)
			}
			stalled, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if _, err := store.get(stalled, "slow", 4); !errors.Is(err, context.DeadlineExceeded) || stalled.Err() != nil {
				t.Errorf("HTTP client did not time out the stalled body: %v", err)
			}
			if err := store.remove(ctx, "sample"); err != nil {
				t.Fatal(err)
			}
		})
	}
	// Also check a wire-level range. AppKit exposes this via the raw SDK.
	for _, client := range []*s3.Client{current.client, candidate.Raw()} {
		obj, err := client.GetObject(ctx, &s3.GetObjectInput{
			Bucket: &current.bucket, Key: aws.String("sample"), Range: aws.String("bytes=1-2"),
		})
		if err != nil {
			t.Fatal(err)
		}
		part, err := io.ReadAll(obj.Body)
		obj.Body.Close()
		if err != nil || string(part) != "at" || aws.ToString(obj.ContentRange) != "bytes 1-2/4" {
			t.Errorf("S3 range: %q, %v", part, err)
		}
	}
	// AppKit calls LoadDefaultConfig, so unrelated AWS settings on an existing
	// installation can change retries or even prevent offline config validation.
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
	ambient, err := apps3.NewClient(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if ambient.Raw().Options().Retryer.MaxAttempts() != 1 || load().client.Options().Retryer.MaxAttempts() == 1 {
		t.Fatal("re-evaluate AppKit's AWS environment isolation")
	}
	t.Setenv("AWS_MAX_ATTEMPTS", "invalid")
	load()
	if _, err := apps3.NewClient(ctx, cfg); err == nil {
		t.Fatal("re-evaluate AppKit's dependency on ambient AWS config")
	}
}

type appKitBucket struct{ *apps3.Client }

func (b appKitBucket) put(ctx context.Context, key, mime string, body []byte) error {
	return b.Put(ctx, key, bytes.NewReader(body), func(o *apps3.Options) { o.ContentType = &mime })
}
func (b appKitBucket) get(ctx context.Context, key string, limit int64) ([]byte, error) {
	data, _, err := b.GetBounded(ctx, key, limit)
	return data, err
}
func (b appKitBucket) remove(ctx context.Context, key string) error {
	return b.Delete(ctx, key)
}
