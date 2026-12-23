package server

import "net/http"

func (server *Server) registerTokens(mux *http.ServeMux) {
	server.registerWalt(mux)
	server.registerPayPal(mux)
	mux.HandleFunc("GET /api/v1/tokens/assets", server.handleTokenHTTPAssets)
	mux.HandleFunc("GET /api/v1/tokens/products", server.handleTokenHTTPProducts)
	mux.HandleFunc("GET /api/v1/tokens/issuer", server.handleTokenHTTPIssuer)
	mux.HandleFunc("GET /api/v1/rates", server.handleExchangeRate)
	mux.HandleFunc("GET /api/v1/tokens/balance", server.handleTokenHTTPBalance)
	mux.HandleFunc("GET /api/v1/tokens/ledger", server.handleTokenHTTPLedger)
	mux.HandleFunc("GET /api/v1/tokens/activity", server.handleTokenHTTPActivity)
	mux.HandleFunc("POST /api/v1/tokens/spend", server.handleTokenHTTPSpend)
	mux.HandleFunc("POST /api/v1/tokens/gifts", server.handleTokenGift)
	mux.HandleFunc("POST /api/v1/tokens/purchases/google/verify", server.handleGooglePlayHTTPVerify)
	mux.HandleFunc("GET /api/v1/tokens/purchases/telegram/catalog", server.handleTelegramStarsCatalog)
	mux.HandleFunc("GET /api/v1/tokens/purchases/telegram/balance", server.handleTelegramStarsBalance)
	mux.HandleFunc("POST /api/v1/tokens/purchases/telegram/invoices", server.handleTelegramStarsCreate)
	mux.HandleFunc("GET /api/v1/tokens/purchases/telegram/invoices/{invoice_id}", server.handleTelegramStarsInvoice)
	mux.HandleFunc("POST /api/v1/tokens/purchases/telegram/invoices/{invoice_id}/cancel", server.handleTelegramStarsCancel)
	mux.HandleFunc("POST /api/v1/admin/tokens/purchases/telegram/reconcile", server.handleTelegramStarsReconcile)
	mux.HandleFunc("POST /api/v1/tokens/purchases/monero/invoices", server.handleMoneroInvoicesCreate)
	mux.HandleFunc("GET /api/v1/tokens/purchases/monero/invoices/", server.handleMoneroInvoicesRead)
	mux.HandleFunc("GET /api/v1/tokens/purchases/bitcoin/address", server.handleBitcoinAddress)
	mux.HandleFunc("GET /api/v1/tokens/purchases/bitcoin/deposits", server.handleBitcoinDeposits)
	mux.HandleFunc("GET /api/v1/tokens/purchases/monero/address", server.handleMoneroDepositsAddress)
	mux.HandleFunc("GET /api/v1/tokens/purchases/monero/address/", server.handleMoneroDepositsAddress)
	mux.HandleFunc("GET /api/v1/tokens/purchases/monero/deposits", server.handleMoneroDepositsDeposits)
	mux.HandleFunc("GET /api/v1/tokens/checkpoints/latest", server.handleTokenHTTPLatestCheckpoint)
	mux.HandleFunc("GET /api/v1/tokens/receipts/", server.handleTokenHTTPReceipt)
	mux.HandleFunc("POST /api/v1/admin/tokens/manual-credit", server.handleTokenHTTPManualCredit)
	mux.HandleFunc("POST /api/v1/admin/tokens/checkpoint", server.handleTokenHTTPCreateCheckpoint)
}

func (server *Server) handleTokenHTTPAssets(writer http.ResponseWriter, request *http.Request) {
	tokenHTTPAssets(server.tokens(), writer, request)
}

func (server *Server) handleTokenHTTPProducts(writer http.ResponseWriter, request *http.Request) {
	tokenHTTPProducts(server.tokens(), writer, request)
}

func (server *Server) handleTokenHTTPIssuer(writer http.ResponseWriter, request *http.Request) {
	tokenHTTPIssuer(server.tokens(), writer, request)
}

