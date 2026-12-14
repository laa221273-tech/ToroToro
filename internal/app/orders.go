package app

import "net/http"

type orderAPI struct {
	db              catalogDatabase
	trustCaddyProxy bool
}

func (api orderAPI) register(mux *http.ServeMux, catalog catalogAPI) {
	mux.HandleFunc("GET /api/v1/order-availability", api.availability)
	mux.HandleFunc("GET /api/v1/admin/operations/schedule", catalog.protected(false, api.getSchedule))
	mux.HandleFunc("PUT /api/v1/admin/operations/schedule", catalog.protected(true, api.putSchedule))
	mux.HandleFunc("GET /api/v1/admin/delivery-tariff", catalog.protected(false, api.deliveryTariff))
	mux.HandleFunc("PUT /api/v1/admin/delivery-tariff", catalog.protected(true, api.updateDeliveryTariff))
	mux.HandleFunc("GET /api/v1/admin/orders/report", catalog.protected(false, api.report))
	mux.HandleFunc("GET /api/v1/admin/orders/report.csv", catalog.protected(false, api.report))
	mux.HandleFunc("GET /api/v1/admin/orders/audit", catalog.protected(false, api.audit))
	mux.HandleFunc("POST /api/v1/admin/orders/{number}/delivery-fee", catalog.protected(true, api.adjustDeliveryFee))
	mux.HandleFunc("POST /api/v1/orders/quote", api.quote)
	mux.HandleFunc("POST /api/v1/orders", api.create)
	mux.HandleFunc("GET /api/v1/orders/{number}/status", api.status)
	mux.HandleFunc("GET /api/v1/admin/orders", catalog.protected(false, api.queue))
	mux.HandleFunc("GET /api/v1/admin/orders/archive", catalog.protected(false, api.archive))
	mux.HandleFunc("POST /api/v1/admin/orders/{number}/decision", catalog.protected(true, api.decision))
	mux.HandleFunc("POST /api/v1/admin/orders/{number}/payment", catalog.protected(true, api.payment))
	mux.HandleFunc("GET /api/v1/admin/orders/{number}/contact-retention", catalog.protected(false, api.getContactRetention))
	mux.HandleFunc("PUT /api/v1/admin/orders/{number}/contact-retention", catalog.protected(true, api.changeContactRetention))
	mux.HandleFunc("DELETE /api/v1/admin/orders/{number}/contact-retention", catalog.protected(true, api.changeContactRetention))
	mux.HandleFunc("POST /api/v1/admin/orders/{number}/contact-retention/erase", catalog.protected(true, api.changeContactRetention))
}
