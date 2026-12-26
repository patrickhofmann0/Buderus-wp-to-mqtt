// Package app enthält die eigentliche Anwendungslogik: Werte abfragen und veröffentlichen.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/patrickhofmann0/Buderus-wp-to-mqtt/internal/buderus"
	"github.com/patrickhofmann0/Buderus-wp-to-mqtt/internal/mqtt"
)

// Fetcher liest Energiezähler und einzelne Messwerte. *buderus.Client erfüllt dieses Interface automatisch.
//
// Für Java-Entwickler: In Go definiert der Nutzer das Interface (hier der Poller),
// nicht der Anbieter. Eine Klasse muss es nicht mit "implements" deklarieren –
// es reicht, die Methoden zu haben. Dadurch lässt sich im Test leicht ein Fake einsetzen.
type Fetcher interface {
	FetchEmon(ctx context.Context, path string) (buderus.EmonResponse, error)
	FetchCounter(ctx context.Context, path string) (buderus.CounterResponse, error)
	FetchValue(ctx context.Context, path string) (buderus.ValueResponse, error)
	FetchString(ctx context.Context, path string) (buderus.StringResponse, error)
}

// Publisher veröffentlicht MQTT-Nachrichten. *mqtt.Client erfüllt dieses Interface.
type Publisher interface {
	Publish(ctx context.Context, topic string, payload []byte, retain bool) error
}

// Circuit ist ein abgefragter Energiezähler, z. B. Heizung oder Warmwasser.
type Circuit struct {
	// Key wird für Topic und Sensor-IDs verwendet, z. B. "heating".
	Key string
	// Label ist der Anzeigename in Home Assistant, z. B. "Heizung".
	Label string
	// Path ist der REST-Pfad am Gateway.
	Path string
}

// HeatingCircuit ist ein unterstützter Heizkreis für Statuswerte.
type HeatingCircuit struct {
	Key      string
	Label    string
	HasMixer bool
	// HasFlowTemp und HasFlowSetpoint: Signale für Vorlauf-Ist und -Soll sind vorhanden.
	HasFlowTemp     bool
	HasFlowSetpoint bool
}

// DefaultCircuits sind die aktuell unterstützten Energiezähler.
var DefaultCircuits = []Circuit{
	{Key: "heating", Label: "Heizung", Path: buderus.PathHeatingConsumption},
	{Key: "dhw", Label: "Warmwasser", Path: buderus.PathDHWConsumption},
}

// DefaultHeatingCircuits sind die fest unterstützten Heizkreise.
var DefaultHeatingCircuits = []HeatingCircuit{
	{Key: "hc1", Label: "Heizkreis 1"},
	{Key: "hc2", Label: "Heizkreis 2"},
}

// DetectHeatingCircuits erkennt beim Start, welche Heizkreise einen Mischer und Vorlaufsignale haben.
// Bei 404 wird der Wert ausgelassen; bei anderen Fehlern wird vorsichtshalber weiter abgefragt.
func DetectHeatingCircuits(ctx context.Context, fetcher Fetcher, logger *slog.Logger) []HeatingCircuit {
	circuits := append([]HeatingCircuit(nil), DefaultHeatingCircuits...)
	for i := range circuits {
		path := buderus.HeatingCircuitPath(circuits[i].Key, "mixerPosition")
		_, err := fetcher.FetchValue(ctx, path)
		switch {
		case err == nil:
			circuits[i].HasMixer = true
			logger.Info("heating circuit mixer detected", "heatingCircuit", circuits[i].Key)
		case errors.Is(err, buderus.ErrNotFound):
			logger.Info("heating circuit has no mixer", "heatingCircuit", circuits[i].Key)
		default:
			circuits[i].HasMixer = true
			logger.Warn("mixer detection failed; assuming mixer is present", "heatingCircuit", circuits[i].Key, "error", err)
		}
		key := circuits[i].Key
		circuits[i].HasFlowTemp = detectEndpoint(ctx, fetcher, logger, "flow temperature", key, buderus.FlowTemperatureSignalPath(key))
		circuits[i].HasFlowSetpoint = detectEndpoint(ctx, fetcher, logger, "flow setpoint", key, buderus.FlowSetpointSignalPath(key))
	}
	return circuits
}

// VolumeFlows hält fest, welche Volumenstrom-Endpunkte das Gateway bereitstellt.
type VolumeFlows struct {
	Heating bool
	DHW     bool
}

// Erwartete Einheiten der Volumenstrom-Endpunkte (Vergleich ohne Groß-/Kleinschreibung).
const (
	heatingVolumeFlowUnit = "l/h"
	dhwVolumeFlowUnit     = "l/min"
)

