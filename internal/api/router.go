package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"golang-interview/internal/api/handler"
	"golang-interview/internal/api/middleware"
)

func NewRouter(wh *handler.WithdrawalHandler, apiToken string) *chi.Mux {
	r := chi.NewRouter()

	r.Use(middleware.Recovery)
	r.Use(middleware.Logging)

	r.Route("/v1", func(r chi.Router) {
		r.Use(middleware.Auth(apiToken))

		r.Post("/withdrawals", wh.Create)
		r.Get("/withdrawals/{id}", wh.Get)
		r.Post("/withdrawals/{id}/confirm", wh.Confirm)
	})

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok"}`))
	})

	return r
}
