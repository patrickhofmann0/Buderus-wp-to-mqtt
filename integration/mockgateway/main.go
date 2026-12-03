// Command mockgateway startet das simulierte Buderus-Gateway (HTTPS) für den Integrationstest-Stack.
package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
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
	healthcheck := flag.Bool("healthcheck", false, "HTTPS-Bereitschaft prüfen")
	flag.Parse()

	if *healthcheck {
		if err := checkHealth("https://localhost:9443/heatSources/systemPressure", *token); err != nil {
			log.Fatal(err)
		}
		return
	}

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

func checkHealth(url, token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // kurzlebiges, selbstsigniertes Mock-Zertifikat
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("gateway: HTTP %s", resp.Status)
	}
	return nil
}