// DetectVolumeFlows erkennt beim Start, welche Volumenstrom-Endpunkte vorhanden sind.
// Bei 404 wird der Wert ausgelassen; bei anderen Fehlern wird er vorsichtshalber weiter abgefragt.
func DetectVolumeFlows(ctx context.Context, fetcher Fetcher, logger *slog.Logger) VolumeFlows {
	return VolumeFlows{
		Heating: detectEndpoint(ctx, fetcher, logger, "volume flow", "heating", buderus.PathHeatingVolumeFlow),
		DHW:     detectEndpoint(ctx, fetcher, logger, "volume flow", "dhw", buderus.PathDHWVolumeFlow),
	}
}

func detectEndpoint(ctx context.Context, fetcher Fetcher, logger *slog.Logger, value, circuit, path string) bool {
	_, err := fetcher.FetchValue(ctx, path)
	switch {
	case err == nil:
		logger.Info(value+" detected", "circuit", circuit)
		return true
	case errors.Is(err, buderus.ErrNotFound):
		logger.Info(value+" not available", "circuit", circuit)
		return false
	default:
		logger.Warn(value+" detection failed; assuming it is present", "circuit", circuit, "error", err)
		return true
	}
}

// litersPerHourToLitersPerMinute rechnet l/h in l/min um und rundet auf 2 Nachkommastellen.
func litersPerHourToLitersPerMinute(v float64) float64 {
	return math.Round(v/60*100) / 100
}

var summerWinterModes = map[string]string{
	"forced":  "Winter",
	"off":     "Sommer",
	"cooling": "Kühlen",
}

// StatePayload ist der JSON-Inhalt, der pro Circuit veröffentlicht wird.
// Nicht gelieferte Werte (nil) werden weggelassen.
type StatePayload struct {
	// Electricity ist der gesamte Stromverbrauch (ggf. berechnet aus Compressor + EHeater).
	Electricity    *float64 `json:"electricity,omitempty"`
	Compressor     *float64 `json:"compressor,omitempty"`
	EHeater        *float64 `json:"eheater,omitempty"`
	Burner         *float64 `json:"burner,omitempty"`
	OutputProduced *float64 `json:"outputProduced,omitempty"`
	Unit           string   `json:"unit"`
}

// PowerPayload ist der JSON-Inhalt des Leistungstopics.
type PowerPayload struct {
	CompressorPower *float64 `json:"compressorPower,omitempty"`
	Modulation      *float64 `json:"modulation,omitempty"`
}

// TemperaturesPayload ist der JSON-Inhalt des Temperaturtopics.
type TemperaturesPayload struct {
	Outdoor     *float64 `json:"outdoor,omitempty"`
	Supply      *float64 `json:"supply,omitempty"`
	Return      *float64 `json:"return,omitempty"`
	DHWActual   *float64 `json:"dhwActual,omitempty"`
	DHWSetpoint *float64 `json:"dhwSetpoint,omitempty"`
}

// MaintenancePayload ist der JSON-Inhalt des Wartungstopics:
// Verdichterstarts und Betriebszeiten in Sekunden. Nicht gelieferte Werte werden weggelassen.
// Kühlwerte stehen nur im Payload; dafür gibt es keine Home-Assistant-Sensoren.
type MaintenancePayload struct {
	StartsHeating      *float64 `json:"startsHeating,omitempty"`
	StartsDHW          *float64 `json:"startsDhw,omitempty"`
	StartsCooling      *float64 `json:"startsCooling,omitempty"`
	StartsTotal        *float64 `json:"startsTotal,omitempty"`
	WorkingTimeHeating *float64 `json:"workingTimeHeating,omitempty"`
	WorkingTimeDHW     *float64 `json:"workingTimeDhw,omitempty"`
	WorkingTimeCooling *float64 `json:"workingTimeCooling,omitempty"`
	WorkingTimeTotal   *float64 `json:"workingTimeTotal,omitempty"`
}

// FlowPayload ist der JSON-Inhalt des Volumenstromtopics in l/min.
// Nicht gelieferte Werte (nil) werden weggelassen.
type FlowPayload struct {
	Heating *float64 `json:"heating,omitempty"`
	DHW     *float64 `json:"dhw,omitempty"`
}

// PressurePayload ist der JSON-Inhalt des Drucktopics in bar.
// Nicht gelieferte Werte (nil) werden weggelassen.
type PressurePayload struct {
	System *float64 `json:"system,omitempty"`
}

// Poller fragt die Werte regelmäßig ab und veröffentlicht sie.
type Poller struct {
	volumeFlows     VolumeFlows
	fetcher         Fetcher
	publisher       Publisher
	topicPrefix     string
	circuits        []Circuit
	heatingCircuits []HeatingCircuit
	logger          *slog.Logger
	recorder        StateRecorder
}

// StateRecorder merkt sich die veröffentlichten Werte, z. B. für die Weboberfläche.
// Der Poller ruft es zusätzlich zum Publisher auf; ohne Recorder entfällt das.
type StateRecorder interface {
	// Record wird für jedes Payload aufgerufen; publishErr ist der Fehler beim MQTT-Versand (oder nil).
	Record(key string, payload []byte, publishErr error)
	// PollCompleted wird nach jedem vollständigen Abfragedurchlauf aufgerufen.
	PollCompleted(at time.Time)
}

