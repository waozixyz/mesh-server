package main

func serverRegisterRewards(mux *Mux, server *Server) {
	serverRoute(mux, "GET /api/v1/storage/plan", server, serverHandleStoragePlan)
	serverRoute(mux, "POST /api/v1/storage/plan", server, serverHandleStoragePlan)
	serverRoute(mux, "GET /api/v1/unlocks", server, serverHandleUnlocks)
	serverRoute(mux, "POST /api/v1/unlocks", server, serverHandleUnlocks)
	serverRoute(mux, "POST /api/v1/unlocks/grant", server, serverHandleUnlockGrant)
	serverRoute(mux, "GET /api/v1/unlocks/products", server, serverHandleUnlockPrices)
	serverRoute(mux, "GET /api/v1/rewards", server, serverHandleRewards)
	serverRoute(mux, "GET /api/v1/rewards/migration", server, serverHandleRewardMigration)
	serverRoute(mux, "POST /api/v1/rewards/migration", server, serverHandleRewardMigration)
	serverRoute(mux, "POST /api/v1/rewards", server, serverHandleRewards)
	serverRoute(mux, "POST /api/v1/admin/game-maps", server, serverHandleGameMaps)
	serverRoute(mux, "POST /api/v1/game-completions", server, serverHandleGameCompletions)
	serverRoute(mux, "GET /api/v1/game-completions", server, serverHandleGameCompletions)
	serverRoute(mux, "GET /api/v1/referrals/me", server, serverHandleReferralMe)
	serverRoute(mux, "POST /api/v1/referrals/claim", server, serverHandleReferralClaim)
	serverRoute(mux, "GET /api/v1/referrals/accepted", server, serverHandleReferralAccepted)
	serverRoute(mux, "POST /api/v1/referrals/code/rotate", server, serverHandleReferralRotate)
}

func serverHandleStoragePlan(server *Server, writer ResponseWriter, request *Request) {
	storagePlanHttpHandle(serverAccounts(server), writer, request)
}

func serverHandleRewardMigration(server *Server, writer ResponseWriter, request *Request) {
	rewardMigrationHandle(serverAccounts(server), writer, request)
}

func serverHandleRewards(server *Server, writer ResponseWriter, request *Request) {
	rewardHttpHandle(serverAccounts(server), writer, request)
}

func serverHandleGameMaps(server *Server, writer ResponseWriter, request *Request) {
	gameEvidenceHttpRegisterMaps(serverAccounts(server), writer, request)
}

func serverHandleGameCompletions(server *Server, writer ResponseWriter, request *Request) {
	gameEvidenceHttpHandle(serverAccounts(server), writer, request)
}

func serverHandleUnlocks(server *Server, writer ResponseWriter, request *Request) {
	unlockHttpHandle(serverAccounts(server), writer, request)
}

func serverHandleUnlockGrant(server *Server, writer ResponseWriter, request *Request) {
	unlockHttpGrant(serverAccounts(server), writer, request)
}

func serverHandleUnlockPrices(server *Server, writer ResponseWriter, request *Request) {
	unlockHttpPrices(serverAccounts(server), writer, request)
}

func serverHandleReferralMe(server *Server, writer ResponseWriter, request *Request) {
	referralHttpMe(serverTokens(server), writer, request)
}

func serverHandleReferralClaim(server *Server, writer ResponseWriter, request *Request) {
	referralHttpClaim(serverTokens(server), writer, request)
}

func serverHandleReferralAccepted(server *Server, writer ResponseWriter, request *Request) {
	referralHttpAccepted(serverTokens(server), writer, request)
}

func serverHandleReferralRotate(server *Server, writer ResponseWriter, request *Request) {
	referralHttpRotate(serverTokens(server), writer, request)
}
