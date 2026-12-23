package bookstores

import (
	"context"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbgen"
)

type Handler struct {
	queries *dbgen.Queries
}

func NewHandler(db dbgen.DBTX) Handler {
	return Handler{dbgen.New(db)}
}

func (h Handler) ListBookstores(ctx context.Context, _ api.ListBookstoresRequestObject) (api.ListBookstoresResponseObject, error) {
	rows, err := h.queries.ListBookstores(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.Bookstore, len(rows))
	for i, row := range rows {
		items[i] = api.Bookstore{
			ID:           row.ID,
			Name:         row.Name,
			Region:       row.Region,
			TextURL:      row.TextUrl,
			IsbnURL:      row.IsbnUrl,
			AffiliateURL: row.AffiliateUrl,
		}
	}
	return api.ListBookstores200JSONResponse{Items: items}, nil
}