// SetVolumeFlows legt fest, welche Volumenströme abgefragt werden (Standard: keine).
func (p *Poller) SetVolumeFlows(flows VolumeFlows) {
	p.volumeFlows = flows
}

// SetRecorder setzt einen optionalen StateRecorder (≈ Setter Injection).
func (p *Poller) SetRecorder(recorder StateRecorder) {
	p.recorder = recorder
}

// publish versendet ein Payload per MQTT und meldet es an den Recorder.
func (p *Poller) publish(ctx context.Context, key, topic string, payload []byte) error {
	err := p.publisher.Publish(ctx, topic, payload, true)
	if p.recorder != nil {
		p.recorder.Record(key, payload, err)
	}
	if err != nil {
		return err
	}
	p.logger.Debug("published", "topic", topic, "payload", string(payload))
	return nil
}

// NewPoller erzeugt einen Poller. Abhängigkeiten werden übergeben (≈ Constructor Injection).
func NewPoller(fetcher Fetcher, publisher Publisher, topicPrefix string, circuits []Circuit, heatingCircuits []HeatingCircuit, logger *slog.Logger) *Poller {
	return &Poller{
		fetcher:         fetcher,
		publisher:       publisher,
		topicPrefix:     topicPrefix,
		circuits:        circuits,
		heatingCircuits: heatingCircuits,
		logger:          logger,
	}
}

// StateTopic liefert das Topic, auf dem die Werte eines Circuits veröffentlicht werden.
func StateTopic(topicPrefix string, c Circuit) string {
	return topicPrefix + "/" + c.Key
}

// PowerTopic liefert das Topic für aktuelle Leistungswerte.
func PowerTopic(topicPrefix string) string {
	return topicPrefix + "/power"
}

// TemperaturesTopic liefert das Topic für Temperaturwerte.
func TemperaturesTopic(topicPrefix string) string {
	return topicPrefix + "/temperatures"
}

// MaintenanceTopic liefert das Topic für Verdichterstarts und Betriebszeiten.
func MaintenanceTopic(topicPrefix string) string {
	return topicPrefix + "/maintenance"
}

// FlowTopic liefert das Topic für Volumenströme.
func FlowTopic(topicPrefix string) string {
	return topicPrefix + "/flow"
}

// PressureTopic liefert das Topic für Druckwerte.
func PressureTopic(topicPrefix string) string {
	return topicPrefix + "/pressure"
}

// Run fragt sofort und danach im angegebenen Intervall ab, bis ctx beendet wird.
// Fehler werden geloggt; das Programm läuft weiter.
func (p *Poller) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		p.PollOnce(ctx)

		// select wartet auf das erste Ereignis: nächster Tick oder Programmende.
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// PollOnce fragt alle Circuits einmal ab. Ein Fehler bei einem Circuit stoppt die anderen nicht.
func (p *Poller) PollOnce(ctx context.Context) {
	for _, c := range p.circuits {
		if err := p.pollCircuit(ctx, c); err != nil {
			p.logger.Error("poll failed", "circuit", c.Key, "error", err)
		}
	}
	if err := p.pollPower(ctx); err != nil {
		p.logger.Error("poll failed", "group", "power", "error", err)
	}
	if err := p.pollTemperatures(ctx); err != nil {
		p.logger.Error("poll failed", "group", "temperatures", "error", err)
	}
	if err := p.pollMaintenance(ctx); err != nil {
		p.logger.Error("poll failed", "group", "maintenance", "error", err)
	}
	if err := p.pollFlow(ctx); err != nil {
		p.logger.Error("poll failed", "group", "flow", "error", err)
	}
	if err := p.pollPressure(ctx); err != nil {
		p.logger.Error("poll failed", "group", "pressure", "error", err)
	}
	for _, circuit := range p.heatingCircuits {
		if err := p.pollHeatingCircuit(ctx, circuit); err != nil {
			p.logger.Error("poll failed", "heatingCircuit", circuit.Key, "error", err)
		}
	}
	if p.recorder != nil {
		p.recorder.PollCompleted(time.Now())
	}
}

func translateSummerWinterMode(mode string) (string, bool) {
	translated, ok := summerWinterModes[mode]
	return translated, ok
}

// HeatingCircuitPayload ist der JSON-Inhalt des Topics eines Heizkreises.
type HeatingCircuitPayload struct {
	SummerWinterMode string   `json:"summerWinterMode,omitempty"`
	RoomSetpoint     *float64 `json:"roomSetpoint,omitempty"`
	MixerPosition    *float64 `json:"mixerPosition,omitempty"`
	// Vorlauf-Ist und -Soll in °C.
	FlowTemperature         *float64 `json:"flowTemperature,omitempty"`
	FlowTemperatureSetpoint *float64 `json:"flowTemperatureSetpoint,omitempty"`
}

