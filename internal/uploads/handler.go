package uploads

import (
	"context"
	"net/http"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/auth"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/httpx"
)

const largestPhoto = 500_000

var (
	extensions = map[api.PhotoType]string{api.ImageJpeg: ".jpg", api.ImageWebp: ".webp"}
	validName  = regexp.MustCompile(`^[0-9a-f-]{36}\.(jpg|webp)$`)
)

type Handler struct {
	storage *Storage
}

func NewHandler(storage *Storage) Handler {
	return Handler{storage}
}

func (h Handler) CreateUpload(ctx context.Context, request api.CreateUploadRequestObject) (api.CreateUploadResponseObject, error) {
	userID, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	photo := *request.Body
	extension, isImage := extensions[photo.ContentType]
	switch {
	case !isImage:
		return nil, httpx.Fail(http.StatusUnsupportedMediaType, "Send a JPEG or a WebP image.")
	case photo.Size > largestPhoto:
		return nil, httpx.Fail(http.StatusRequestEntityTooLarge, "A photo can be 500 KB at most.")
	case photo.Size < 1:
		return nil, httpx.Fail(http.StatusBadRequest, "The size must be the length of the file in bytes.")
	}
	key := folderOf(userID) + uuid.NewString() + extension
	expiresAt := expiry()
	link, err := h.storage.uploadLink(ctx, key, string(photo.ContentType), photo.Size)
	if err != nil {
		return nil, err
	}
	return api.CreateUpload200JSONResponse{Key: key, URL: link.String(), ExpiresAt: expiresAt}, nil
}

func (h Handler) GetUpload(ctx context.Context, request api.GetUploadRequestObject) (api.GetUploadResponseObject, error) {
	userID, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	if !owns(userID, request.Params.Key) {
		return nil, httpx.Fail(http.StatusNotFound, "This account has no such photo.")
	}
	expiresAt := expiry()
	link, err := h.storage.downloadLink(ctx, request.Params.Key)
	if err != nil {
		return nil, err
	}
	return api.GetUpload200JSONResponse{URL: link.String(), ExpiresAt: expiresAt}, nil
}

func (h Handler) caller(ctx context.Context) (uuid.UUID, error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return uuid.Nil, httpx.Fail(http.StatusUnauthorized, "Sign in again.")
	}
	if h.storage == nil {
		return uuid.Nil, httpx.Fail(http.StatusServiceUnavailable, "Photo uploads are not set up on this server.")
	}
	return userID, nil
}

func expiry() time.Time {
	return time.Now().UTC().Add(linkLifetime).Truncate(time.Millisecond)
}
