package server

import "net/http"

func (server *Server) registerRewards(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/storage/plan", server.handleStoragePlan)
	mux.HandleFunc("POST /api/v1/storage/plan", server.handleStoragePlan)
	mux.HandleFunc("GET /api/v1/unlocks", server.handleUnlocks)
	mux.HandleFunc("POST /api/v1/unlocks", server.handleUnlocks)
	mux.HandleFunc("POST /api/v1/unlocks/grant", server.handleUnlockGrant)
	mux.HandleFunc("GET /api/v1/unlocks/products", server.handleUnlockPrices)
	mux.HandleFunc("GET /api/v1/rewards", server.handleRewards)
	mux.HandleFunc("GET /api/v1/rewards/migration", server.handleRewardMigration)
	mux.HandleFunc("POST /api/v1/rewards/migration", server.handleRewardMigration)
	mux.HandleFunc("POST /api/v1/rewards", server.handleRewards)
	mux.HandleFunc("POST /api/v1/admin/game-maps", server.handleGameMaps)
	mux.HandleFunc("POST /api/v1/game-completions", server.handleGameCompletions)
	mux.HandleFunc("GET /api/v1/game-completions", server.handleGameCompletions)
	mux.HandleFunc("POST /api/v1/game-coins", server.handleGameCoins)
	mux.HandleFunc("GET /api/v1/game-coins", server.handleGameCoins)
	mux.HandleFunc("GET /api/v1/referrals/me", server.handleReferralMe)
	mux.HandleFunc("POST /api/v1/referrals/claim", server.handleReferralClaim)
	mux.HandleFunc("GET /api/v1/referrals/accepted", server.handleReferralAccepted)
	mux.HandleFunc("POST /api/v1/referrals/code/rotate", server.handleReferralRotate)
}

func (server *Server) handleStoragePlan(writer http.ResponseWriter, request *http.Request) {
	storagePlanHTTPHandle(server.accounts(), writer, request)
}

func (server *Server) handleRewardMigration(writer http.ResponseWriter, request *http.Request) {
	rewardMigrationHandle(server.accounts(), writer, request)
}

func (server *Server) handleRewards(writer http.ResponseWriter, request *http.Request) {
	rewardHTTPHandle(server.accounts(), writer, request)
}

func (server *Server) handleGameMaps(writer http.ResponseWriter, request *http.Request) {
	gameEvidenceHTTPRegisterMaps(server.accounts(), writer, request)
}

func (server *Server) handleGameCompletions(writer http.ResponseWriter, request *http.Request) {
	gameEvidenceHTTPHandle(server.accounts(), writer, request)
}

func (server *Server) handleGameCoins(writer http.ResponseWriter, request *http.Request) {
	gameCoinHTTPHandle(server.accounts(), writer, request)
}

func (server *Server) handleUnlocks(writer http.ResponseWriter, request *http.Request) {
	unlockHTTPHandle(server.accounts(), writer, request)
}

func (server *Server) handleUnlockGrant(writer http.ResponseWriter, request *http.Request) {
	unlockHTTPGrant(server.accounts(), writer, request)
}

func (server *Server) handleUnlockPrices(writer http.ResponseWriter, request *http.Request) {
	unlockHTTPPrices(server.accounts(), writer, request)
}

func (server *Server) handleReferralMe(writer http.ResponseWriter, request *http.Request) {
	referralHTTPMe(server.tokens(), writer, request)
}

func (server *Server) handleReferralClaim(writer http.ResponseWriter, request *http.Request) {
	referralHTTPClaim(server.tokens(), writer, request)
}

func (server *Server) handleReferralAccepted(writer http.ResponseWriter, request *http.Request) {
	referralHTTPAccepted(server.tokens(), writer, request)
}

func (server *Server) handleReferralRotate(writer http.ResponseWriter, request *http.Request) {
	referralHTTPRotate(server.tokens(), writer, request)
}