func (p *Poller) pollHeatingCircuit(ctx context.Context, circuit HeatingCircuit) error {
	var state HeatingCircuitPayload

	modePath := buderus.HeatingCircuitPath(circuit.Key, "currentSuWiMode")
	modeResponse, err := p.fetcher.FetchString(ctx, modePath)
	if err != nil {
		p.logger.Error("poll failed", "path", modePath, "error", err)
	} else if mode, ok := translateSummerWinterMode(modeResponse.Value); ok {
		state.SummerWinterMode = mode
	} else {
		p.logger.Warn("unknown heating circuit summer/winter mode", "heatingCircuit", circuit.Key, "value", modeResponse.Value)
	}

	setpointPath := buderus.HeatingCircuitPath(circuit.Key, "currentRoomSetpoint")
	setpointResponse, err := p.fetcher.FetchValue(ctx, setpointPath)
	if err != nil {
		p.logger.Error("poll failed", "path", setpointPath, "error", err)
	} else if setpointResponse.SensorFaultState() == "off" {
		p.logger.Warn("heating circuit is off; skipping room setpoint", "heatingCircuit", circuit.Key, "value", setpointResponse.Value)
	} else {
		state.RoomSetpoint = setpointResponse.Value
	}

	if circuit.HasMixer {
		mixerPath := buderus.HeatingCircuitPath(circuit.Key, "mixerPosition")
		mixerResponse, err := p.fetcher.FetchValue(ctx, mixerPath)
		if err != nil {
			if errors.Is(err, buderus.ErrNotFound) {
				p.logger.Warn("heating circuit mixer no longer available", "heatingCircuit", circuit.Key)
			} else {
				p.logger.Error("mixer position fetch failed", "path", mixerPath, "error", err)
			}
		} else {
			state.MixerPosition = mixerResponse.Value
		}
	}

	if circuit.HasFlowTemp {
		state.FlowTemperature = p.fetchTemperature(ctx, buderus.FlowTemperatureSignalPath(circuit.Key))
	}
	if circuit.HasFlowSetpoint {
		state.FlowTemperatureSetpoint = p.fetchFlowSetpoint(ctx, buderus.FlowSetpointSignalPath(circuit.Key))
	}

	if state == (HeatingCircuitPayload{}) {
		return nil
	}

	payload, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal heating circuit state: %w", err)
	}

	return p.publish(ctx, circuit.Key, StateTopic(p.topicPrefix, Circuit{Key: circuit.Key}), payload)
}

func (p *Poller) pollPower(ctx context.Context) error {
	var payloadState PowerPayload

	compressorPower, err := p.fetcher.FetchValue(ctx, buderus.PathCompressorPower)
	if err != nil {
		p.logger.Error("poll failed", "path", buderus.PathCompressorPower, "error", err)
	} else {
		payloadState.CompressorPower = compressorPower.Value
	}

	modulation, err := p.fetcher.FetchValue(ctx, buderus.PathModulation)
	if err != nil {
		p.logger.Error("poll failed", "path", buderus.PathModulation, "error", err)
	} else {
		payloadState.Modulation = modulation.Value
	}

	if payloadState.CompressorPower == nil && payloadState.Modulation == nil {
		return nil
	}

	payload, err := json.Marshal(payloadState)
	if err != nil {
		return fmt.Errorf("marshal power state: %w", err)
	}

	return p.publish(ctx, "power", PowerTopic(p.topicPrefix), payload)
}

const (
	minPlausibleTemperature = -50
	maxPlausibleTemperature = 150
)

func (p *Poller) fetchTemperature(ctx context.Context, path string) *float64 {
	resp, err := p.fetcher.FetchValue(ctx, path)
	if err != nil {
		p.logger.Error("temperature fetch failed", "path", path, "error", err)
		return nil
	}
	if resp.SensorFault() {
		p.logger.Warn("temperature sensor fault", "path", path, "state", resp.SensorFaultState(), "value", *resp.Value)
		return nil
	}
	if resp.Value == nil {
		return nil
	}
	if *resp.Value < minPlausibleTemperature || *resp.Value > maxPlausibleTemperature {
		p.logger.Warn("temperature outside plausible range", "path", path, "value", *resp.Value, "minimum", minPlausibleTemperature, "maximum", maxPlausibleTemperature)
		return nil
	}
	return resp.Value
}

// fetchFlowSetpoint liefert den Vorlauf-Sollwert. Das Gateway markiert "kein Bedarf" im state
// (OFF_HEAT = 0, OFF_COOL = 90); das ist im Betrieb normal und wird deshalb nur auf Debug geloggt.
func (p *Poller) fetchFlowSetpoint(ctx context.Context, path string) *float64 {
	resp, err := p.fetcher.FetchValue(ctx, path)
	if err != nil {
		p.logger.Error("flow setpoint fetch failed", "path", path, "error", err)
		return nil
	}
	if state := resp.SensorFaultState(); state != "" {
		p.logger.Debug("no flow setpoint", "path", path, "state", state, "value", *resp.Value)
		return nil
	}
	if resp.Value == nil {
		return nil
	}
	if *resp.Value < minPlausibleTemperature || *resp.Value > maxPlausibleTemperature {
		p.logger.Warn("flow setpoint outside plausible range", "path", path, "value", *resp.Value)
		return nil
	}
	return resp.Value
}

