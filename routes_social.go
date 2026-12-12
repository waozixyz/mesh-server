package main

func serverRegisterSocial(mux *Mux, server *Server) {
	serverRoute(mux, "GET /api/v1/friends", server, serverHandleSocialHttpFriends)
	serverRoute(mux, "GET /api/v1/lists", server, serverHandleLists)
	serverRoute(mux, "POST /api/v1/lists", server, serverHandleLists)
	serverRoute(mux, "GET /api/v1/publications", server, serverHandlePublicationsList)
	serverRoute(mux, "POST /api/v1/publications", server, serverHandlePublicationsPublish)
	serverRoute(mux, "GET /api/v1/publications/", server, serverHandlePublicationsRead)
	serverRoute(mux, "DELETE /api/v1/publications/", server, serverHandlePublicationsUnpublish)
	serverRoute(mux, "DELETE /api/v1/friends/", server, serverHandleSocialHttpRemoveFriend)
	serverRoute(mux, "GET /api/v1/friends/requests", server, serverHandleSocialHttpRequests)
	serverRoute(mux, "POST /api/v1/friends/requests", server, serverHandleSocialHttpCreateRequest)
	serverRoute(mux, "POST /api/v1/friends/requests/", server, serverHandleSocialHttpRequestAction)
	serverRoute(mux, "PUT /api/v1/profile/stats", server, serverHandleSocialHttpPutStats)
	serverRoute(mux, "GET /api/v1/friends/stats", server, serverHandleSocialHttpFriendStats)
}

func serverHandleSocialHttpFriends(server *Server, writer ResponseWriter, request *Request) {
	socialHttpFriends(serverSocial(server), writer, request)
}

func serverHandleLists(server *Server, writer ResponseWriter, request *Request) {
	sharedListsHandle(serverAccounts(server), writer, request)
}

func serverPublications(server *Server) publicationsHttpPublications {
	var result publicationsHttpPublications
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Limiter = server.Limiter
	return result
}

func serverHandlePublicationsList(server *Server, writer ResponseWriter, request *Request) {
	publicationsHttpList(serverPublications(server), writer, request)
}

func serverHandlePublicationsPublish(server *Server, writer ResponseWriter, request *Request) {
	publicationsHttpPublish(serverPublications(server), writer, request)
}

func serverHandlePublicationsRead(server *Server, writer ResponseWriter, request *Request) {
	publicationsHttpRead(serverPublications(server), writer, request)
}

func serverHandlePublicationsUnpublish(server *Server, writer ResponseWriter, request *Request) {
	publicationsHttpUnpublish(serverPublications(server), writer, request)
}

func serverHandleSocialHttpRemoveFriend(server *Server, writer ResponseWriter, request *Request) {
	socialHttpRemoveFriend(serverSocial(server), writer, request)
}

func serverHandleSocialHttpRequests(server *Server, writer ResponseWriter, request *Request) {
	socialHttpRequests(serverSocial(server), writer, request)
}

func serverHandleSocialHttpCreateRequest(server *Server, writer ResponseWriter, request *Request) {
	socialHttpCreateRequest(serverSocial(server), writer, request)
}

func serverHandleSocialHttpRequestAction(server *Server, writer ResponseWriter, request *Request) {
	socialHttpRequestAction(serverSocial(server), writer, request)
}

func serverHandleSocialHttpPutStats(server *Server, writer ResponseWriter, request *Request) {
	socialHttpPutStats(serverSocial(server), writer, request)
}

func serverHandleSocialHttpFriendStats(server *Server, writer ResponseWriter, request *Request) {
	socialHttpFriendStats(serverSocial(server), writer, request)
}
