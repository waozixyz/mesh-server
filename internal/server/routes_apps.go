package server

import "net/http"

func (server *Server) registerApps(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/apps", server.handleAppHTTPList)
	mux.HandleFunc("POST /api/v1/apps", server.handleAppHTTPList)
	mux.HandleFunc("POST /api/v1/apps/register-signed", server.handleAppHTTPRegisterSigned)
	mux.HandleFunc("GET /api/v1/apps/", server.handleAppHTTPRoute)
	mux.HandleFunc("PUT /api/v1/apps/", server.handleAppHTTPRoute)
	mux.HandleFunc("GET /api/v1/account/app-grants", server.handleAppHTTPGrants)
	mux.HandleFunc("POST /api/v1/account/app-grants", server.handleAppHTTPGrants)
	mux.HandleFunc("POST /api/v1/account/app-grants/signed", server.handleAppHTTPGrantSigned)
	mux.HandleFunc("DELETE /api/v1/account/app-grants/", server.handleAppHTTPGrantRoute)
	mux.HandleFunc("GET /api/v1/account/app-records", server.handleAppHTTPRecords)
	mux.HandleFunc("GET /api/v1/blobs/", server.handleBlobHTTPRoute)
	mux.HandleFunc("HEAD /api/v1/blobs/", server.handleBlobHTTPRoute)
	mux.HandleFunc("PUT /api/v1/blobs/", server.handleBlobHTTPRoute)
	mux.HandleFunc("DELETE /api/v1/blobs/", server.handleBlobHTTPRoute)
	mux.HandleFunc("POST /api/v1/blobs/", server.handleBlobHTTPRoute)
	mux.HandleFunc("GET /api/v1/packages/", server.handleBundleHTTPRoute)
	mux.HandleFunc("GET /api/v2/packages/", server.handlePackageHTTPRoute)
}

func (server *Server) handleAppHTTPList(writer http.ResponseWriter, request *http.Request) {
	appHTTPList(server.appRegistry(), writer, request)
}

func (server *Server) handleBundleHTTPRoute(writer http.ResponseWriter, request *http.Request) {
	bundleHTTPRoute(server.appRegistry(), writer, request)
}

func (server *Server) handleBlobHTTPRoute(writer http.ResponseWriter, request *http.Request) {
	blobHTTPRoute(server.appRegistry(), writer, request)
}

func (server *Server) handlePackageHTTPRoute(writer http.ResponseWriter, request *http.Request) {
	packageHTTPRoute(server.appRegistry(), writer, request)
}

func (server *Server) handleAppHTTPRegisterSigned(writer http.ResponseWriter, request *http.Request) {
	appHTTPRegisterSigned(server.appRegistry(), writer, request)
}

func (server *Server) handleAppHTTPRoute(writer http.ResponseWriter, request *http.Request) {
	appHTTPRoute(server.appRegistry(), writer, request)
}

func (server *Server) handleAppHTTPGrants(writer http.ResponseWriter, request *http.Request) {
	appHTTPGrants(server.appRegistry(), writer, request)
}

func (server *Server) handleAppHTTPGrantSigned(writer http.ResponseWriter, request *http.Request) {
	appHTTPGrantSigned(server.appRegistry(), writer, request)
}

func (server *Server) handleAppHTTPGrantRoute(writer http.ResponseWriter, request *http.Request) {
	appHTTPGrantRoute(server.appRegistry(), writer, request)
}

func (server *Server) handleAppHTTPRecords(writer http.ResponseWriter, request *http.Request) {
	appHTTPRecords(server.appRegistry(), writer, request)
}
