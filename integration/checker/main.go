// Command checker prüft eine laufende buderus2mqtt-Instanz von außen: veröffentlichte MQTT-Topics und
// Home-Assistant-Discovery gegen erwartete Werte sowie JSON-API, SSE und Health-Endpunkt der Weboberfläche.
//
// Die Prüfung wird wiederholt, bis alles stimmt oder das Zeitlimit abläuft; so muss nicht auf den
// ersten Abfragezyklus zeitlich genau gewartet werden.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
)

// statusOnline ist der erwartete Inhalt des Availability-Topics.
const statusOnline = "online"

type options struct {
	broker          string
	topicPrefix     string
	discoveryPrefix string
	webURL          string
	expectedDir     string
	timeout         time.Duration
}

// expectations sind die erwarteten Werte aus dem Verzeichnis expected/.
type expectations struct {
	// mqtt: Name des Topics (ohne Präfix) → erwartetes JSON. Der Name ist zugleich der Schlüssel in der Web-API.
	mqtt map[string]any
	// discovery: Discovery-Topic → erwartete Teilfelder der Konfigurationsnachricht.
	discovery map[string]map[string]any
	web       webExpectation
}

type webExpectation struct {
	HeatingCircuits []heatingCircuit `json:"heatingCircuits"`
}

type heatingCircuit struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	HasMixer bool   `json:"hasMixer"`
}

// webState entspricht der JSON-Antwort von /api/state (und dem SSE-Event "state").
type webState struct {
	GatewayOK       bool                       `json:"gatewayOk"`
	MQTTOK          bool                       `json:"mqttOk"`
	HeatingCircuits []heatingCircuit           `json:"heatingCircuits"`
	Values          map[string]json.RawMessage `json:"values"`
}

func main() {
	var o options
	flag.StringVar(&o.broker, "broker", "tcp://mosquitto:1883", "MQTT-Broker")
	flag.StringVar(&o.topicPrefix, "topic-prefix", "buderus/wp", "MQTT-Topic-Präfix der App")
	flag.StringVar(&o.discoveryPrefix, "discovery-prefix", "homeassistant", "Home-Assistant-Discovery-Präfix")
	flag.StringVar(&o.webURL, "web-url", "http://buderus2mqtt:8080", "Basis-URL der Weboberfläche")
	flag.StringVar(&o.expectedDir, "expected", "/expected", "Verzeichnis mit den erwarteten Werten")
	flag.DurationVar(&o.timeout, "timeout", 90*time.Second, "Gesamtzeitlimit für alle Prüfungen")
	flag.Parse()

	if err := run(o); err != nil {
		log.Fatalf("FEHLER: %v", err)
	}
	log.Print("alle Integrationsprüfungen bestanden")
}

func run(o options) error {
	exp, err := loadExpectations(o.expectedDir)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), o.timeout)
	defer cancel()

	rec := &recorder{msgs: map[string][]byte{}}
	client, err := connectMQTT(o, rec, "buderus2mqtt-checker")
	if err != nil {
		return err
	}
	defer client.Disconnect(250)

	if err := waitFor(ctx, "MQTT", func() []string { return checkMQTT(rec.snapshot(), o, exp) }); err != nil {
		return err
	}
	retained := &recorder{msgs: map[string][]byte{}, retainedOnly: true}
	replayClient, err := connectMQTT(o, retained, "buderus2mqtt-checker-replay")
	if err != nil {
		return err
	}
	defer replayClient.Disconnect(250)
	if err := waitFor(ctx, "MQTT Retained-Replay", func() []string { return checkMQTT(retained.snapshot(), o, exp) }); err != nil {
		return err
	}
	return waitFor(ctx, "Web", func() []string { return checkWeb(ctx, o, exp) })
}

// waitFor führt check wiederholt aus, bis keine Abweichungen mehr gemeldet werden oder ctx abläuft.
func waitFor(ctx context.Context, name string, check func() []string) error {
	for {
		problems := check()
		if len(problems) == 0 {
			log.Printf("%s: alle Werte stimmen", name)
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s: %d Abweichung(en):\n  - %s", name, len(problems), strings.Join(problems, "\n  - "))
		case <-time.After(time.Second):
		}
	}
}

