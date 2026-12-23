package entitlements

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbgen"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/httpx"
)

const (
	WebhookPath       = "/v1/webhooks/revenuecat"
	LiveRevenueCat    = "https://api.revenuecat.com"
	revenueCatTimeout = 5 * time.Second
	largestAnswer     = 4 << 20
)

var ErrRevenueCat = errors.New("revenuecat did not answer")

type RevenueCat struct {
	pool        *pgxpool.Pool
	client      *http.Client
	url         string
	secretKey   string
	webhookAuth string
}

func NewRevenueCat(settings config.RevenueCat, pool *pgxpool.Pool, baseURL string) (*RevenueCat, error) {
	switch {
	case settings.SecretKey == "" && settings.WebhookAuth == "":
		return nil, nil
	case settings.SecretKey == "" || settings.WebhookAuth == "":
		return nil, errors.New("purchases need both REVENUECAT_SECRET_KEY and REVENUECAT_WEBHOOK_AUTH, or neither")
	}
	return &RevenueCat{pool, &http.Client{Timeout: revenueCatTimeout}, baseURL, settings.SecretKey, settings.WebhookAuth}, nil
}

func (r *RevenueCat) Refresh(ctx context.Context, userID uuid.UUID) (paid bool, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) (err error) {
		if _, err := dbgen.New(tx).LockUser(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
			return ErrUnknownUser
		} else if err != nil {
			return err
		}
		if paid, err = r.hasLifetime(ctx, userID); err != nil {
			return errors.Join(ErrRevenueCat, err)
		}
		if paid {
			return NewStore(tx).Grant(ctx, userID)
		}
		return NewStore(tx).Revoke(ctx, userID)
	})
	return paid && err == nil, err
}

func (r *RevenueCat) hasLifetime(ctx context.Context, userID uuid.UUID) (bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, r.url+"/v1/subscribers/"+url.PathEscape(userID.String()), nil)
	if err != nil {
		return false, err
	}
	request.Header.Set("Authorization", "Bearer "+r.secretKey)
	response, err := r.client.Do(request)
	if err != nil {
		return false, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusCreated {
		return false, fmt.Errorf("status %d", response.StatusCode)
	}
	var customer struct {
		Subscriber struct {
			Entitlements map[string]struct {
				ExpiresDate *time.Time `json:"expires_date"`
			} `json:"entitlements"`
		} `json:"subscriber"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, largestAnswer)).Decode(&customer); err != nil {
		return false, err
	}
	if customer.Subscriber.Entitlements == nil {
		return false, errors.New("the answer has no entitlements")
	}
	owned, found := customer.Subscriber.Entitlements[lifetime]
	return found && (owned.ExpiresDate == nil || owned.ExpiresDate.After(time.Now())), nil
}

type webhook struct {
	Event struct {
		ID              string   `json:"id"`
		Type            string   `json:"type"`
		AppUserID       string   `json:"app_user_id"`
		OriginalID      string   `json:"original_app_user_id"`
		Aliases         []string `json:"aliases"`
		TransferredFrom []string `json:"transferred_from"`
		TransferredTo   []string `json:"transferred_to"`
	} `json:"event"`
}

func (w webhook) users() (users []uuid.UUID) {
	seen := map[string]bool{}
	for _, ids := range [][]string{
		{w.Event.AppUserID, w.Event.OriginalID}, w.Event.Aliases, w.Event.TransferredFrom, w.Event.TransferredTo,
	} {
		for _, id := range ids {
			user, err := uuid.Parse(id)
			if err != nil || user.String() != id || seen[id] {
				continue
			}
			seen[id] = true
			users = append(users, user)
		}
	}
	return users
}

func Webhook(purchases *RevenueCat, logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if purchases == nil {
			httpx.Abort(c, http.StatusServiceUnavailable, httpx.TypeBlank, purchasesOff)
			return
		}
		if subtle.ConstantTimeCompare([]byte(c.GetHeader("Authorization")), []byte(purchases.webhookAuth)) != 1 {
			httpx.Abort(c, http.StatusUnauthorized, httpx.TypeBlank, "")
			return
		}
		var received webhook
		if err := c.ShouldBindJSON(&received); err != nil || received.Event.Type == "" {
			httpx.Abort(c, http.StatusBadRequest, httpx.TypeBlank, "This is not a RevenueCat event.")
			return
		}
		ctx := c.Request.Context()
		refreshed := 0
		var failures []error
		for _, user := range received.users() {
			switch _, err := purchases.Refresh(ctx, user); {
			case err == nil:
				refreshed++
			case !errors.Is(err, ErrUnknownUser):
				failures = append(failures, err)
			}
		}
		event := []any{
			slog.String("event", received.Event.ID), slog.String("type", received.Event.Type), slog.Int("refreshed", refreshed),
		}
		if err := errors.Join(failures...); err != nil {
			logger.ErrorContext(ctx, "purchase event failed", append(event, slog.Any("error", err))...)
			httpx.Abort(c, http.StatusBadGateway, httpx.TypeBlank, "Send this event again.")
			return
		}
		logger.InfoContext(ctx, "purchase event", event...)
		c.Status(http.StatusOK)
	}
}
