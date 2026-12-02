// Command mock-oidc runs a fake OpenID Connect provider for trying Greenlight's single
// sign-on locally, without an Entra ID tenant. Development only: it signs anyone in.
//
//	go run ./cmd/mock-oidc            # listens on :9000
//
// Then start Greenlight with:
//
//	GREENLIGHT_OIDC_ISSUER=http://localhost:9000
//	GREENLIGHT_OIDC_CLIENT_ID=greenlight GREENLIGHT_OIDC_CLIENT_SECRET=dev-secret
//	GREENLIGHT_PUBLIC_URL=http://localhost:8080
//	GREENLIGHT_OIDC_GROUP_ROLES=qa-leads=lead
package main

import (
	"flag"
	"log"
	"net/http"

	"github.com/johnnyazzi/greenlight/backend/internal/mockidp"
)

func main() {
	addr := flag.String("addr", ":9000", "listen address")
	issuer := flag.String("issuer", "http://localhost:9000", "issuer URL (must match how Greenlight reaches this server)")
	flag.Parse()
	idp := mockidp.New("greenlight", "dev-secret",
		mockidp.User{Subject: "u-ana", Email: "ana@example.com", Name: "Ana Lopez", Groups: []string{"qa-leads"}},
		mockidp.User{Subject: "u-ben", Email: "ben@example.com", Name: "Ben Okafor"},
		mockidp.User{Subject: "u-chen", Email: "chen@example.com", Name: "Chen Wei", Roles: []string{"Greenlight.Viewer"}},
	)
	idp.Issuer = *issuer
	log.Printf("mock OIDC provider (DEVELOPMENT ONLY) on %s, issuer %s", *addr, *issuer)
	log.Fatal(http.ListenAndServe(*addr, idp.Handler()))
}
