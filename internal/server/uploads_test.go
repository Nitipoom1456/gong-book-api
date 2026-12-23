package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/auth"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbtest"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/log"
	"github.com/Nitipoom1456/gong-book-api/internal/uploads"
)

const uploadPath = "/v1/uploads/covers"

type photoServer struct {
	*testing.T
	engine  *gin.Engine
	pool    *pgxpool.Pool
	users   fakeAuthenticator
	files   *minio.Client
	storage config.Storage
}

func newPhotoServer(t *testing.T) *photoServer {
	t.Helper()
	container, err := testcontainers.Run(t.Context(), "cgr.dev/chainguard/minio:latest",
		testcontainers.WithCmd("server", "/data"),
		testcontainers.WithEnv(map[string]string{"MINIO_ROOT_USER": "gong", "MINIO_ROOT_PASSWORD": "gong-local"}),
		testcontainers.WithExposedPorts("9000/tcp"),
		testcontainers.WithWaitStrategy(wait.ForHTTP("/minio/health/ready").WithPort("9000/tcp")),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatal(err)
	}
	host, err := container.PortEndpoint(t.Context(), "9000/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	files, err := minio.New(host, &minio.Options{Creds: credentials.NewStaticV4("gong", "gong-local", "")})
	if err != nil {
		t.Fatal(err)
	}
	if err := files.MakeBucket(t.Context(), "photos", minio.MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	s := &photoServer{
		T: t, pool: dbtest.New(t), users: fakeAuthenticator{}, files: files,
		storage: config.Storage{Endpoint: "http://" + host, Bucket: "photos", Region: "us-east-1", AccessKey: "gong", SecretKey: "gong-local"},
	}
	s.engine = s.engineWith(s.storage)
	return s
}

func (s *photoServer) engineWith(settings config.Storage) *gin.Engine {
	s.Helper()
	photos, err := uploads.NewStorage(settings)
	if err != nil {
		s.Fatal(err)
	}
	accessTokens, err := auth.NewAccessTokens(jwtSecret)
	if err != nil {
		s.Fatal(err)
	}
	engine, err := New(Dependencies{
		Config: config.Config{Environment: config.Production, AndroidPackage: "com.example.gong"},
		Logger: log.New(io.Discard), Pool: s.pool, Authenticator: s.users, Photos: photos,
		Sessions: auth.NewSessions(s.pool, accessTokens, nil, nil),
	})
	if err != nil {
		s.Fatal(err)
	}
	return engine
}

func (s *photoServer) paidUser() uuid.UUID {
	s.Helper()
	user := dbtest.NewUser(s.Context(), s.T, s.pool)
	s.users[user.String()] = user
	if _, err := s.pool.Exec(s.Context(), "INSERT INTO entitlements (user_id, name) VALUES ($1, 'lifetime')", user); err != nil {
		s.Fatal(err)
	}
	return user
}

func (s *photoServer) call(engine http.Handler, user uuid.UUID, method, path string, body any) *httptest.ResponseRecorder {
	s.Helper()
	content, err := json.Marshal(body)
	if err != nil {
		s.Fatal(err)
	}
	request := httptest.NewRequestWithContext(s.Context(), method, path, bytes.NewReader(content))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+user.String())
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	return response
}

func answer[T any](t *testing.T, response *httptest.ResponseRecorder) (content T) {
	t.Helper()
	if err := json.Unmarshal(response.Body.Bytes(), &content); err != nil || response.Code != http.StatusOK {
		t.Fatalf("answer = %d %s", response.Code, response.Body)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	return content
}

func (s *photoServer) ask(user uuid.UUID, contentType string, size int) *httptest.ResponseRecorder {
	s.Helper()
	return s.call(s.engine, user, http.MethodPost, uploadPath, claims{"contentType": contentType, "size": size})
}

func (s *photoServer) read(user uuid.UUID, key string) *httptest.ResponseRecorder {
	s.Helper()
	return s.call(s.engine, user, http.MethodGet, uploadPath+"?key="+url.QueryEscape(key), nil)
}

func (s *photoServer) http(method, link, contentType, body string) (status int, content string) {
	s.Helper()
	request, err := http.NewRequestWithContext(s.Context(), method, link, strings.NewReader(body))
	if err != nil {
		s.Fatal(err)
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		s.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	read, err := io.ReadAll(response.Body)
	if err != nil {
		s.Fatal(err)
	}
	return response.StatusCode, string(read)
}

func (s *photoServer) upload(user uuid.UUID, photo string) (key string) {
	s.Helper()
	link := answer[api.UploadLink](s.T, s.ask(user, "image/jpeg", len(photo)))
	if status, body := s.http(http.MethodPut, link.URL, "image/jpeg", photo); status != http.StatusOK {
		s.Fatalf("upload = %d %s", status, body)
	}
	return link.Key
}

func (s *photoServer) stored() (keys []string) {
	s.Helper()
	for file := range s.files.ListObjectsIter(s.Context(), "photos", minio.ListObjectsOptions{Recursive: true}) {
		if file.Err != nil {
			s.Fatal(file.Err)
		}
		keys = append(keys, file.Key)
	}
	return keys
}

func TestPhotos(t *testing.T) {
	t.Parallel()
	s := newPhotoServer(t)
	ann, bob := s.paidUser(), s.paidUser()

	t.Run("a photo comes back as it was sent", func(t *testing.T) {
		key := s.upload(ann, "a cover")
		link := answer[api.DownloadLink](t, s.read(ann, key))
		if left := time.Until(link.ExpiresAt); left < 4*time.Minute || left > 5*time.Minute {
			t.Errorf("the link lasts %s", left)
		}
		if status, body := s.http(http.MethodGet, link.URL, "", ""); status != http.StatusOK || body != "a cover" {
			t.Errorf("download = %d %q", status, body)
		}
		if again := s.upload(ann, "a cover"); again == key {
			t.Error("two uploads got the same key")
		}
	})

	t.Run("the server refuses what is not a small image", func(t *testing.T) {
		expectProblem(t, s.ask(ann, "image/jpeg", 500_001), http.StatusRequestEntityTooLarge, "about:blank")
		expectProblem(t, s.ask(ann, "image/jpeg", 0), http.StatusBadRequest, "about:blank")
		for _, contentType := range []string{"application/pdf", "image/svg+xml", "text/html", ""} {
			expectProblem(t, s.ask(ann, contentType, 100), http.StatusUnsupportedMediaType, "about:blank")
		}
		if largest := s.ask(ann, "image/webp", 500_000); largest.Code != http.StatusOK {
			t.Errorf("500 KB = %d %s", largest.Code, largest.Body)
		}
	})

	t.Run("the storage refuses anything but the photo that was announced", func(t *testing.T) {
		before := len(s.stored())
		link := answer[api.UploadLink](t, s.ask(ann, "image/jpeg", 5)).URL
		for name, sent := range map[string]struct{ contentType, body string }{
			"a larger file": {"image/jpeg", strings.Repeat("a", 600_000)},
			"another type":  {"text/html", "12345"},
		} {
			if status, _ := s.http(http.MethodPut, link, sent.contentType, sent.body); status != http.StatusForbidden {
				t.Errorf("%s = %d, want 403", name, status)
			}
		}
		if after := len(s.stored()); after != before {
			t.Errorf("%d files became %d", before, after)
		}
	})

	t.Run("only the owner can read a photo", func(t *testing.T) {
		key := s.upload(ann, "private")
		if status, _ := s.http(http.MethodGet, s.storage.Endpoint+"/photos/"+key, "", ""); status != http.StatusForbidden {
			t.Errorf("without a link = %d, want 403", status)
		}
		for _, wrong := range []string{key, "", bob.String() + "/", bob.String() + "/../" + key, bob.String() + key} {
			expectProblem(t, s.read(bob, wrong), http.StatusNotFound, "about:blank")
		}
	})

	t.Run("a free account gets no links", func(t *testing.T) {
		free := dbtest.NewUser(t.Context(), t, s.pool)
		s.users[free.String()] = free
		expectProblem(t, s.ask(free, "image/jpeg", 100), http.StatusForbidden, "entitlements/required")
	})

	t.Run("a server without storage says so", func(t *testing.T) {
		off := s.engineWith(config.Storage{Region: "us-east-1"})
		expectProblem(t, s.call(off, ann, http.MethodPost, uploadPath, claims{"contentType": "image/jpeg", "size": 1}), http.StatusServiceUnavailable, "about:blank")
	})
}

func TestDeletingAnAccountDeletesItsPhotos(t *testing.T) {
	t.Parallel()
	s := newPhotoServer(t)
	ann, bob := s.paidUser(), s.paidUser()
	s.upload(ann, "a cover")
	s.upload(ann, "a spine")
	kept := s.upload(bob, "a cover")

	broken := s.storage
	broken.Bucket = "a-bucket-that-is-gone"
	expectProblem(t, s.call(s.engineWith(broken), ann, http.MethodDelete, "/v1/me", nil), http.StatusInternalServerError, "about:blank")
	if me := s.call(s.engine, ann, http.MethodGet, "/v1/me", nil); me.Code != http.StatusOK {
		t.Fatalf("the account is gone although its photos are not: %d", me.Code)
	}

	if deleted := s.call(s.engine, ann, http.MethodDelete, "/v1/me", nil); deleted.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", deleted.Code, deleted.Body)
	}
	if left := s.stored(); len(left) != 1 || left[0] != kept {
		t.Errorf("left %v, want only %s", left, kept)
	}
}