// recorder hält die jeweils letzte zugelassene Nachricht pro Topic.
type recorder struct {
	mu           sync.Mutex
	msgs         map[string][]byte
	retainedOnly bool
}

func (r *recorder) handle(_ paho.Client, m paho.Message) {
	if r.retainedOnly && !m.Retained() {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.msgs[m.Topic()] = append([]byte(nil), m.Payload()...)
}

func (r *recorder) snapshot() map[string][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := make(map[string][]byte, len(r.msgs))
	for k, v := range r.msgs {
		cp[k] = v
	}
	return cp
}

func connectMQTT(o options, rec *recorder, clientID string) (paho.Client, error) {
	opts := paho.NewClientOptions().
		AddBroker(o.broker).
		SetClientID(clientID).
		SetConnectRetry(true).
		SetConnectRetryInterval(time.Second)
	client := paho.NewClient(opts)

	connect := client.Connect()
	if !connect.WaitTimeout(30 * time.Second) {
		return nil, fmt.Errorf("MQTT-Verbindung zu %s: Zeitüberschreitung", o.broker)
	}
	if err := connect.Error(); err != nil {
		return nil, fmt.Errorf("MQTT-Verbindung zu %s: %w", o.broker, err)
	}

	for _, filter := range []string{o.topicPrefix + "/#", o.discoveryPrefix + "/#"} {
		sub := client.Subscribe(filter, 1, rec.handle)
		if !sub.WaitTimeout(10 * time.Second) {
			client.Disconnect(250)
			return nil, fmt.Errorf("subscribe %s: Zeitüberschreitung", filter)
		}
		if err := sub.Error(); err != nil {
			client.Disconnect(250)
			return nil, fmt.Errorf("subscribe %s fehlgeschlagen: %w", filter, err)
		}
	}
	return client, nil
}

// checkMQTT liefert alle Abweichungen zwischen den empfangenen MQTT-Nachrichten und den Erwartungen.
func checkMQTT(msgs map[string][]byte, o options, e expectations) []string {
	var problems []string

	status := o.topicPrefix + "/status"
	expectedTopics := map[string]bool{status: true}
	for name, want := range e.mqtt {
		topic := o.topicPrefix + "/" + name
		expectedTopics[topic] = true
		got, ok := msgs[topic]
		if !ok {
			problems = append(problems, topic+": keine Nachricht")
			continue
		}
		var value any
		if err := json.Unmarshal(got, &value); err != nil {
			problems = append(problems, fmt.Sprintf("%s: kein gültiges JSON: %s", topic, got))
			continue
		}
		if !reflect.DeepEqual(value, want) {
			problems = append(problems, fmt.Sprintf("%s: erwartet %s, erhalten %s", topic, mustJSON(want), got))
		}
	}

	if got, ok := msgs[status]; !ok || string(got) != statusOnline {
		problems = append(problems, fmt.Sprintf("%s: erwartet %q, erhalten %q", status, statusOnline, got))
	}
	for topic := range msgs {
		if strings.HasPrefix(topic, o.topicPrefix+"/") && !expectedTopics[topic] {
			problems = append(problems, topic+": unerwartetes Topic")
		}
	}

	for topic, want := range e.discovery {
		got, ok := msgs[topic]
		if !ok {
			problems = append(problems, topic+": keine Discovery-Nachricht")
			continue
		}
		var value any
		if err := json.Unmarshal(got, &value); err != nil {
			problems = append(problems, fmt.Sprintf("%s: kein gültiges JSON", topic))
			continue
		}
		if !containsSubset(want, value) {
			problems = append(problems, fmt.Sprintf("%s: Discovery weicht ab, erwartet Teilmenge %s, erhalten %s", topic, mustJSON(want), got))
		}
	}
	for topic := range msgs {
		if strings.HasPrefix(topic, o.discoveryPrefix+"/") {
			if _, ok := e.discovery[topic]; !ok {
				problems = append(problems, topic+": unerwartete Discovery-Nachricht")
			}
		}
	}

	sort.Strings(problems)
	return problems
}

// checkWeb prüft /healthz, /api/state und das erste SSE-Event von /api/events.
func checkWeb(ctx context.Context, o options, e expectations) []string {
	var problems []string

	body, err := get(ctx, o.webURL+"/healthz")
	if err != nil {
		return []string{"healthz: " + err.Error()}
	}
	if strings.TrimSpace(string(body)) != "ok" {
		problems = append(problems, fmt.Sprintf("healthz: erwartet \"ok\", erhalten %q", body))
	}

	state, err := fetchState(ctx, o.webURL+"/api/state")
	if err != nil {
		return append(problems, "api/state: "+err.Error())
	}
	problems = append(problems, compareState("api/state", state, e)...)

	event, err := firstSSEState(ctx, o.webURL+"/api/events")
	if err != nil {
		return append(problems, "api/events: "+err.Error())
	}
	problems = append(problems, compareState("api/events", event, e)...)
	return problems
}

func compareState(source string, s webState, e expectations) []string {
	var problems []string
	if !s.GatewayOK {
		problems = append(problems, source+": gatewayOk ist false")
	}
	if !s.MQTTOK {
		problems = append(problems, source+": mqttOk ist false")
	}
	if !reflect.DeepEqual(s.HeatingCircuits, e.web.HeatingCircuits) {
		problems = append(problems, fmt.Sprintf("%s: heatingCircuits erwartet %s, erhalten %s", source, mustJSON(e.web.HeatingCircuits), mustJSON(s.HeatingCircuits)))
	}

	for name, want := range e.mqtt {
		got, ok := s.Values[name]
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: values.%s fehlt", source, name))
			continue
		}
		var value any
		if err := json.Unmarshal(got, &value); err != nil || !reflect.DeepEqual(value, want) {
			problems = append(problems, fmt.Sprintf("%s: values.%s erwartet %s, erhalten %s", source, name, mustJSON(want), got))
		}
	}
	for name := range s.Values {
		if _, ok := e.mqtt[name]; !ok {
			problems = append(problems, fmt.Sprintf("%s: unerwartetes values.%s", source, name))
		}
	}
	sort.Strings(problems)
	return problems
}

