package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckHealth(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/heatSources/systemPressure" || r.Header.Get("Authorization") != "Bearer "+"it-token" {
			http.Error(w, "nicht bereit", http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := checkHealth(srv.URL+"/heatSources/systemPressure", "it-token"); err != nil {
		t.Fatalf("bereites Gateway: %v", err)
	}
	if err := checkHealth(srv.URL+"/heatSources/systemPressure", "falsch"); err == nil {
		t.Error("falscher Token muss fehlschlagen")
	}
	if err := checkHealth(srv.URL+"/missing", "it-token"); err == nil {
		t.Error("fehlender Endpunkt muss fehlschlagen")
	}
}