func (p *Poller) pollTemperatures(ctx context.Context) error {
	state := TemperaturesPayload{
		Outdoor:     p.fetchTemperature(ctx, buderus.PathOutdoorTemperature),
		Supply:      p.fetchTemperature(ctx, buderus.PathSupplyTemperature),
		Return:      p.fetchTemperature(ctx, buderus.PathReturnTemperature),
		DHWActual:   p.fetchTemperature(ctx, buderus.DHWCircuitPath("dhw1", "actualTemp")),
		DHWSetpoint: p.fetchTemperature(ctx, buderus.DHWCircuitPath("dhw1", "currentSetpoint")),
	}
	if state.Outdoor == nil && state.Supply == nil && state.Return == nil && state.DHWActual == nil && state.DHWSetpoint == nil {
		return nil
	}

	payload, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal temperature state: %w", err)
	}

	return p.publish(ctx, "temperatures", TemperaturesTopic(p.topicPrefix), payload)
}

// heatingVolumeFlowSpecialValue erkennt den Sonderwert der Heizung (l/h) unabhängig vom
// optionalen state-Array der Antwort: 65535 bedeutet "lowflow".
func heatingVolumeFlowSpecialValue(v float64) (string, bool) {
	if v == 65535 {
		return "lowflow", true
	}
	return "", false
}

// dhwVolumeFlowSpecialValue erkennt die Fehlerwerte des Warmwasser-Volumenstroms (l/min)
// unabhängig vom optionalen state-Array: -32768 bedeutet "open", 32767 "short".
func dhwVolumeFlowSpecialValue(v float64) (string, bool) {
	switch v {
	case -32768:
		return "open", true
	case 32767:
		return "short", true
	}
	return "", false
}

// fetchVolumeFlow liefert den Volumenstrom in der erwarteten Einheit oder nil, wenn er fehlt oder unbrauchbar ist.
// special prüft endpunktspezifische Sonderwerte; sie haben Vorrang vor der Einheitenprüfung.
func (p *Poller) fetchVolumeFlow(ctx context.Context, path, expectedUnit string, special func(float64) (string, bool)) *float64 {
	resp, err := p.fetcher.FetchValue(ctx, path)
	if err != nil {
		if errors.Is(err, buderus.ErrNotFound) {
			p.logger.Warn("volume flow no longer available", "path", path)
		} else {
			p.logger.Error("volume flow fetch failed", "path", path, "error", err)
		}
		return nil
	}
	if state := resp.SensorFaultState(); state != "" {
		p.logger.Warn("volume flow unavailable", "path", path, "state", state, "value", *resp.Value)
		return nil
	}
	if resp.Value == nil {
		return nil
	}
	if state, ok := special(*resp.Value); ok {
		p.logger.Warn("volume flow special value; skipping value", "path", path, "state", state, "value", *resp.Value)
		return nil
	}
	unit := resp.UnitOfMeasure
	if unit == "" {
		unit = resp.Unit
	}
	if unit != "" && !strings.EqualFold(unit, expectedUnit) {
		p.logger.Warn("unexpected volume flow unit; skipping value", "path", path, "unit", unit, "expected", expectedUnit)
		return nil
	}
	return resp.Value
}

func (p *Poller) pollFlow(ctx context.Context) error {
	var state FlowPayload

	if p.volumeFlows.Heating {
		if v := p.fetchVolumeFlow(ctx, buderus.PathHeatingVolumeFlow, heatingVolumeFlowUnit, heatingVolumeFlowSpecialValue); v != nil {
			liters := litersPerHourToLitersPerMinute(*v)
			state.Heating = &liters
		}
	}
	if p.volumeFlows.DHW {
		state.DHW = p.fetchVolumeFlow(ctx, buderus.PathDHWVolumeFlow, dhwVolumeFlowUnit, dhwVolumeFlowSpecialValue)
	}

	if state.Heating == nil && state.DHW == nil {
		return nil
	}

	payload, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal flow state: %w", err)
	}

	return p.publish(ctx, "flow", FlowTopic(p.topicPrefix), payload)
}

// Erwartete Einheit und Plausibilitätsbereich (exklusive Untergrenze) des Systemdrucks.
const (
	pressureUnit         = "bar"
	minPlausiblePressure = 0
	maxPlausiblePressure = 10
)

