package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/patrickhofmann0/Buderus-wp-to-mqtt/internal/web"
)

const testPrefix = "buderus/wp"

func testOptions() options {
	return options{topicPrefix: testPrefix, discoveryPrefix: "homeassistant"}
}

// expectedMessages baut aus den Erwartungen die Nachrichten, die eine korrekte App veröffentlichen würde.
func expectedMessages(t *testing.T, e expectations) map[string][]byte {
	t.Helper()
	msgs := map[string][]byte{testPrefix + "/status": []byte(statusOnline)}
	for name, value := range e.mqtt {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		msgs[testPrefix+"/"+name] = data
	}
	for topic, fields := range e.discovery {
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		msgs[topic] = data
	}
	return msgs
}

func loadTestExpectations(t *testing.T) expectations {
	t.Helper()
	e, err := loadExpectations("../expected")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestCheckMQTTAcceptsExpectedMessages(t *testing.T) {
	e := loadTestExpectations(t)
	if problems := checkMQTT(expectedMessages(t, e), testOptions(), e); len(problems) != 0 {
		t.Fatalf("unerwartete Abweichungen: %v", problems)
	}
}

func TestCheckMQTTReportsDeviations(t *testing.T) {
	e := loadTestExpectations(t)
	msgs := expectedMessages(t, e)
	msgs[testPrefix+"/flow"] = []byte(`{"heating":21,"dhw":8.5}`)
	delete(msgs, testPrefix+"/pressure")
	msgs[testPrefix+"/neu"] = []byte(`{}`)
	msgs[testPrefix+"/status"] = []byte("offline")

	problems := strings.Join(checkMQTT(msgs, testOptions(), e), "\n")
	for _, want := range []string{"buderus/wp/flow: erwartet", "buderus/wp/pressure: keine Nachricht", "buderus/wp/neu: unerwartetes Topic", "buderus/wp/status: erwartet"} {
		if !strings.Contains(problems, want) {
			t.Errorf("Abweichung %q fehlt in:\n%s", want, problems)
		}
	}
}

func TestCheckWebAgainstStore(t *testing.T) {
	e := loadTestExpectations(t)
	var circuits []web.HeatingCircuit
	for _, c := range e.web.HeatingCircuits {
		circuits = append(circuits, web.HeatingCircuit{Key: c.Key, Label: c.Label, HasMixer: c.HasMixer})
	}
	store := web.NewStore("it", 10*time.Second, circuits)
	for name, value := range e.mqtt {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		store.Record(name, data, nil)
	}
	store.PollCompleted(time.Now())

	srv := httptest.NewServer(web.NewHandler(store, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)
	o := options{webURL: srv.URL}

	if problems := checkWeb(context.Background(), o, e); len(problems) != 0 {
		t.Fatalf("unerwartete Abweichungen: %v", problems)
	}
}
