// Command mockgateway startet das simulierte Buderus-Gateway (HTTPS) für den Integrationstest-Stack.
package main

import (
	"crypto/tls"
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/patrickhofmann0/Buderus-wp-to-mqtt/integration/gateway"
)

func main() {
	addr := flag.String("addr", ":9443", "Listen-Adresse (HTTPS)")
	fixtures := flag.String("fixtures", "/fixtures/gateway", "Verzeichnis mit den JSON-Antworten")
	token := flag.String("token", "it-token", "erwarteter Bearer-Token")
	flag.Parse()

	cert, err := gateway.SelfSignedCert()
	if err != nil {
		log.Fatalf("zertifikat: %v", err)
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           gateway.NewHandler(os.DirFS(*fixtures), *token),
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		},
	}
	log.Printf("mock gateway lauscht auf %s", *addr)
	log.Fatal(srv.ListenAndServeTLS("", ""))
}