// fetchPressure liefert den Systemdruck in bar oder nil, wenn er fehlt oder unbrauchbar ist.
// Ein 404 wird nicht beim Start erkannt, sondern in jeder Runde erneut versucht.
func (p *Poller) fetchPressure(ctx context.Context) *float64 {
	path := buderus.PathSystemPressure
	resp, err := p.fetcher.FetchValue(ctx, path)
	if err != nil {
		if errors.Is(err, buderus.ErrNotFound) {
			p.logger.Warn("system pressure not available", "path", path)
		} else {
			p.logger.Error("system pressure fetch failed", "path", path, "error", err)
		}
		return nil
	}
	if state := resp.SensorFaultState(); state != "" {
		p.logger.Warn("system pressure unavailable", "path", path, "state", state)
		return nil
	}
	if resp.Value == nil {
		return nil
	}
	unit := resp.UnitOfMeasure
	if unit == "" {
		unit = resp.Unit
	}
	if unit != "" && !strings.EqualFold(unit, pressureUnit) {
		p.logger.Warn("unexpected system pressure unit; skipping value", "path", path, "unit", unit, "expected", pressureUnit)
		return nil
	}
	if *resp.Value <= minPlausiblePressure || *resp.Value > maxPlausiblePressure {
		p.logger.Warn("system pressure outside plausible range", "path", path, "value", *resp.Value, "minimum", minPlausiblePressure, "maximum", maxPlausiblePressure)
		return nil
	}
	return resp.Value
}

func (p *Poller) pollPressure(ctx context.Context) error {
	state := PressurePayload{System: p.fetchPressure(ctx)}
	if state.System == nil {
		return nil
	}

	payload, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal pressure state: %w", err)
	}

	return p.publish(ctx, "pressure", PressureTopic(p.topicPrefix), payload)
}

func (p *Poller) pollMaintenance(ctx context.Context) error {
	var state MaintenancePayload

	starts, err := p.fetcher.FetchCounter(ctx, buderus.PathNumberOfStarts)
	if err != nil {
		p.logger.Error("poll failed", "path", buderus.PathNumberOfStarts, "error", err)
	} else {
		state.StartsHeating = starts.Values.Get("ch")
		state.StartsDHW = starts.Values.Get("dhw")
		state.StartsCooling = starts.Values.Get("cooling")
		state.StartsTotal = starts.Values.Get("total")
	}

	workingTime, err := p.fetcher.FetchCounter(ctx, buderus.PathWorkingTime)
	if err != nil {
		p.logger.Error("poll failed", "path", buderus.PathWorkingTime, "error", err)
	} else if workingTime.Unit != "" && workingTime.Unit != "s" {
		p.logger.Warn("unexpected working time unit; skipping working times", "unit", workingTime.Unit)
	} else {
		state.WorkingTimeHeating = workingTime.Values.Get("ch")
		state.WorkingTimeDHW = workingTime.Values.Get("dhw")
		state.WorkingTimeCooling = workingTime.Values.Get("cooling")
		state.WorkingTimeTotal = workingTime.Values.Get("total")
	}

	if state.StartsHeating == nil && state.StartsDHW == nil && state.StartsCooling == nil && state.StartsTotal == nil &&
		state.WorkingTimeHeating == nil && state.WorkingTimeDHW == nil && state.WorkingTimeCooling == nil && state.WorkingTimeTotal == nil {
		return nil
	}

	payload, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal maintenance state: %w", err)
	}

	return p.publish(ctx, "maintenance", MaintenanceTopic(p.topicPrefix), payload)
}

func (p *Poller) pollCircuit(ctx context.Context, c Circuit) error {
	resp, err := p.fetcher.FetchEmon(ctx, c.Path)
	if err != nil {
		return err
	}

	payload, err := json.Marshal(StatePayload{
		Electricity:    resp.Values.TotalElectricity(),
		Compressor:     resp.Values.Compressor,
		EHeater:        resp.Values.EHeater,
		Burner:         resp.Values.Burner,
		OutputProduced: resp.Values.OutputProduced,
		Unit:           resp.Unit,
	})
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}

	return p.publish(ctx, c.Key, StateTopic(p.topicPrefix, c), payload)
}

