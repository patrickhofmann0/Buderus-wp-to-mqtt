// Package integration prüft das Zusammenspiel von Gateway-Client, Poller und Home-Assistant-Discovery
// gegen die Fixtures und die erwarteten Werte. Der Test braucht kein Docker und keinen Broker; die
// vollständige Prüfung mit Mosquitto, App-Container und Browser läuft über integration/run.sh.
package integration

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/patrickhofmann0/Buderus-wp-to-mqtt/integration/gateway"
	"github.com/patrickhofmann0/Buderus-wp-to-mqtt/internal/app"
	"github.com/patrickhofmann0/Buderus-wp-to-mqtt/internal/buderus"
	"github.com/patrickhofmann0/Buderus-wp-to-mqtt/internal/mqtt"
)

const (
	testToken       = "it-token"
	topicPrefix     = "buderus/wp"
	discoveryPrefix = "homeassistant"
)

// recordingPublisher merkt sich die jeweils letzte Nachricht pro Topic.
type recordingPublisher struct {
	mu   sync.Mutex
	msgs map[string][]byte
}

func (p *recordingPublisher) Publish(_ context.Context, topic string, payload []byte, _ bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.msgs[topic] = append([]byte(nil), payload...)
	return nil
}

func TestFixturesProduceExpectedMessages(t *testing.T) {
	srv := httptest.NewTLSServer(gateway.NewHandler(os.DirFS("fixtures/gateway"), testToken))
	t.Cleanup(srv.Close)
	host, portStr, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	client := buderus.NewClient(host, port, testToken, logger)
	expected := os.DirFS("expected")

	heatingCircuits := app.DetectHeatingCircuits(ctx, client, logger)
	volumeFlows := app.DetectVolumeFlows(ctx, client, logger)
	publisher := &recordingPublisher{msgs: map[string][]byte{}}
	poller := app.NewPoller(client, publisher, topicPrefix, app.DefaultCircuits, heatingCircuits, logger)
	poller.SetVolumeFlows(volumeFlows)
	poller.PollOnce(ctx)

	checkMQTT(t, expected, publisher.msgs)
	checkWebCircuits(t, expected, heatingCircuits)
	checkDiscovery(t, expected, heatingCircuits, volumeFlows)
}

func checkMQTT(t *testing.T, expected fs.FS, published map[string][]byte) {
	t.Helper()
	entries, err := fs.ReadDir(expected, "mqtt")
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]bool{}
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".json")
		topic := topicPrefix + "/" + name
		want[topic] = true

		got, ok := published[topic]
		if !ok {
			t.Errorf("%s: keine Nachricht veröffentlicht", topic)
			continue
		}
		wantData, err := fs.ReadFile(expected, "mqtt/"+entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		assertJSONEqual(t, topic, wantData, got)
	}
	for topic := range published {
		if !want[topic] {
			t.Errorf("%s: unerwartetes Topic (payload %s)", topic, published[topic])
		}
	}
}

func checkWebCircuits(t *testing.T, expected fs.FS, heatingCircuits []app.HeatingCircuit) {
	t.Helper()
	var got []map[string]any
	for _, c := range heatingCircuits {
		got = append(got, map[string]any{"key": c.Key, "label": c.Label, "hasMixer": c.HasMixer})
	}
	data, err := fs.ReadFile(expected, "web.json")
	if err != nil {
		t.Fatal(err)
	}
	var want struct {
		HeatingCircuits []map[string]any `json:"heatingCircuits"`
	}
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want.HeatingCircuits) {
		t.Errorf("heatingCircuits: erwartet %v, erhalten %v", want.HeatingCircuits, got)
	}
}

func checkDiscovery(t *testing.T, expected fs.FS, heatingCircuits []app.HeatingCircuit, volumeFlows app.VolumeFlows) {
	t.Helper()
	device := mqtt.Device{ID: "wp", Name: "Buderus Wärmepumpe", Manufacturer: "Buderus", Model: "Wärmepumpe"}
	sensors := app.Sensors(topicPrefix, app.DefaultCircuits, heatingCircuits, volumeFlows)
	messages, err := mqtt.BuildDiscoveryMessages(discoveryPrefix, topicPrefix+"/status", device, sensors)
	if err != nil {
		t.Fatal(err)
	}

	data, err := fs.ReadFile(expected, "discovery.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]map[string]any
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	for _, m := range messages {
		seen[m.Topic] = true
		wantFields, ok := want[m.Topic]
		if !ok {
			t.Errorf("%s: unerwartete Discovery-Nachricht", m.Topic)
			continue
		}
		var got any
		if err := json.Unmarshal(m.Payload, &got); err != nil {
			t.Fatal(err)
		}
		if !containsSubset(wantFields, got) {
			t.Errorf("%s: erwartete Felder %v, erhalten %s", m.Topic, wantFields, m.Payload)
		}
	}
	for topic := range want {
		if !seen[topic] {
			t.Errorf("%s: keine Discovery-Nachricht erzeugt", topic)
		}
	}
}

func assertJSONEqual(t *testing.T, name string, wantData, gotData []byte) {
	t.Helper()
	var want, got any
	if err := json.Unmarshal(wantData, &want); err != nil {
		t.Fatalf("%s: erwartete Datei ist kein JSON: %v", name, err)
	}
	if err := json.Unmarshal(gotData, &got); err != nil {
		t.Fatalf("%s: veröffentlichtes Payload ist kein JSON: %s", name, gotData)
	}
	if !reflect.DeepEqual(want, got) {
		t.Errorf("%s: erwartet %s, erhalten %s", name, wantData, gotData)
	}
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
