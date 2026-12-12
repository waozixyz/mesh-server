package main

func serverRegisterTokens(mux *Mux, server *Server) {
	serverRoute(mux, "GET /api/v1/tokens/assets", server, serverHandleTokenHttpAssets)
	serverRoute(mux, "GET /api/v1/tokens/products", server, serverHandleTokenHttpProducts)
	serverRoute(mux, "GET /api/v1/tokens/issuer", server, serverHandleTokenHttpIssuer)
	serverRoute(mux, "GET /api/v1/rates", server, serverHandleExchangeRate)
	serverRoute(mux, "GET /api/v1/tokens/balance", server, serverHandleTokenHttpBalance)
	serverRoute(mux, "GET /api/v1/tokens/ledger", server, serverHandleTokenHttpLedger)
	serverRoute(mux, "GET /api/v1/tokens/activity", server, serverHandleTokenHttpActivity)
	serverRoute(mux, "POST /api/v1/tokens/spend", server, serverHandleTokenHttpSpend)
	serverRoute(mux, "POST /api/v1/tokens/gifts", server, serverHandleTokenGift)
	serverRoute(mux, "POST /api/v1/tokens/purchases/google/verify", server, serverHandleGooglePlayHttpVerify)
	serverRoute(mux, "GET /api/v1/tokens/purchases/telegram/catalog", server, serverHandleTelegramStarsCatalog)
	serverRoute(mux, "GET /api/v1/tokens/purchases/telegram/balance", server, serverHandleTelegramStarsBalance)
	serverRoute(mux, "POST /api/v1/tokens/purchases/telegram/invoices", server, serverHandleTelegramStarsCreate)
	serverRoute(mux, "GET /api/v1/tokens/purchases/telegram/invoices/{invoice_id}", server, serverHandleTelegramStarsInvoice)
	serverRoute(mux, "POST /api/v1/tokens/purchases/telegram/invoices/{invoice_id}/cancel", server, serverHandleTelegramStarsCancel)
	serverRoute(mux, "POST /api/v1/admin/tokens/purchases/telegram/reconcile", server, serverHandleTelegramStarsReconcile)
	serverRoute(mux, "POST /api/v1/tokens/purchases/monero/invoices", server, serverHandleMoneroInvoicesCreate)
	serverRoute(mux, "GET /api/v1/tokens/purchases/monero/invoices/", server, serverHandleMoneroInvoicesRead)
	serverRoute(mux, "GET /api/v1/tokens/purchases/monero/address", server, serverHandleMoneroDepositsAddress)
	serverRoute(mux, "GET /api/v1/tokens/purchases/monero/address/", server, serverHandleMoneroDepositsAddress)
	serverRoute(mux, "GET /api/v1/tokens/purchases/monero/deposits", server, serverHandleMoneroDepositsDeposits)
	serverRoute(mux, "GET /api/v1/tokens/checkpoints/latest", server, serverHandleTokenHttpLatestCheckpoint)
	serverRoute(mux, "GET /api/v1/tokens/receipts/", server, serverHandleTokenHttpReceipt)
	serverRoute(mux, "POST /api/v1/admin/tokens/manual-credit", server, serverHandleTokenHttpManualCredit)
	serverRoute(mux, "POST /api/v1/admin/tokens/checkpoint", server, serverHandleTokenHttpCreateCheckpoint)
}

func serverHandleTokenHttpAssets(server *Server, writer ResponseWriter, request *Request) {
	tokenHttpAssets(serverTokens(server), writer, request)
}

func serverHandleTokenHttpProducts(server *Server, writer ResponseWriter, request *Request) {
	tokenHttpProducts(serverTokens(server), writer, request)
}

func serverHandleTokenHttpIssuer(server *Server, writer ResponseWriter, request *Request) {
	tokenHttpIssuer(serverTokens(server), writer, request)
}