// Sensors liefert die Sensor-Definitionen für die Home-Assistant-Discovery.
func Sensors(topicPrefix string, circuits []Circuit, heatingCircuits []HeatingCircuit, volumeFlows VolumeFlows) []mqtt.Sensor {
	// Felder, für die pro Circuit ein Sensor angelegt wird.
	fields := []struct {
		keySuffix string
		label     string
		jsonField string
		icon      string
	}{
		{"electricity", "Stromverbrauch", "electricity", "mdi:lightning-bolt"},
		{"compressor", "Strom Verdichter", "compressor", "mdi:heat-pump"},
		{"eheater", "Strom Zuheizer", "eheater", "mdi:heating-coil"},
		{"output_produced", "erzeugte Wärme", "outputProduced", "mdi:fire"},
	}

	var sensors []mqtt.Sensor
	for _, c := range circuits {
		for _, f := range fields {
			sensors = append(sensors, mqtt.Sensor{
				Key:         c.Key + "_" + f.keySuffix,
				Name:        f.label,
				StateTopic:  StateTopic(topicPrefix, c),
				JSONField:   f.jsonField,
				Unit:        "kWh",
				DeviceClass: "energy",
				StateClass:  "total_increasing",
				Icon:        f.icon,
				SubDevice:   &mqtt.SubDevice{Key: c.Key, Name: c.Label},
			})
		}
	}
	sensors = append(sensors, mqtt.Sensor{
		Key:         "compressor_power",
		Name:        "Leistung Verdichter",
		StateTopic:  PowerTopic(topicPrefix),
		JSONField:   "compressorPower",
		Unit:        "W",
		DeviceClass: "power",
		StateClass:  "measurement",
		Icon:        "mdi:heat-pump",
	})
	sensors = append(sensors, mqtt.Sensor{
		Key:        "modulation",
		Name:       "Modulation",
		StateTopic: PowerTopic(topicPrefix),
		JSONField:  "modulation",
		Unit:       "%",
		StateClass: "measurement",
		Icon:       "mdi:sine-wave",
	})
	sensors = append(sensors, mqtt.Sensor{
		Key:         "outdoor_temperature",
		Name:        "Außentemperatur",
		StateTopic:  TemperaturesTopic(topicPrefix),
		JSONField:   "outdoor",
		Unit:        "°C",
		DeviceClass: "temperature",
		StateClass:  "measurement",
		Icon:        "mdi:thermometer",
	})
	sensors = append(sensors, mqtt.Sensor{
		Key:         "system_pressure",
		Name:        "Systemdruck",
		StateTopic:  PressureTopic(topicPrefix),
		JSONField:   "system",
		Unit:        "bar",
		DeviceClass: "pressure",
		StateClass:  "measurement",
		Icon:        "mdi:gauge",
	})
	for _, temperature := range []struct {
		key       string
		name      string
		field     string
		icon      string
		subDevice *mqtt.SubDevice
	}{
		{key: "supply_temperature", name: "Vorlauftemperatur", field: "supply", icon: "mdi:thermometer-water"},
		{key: "return_temperature", name: "Rücklauftemperatur", field: "return", icon: "mdi:thermometer-water"},
		{key: "dhw_temperature", name: "Ist-Temperatur", field: "dhwActual", icon: "mdi:water-thermometer", subDevice: &mqtt.SubDevice{Key: "dhw", Name: "Warmwasser"}},
		{key: "dhw_setpoint", name: "Solltemperatur", field: "dhwSetpoint", icon: "mdi:thermometer-chevron-up", subDevice: &mqtt.SubDevice{Key: "dhw", Name: "Warmwasser"}},
	} {
		sensors = append(sensors, mqtt.Sensor{
			Key:         temperature.key,
			Name:        temperature.name,
			StateTopic:  TemperaturesTopic(topicPrefix),
			JSONField:   temperature.field,
			Unit:        "°C",
			DeviceClass: "temperature",
			StateClass:  "measurement",
			Icon:        temperature.icon,
			SubDevice:   temperature.subDevice,
		})
	}
	for _, circuit := range heatingCircuits {
		sensors = append(sensors, mqtt.Sensor{
			Key:         circuit.Key + "_summer_winter_mode",
			Name:        "Sommer/Winter",
			StateTopic:  topicPrefix + "/" + circuit.Key,
			JSONField:   "summerWinterMode",
			DeviceClass: "enum",
			Options:     []string{"Winter", "Sommer", "Kühlen"},
			Icon:        "mdi:sun-snowflake-variant",
			SubDevice:   &mqtt.SubDevice{Key: circuit.Key, Name: circuit.Label},
		})
		sensors = append(sensors, mqtt.Sensor{
			Key:         circuit.Key + "_room_setpoint",
			Name:        "Raumsollwert",
			StateTopic:  topicPrefix + "/" + circuit.Key,
			JSONField:   "roomSetpoint",
			Unit:        "°C",
			DeviceClass: "temperature",
			StateClass:  "measurement",
			Icon:        "mdi:home-thermometer",
			SubDevice:   &mqtt.SubDevice{Key: circuit.Key, Name: circuit.Label},
		})
		if circuit.HasMixer {
			sensors = append(sensors, mqtt.Sensor{
				Key:        circuit.Key + "_mixer_position",
				Name:       "Mischerstellung",
				StateTopic: topicPrefix + "/" + circuit.Key,
				JSONField:  "mixerPosition",
				Unit:       "%",
				StateClass: "measurement",
				Icon:       "mdi:valve",
				SubDevice:  &mqtt.SubDevice{Key: circuit.Key, Name: circuit.Label},
			})
		}
		for _, flow := range []struct {
			present                      bool
			keySuffix, name, field, icon string
		}{
			{circuit.HasFlowTemp, "_flow_temperature", "Vorlauftemperatur", "flowTemperature", "mdi:thermometer-water"},
			{circuit.HasFlowSetpoint, "_flow_setpoint", "Vorlauf-Solltemperatur", "flowTemperatureSetpoint", "mdi:thermometer-chevron-up"},
		} {
			if !flow.present {
				continue
			}
			sensors = append(sensors, mqtt.Sensor{
				Key:         circuit.Key + flow.keySuffix,
				Name:        flow.name,
				StateTopic:  topicPrefix + "/" + circuit.Key,
				JSONField:   flow.field,
				Unit:        "°C",
				DeviceClass: "temperature",
				StateClass:  "measurement",
				Icon:        flow.icon,
				SubDevice:   &mqtt.SubDevice{Key: circuit.Key, Name: circuit.Label},
			})
		}
	}
	// Kühlwerte werden nur im Wartungspayload veröffentlicht, nicht als HA-Sensoren angelegt.
	sensors = append(sensors,
		mqtt.Sensor{
			Key:        "compressor_starts_total",
			Name:       "Verdichterstarts",
			StateTopic: MaintenanceTopic(topicPrefix),
			JSONField:  "startsTotal",
			StateClass: "total_increasing",
			Icon:       "mdi:counter",
		},
		mqtt.Sensor{
			Key:         "working_time_total",
			Name:        "Betriebszeit",
			StateTopic:  MaintenanceTopic(topicPrefix),
			JSONField:   "workingTimeTotal",
			Unit:        "s",
			DeviceClass: "duration",
			StateClass:  "total_increasing",
			Icon:        "mdi:timer-outline",
		},
		mqtt.Sensor{
			Key:        "compressor_starts_heating",
			Name:       "Verdichterstarts",
			StateTopic: MaintenanceTopic(topicPrefix),
			JSONField:  "startsHeating",
			StateClass: "total_increasing",
			Icon:       "mdi:counter",
			SubDevice:  &mqtt.SubDevice{Key: "heating", Name: "Heizung"},
		},
		mqtt.Sensor{
			Key:         "working_time_heating",
			Name:        "Betriebszeit",
			StateTopic:  MaintenanceTopic(topicPrefix),
			JSONField:   "workingTimeHeating",
			Unit:        "s",
			DeviceClass: "duration",
			StateClass:  "total_increasing",
			Icon:        "mdi:timer-outline",
			SubDevice:   &mqtt.SubDevice{Key: "heating", Name: "Heizung"},
		},
		mqtt.Sensor{
			Key:        "compressor_starts_dhw",
			Name:       "Verdichterstarts",
			StateTopic: MaintenanceTopic(topicPrefix),
			JSONField:  "startsDhw",
			StateClass: "total_increasing",
			Icon:       "mdi:counter",
			SubDevice:  &mqtt.SubDevice{Key: "dhw", Name: "Warmwasser"},
		},
		mqtt.Sensor{
			Key:         "working_time_dhw",
			Name:        "Betriebszeit",
			StateTopic:  MaintenanceTopic(topicPrefix),
			JSONField:   "workingTimeDhw",
			Unit:        "s",
			DeviceClass: "duration",
			StateClass:  "total_increasing",
			Icon:        "mdi:timer-outline",
			SubDevice:   &mqtt.SubDevice{Key: "dhw", Name: "Warmwasser"},
		},
	)

	// Volumenströme nur, wenn der Endpunkt beim Start erkannt wurde.
	if volumeFlows.Heating {
		sensors = append(sensors, mqtt.Sensor{
			Key:         "heating_volume_flow",
			Name:        "Volumenstrom",
			StateTopic:  FlowTopic(topicPrefix),
			JSONField:   "heating",
			Unit:        "L/min",
			DeviceClass: "volume_flow_rate",
			StateClass:  "measurement",
			Icon:        "mdi:water-pump",
			SubDevice:   &mqtt.SubDevice{Key: "heating", Name: "Heizung"},
		})
	}
	if volumeFlows.DHW {
		sensors = append(sensors, mqtt.Sensor{
			Key:         "dhw_volume_flow",
			Name:        "Volumenstrom",
			StateTopic:  FlowTopic(topicPrefix),
			JSONField:   "dhw",
			Unit:        "L/min",
			DeviceClass: "volume_flow_rate",
			StateClass:  "measurement",
			Icon:        "mdi:water-sync",
			SubDevice:   &mqtt.SubDevice{Key: "dhw", Name: "Warmwasser"},
		})
	}

	// Home Assistant muss das Hauptgerät kennen, bevor es Untergeräte über via_device verknüpfen kann.
	mainDeviceSensors := make([]mqtt.Sensor, 0, len(sensors))
	subDeviceSensors := make([]mqtt.Sensor, 0, len(sensors))
	for _, sensor := range sensors {
		if sensor.SubDevice == nil {
			mainDeviceSensors = append(mainDeviceSensors, sensor)
		} else {
			subDeviceSensors = append(subDeviceSensors, sensor)
		}
	}
	return append(mainDeviceSensors, subDeviceSensors...)
}