func fetchState(ctx context.Context, url string) (webState, error) {
	var s webState
	body, err := get(ctx, url)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(body, &s); err != nil {
		return s, fmt.Errorf("JSON: %w", err)
	}
	return s, nil
}

// firstSSEState liest bis zum ersten "event: state" und gibt dessen Daten zurück.
func firstSSEState(ctx context.Context, url string) (webState, error) {
	var s webState
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return s, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return s, err
	}
	defer func() { _ = resp.Body.Close() }()

	scanner := bufio.NewScanner(resp.Body)
	expectData := false
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case line == "event: state":
			expectData = true
		case expectData && strings.HasPrefix(line, "data: "):
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &s); err != nil {
				return s, fmt.Errorf("SSE-JSON: %w", err)
			}
			return s, nil
		}
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return s, err
	}
	return s, errors.New("kein state-Event empfangen")
}

func get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// containsSubset prüft, ob got alle Felder aus want (rekursiv für Objekte) mit gleichem Wert enthält.
func containsSubset(want, got any) bool {
	wm, ok := want.(map[string]any)
	if !ok {
		return reflect.DeepEqual(want, got)
	}
	gm, ok := got.(map[string]any)
	if !ok {
		return false
	}
	for k, wv := range wm {
		gv, ok := gm[k]
		if !ok || !containsSubset(wv, gv) {
			return false
		}
	}
	return true
}

func loadExpectations(dir string) (expectations, error) {
	fsys := os.DirFS(dir)
	e := expectations{mqtt: map[string]any{}}

	entries, err := fs.ReadDir(fsys, "mqtt")
	if err != nil {
		return e, fmt.Errorf("erwartete MQTT-Werte: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || path.Ext(entry.Name()) != ".json" {
			continue
		}
		var value any
		if err := readJSON(fsys, "mqtt/"+entry.Name(), &value); err != nil {
			return e, err
		}
		e.mqtt[strings.TrimSuffix(entry.Name(), ".json")] = value
	}

	if err := readJSON(fsys, "discovery.json", &e.discovery); err != nil {
		return e, err
	}
	if err := readJSON(fsys, "web.json", &e.web); err != nil {
		return e, err
	}
	return e, nil
}

func readJSON(fsys fs.FS, name string, target any) error {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func mustJSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("<%v>", err)
	}
	return string(data)
}
