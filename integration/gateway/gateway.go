// Package gateway simuliert die lokale REST-API des Buderus-Gateways für Integrationstests.
// Antworten kommen aus JSON-Fixtures (ein Pfad = eine Datei). Fehlt eine Datei, antwortet der Handler
// mit 404 – wie das echte Gateway bei nicht unterstützten Endpunkten.
package gateway

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io/fs"
	"log"
	"math/big"
	"net/http"
	"path"
	"strings"
	"time"
)

// NewHandler liefert die Gateway-API. Anfragen ohne passenden Bearer-Token werden mit 401 abgelehnt.
func NewHandler(fsys fs.FS, token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			log.Printf("401 %q", r.URL.Path) //nolint:gosec // Testgateway; %q escaped den Pfad bereits
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		// path.Clean verhindert ".." im Pfad; die Fixture-Datei heißt wie der Endpunkt plus ".json".
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/") + ".json"
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			log.Printf("404 %q", r.URL.Path) //nolint:gosec // Testgateway; %q escaped den Pfad bereits
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		log.Printf("200 %q", r.URL.Path) //nolint:gosec // Testgateway; %q escaped den Pfad bereits
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data) //nolint:gosec // Mock-Antwort aus eigenen JSON-Fixtures; Request-Daten werden nicht zurückgespiegelt
	})
}

// SelfSignedCert erzeugt ein kurzlebiges Zertifikat; der Client der App prüft es nicht (wie beim echten Gateway).
func SelfSignedCert() (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "mock-gateway"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		DNSNames:     []string{"mock-gateway", "localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}