func (server *Server) handleTokenHTTPBalance(writer http.ResponseWriter, request *http.Request) {
	tokenHTTPBalance(server.tokens(), writer, request)
}

func (server *Server) handleTokenHTTPLedger(writer http.ResponseWriter, request *http.Request) {
	tokenHTTPLedger(server.tokens(), writer, request)
}

func (server *Server) handleTokenHTTPActivity(writer http.ResponseWriter, request *http.Request) {
	tokenHTTPActivity(server.tokens(), writer, request)
}

func (server *Server) handleTokenHTTPSpend(writer http.ResponseWriter, request *http.Request) {
	tokenHTTPSpend(server.tokens(), writer, request)
}

func (server *Server) handleGooglePlayHTTPVerify(writer http.ResponseWriter, request *http.Request) {
	googlePlayHTTPVerify(server.tokens(), writer, request)
}

func (server *Server) handleMoneroInvoicesCreate(writer http.ResponseWriter, request *http.Request) {
	moneroInvoicesCreate(server.monero(), writer, request)
}

func (server *Server) handleMoneroInvoicesRead(writer http.ResponseWriter, request *http.Request) {
	moneroInvoicesRead(server.monero(), writer, request)
}

func (server *Server) handleMoneroDepositsAddress(writer http.ResponseWriter, request *http.Request) {
	moneroDepositsAddress(server.monero(), writer, request)
}

func (server *Server) handleMoneroDepositsDeposits(writer http.ResponseWriter, request *http.Request) {
	moneroDepositsDeposits(server.monero(), writer, request)
}

func (server *Server) handleTokenHTTPLatestCheckpoint(writer http.ResponseWriter, request *http.Request) {
	tokenHTTPLatestCheckpoint(server.tokens(), writer, request)
}

func (server *Server) handleTokenHTTPReceipt(writer http.ResponseWriter, request *http.Request) {
	tokenHTTPReceipt(server.tokens(), writer, request)
}

func (server *Server) handleTokenHTTPManualCredit(writer http.ResponseWriter, request *http.Request) {
	tokenHTTPManualCredit(server.tokens(), writer, request)
}

func (server *Server) handleTokenHTTPCreateCheckpoint(writer http.ResponseWriter, request *http.Request) {
	tokenHTTPCreateCheckpoint(server.tokens(), writer, request)
}

func serverTelegramStars(server *Server) Service {
	var service Service
	service.Database = server.Store.Database
	service.Configuration = &server.Cfg
	service.Counters = server.Metrics
	service.Limiter = server.Limiter
	service.Node = server.Node.ID
	return service
}

func (server *Server) handleTelegramStarsCatalog(writer http.ResponseWriter, request *http.Request) {
	telegramStarsCatalog(serverTelegramStars(server), writer, request)
}

func (server *Server) handleTelegramStarsBalance(writer http.ResponseWriter, request *http.Request) {
	telegramStarsBalance(serverTelegramStars(server), writer, request)
}

func (server *Server) handleTelegramStarsCreate(writer http.ResponseWriter, request *http.Request) {
	telegramStarsCreate(serverTelegramStars(server), writer, request)
}

func (server *Server) handleTelegramStarsInvoice(writer http.ResponseWriter, request *http.Request) {
	telegramStarsInvoice(serverTelegramStars(server),
		writer, request, false)
}

func (server *Server) handleTelegramStarsCancel(writer http.ResponseWriter, request *http.Request) {
	telegramStarsInvoice(serverTelegramStars(server),
		writer, request, true)
}

func (server *Server) handleTelegramStarsReconcile(writer http.ResponseWriter, request *http.Request) {
	telegramStarsReconcile(serverTelegramStars(server), writer, request)
}

func (server *Server) handleTokenGift(writer http.ResponseWriter, request *http.Request) {
	tokenGiftHTTPHandle(server.accounts(), writer, request)
}

func (server *Server) handleExchangeRate(writer http.ResponseWriter, request *http.Request) {
	exchangeRateHandle(server.Cfg, writer, request)
}