func serverHandleTokenHttpBalance(server *Server, writer ResponseWriter, request *Request) {
	tokenHttpBalance(serverTokens(server), writer, request)
}

func serverHandleTokenHttpLedger(server *Server, writer ResponseWriter, request *Request) {
	tokenHttpLedger(serverTokens(server), writer, request)
}

func serverHandleTokenHttpActivity(server *Server, writer ResponseWriter, request *Request) {
	tokenHttpActivity(serverTokens(server), writer, request)
}

func serverHandleTokenHttpSpend(server *Server, writer ResponseWriter, request *Request) {
	tokenHttpSpend(serverTokens(server), writer, request)
}

func serverHandleGooglePlayHttpVerify(server *Server, writer ResponseWriter, request *Request) {
	googlePlayHttpVerify(serverTokens(server), writer, request)
}

func serverHandleMoneroInvoicesCreate(server *Server, writer ResponseWriter, request *Request) {
	moneroInvoicesCreate(serverMonero(server), writer, request)
}

func serverHandleMoneroInvoicesRead(server *Server, writer ResponseWriter, request *Request) {
	moneroInvoicesRead(serverMonero(server), writer, request)
}

func serverHandleMoneroDepositsAddress(server *Server, writer ResponseWriter, request *Request) {
	moneroDepositsAddress(serverMonero(server), writer, request)
}

func serverHandleMoneroDepositsDeposits(server *Server, writer ResponseWriter, request *Request) {
	moneroDepositsDeposits(serverMonero(server), writer, request)
}

func serverHandleTokenHttpLatestCheckpoint(server *Server, writer ResponseWriter, request *Request) {
	tokenHttpLatestCheckpoint(serverTokens(server), writer, request)
}

func serverHandleTokenHttpReceipt(server *Server, writer ResponseWriter, request *Request) {
	tokenHttpReceipt(serverTokens(server), writer, request)
}

func serverHandleTokenHttpManualCredit(server *Server, writer ResponseWriter, request *Request) {
	tokenHttpManualCredit(serverTokens(server), writer, request)
}

func serverHandleTokenHttpCreateCheckpoint(server *Server, writer ResponseWriter, request *Request) {
	tokenHttpCreateCheckpoint(serverTokens(server), writer, request)
}

func serverTelegramStars(server *Server) Service {
	var value_0 Service
	value_0.Database = server.Store.Database
	value_0.Configuration = &server.Cfg
	value_0.Counters = server.Metrics
	value_0.Limiter = server.Limiter
	value_0.Node = serverRetainPath(server.Node.ID)
	return value_0
}

func serverHandleTelegramStarsCatalog(server *Server, writer ResponseWriter, request *Request) {
	telegramStarsCatalog(serverTelegramStars(server), writer, request)
}

func serverHandleTelegramStarsBalance(server *Server, writer ResponseWriter, request *Request) {
	telegramStarsBalance(serverTelegramStars(server), writer, request)
}

func serverHandleTelegramStarsCreate(server *Server, writer ResponseWriter, request *Request) {
	telegramStarsCreate(serverTelegramStars(server), writer, request)
}

func serverHandleTelegramStarsInvoice(server *Server, writer ResponseWriter, request *Request) {
	telegramStarsInvoice(serverTelegramStars(server),
		writer, request, false)
}

func serverHandleTelegramStarsCancel(server *Server, writer ResponseWriter, request *Request) {
	telegramStarsInvoice(serverTelegramStars(server),
		writer, request, true)
}

func serverHandleTelegramStarsReconcile(server *Server, writer ResponseWriter, request *Request) {
	telegramStarsReconcile(serverTelegramStars(server), writer, request)
}

func serverHandleTokenGift(server *Server, writer ResponseWriter, request *Request) {
	tokenGiftHttpHandle(serverAccounts(server), writer, request)
}

func serverHandleExchangeRate(server *Server, writer ResponseWriter, request *Request) {
	exchangeRateHandle(server.Cfg, writer, request)
}
