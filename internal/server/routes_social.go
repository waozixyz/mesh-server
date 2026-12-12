package server

import "net/http"

func (server *Server) registerSocial(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/friends", server.handleSocialHTTPFriends)
	mux.HandleFunc("GET /api/v1/lists", server.handleLists)
	mux.HandleFunc("POST /api/v1/lists", server.handleLists)
	mux.HandleFunc("GET /api/v1/publications", server.handlePublicationsList)
	mux.HandleFunc("POST /api/v1/publications", server.handlePublicationsPublish)
	mux.HandleFunc("GET /api/v1/publications/", server.handlePublicationsRead)
	mux.HandleFunc("DELETE /api/v1/publications/", server.handlePublicationsUnpublish)
	mux.HandleFunc("DELETE /api/v1/friends/", server.handleSocialHTTPRemoveFriend)
	mux.HandleFunc("GET /api/v1/friends/requests", server.handleSocialHTTPRequests)
	mux.HandleFunc("POST /api/v1/friends/requests", server.handleSocialHTTPCreateRequest)
	mux.HandleFunc("POST /api/v1/friends/requests/", server.handleSocialHTTPRequestAction)
	mux.HandleFunc("PUT /api/v1/profile/stats", server.handleSocialHTTPPutStats)
	mux.HandleFunc("GET /api/v1/friends/stats", server.handleSocialHTTPFriendStats)
}

func (server *Server) handleSocialHTTPFriends(writer http.ResponseWriter, request *http.Request) {
	socialHTTPFriends(server.social(), writer, request)
}

func (server *Server) handleLists(writer http.ResponseWriter, request *http.Request) {
	sharedListsHandle(server.accounts(), writer, request)
}

func serverPublications(server *Server) publicationsHTTPPublications {
	var result publicationsHTTPPublications
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Limiter = server.Limiter
	return result
}

func (server *Server) handlePublicationsList(writer http.ResponseWriter, request *http.Request) {
	publicationsHTTPList(serverPublications(server), writer, request)
}

func (server *Server) handlePublicationsPublish(writer http.ResponseWriter, request *http.Request) {
	publicationsHTTPPublish(serverPublications(server), writer, request)
}

func (server *Server) handlePublicationsRead(writer http.ResponseWriter, request *http.Request) {
	publicationsHTTPRead(serverPublications(server), writer, request)
}

func (server *Server) handlePublicationsUnpublish(writer http.ResponseWriter, request *http.Request) {
	publicationsHTTPUnpublish(serverPublications(server), writer, request)
}

func (server *Server) handleSocialHTTPRemoveFriend(writer http.ResponseWriter, request *http.Request) {
	socialHTTPRemoveFriend(server.social(), writer, request)
}

func (server *Server) handleSocialHTTPRequests(writer http.ResponseWriter, request *http.Request) {
	socialHTTPRequests(server.social(), writer, request)
}

func (server *Server) handleSocialHTTPCreateRequest(writer http.ResponseWriter, request *http.Request) {
	socialHTTPCreateRequest(server.social(), writer, request)
}

func (server *Server) handleSocialHTTPRequestAction(writer http.ResponseWriter, request *http.Request) {
	socialHTTPRequestAction(server.social(), writer, request)
}

func (server *Server) handleSocialHTTPPutStats(writer http.ResponseWriter, request *http.Request) {
	socialHTTPPutStats(server.social(), writer, request)
}

func (server *Server) handleSocialHTTPFriendStats(writer http.ResponseWriter, request *http.Request) {
	socialHTTPFriendStats(server.social(), writer, request)
}
