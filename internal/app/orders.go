package app

import "net/http"

type orderAPI struct {
	db                 catalogDatabase
	deliveryFeeKopecks int64
	trustCaddyProxy    bool
}

func (api orderAPI) register(mux *http.ServeMux, catalog catalogAPI) {
	mux.HandleFunc("POST /api/v1/orders/quote", api.quote)
	mux.HandleFunc("POST /api/v1/orders", api.create)
	mux.HandleFunc("GET /api/v1/orders/{number}/status", api.status)
	mux.HandleFunc("GET /api/v1/admin/orders", catalog.protected(false, api.queue))
	mux.HandleFunc("GET /api/v1/admin/orders/archive", catalog.protected(false, api.archive))
	mux.HandleFunc("POST /api/v1/admin/orders/{number}/decision", catalog.protected(true, api.decision))
	mux.HandleFunc("POST /api/v1/admin/orders/{number}/payment", catalog.protected(true, api.payment))
}
