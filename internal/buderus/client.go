// Package buderus enthält den REST-Client für die lokale API des Buderus-Gateways (z. B. MX400).
package buderus

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound kennzeichnet einen API-Endpunkt, den das Gateway nicht bereitstellt.
var ErrNotFound = errors.New("gateway resource not found")

// Pfade der Energiezähler für Heizung (central heating) und Warmwasser (domestic hot water).
const (
	PathHeatingConsumption = "/heatSources/emon/chConsumption"
	PathDHWConsumption     = "/heatSources/emon/dhwConsumption"
	// Zähler der Wärmequelle hs1: Verdichterstarts und Betriebszeit in Sekunden.
	PathNumberOfStarts     = "/heatSources/hs1/numberOfStarts"
	PathWorkingTime        = "/heatSources/hs1/workingTime"
	PathCompressorPower    = "/heatSources/compressor/powerElecActual"
	PathModulation         = "/heatSources/actualModulation"
	PathOutdoorTemperature = "/system/sensors/temperatures/outdoor_t1"
	PathSupplyTemperature  = "/heatSources/actualSupplyTemperature"
	PathReturnTemperature  = "/heatSources/returnTemperature"
	// Volumenströme: Heizung in l/h (Sonderwert lowflow), Warmwasser in l/min.
	PathHeatingVolumeFlow = "/heatSources/hs1/pumpVolumeFlow"
	PathDHWVolumeFlow     = "/dhwCircuits/dhw1/volumeFlow"
	// Systemdruck in bar (state invalid bei 255).
	PathSystemPressure = "/heatSources/systemPressure"
)

// maxBodySize begrenzt die gelesene Antwortgröße (1 MiB).
const maxBodySize = 1 << 20

// Client ruft Werte vom Gateway ab.
//
// Für Java-Entwickler: Ein Struct mit Methoden ist das Gegenstück zu einer Klasse.
// Kleingeschriebene Felder sind nur innerhalb des Packages sichtbar (≈ private).
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
	logger     *slog.Logger
}

// NewClient erzeugt einen Client. Go hat keine Konstruktoren – New...-Funktionen sind die Konvention.
func NewClient(host string, port int, token string, logger *slog.Logger) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Das Gateway verwendet ein selbstsigniertes Zertifikat (entspricht curl --insecure).
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // selbstsigniertes Gateway-Zertifikat

	return &Client{
		baseURL: "https://" + net.JoinHostPort(host, strconv.Itoa(port)),
		token:   token,
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   30 * time.Second,
		},
		logger: logger,
	}
}

// FetchEmon ruft einen Energiezähler-Endpunkt ab, z. B. PathHeatingConsumption.
//
// Go hat keine Exceptions: Fehler werden als zweiter Rückgabewert geliefert und
// müssen vom Aufrufer geprüft werden.
func (c *Client) FetchEmon(ctx context.Context, path string) (EmonResponse, error) {
	var result EmonResponse
	if err := c.getJSON(ctx, path, &result); err != nil {
		return EmonResponse{}, err
	}
	return result, nil
}

// FetchCounter ruft einen Zählerendpunkt ab, z. B. PathNumberOfStarts.
func (c *Client) FetchCounter(ctx context.Context, path string) (CounterResponse, error) {
	var result CounterResponse
	if err := c.getJSON(ctx, path, &result); err != nil {
		return CounterResponse{}, err
	}
	return result, nil
}

// FetchValue ruft einen Endpunkt ab, der einen einzelnen numerischen Wert liefert.
func (c *Client) FetchValue(ctx context.Context, path string) (ValueResponse, error) {
	var result ValueResponse
	if err := c.getJSON(ctx, path, &result); err != nil {
		return ValueResponse{}, err
	}
	return result, nil
}

// FetchString ruft einen Endpunkt ab, der einen einzelnen Textwert liefert.
func (c *Client) FetchString(ctx context.Context, path string) (StringResponse, error) {
	var result StringResponse
	if err := c.getJSON(ctx, path, &result); err != nil {
		return StringResponse{}, err
	}
	return result, nil
}

// HeatingCircuitPath erzeugt einen API-Pfad für einen Heizkreis.
func HeatingCircuitPath(heatingCircuit, resource string) string {
	return fmt.Sprintf("/heatingCircuits/%s/%s", heatingCircuit, resource)
}

// FlowTemperatureSignalPath liefert das Signal mit der gemessenen Vorlauftemperatur eines
// Heizkreises. Das Gateway stellt es nur für Heizkreise mit Mischermodul bereit.
func FlowTemperatureSignalPath(heatingCircuit string) string {
	return fmt.Sprintf("/signals/%sMOD.FlowTemp", strings.ToUpper(heatingCircuit))
}

// FlowSetpointSignalPath liefert das Signal mit dem Vorlauf-Sollwert eines Heizkreises.
func FlowSetpointSignalPath(heatingCircuit string) string {
	return fmt.Sprintf("/signals/SC.%s.FlowTempSetp", strings.ToUpper(heatingCircuit))
}

// DHWCircuitPath erzeugt einen API-Pfad für einen Warmwasserkreis.
func DHWCircuitPath(dhwCircuit, resource string) string {
	return fmt.Sprintf("/dhwCircuits/%s/%s", dhwCircuit, resource)
}

func (c *Client) getJSON(ctx context.Context, path string, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("create request %s: %w", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	// defer wird beim Verlassen der Funktion ausgeführt (≈ finally / try-with-resources).
	// Ein Fehler beim Schließen ist hier unkritisch und wird bewusst ignoriert.
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodySize))
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}

	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("GET %s: %w", path, ErrNotFound)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: unexpected status %s: %.512s", path, resp.Status, body)
	}

	// Rohantwort bei LOG_LEVEL=debug, hilfreich bei Gateways mit abweichenden Feldern.
	c.logger.Debug("gateway response", "path", path, "body", string(body))

	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}
