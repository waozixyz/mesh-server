package main

func serverRegisterApps(mux *Mux, server *Server) {
	serverRoute(mux, "GET /api/v1/apps", server, serverHandleAppHttpList)
	serverRoute(mux, "POST /api/v1/apps", server, serverHandleAppHttpList)
	serverRoute(mux, "POST /api/v1/apps/register-signed", server, serverHandleAppHttpRegisterSigned)
	serverRoute(mux, "GET /api/v1/apps/", server, serverHandleAppHttpRoute)
	serverRoute(mux, "PUT /api/v1/apps/", server, serverHandleAppHttpRoute)
	serverRoute(mux, "GET /api/v1/account/app-grants", server, serverHandleAppHttpGrants)
	serverRoute(mux, "POST /api/v1/account/app-grants", server, serverHandleAppHttpGrants)
	serverRoute(mux, "POST /api/v1/account/app-grants/signed", server, serverHandleAppHttpGrantSigned)
	serverRoute(mux, "DELETE /api/v1/account/app-grants/", server, serverHandleAppHttpGrantRoute)
	serverRoute(mux, "GET /api/v1/account/app-records", server, serverHandleAppHttpRecords)
	serverRoute(mux, "GET /api/v1/blobs/", server, serverHandleBlobHttpRoute)
	serverRoute(mux, "HEAD /api/v1/blobs/", server, serverHandleBlobHttpRoute)
	serverRoute(mux, "PUT /api/v1/blobs/", server, serverHandleBlobHttpRoute)
	serverRoute(mux, "DELETE /api/v1/blobs/", server, serverHandleBlobHttpRoute)
	serverRoute(mux, "POST /api/v1/blobs/", server, serverHandleBlobHttpRoute)
	serverRoute(mux, "GET /api/v1/packages/", server, serverHandleBundleHttpRoute)
	serverRoute(mux, "GET /api/v2/packages/", server, serverHandlePackageHttpRoute)
}

func serverHandleAppHttpList(server *Server, writer ResponseWriter, request *Request) {
	appHttpList(serverAppRegistry(server), writer, request)
}

func serverHandleBundleHttpRoute(server *Server, writer ResponseWriter, request *Request) {
	bundleHttpRoute(serverAppRegistry(server), writer, request)
}

func serverHandleBlobHttpRoute(server *Server, writer ResponseWriter, request *Request) {
	blobHttpRoute(serverAppRegistry(server), writer, request)
}

func serverHandlePackageHttpRoute(server *Server, writer ResponseWriter, request *Request) {
	packageHttpRoute(serverAppRegistry(server), writer, request)
}

func serverHandleAppHttpRegisterSigned(server *Server, writer ResponseWriter, request *Request) {
	appHttpRegisterSigned(serverAppRegistry(server), writer, request)
}

func serverHandleAppHttpRoute(server *Server, writer ResponseWriter, request *Request) {
	appHttpRoute(serverAppRegistry(server), writer, request)
}

func serverHandleAppHttpGrants(server *Server, writer ResponseWriter, request *Request) {
	appHttpGrants(serverAppRegistry(server), writer, request)
}

func serverHandleAppHttpGrantSigned(server *Server, writer ResponseWriter, request *Request) {
	appHttpGrantSigned(serverAppRegistry(server), writer, request)
}

func serverHandleAppHttpGrantRoute(server *Server, writer ResponseWriter, request *Request) {
	appHttpGrantRoute(serverAppRegistry(server), writer, request)
}

func serverHandleAppHttpRecords(server *Server, writer ResponseWriter, request *Request) {
	appHttpRecords(serverAppRegistry(server), writer, request)
}
