package buderus

import (
	"encoding/json"
	"fmt"
	"math"
)

// EmonResponse ist die Antwort der Endpunkte /heatSources/emon/*Consumption.
//
// Beispiel (MX400):
//
//	{"id":"/heatSources/emon/chConsumption","type":"emonValue","unit":"kWh",
//	 "values":[{"outputProduced":24797.11},{"eheater":0.0},{"compressor":6265.99}]}
//
// Die Struct-Tags `json:"..."` entsprechen @JsonProperty in Jackson.
type EmonResponse struct {
	ID     string     `json:"id"`
	Type   string     `json:"type"`
	Values EmonValues `json:"values"`
	Unit   string     `json:"unit"`
}

// CounterResponse ist die Antwort von Zählerendpunkten wie
// /heatSources/hs1/numberOfStarts oder /heatSources/hs1/workingTime.
//
// Beispiel:
//
//	{"values":[{"ch":737},{"dhw":194},{"cooling":0},{"total":931}]}
type CounterResponse struct {
	ID     string        `json:"id"`
	Type   string        `json:"type"`
	Values CounterValues `json:"values"`
	Unit   string        `json:"unit"`
}

// CounterValues bildet die Liste einzelner Objekte auf Schlüssel → Wert ab
// (≈ Map<String, Double> in Java).
type CounterValues map[string]float64

// UnmarshalJSON wandelt die Liste einzelner Objekte in eine Map um.
// Die API liefert z. B. [{"ch":737},{"dhw":194}] statt eines einzelnen Objekts.
//
// Für Java-Entwickler: Das entspricht einem eigenen Jackson-JsonDeserializer.
// encoding/json ruft diese Methode automatisch auf, weil CounterValues das
// Interface json.Unmarshaler implementiert (implizit, ohne "implements").
func (v *CounterValues) UnmarshalJSON(data []byte) error {
	var entries []map[string]float64
	if err := json.Unmarshal(data, &entries); err != nil {
		return fmt.Errorf("decode counter values: %w", err)
	}

	*v = make(CounterValues)
	for _, entry := range entries {
		for key, value := range entry {
			(*v)[key] = value
		}
	}
	return nil
}

// Get liefert einen Zählerwert; nil bedeutet, dass ihn das Gateway nicht geliefert hat.
func (v CounterValues) Get(key string) *float64 {
	value, ok := v[key]
	if !ok {
		return nil
	}
	return &value
}

// ValueResponse ist die Antwort eines Endpunkts, der einen einzelnen Messwert liefert.
type ValueResponse struct {
	ID            string       `json:"id"`
	Type          string       `json:"type"`
	Value         *float64     `json:"value"`
	Unit          string       `json:"unit"`
	UnitOfMeasure string       `json:"unitOfMeasure"`
	State         SensorStates `json:"state"`
}

// SensorStates ordnet Zustandsnamen den Werten zu, die keine Messwerte sind.
type SensorStates []map[string]float64

// UnmarshalJSON akzeptiert beide Formate des Gateways: die REST-Endpunkte liefern
// eine Liste ([{"open":-32768}]), die Signale unter /signals ein Objekt ({"NA_OPEN":-3276.8}).
func (s *SensorStates) UnmarshalJSON(data []byte) error {
	var list []map[string]float64
	if err := json.Unmarshal(data, &list); err == nil {
		*s = list
		return nil
	}

	var object map[string]float64
	if err := json.Unmarshal(data, &object); err != nil {
		return fmt.Errorf("decode sensor states: %w", err)
	}
	*s = SensorStates{object}
	return nil
}

// StringResponse ist die Antwort eines Endpunkts, der einen Textwert liefert.
type StringResponse struct {
	ID            string   `json:"id"`
	Type          string   `json:"type"`
	Value         string   `json:"value"`
	AllowedValues []string `json:"allowedValues"`
}

// SensorFault meldet, ob der Wert einem vom Gateway als Fehlerwert markierten Zustand entspricht.
func (r ValueResponse) SensorFault() bool {
	return r.SensorFaultState() != ""
}

// SensorFaultState liefert den Namen des fehlerhaften Sensorzustands, z. B. "open" oder "short".
func (r ValueResponse) SensorFaultState() string {
	if r.Value == nil {
		return ""
	}
	for _, state := range r.State {
		for name, value := range state {
			if *r.Value == value {
				return name
			}
		}
	}
	return ""
}

// EmonValues sind die Energiewerte in der Einheit aus EmonResponse.Unit.
// Pointer (*float64) unterscheiden "nicht geliefert" (nil) von "0".
type EmonValues struct {
	// Electricity ist der gesamte Stromverbrauch. Nicht jedes Gateway liefert ihn (z. B. MX400 nicht).
	Electricity *float64
	// Compressor ist der Stromverbrauch des Verdichters.
	Compressor *float64
	// EHeater ist der Stromverbrauch des elektrischen Zuheizers.
	EHeater *float64
	// Burner ist der Verbrauch eines Brenners (Hybridsysteme).
	Burner *float64
	// OutputProduced ist die erzeugte Wärme.
	OutputProduced *float64
}

// UnmarshalJSON wandelt die Liste einzelner Objekte in ein Struct um.
// Die API liefert [{"compressor":2},{"outputProduced":30}] statt eines einzelnen Objekts.
//
// Für Java-Entwickler: Das entspricht einem eigenen Jackson-JsonDeserializer.
// encoding/json ruft diese Methode automatisch auf, weil EmonValues das
// Interface json.Unmarshaler implementiert (implizit, ohne "implements").
func (v *EmonValues) UnmarshalJSON(data []byte) error {
	var entries []map[string]float64
	if err := json.Unmarshal(data, &entries); err != nil {
		return fmt.Errorf("decode emon values: %w", err)
	}

	for _, entry := range entries {
		for key, value := range entry {
			// Kopie anlegen, damit jeder Pointer auf einen eigenen Wert zeigt.
			val := value
			switch key {
			case "electricity":
				v.Electricity = &val
			case "compressor":
				v.Compressor = &val
			case "eheater":
				v.EHeater = &val
			case "burner":
				v.Burner = &val
			case "outputProduced":
				v.OutputProduced = &val
			}
		}
	}
	return nil
}

// TotalElectricity liefert den gesamten Stromverbrauch.
// Fehlt "electricity", wird er aus Verdichter + Zuheizer berechnet.
// Ist keiner der Werte vorhanden, ist das Ergebnis nil.
func (v EmonValues) TotalElectricity() *float64 {
	if v.Electricity != nil {
		return v.Electricity
	}
	if v.Compressor == nil && v.EHeater == nil {
		return nil
	}

	var sum float64
	for _, part := range []*float64{v.Compressor, v.EHeater} {
		if part != nil {
			sum += *part
		}
	}
	// Auf 3 Nachkommastellen runden, um Artefakte wie 3.3000000000000003 zu vermeiden.
	sum = math.Round(sum*1000) / 1000
	return &sum
}
