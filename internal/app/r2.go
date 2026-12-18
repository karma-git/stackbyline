package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// R2 is never public. The application checks ownership and publication on reads.
type objectStore interface {
	put(context.Context, string, string, []byte) error
	get(context.Context, string, int64) ([]byte, error)
	remove(context.Context, string) error
}
type r2Store struct {
	client *s3.Client
	bucket string
}

func loadR2() (objectStore, error) {
	account, bucket := os.Getenv("R2_ACCOUNT_ID"), os.Getenv("R2_PRIVATE_BUCKET")
	id, key := os.Getenv("R2_ACCESS_KEY_ID"), os.Getenv("R2_SECRET_ACCESS_KEY")
	if account == "" && bucket == "" && id == "" && key == "" {
		return nil, nil
	}
	if !regexp.MustCompile("^[a-f0-9]{32}$").MatchString(account) || !regexp.MustCompile("^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$").MatchString(bucket) || id == "" || key == "" {
		return nil, errors.New("incomplete or invalid R2 configuration")
	}
	return &r2Store{s3.New(s3.Options{
		Region: "auto", BaseEndpoint: aws.String("https://" + account + ".r2.cloudflarestorage.com"),
		UsePathStyle: true, Credentials: credentials.NewStaticCredentialsProvider(id, key, ""),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
		HTTPClient:                 &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}), bucket}, nil
}

func (b *r2Store) put(ctx context.Context, key, mime string, body []byte) error {
	_, err := b.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &b.bucket, Key: &key, ContentType: &mime, Body: bytes.NewReader(body)})
	return err
}
func (b *r2Store) get(ctx context.Context, key string, limit int64) ([]byte, error) {
	obj, err := b.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &b.bucket, Key: &key})
	if err != nil {
		return nil, err
	}
	defer obj.Body.Close()
	if obj.ContentLength == nil || *obj.ContentLength < 0 || *obj.ContentLength > limit {
		return nil, errors.New("oversize R2 object")
	}
	data := make([]byte, *obj.ContentLength)
	_, err = io.ReadFull(obj.Body, data)
	return data, err
}
func (b *r2Store) remove(ctx context.Context, key string) error {
	_, err := b.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &b.bucket, Key: &key})
	return err
}
