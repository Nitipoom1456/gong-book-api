package uploads

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
)

const (
	linkLifetime  = 5 * time.Minute
	deleteTimeout = 20 * time.Second
	attempts      = 3
)

type Storage struct {
	client *minio.Client
	bucket string
}

func NewStorage(settings config.Storage) (*Storage, error) {
	if settings.Endpoint == "" && settings.Bucket == "" && settings.AccessKey == "" && settings.SecretKey == "" {
		return nil, nil
	}
	for name, value := range map[string]string{
		"STORAGE_ENDPOINT":   settings.Endpoint,
		"STORAGE_BUCKET":     settings.Bucket,
		"STORAGE_ACCESS_KEY": settings.AccessKey,
		"STORAGE_SECRET_KEY": settings.SecretKey,
	} {
		if value == "" {
			return nil, fmt.Errorf("%s is missing: photo uploads need all of their settings, or none", name)
		}
	}
	endpoint, err := url.Parse(settings.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("STORAGE_ENDPOINT: %w", err)
	}
	if endpoint.Host == "" || (endpoint.Scheme != "https" && endpoint.Scheme != "http") {
		return nil, errors.New("STORAGE_ENDPOINT must start with https:// or http://")
	}
	client, err := minio.New(endpoint.Host, &minio.Options{
		Creds:      credentials.NewStaticV4(settings.AccessKey, settings.SecretKey, ""),
		Secure:     endpoint.Scheme == "https",
		Region:     settings.Region,
		MaxRetries: attempts,
	})
	if err != nil {
		return nil, fmt.Errorf("STORAGE_ENDPOINT: %w", err)
	}
	return &Storage{client, settings.Bucket}, nil
}

func (s *Storage) uploadLink(ctx context.Context, key, contentType string, size int64) (*url.URL, error) {
	return s.client.PresignHeader(ctx, http.MethodPut, s.bucket, key, linkLifetime, nil, http.Header{
		"Content-Type":   {contentType},
		"Content-Length": {strconv.FormatInt(size, 10)},
	})
}

func (s *Storage) downloadLink(ctx context.Context, key string) (*url.URL, error) {
	return s.client.PresignedGetObject(ctx, s.bucket, key, linkLifetime, nil)
}

func (s *Storage) DeleteFilesOf(ctx context.Context, userID uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, deleteTimeout)
	defer cancel()
	var keys []string
	for file := range s.client.ListObjectsIter(ctx, s.bucket, minio.ListObjectsOptions{Prefix: folderOf(userID), Recursive: true}) {
		if file.Err != nil {
			return fmt.Errorf("list the files: %w", file.Err)
		}
		keys = append(keys, file.Key)
	}
	return s.Delete(ctx, keys)
}

func (s *Storage) Delete(ctx context.Context, keys []string) error {
	doomed := make(chan minio.ObjectInfo, len(keys))
	for _, key := range keys {
		doomed <- minio.ObjectInfo{Key: key}
	}
	close(doomed)
	var failures []error
	for failure := range s.client.RemoveObjects(ctx, s.bucket, doomed, minio.RemoveObjectsOptions{}) {
		failures = append(failures, fmt.Errorf("delete a file: %w", failure.Err))
	}
	return errors.Join(failures...)
}

type Folder struct {
	Owner uuid.UUID
	Files []File
}

type File struct {
	Key        string
	UploadedAt time.Time
}

func (s *Storage) Folders(ctx context.Context) iter.Seq2[Folder, error] {
	return func(yield func(Folder, error) bool) {
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		var folder Folder
		for file := range s.client.ListObjectsIter(ctx, s.bucket, minio.ListObjectsOptions{Recursive: true}) {
			if file.Err != nil {
				yield(Folder{}, fmt.Errorf("list the files: %w", file.Err))
				return
			}
			owner, ok := ownerOf(file.Key)
			if !ok {
				continue
			}
			if owner != folder.Owner && len(folder.Files) > 0 {
				if !yield(folder, nil) {
					return
				}
				folder.Files = nil
			}
			folder.Owner = owner
			folder.Files = append(folder.Files, File{file.Key, file.LastModified})
		}
		if len(folder.Files) > 0 {
			yield(folder, nil)
		}
	}
}

func folderOf(userID uuid.UUID) string {
	return userID.String() + "/"
}

func owns(userID uuid.UUID, key string) bool {
	name, inside := strings.CutPrefix(key, folderOf(userID))
	return inside && validName.MatchString(name)
}

func ownerOf(key string) (uuid.UUID, bool) {
	folder, _, _ := strings.Cut(key, "/")
	owner, err := uuid.Parse(folder)
	return owner, err == nil && owns(owner, key)
}
