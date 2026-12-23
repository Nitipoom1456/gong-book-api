package uploads

import (
	"strings"
	"testing"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
)

func TestStorageNeedsAllOfItsSettingsOrNone(t *testing.T) {
	full := config.Storage{Endpoint: "https://files.example", Bucket: "photos", Region: "auto", AccessKey: "key", SecretKey: "secret"}
	if storage, err := NewStorage(full); storage == nil || err != nil {
		t.Errorf("all settings = %v, %v", storage, err)
	}
	if storage, err := NewStorage(config.Storage{Region: "auto"}); storage != nil || err != nil {
		t.Errorf("no settings = %v, %v", storage, err)
	}
	for setting, change := range map[string]func(*config.Storage){
		"STORAGE_ENDPOINT is missing":   func(s *config.Storage) { s.Endpoint = "" },
		"STORAGE_BUCKET is missing":     func(s *config.Storage) { s.Bucket = "" },
		"STORAGE_ACCESS_KEY is missing": func(s *config.Storage) { s.AccessKey = "" },
		"STORAGE_SECRET_KEY is missing": func(s *config.Storage) { s.SecretKey = "" },
		"STORAGE_ENDPOINT must start":   func(s *config.Storage) { s.Endpoint = "files.example" },
	} {
		settings := full
		change(&settings)
		if storage, err := NewStorage(settings); storage != nil || err == nil || !strings.HasPrefix(err.Error(), setting) {
			t.Errorf("NewStorage = %v, %v, want %q", storage, err, setting)
		}
	}
}
