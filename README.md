# Buderus-wp-to-mqtt

Ein Dienst, der Energiezähler und Messwerte einer Buderus-Wärmepumpe über die lokale REST-API des Gateways (z. B. **MX400**, **K 40 RF**) abfragt und per **MQTT** veröffentlicht. Optional legt er die Sensoren per **Home-Assistant-MQTT-Discovery** automatisch an.

Aktuell werden abgefragt:

| Bereich | REST-Pfad | Werte |
|---|---|---|
| Heizung | `/heatSources/emon/chConsumption` | Stromverbrauch (gesamt, Verdichter, Zuheizer), erzeugte Wärme (kWh) |
| Warmwasser | `/heatSources/emon/dhwConsumption` | Stromverbrauch (gesamt, Verdichter, Zuheizer), erzeugte Wärme (kWh) |
| Verdichterstarts | `/heatSources/hs1/numberOfStarts` | Anzahl Verdichterstarts Heizung, Warmwasser, Kühlen und gesamt |
| Betriebszeit | `/heatSources/hs1/workingTime` | Betriebszeit Heizung, Warmwasser, Kühlen und gesamt (s) |
| Verdichterleistung | `/heatSources/compressor/powerElecActual` | aktuelle elektrische Leistung des Verdichters (W) |
| Modulation | `/heatSources/actualModulation` | aktuelle Modulation (%) |
| Außentemperatur | `/system/sensors/temperatures/outdoor_t1` | Außentemperatur (°C) |
| Vorlauftemperatur | `/heatSources/actualSupplyTemperature` | aktuelle Temperatur im Vorlauf (°C) |
| Rücklauftemperatur | `/heatSources/returnTemperature` | aktuelle Temperatur im Rücklauf (°C) |
| Warmwasser Ist | `/dhwCircuits/dhw1/actualTemp` | aktuelle Warmwassertemperatur (°C) |
| Warmwasser Soll | `/dhwCircuits/dhw1/currentSetpoint` | eingestellte Warmwassertemperatur (°C) |
| HK1 Sommer/Winter | `/heatingCircuits/hc1/currentSuWiMode` | Heizkreisstatus: Winter, Sommer oder Kühlen |
| HK2 Sommer/Winter | `/heatingCircuits/hc2/currentSuWiMode` | Heizkreisstatus: Winter, Sommer oder Kühlen |
| HK1 Raumsollwert | `/heatingCircuits/hc1/currentRoomSetpoint` | eingestellte Raumtemperatur (°C) |
| HK2 Raumsollwert | `/heatingCircuits/hc2/currentRoomSetpoint` | eingestellte Raumtemperatur (°C) |
| Mischerstellung | `/heatingCircuits/{hc}/mixerPosition` | Mischerposition in % (nur Heizkreise mit Mischer) |
| Vorlauf je Heizkreis | `/signals/HC<n>MOD.FlowTemp` | gemessene Vorlauftemperatur (°C), nur Heizkreise mit Mischermodul |
| Vorlauf-Soll je Heizkreis | `/signals/SC.HC<n>.FlowTempSetp` | Vorlauf-Sollwert (°C) |
| Volumenstrom Heizung | `/heatSources/hs1/pumpVolumeFlow` | Volumenstrom der Heizung (l/min, vom Gateway in l/h geliefert und umgerechnet) |
| Volumenstrom Warmwasser | `/dhwCircuits/dhw1/volumeFlow` | Volumenstrom des Warmwassers (l/min) |
| Systemdruck | `/heatSources/systemPressure` | Systemdruck der Anlage (bar) |

Manche Gateways (z. B. MX400) liefern keinen Gesamt-Stromverbrauch (`electricity`), sondern nur `compressor` und `eheater`. In diesem Fall wird `electricity` als Summe der beiden berechnet.

> [!NOTE]
> **Inoffizielles Projekt.** Dieses Projekt steht in keiner Verbindung zu Bosch Thermotechnik GmbH oder Buderus und wird von diesen weder unterstützt noch geprüft. „Buderus“, „Bosch“ und „Logatherm“ sind Marken ihrer jeweiligen Inhaber.
>
> Der Dienst greift ausschließlich **lesend** auf die lokale API zu. Die Nutzung erfolgt auf eigene Verantwortung und ohne Gewähr – insbesondere für die Richtigkeit der Messwerte (z. B. für Abrechnungszwecke).

### Getestete Hardware

| Komponente | Version |
|---|---|
| Wärmepumpe | Buderus Logatherm WLW186i-12 E (Luft/Wasser) |
| Gateway | Buderus MX400 (meldet sich als `K40RF_v1`), Firmware `15.00.01` |
| Bedieneinheit | Logamatic BC400 (Systembus EMS 2.0) |

Andere Geräte mit der *K 40 RF Local API* sollten ebenfalls funktionieren; Rückmeldungen dazu gern als Issue.

## Schnellstart (Docker Compose)

Das Image wird bei jedem Push und Release nach `ghcr.io/patrickhofmann0/buderus-wp-to-mqtt` gepusht (siehe [Release & Deployment](#release--deployment)).

1. Token holen: siehe [authenticate.md](authenticate.md). Der Token läuft nicht ab.
2. Repository bzw. `docker-compose.yml` und `.env.example` auf den Server kopieren und Konfiguration anlegen:
   ```sh
   cp .env.example .env
   # .env bearbeiten: BUDERUS_HOST, BUDERUS_TOKEN, MQTT_BROKER, ggf. MQTT_USERNAME/MQTT_PASSWORD, IMAGE_TAG
   ```
3. Einmalig an der Registry anmelden (solange das Image privat ist, siehe unten).
4. Starten:
   ```sh
   docker compose pull
   docker compose up -d
   docker compose logs -f
   ```

## Konfiguration

Alle Einstellungen werden über Umgebungsvariablen gesetzt.

| Variable | Pflicht | Default | Beschreibung |
|---|---|---|---|
| `BUDERUS_HOST` | ja | – | Hostname oder IP des Gateways |
| `BUDERUS_TOKEN` | ja | – | Access-Token aus [authenticate.md](authenticate.md) |
| `BUDERUS_PORT` | | `9443` | Port der REST-API |
| `MQTT_BROKER` | ja | – | z. B. `tcp://192.168.1.10:1883` oder `ssl://…:8883` |
| `MQTT_USERNAME` | | – | Benutzername am Broker |
| `MQTT_PASSWORD` | | – | Passwort am Broker |
| `MQTT_TOPIC_PREFIX` | | `buderus/wp` | Präfix für alle Topics; `/` am Anfang/Ende wird entfernt |
| `MQTT_DISCOVERY_ENABLED` | | `true` | Home-Assistant-Discovery senden (`false` für reine MQTT-Nutzung) |
| `MQTT_HA_DISCOVERY_PREFIX` | | `homeassistant` | Discovery-Präfix von Home Assistant |
| `DEVICE_NAME` | | `Buderus Wärmepumpe` | Anzeigename des Geräts |
| `DEVICE_ID` | | aus `DEVICE_NAME` abgeleitet | Stabile ID (`[a-z0-9_]`); setzen, wenn der Name sich ändern darf |
| `POLL_INTERVAL` | | `5m` | Abfrageintervall (Go-Duration, z. B. `30s`, `5m`, `1h`; min. `10s`) |
| `LOG_LEVEL` | | `info` | `debug`, `info`, `warn`, `error` |
| `WEB_ENABLED` | | `false` | Weboberfläche mit den aktuellen Werten aktivieren |
| `WEB_LISTEN` | | `:8080` | Adresse und Port der Weboberfläche |

Die TLS-Prüfung zum Gateway ist deaktiviert, da es ein selbstsigniertes Zertifikat verwendet (entspricht `curl --insecure`).

## Weboberfläche

Mit `WEB_ENABLED=true` liefert das Programm unter `http://<host>:8080/` ein kleines Dashboard mit den zuletzt abgefragten Werten (Kacheln, Gauges, Hell-/Dunkelmodus nach Systemeinstellung). Die Werte werden per Server-Sent Events live aktualisiert, sobald eine Abfrage abgeschlossen ist. Es gibt keine Anmeldung – nur im lokalen Netz betreiben. Die Kachel „Volumenstrom“ zeigt den Volumenstrom von Heizung und Warmwasser in l/min, sofern das Gateway die Werte liefert. Die Kachel „Systemdruck“ zeigt den Systemdruck in bar, sofern ein gültiger Wert vorliegt.

| Pfad | Inhalt |
|---|---|
| `/` | Dashboard |
| `/api/state` | aktueller Zustand als JSON (Werte wie in den MQTT-Payloads, letzter Abfragezeitpunkt, Gateway-/MQTT-Status) |
| `/api/events` | Server-Sent Events (`event: state`) mit demselben JSON bei jeder Aktualisierung |
| `/healthz` | `ok` |

Im Docker-Container den Port freigeben, z. B. in `docker-compose.yml` den Abschnitt `ports` einkommentieren.

## MQTT-Topics

Beispiel mit `MQTT_TOPIC_PREFIX=buderus/wp`:

| Topic | Inhalt | Retained |
|---|---|---|
| `buderus/wp/status` | `online` / `offline` (Last Will) | ja |
| `buderus/wp/heating` | `{"electricity":6265.99,"compressor":6265.99,"eheater":0,"outputProduced":24797.11,"unit":"kWh"}` | ja |
| `buderus/wp/dhw` | `{"electricity":1100.5,"compressor":1100.5,"eheater":0,"outputProduced":3382.54,"unit":"kWh"}` | ja |
| `buderus/wp/power` | `{"compressorPower":460,"modulation":13}` | ja |
| `buderus/wp/temperatures` | `{"outdoor":7.5,"supply":30.6,"return":30,"dhwActual":43,"dhwSetpoint":48}` | ja |
| `buderus/wp/maintenance` | `{"startsHeating":737,"startsDhw":194,"startsCooling":0,"startsTotal":931,"workingTimeHeating":19515812,"workingTimeDhw":1135643,"workingTimeCooling":0,"workingTimeTotal":20651456}` | ja |
| `buderus/wp/flow` | `{"heating":18.9,"dhw":12}` | ja |
| `buderus/wp/pressure` | `{"system":1.7}` | ja |
| `buderus/wp/hc1` | `{"summerWinterMode":"Winter","roomSetpoint":21,"flowTemperatureSetpoint":30}` | ja |
| `buderus/wp/hc2` | `{"summerWinterMode":"Sommer","mixerPosition":49,"flowTemperature":27.4}` (Heizkreis aus; Mischer vorhanden) | ja |

| Feld | Bedeutung |
|---|---|
| `electricity` | Gesamter Stromverbrauch (vom Gateway oder berechnet aus `compressor` + `eheater`) |
| `compressor` | Stromverbrauch des Verdichters |
| `eheater` | Stromverbrauch des elektrischen Zuheizers |
| `burner` | Brenner (nur Hybridsysteme) |
| `outputProduced` | Erzeugte Wärme |
| `compressorPower` | Aktuelle elektrische Leistung des Verdichters in W |
| `modulation` | Aktuelle Modulation in % |
| `outdoor` | Außentemperatur in °C |
| `supply` | Vorlauftemperatur in °C |
| `return` | Rücklauftemperatur in °C |
| `dhwActual` | Warmwassertemperatur in °C |
| `dhwSetpoint` | Eingestellte Warmwassertemperatur in °C |
| `startsHeating` | Verdichterstarts Heizung |
| `startsDhw` | Verdichterstarts Warmwasser |
| `startsCooling` | Verdichterstarts Kühlen; nur im MQTT-Payload, kein Home-Assistant-Sensor |
| `startsTotal` | Verdichterstarts gesamt |
| `workingTimeHeating` | Betriebszeit Heizung in Sekunden |
| `workingTimeDhw` | Betriebszeit Warmwasser in Sekunden |
| `workingTimeCooling` | Betriebszeit Kühlen in Sekunden; nur im MQTT-Payload, kein Home-Assistant-Sensor |
| `workingTimeTotal` | Betriebszeit gesamt in Sekunden |
| `summerWinterMode` | Heizkreisbetrieb: `Winter`, `Sommer` oder `Kühlen` |
| `roomSetpoint` | Eingestellte Raumtemperatur in °C; bei ausgeschaltetem Heizkreis (`off`) weggelassen |
| `mixerPosition` | Stellung des Heizkreismischers in %; nur vorhanden, wenn der Heizkreis einen Mischer hat |
| `flowTemperature` | Gemessene Vorlauftemperatur des Heizkreises in °C; bei Fühlerfehler oder unplausiblem Wert weggelassen |
| `flowTemperatureSetpoint` | Vorlauf-Sollwert des Heizkreises in °C; ohne Heiz-/Kühlbedarf (`OFF_HEAT` = 0, `OFF_COOL` = 90) weggelassen |
| `heating` | Volumenstrom der Heizung in l/min (Gateway liefert l/h, umgerechnet und auf 2 Nachkommastellen gerundet); bei Sonderwert `lowflow` (65535) weggelassen |
| `dhw` | Volumenstrom des Warmwassers in l/min; bei Sensorfehler (`open`/`short`) weggelassen |
| `system` | Systemdruck in bar (Topic `buderus/wp/pressure`); bei `invalid`, unerwarteter Einheit oder unplausiblem Wert (nicht im Bereich über 0 bis 10 bar) weggelassen |

Die Felder `heating` und `dhw` stehen im Topic `buderus/wp/flow`; fehlende Werte (nicht geliefert, Sensorfehler, unerwartete Einheit, Abfragefehler) werden einzeln weggelassen.

Fehlt ein Wert in der Antwort des Gateways, wird das Feld weggelassen. Mit `LOG_LEVEL=debug` wird die Rohantwort des Gateways geloggt.

### Home Assistant

Bei `MQTT_DISCOVERY_ENABLED=true` werden beim Start pro Bereich (`heating`, `dhw`) vier Energiesensoren sowie Sensoren für Verdichterleistung, Modulation, fünf Temperaturwerte, Volumenströme (Heizung, Warmwasser), den Systemdruck, Verdichterstarts und Betriebszeiten, die beiden Heizkreis-Modi und die Raumsollwerte angelegt. Die folgende Tabelle listet die Sensor-Keys und Anzeigenamen:

| Sensor-Key | Name |
|---|---|
| `<bereich>_electricity` | Stromverbrauch |
| `<bereich>_compressor` | Strom Verdichter |
| `<bereich>_eheater` | Strom Zuheizer |
| `<bereich>_output_produced` | erzeugte Wärme |
| `compressor_power` | Leistung Verdichter (W) |
| `modulation` | Modulation (%) |
| `outdoor_temperature` | Außentemperatur (°C) |
| `supply_temperature` | Vorlauftemperatur (°C) |
| `return_temperature` | Rücklauftemperatur (°C) |
| `dhw_temperature` | Ist-Temperatur (°C) |
| `dhw_setpoint` | Solltemperatur (°C) |
| `compressor_starts_total` | Verdichterstarts |
| `working_time_total` | Betriebszeit (s) |
| `compressor_starts_heating` | Verdichterstarts |
| `working_time_heating` | Betriebszeit (s) |
| `compressor_starts_dhw` | Verdichterstarts |
| `working_time_dhw` | Betriebszeit (s) |
| `hc1_summer_winter_mode` | Sommer/Winter (Winter, Sommer, Kühlen) |
| `hc2_summer_winter_mode` | Sommer/Winter (Winter, Sommer, Kühlen) |
| `hc1_room_setpoint` | Raumsollwert (°C) |
| `hc2_room_setpoint` | Raumsollwert (°C) |
| `<hc>_mixer_position` | Mischerstellung (%) – wird nur für erkannte Heizkreise mit Mischer angelegt |
| `<hc>_flow_temperature` | Vorlauftemperatur (°C) – nur wenn beim Start erkannt |
| `<hc>_flow_setpoint` | Vorlauf-Solltemperatur (°C) – nur wenn beim Start erkannt |
| `system_pressure` | Systemdruck (bar) |
| `heating_volume_flow` | Volumenstrom (L/min) – nur wenn beim Start erkannt |
| `dhw_volume_flow` | Volumenstrom (L/min) – nur wenn beim Start erkannt |

Discovery-Topic: `<MQTT_HA_DISCOVERY_PREFIX>/sensor/<DEVICE_ID>/<sensor-key>/config`

Die Sensoren sind in Home Assistant auf mehrere Geräte verteilt. Untergeräte sind über `via_device` mit der Wärmepumpe verbunden:

| Home-Assistant-Gerät | Zugeordnete Werte | Geräte-ID |
|---|---|---|
| Buderus Wärmepumpe (Hauptgerät) | Verdichterleistung, Modulation, Vorlauf, Rücklauf, Außentemperatur, Systemdruck, Verdichterstarts und Betriebszeit gesamt | `<DEVICE_ID>` |
| Heizung | Energiezähler Heizung, Volumenstrom, Verdichterstarts und Betriebszeit Heizung | `<DEVICE_ID>_heating` |
| Warmwasser | Energiezähler, Volumenstrom, Warmwasser-Ist-/Solltemperatur, Verdichterstarts und Betriebszeit Warmwasser | `<DEVICE_ID>_dhw` |
| Heizkreis 1 | Modus, Raumsollwert und Vorlaufwerte, ggf. Mischerstellung | `<DEVICE_ID>_hc1` |
| Heizkreis 2 | Modus, Raumsollwert und Vorlaufwerte, ggf. Mischerstellung | `<DEVICE_ID>_hc2` |

Verdichterstarts und Betriebszeit für Kühlen stehen nur im MQTT-Payload (`startsCooling`, `workingTimeCooling`); dafür werden keine Home-Assistant-Sensoren angelegt.

Discovery-Topics und Entitäts-IDs bleiben weiterhin auf `<DEVICE_ID>` basierend. Dadurch bleiben `unique_id`, Entity-IDs und die Zuordnung vorhandener Statistiken erhalten; nur die Gerätezuordnung ändert sich. Sensor-Namen enthalten nicht erneut den Gerätenamen, da Home Assistant diesen im Kontext des Geräts ergänzt.

Die Energiesensoren haben `device_class: energy` und `state_class: total_increasing` und können direkt im **Energie-Dashboard** verwendet werden. Verdichterstarts verwenden `state_class: total_increasing`; Betriebszeiten in Sekunden verwenden `device_class: duration` und ebenfalls `state_class: total_increasing`. Leistung, Modulation, Temperatur, Volumenstrom und Raumsollwerte verwenden `state_class: measurement`; der Systemdruck verwendet `device_class: pressure` und `state_class: measurement`; die Modus-Sensoren sind Enums mit den Optionen „Winter“, „Sommer“ und „Kühlen“.

Temperaturfelder mit einem `open`-/`short`-Fehlerwert oder außerhalb von −50 bis 150 °C werden einzeln weggelassen; gültige Temperaturwerte werden weiterhin veröffentlicht. Bei einem fehlenden Feld zeigt Home Assistant den jeweiligen Sensor als „unbekannt“ an.

Beim Start prüft der Dienst für `hc1` und `hc2`, ob der Mischer-Endpunkt verfügbar ist. Bei HTTP 404 werden Mischerabfrage und Sensor für diesen Heizkreis ausgelassen. Bei anderen Fehlern wird der Mischer vorsichtshalber als vorhanden angenommen und weiter abgefragt; ein vorübergehender Gateway-Ausfall verhindert so nicht die Sensorerkennung.

Ebenso prüft der Dienst beim Start die beiden Volumenstrom-Endpunkte. Bei HTTP 404 werden Abfrage und Sensor für den jeweiligen Wert ausgelassen; bei anderen Fehlern wird er vorsichtshalber als vorhanden angenommen und weiter abgefragt.

Auch die Vorlaufsignale werden beim Start je Heizkreis geprüft und nach derselben Regel behandelt. Sie stammen aus `/signals`, das nicht in der API-Spezifikation beschrieben ist und von der Anlage abhängt; `./scripts/probe-signals.sh` listet alle verfügbaren Signale auf. Einen gemessenen Vorlauf gibt es auf der Testanlage nur für den gemischten Heizkreis.

Der Systemdruck wird nicht beim Start erkannt: Der Sensor wird immer angelegt, der Endpunkt in jedem Zyklus abgefragt. Antwortet das Gateway mit HTTP 404, wird nur eine Warnung geloggt und der Wert für diesen Zyklus weggelassen.

## Lokale Entwicklung

### Voraussetzungen

- [Go 1.27](https://go.dev/dl/) (`go version` zur Kontrolle)
- [golangci-lint v2](https://golangci-lint.run/welcome/install/) für Linting und Formatierung
- Docker (für lokalen MQTT-Broker und Image-Build)
- optional `make` und `mosquitto-clients` (`mosquitto_sub`)

Als IDE eignen sich GoLand (IntelliJ-basiert, für Java-Entwickler vertraut) oder VS Code mit der Go-Extension. Ohne lokale Installation geht es auch mit dem [Dev Container](#dev-container-vs-code--intellij).

### Ablauf

```sh
# 1. Abhängigkeiten laden (≈ mvn dependency:resolve)
go mod download

# 2. Lokalen MQTT-Broker starten (ohne Authentifizierung)
docker compose -f docker-compose.dev.yml up -d mosquitto

# 3. Konfiguration anlegen
cp .env.example .env
# In .env: MQTT_BROKER=tcp://localhost:1883 sowie Gateway-Host und Token eintragen

# 4. In einem zweiten Terminal alle Nachrichten mitlesen
mosquitto_sub -h localhost -t 'buderus/#' -t 'homeassistant/#' -v

# 5. Programm starten (lädt .env)
make run
```

Tipp: Mit `POLL_INTERVAL=30s` und `LOG_LEVEL=debug` sieht man schneller Ergebnisse.

### Befehle

| Make | Ohne Make | Zweck |
|---|---|---|
| `make build` | `go build -o bin/buderus2mqtt ./cmd/buderus2mqtt` | Binary bauen (≈ `mvn package`) |
| `make run` | `set -a; . ./.env; set +a; go run ./cmd/buderus2mqtt` | Lokal starten |
| `make test` | `go test -race -cover ./...` | Unit-Tests (≈ `mvn test`) |
| `make lint` | `golangci-lint run` | Statische Analyse |
| `make fmt` | `golangci-lint fmt` | Code formatieren |
| `make tidy` | `go mod tidy` | `go.mod`/`go.sum` aufräumen |
| `make docker` | `docker build --build-arg VERSION=dev -t buderus2mqtt:dev .` | Docker-Image lokal bauen |
| `make integration` | `integration/run.sh` | Integrationstests mit Docker Compose (siehe unten) |

Einzelnen Test ausführen: `go test ./internal/config -run TestSlugify -v`

### Integrationstests

`make integration` startet einen kompletten Stack aus `docker-compose.dev.yml` (läuft auch in der CI, das Image wird nur bei grünen Integrationstests gebaut):

- `mock-gateway`: simuliert die Gateway-API mit JSON-Fixtures aus `integration/fixtures/gateway/`. Fehlt eine Datei, antwortet es mit 404 (wie das echte Gateway).
- `mosquitto` und `buderus2mqtt` (lokal gebautes Image mit `WEB_ENABLED=true`).
- `checker`: prüft MQTT-Topics, Retained-Status und Home-Assistant-Discovery exakt gegen `integration/expected/`, danach `/healthz`, `/api/state` und `/api/events` (SSE).
- `browser`: Playwright-Test (`integration/browser/tests/web.spec.ts`) prüft die gerenderten Werte und Status der Weboberfläche.

Ändert man einen Messwert, muss man die Fixture und die passende Datei in `integration/expected/` gemeinsam anpassen. Die Abweichung zeigt der Checker mit Topic und Soll/Ist.

Ohne Docker prüft `go test ./integration/...` Fixtures, Client, Poller und Discovery in-process.

### Dev Container (VS Code / IntelliJ)

Unter `.devcontainer/` liegt ein Dev Container mit Go 1.27, golangci-lint v2.15.0 (wie CI), `make`, `mosquitto-clients` und [opencode](https://opencode.ai) 2.2.5. Zusammen mit dem Container starten Mosquitto, Mock-Gateway und die App sowie einmalig `checker` und `browser` aus `docker-compose.dev.yml` (Ergebnis in den Compose-Logs auf dem Host). Das Repo wird nach `/workspaces/Buderus-wp-to-mqtt` gemountet.

Voraussetzungen auf dem Host: Docker und `~/.config/opencode/cli.json` (wird beim ersten Start von opencode angelegt; die Terminal-Einstellungen werden schreibgeschützt übernommen).

- Docker Engine aus dem [offiziellen Docker-Repository](https://docs.docker.com/engine/install/ubuntu/) installieren, **nicht als Snap**: Snap-Docker darf keine versteckten Verzeichnisse wie `~/.config` lesen, dort legt VS Code aber seine Compose-Dateien ab.
- Das Image baut `.devcontainer/initialize.sh` vor jedem Start auf dem Host mit `docker build` (Tag `buderus2mqtt-devcontainer`; dank Cache schnell). Nicht über `docker compose build`, da Compose v5 („buildx bake“) das generierte Dockerfile der Dev-Containers-Erweiterung unter `/tmp` ablehnt.

1. Container öffnen:
   - **VS Code:** Erweiterung *Dev Containers* (`ms-vscode-remote.remote-containers`) installieren, Repo öffnen → `F1` → *Dev Containers: Reopen in Container*. Die Go-Erweiterung wird im Container automatisch installiert und nutzt golangci-lint v2.
   - **IntelliJ Ultimate / GoLand:** `.devcontainer/devcontainer.json` öffnen → Container-Symbol in der Gutter-Leiste → *Create Dev Container and Mount Sources…*
2. Einmalig im Container-Terminal anmelden und *GitHub Copilot* wählen:
   ```sh
   opencode auth login
   ```
   opencode V2 speichert die Anmeldung in seiner Datenbank. Diese liegt im Docker-Volume `opencode-data` und bleibt bei Rebuilds erhalten. Sitzungen im Container sind getrennt von denen auf dem Host. Erst nach `docker volume rm` ist eine neue Anmeldung nötig.
3. Prüfen:
   ```sh
   opencode auth list
   golangci-lint run
   go test -race ./...
   mosquitto_sub -h mosquitto -t 'buderus/#' -t 'homeassistant/#' -v
   ```

Im Container ist `MQTT_BROKER=tcp://mosquitto:1883` gesetzt. `make run` lädt jedoch `.env`; dort muss für den Container ebenfalls `MQTT_BROKER=tcp://mosquitto:1883` stehen.

opencode darf im Container ohne Rückfrage arbeiten (Standard von opencode V2). `.devcontainer/opencode.jsonc` wird als globale opencode-Konfiguration nur in den Container eingebunden und verbietet hart: `.env` lesen/ändern, `git push` und `sudo`. Die Shell-Muster sind nur best effort. Das Repo selbst ist beschreibbar eingebunden, daher regelmäßig committen. Wer Pushes aus dem Container vollständig verhindern will, setzt in den VS-Code-Benutzereinstellungen `"dev.containers.gitCredentialHelperConfigLocation": "none"` und pusht vom Host.

Für opencode ist das VS-Code-Terminal im Container angepasst: Terminals öffnen als Editor-Tab, Farben werden nicht nachkorrigiert, und Tastenkürzel wie `Ctrl+P` gehen im Terminal an opencode statt an VS Code (außerhalb des Terminals funktionieren sie normal). Änderungen an `devcontainer.json` wirken erst nach *Dev Containers: Rebuild Container*.

Für ein Update von opencode `OPENCODE_VERSION` in `.devcontainer/Dockerfile` erhöhen und den Container neu bauen (*Dev Containers: Rebuild Container*). Ein Neubau ohne Cache, etwa für aktuelle Basis-Images, geht nur auf dem Host: `docker build --no-cache -t buderus2mqtt-devcontainer .devcontainer`.

### Agent-Orchestrator (opencode)

Unter `.opencode/` liegt ein Entwicklungsablauf mit getrennten Agenten:

| Agent | Aufgabe | Rechte | Modell (GitHub Copilot) |
|---|---|---|---|
| `orchestrator` | steuert den Ablauf, führt Prüfungen aus, committet | nur lesen, Subagenten, Prüf- und Git-Befehle (kein Push) | `claude-haiku-5.5#high` |
| `specifier` | prüft den Auftrag, erstellt Akzeptanzkriterien oder Rückfragen | nur lesen | `claude-sonnet-5.5#medium` |
| `planner` | erstellt den Umsetzungsplan | nur lesen | `claude-opus-5.5#medium` |
| `coder` | setzt den Plan um, behebt Befunde | schreiben (nicht `.env`, `buderus.yml`, `.github/`, `.opencode/`, `.devcontainer/`) | `claude-sonnet-5.5#medium` |
| `reviewer` | prüft den Diff unabhängig | nur lesen | `gpt-6.1-sol#high` |

Teure Modelle nur dort, wo wenige Aufrufe viel bewirken (Plan, Review); der Reviewer stammt bewusst aus einer anderen Modellfamilie als der Coder. Modelle ändern: Zeile `model:` in `.opencode/agents/<agent>.md`.

Ablauf: Spezifikation (mit Rückfragen) → Plan → **Freigabe durch dich** → Branch `agent/<slug>` (von `develop`) → Coder, Prüfungen (`golangci-lint fmt`, `golangci-lint run`, `go test -race ./...`, `go build ./...`) und Reviewer im Wechsel, höchstens drei Runden → Commit ohne Push. Ist nach drei Runden noch ein `blocker` oder `major` offen, stoppt der Ablauf ohne Commit.

Start:

```sh
make agent TASK="Außentemperatur auch als gerundeten Wert veröffentlichen"
```

Alternativ in opencode `/entwickeln <Auftrag>` eingeben oder den Agenten `orchestrator` wählen. Die Rechte sind in den Agentendateien technisch festgelegt; die Policies aus `.devcontainer/opencode.jsonc` gelten zusätzlich. Die Ablaufsteuerung selbst (Freigabe, Rundenlimit) übernimmt das Modell nach Anweisung – das Ergebnis daher vor dem Push prüfen.

### Ohne lokale Go-Installation

Das Docker-Image führt beim Bauen die Tests aus. Für Tests ohne Image:

```sh
docker run --rm -v "$PWD":/src -w /src golang:1.27 go test ./...
```

Broker und Programm zusammen als Container (Image wird lokal gebaut):

```sh
# in .env: MQTT_BROKER=tcp://mosquitto:1883
docker compose -f docker-compose.dev.yml up -d --build
```

## Release & Deployment

### Branches

| Branch | Inhalt | Änderungen über |
|---|---|---|
| `main` (Standard) | veröffentlichter Stand und Dependabot-Updates | Dependabot-PRs (Squash, Auto-Merge) und Release-PRs von `develop` (Merge-Commit) |
| `develop` | laufende eigene Arbeit | PRs von Feature- und `agent/<slug>`-Branches |

So wird eigene Arbeit nie mit einem automatischen Dependabot-Release vorzeitig veröffentlicht.

Der Workflow [`.github/workflows/build.yml`](.github/workflows/build.yml) läuft bei Pushes auf `main` und `develop`, bei Versions-Tags und bei Pull Requests:

| Ereignis | Lint & Test | Image bauen & pushen | GitHub Release |
|---|---|---|---|
| Pull Request | ✔ | – | – |
| Push auf `main` oder `develop` | ✔ | ✔ | – |
| Tag `vMAJOR.MINOR.PATCH` | ✔ | ✔ | ✔ |
| Manuell gestarteter Workflow auf einem Versions-Tag | ✔ | ✔ | ✔ |

Images werden für `linux/amd64` und `linux/arm64` gebaut und nach `ghcr.io/patrickhofmann0/buderus-wp-to-mqtt` gepusht. Bei Pull Requests bricht ein neuer Push den laufenden Lauf ab.

Alle Actions sind per Commit-SHA gepinnt (`uses: owner/action@<sha> # vX.Y.Z`); Dependabot aktualisiert SHA und Versionskommentar gemeinsam. Neue Actions bitte ebenso einbinden.

### Dependabot

[`.github/dependabot.yml`](.github/dependabot.yml) prüft wöchentlich. Go-Module und alle Go-Basis-Images (`golang` im Service und in `integration/`, `devcontainers/go`; `distroless` aus denselben Dockerfiles) kommen gemeinsam in einem PR (Gruppe `golang`, `multi-ecosystem-groups`).

Für den Browser-Test (`integration/browser`) kommen `@playwright/test` (npm) und das Node-Basis-Image getrennt. Der Browser wird beim Bauen passend zur Version im `package-lock.json` installiert (`npx playwright install`); eine zweite Playwright-Version, die abweichen könnte, gibt es nicht.

Compose-Images (z. B. Mosquitto) und GitHub Actions kommen ebenfalls getrennt. Enthält ein Sammel-PR ein Major-Update oder kann der Auto-Merge ihn nicht auswerten, bitte manuell prüfen und mergen. Die `go`-Version in `go.mod` und die golangci-lint-Version (`version:` in `build.yml`) aktualisiert Dependabot nicht; sie werden von Hand gepflegt.

### Automatische Dependabot-Releases

Für automatisch freigegebene und gemergte Dependabot-Minor- und Patch-Updates
erstellt der Workflow `dependabot-release.yml` das nächste stabile Patch-Tag auf `main`.
Mehrere inzwischen gemergte Updates werden in einem Release zusammengefasst.
Ein automatisches Release gibt es **nur**, wenn seit dem letzten Versions-Tag
ausschließlich freigegebene Dependabot-Merges auf `main` liegen. Enthält `main`
etwas anderes (z. B. einen Merge von `develop` ohne Tag), wird nichts getaggt,
bis ein manuelles Release erstellt ist.

Der Workflow prüft stündlich auf ausstehende Updates; alternativ kann er
manuell gestartet werden. GitHub kann geplante Läufe verzögern. Das Tag startet
den Build über `workflow_dispatch`, da ein mit `GITHUB_TOKEN` gepushtes Tag keinen
Push-Workflow auslöst. Aus demselben Grund baut ein Dependabot-Merge kein neues
`edge`-Image; das entsteht erst beim nächsten eigenen Push auf `main`.

Schlägt der Build für ein automatisches Tag fehl, startet der Workflow ihn erneut,
höchstens dreimal. Danach schlägt jeder Lauf von `dependabot-release.yml` mit
einer Meldung fehl, bis das Problem gelöst ist:

- Vorübergehende Störung (GHCR, Runner): `build.yml` manuell auf dem Tag starten
  (*Actions → Build → Run workflow*, Tag auswählen). Mit dem Release ist der Lauf wieder grün.
- Sonst: das Tag löschen (`git push origin :refs/tags/vX.Y.Z` und lokal `git tag -d vX.Y.Z`)
  oder ein neueres Release erstellen.

Versionsvergabe und Image-Veröffentlichung werden jeweils serialisiert.
Nur das höchste stabile Versions-Tag aktualisiert die Image-Tags `latest`,
Major und Minor sowie das neueste GitHub Release.
Für `dependabot-auto-merge.yml` muss eine Actions-Event-Policy
`pull_request_target` erlauben. Die Ausnahme sollte auf diesen Workflow
beschränkt sein; er darf keinen PR-Code ausführen. Der Release-Workflow
benötigt diese Ausnahme nicht.

### Einmalige Einrichtung in GitHub

1. Branch `develop` von `main` anlegen: `git push origin main:refs/heads/develop`.
2. Branch-Schutz (Ruleset) für `main` und `develop`: Pull Request erforderlich, Pflicht-Prüfungen `Lint & Test` und `Integrationstests`.
3. Repository-Einstellungen: *Allow merge commits* (für Release-PRs), *Allow squash merging* (für Dependabot) und *Allow auto-merge* aktivieren.

### Release erstellen

1. PR `main` → `develop` öffnen und als **Merge-Commit** mergen. So bekommt `develop` die Dependabot-Updates; Konflikte (meist `go.mod`/`go.sum`) werden hier gelöst und von der CI geprüft.
2. PR `develop` → `main` öffnen und als **Merge-Commit** mergen (nicht Squash, sonst laufen die Branches auseinander).
3. Tag auf `main` setzen und pushen:

```sh
git switch main
git pull
git tag v0.1.0
git push origin v0.1.0
```

Fortschritt: GitHub → *Actions*. Die Version wird ins Binary eingebaut und beim Start geloggt (`started version=0.1.0 …`, bei Branch-Builds `version=sha-a1b2c3d`).

### Image-Tags

| Ereignis | Image-Tags |
|---|---|
| Push auf `main` (Commit `a1b2c3d`) | `main`, `edge`, `sha-a1b2c3d` |
| Push auf `develop` | `develop`, `sha-a1b2c3d` |
| Tag `v0.1.0` | `0.1.0`, `0.1`, `latest`, `sha-a1b2c3d` |
| Tag `v1.2.3` | `1.2.3`, `1.2`, `1`, `latest`, `sha-…` |
| Tag `v1.3.0-rc.1` | `1.3.0-rc.1`, `sha-…` (Pre-Release, `latest` bleibt unverändert) |

- `latest` = letzte stabile Version, `edge` = neuester Stand von `main`, `develop` = laufende Arbeit.
- Bei `0.x`-Versionen wird kein Major-Tag (`0`) vergeben, da laut SemVer jede Minor-Version inkompatibel sein darf.

Die Version auf dem Server wird über `IMAGE_TAG` in der `.env` festgelegt (Default `latest`). Zum Testen eines Standes z. B. `IMAGE_TAG=develop` oder `IMAGE_TAG=sha-a1b2c3d`.

### Zugriff auf das private Image

Solange das Package privat ist, braucht der Server ein Login:

1. GitHub → *Settings → Developer settings → Personal access tokens (classic)* → Token mit Berechtigung **`read:packages`** anlegen.
2. Auf dem Server einmalig:
   ```sh
   echo <TOKEN> | docker login ghcr.io -u patrickhofmann0 --password-stdin
   ```

Öffentlich machen: GitHub → *Packages → buderus-wp-to-mqtt → Package settings → Change visibility*.

### Update auf dem Server

```sh
docker compose pull
docker compose up -d
```

## Projektstruktur

```
cmd/buderus2mqtt/main.go     Einstiegspunkt: Config laden, Objekte verdrahten, Poller starten
internal/config/             Umgebungsvariablen lesen und validieren
internal/buderus/            REST-Client und JSON-Modelle des Gateways
internal/mqtt/               MQTT-Verbindung (Paho) und Home-Assistant-Discovery
internal/app/                Poller: Werte abfragen und veröffentlichen
internal/web/                Weboberfläche: Zustandsspeicher, HTTP-Server, statische Dateien (go:embed)
integration/                 Integrationstests: Mock-Gateway, erwartete Werte, Checker, Browser-Test (Docker Compose)
```

`internal/` ist ein Go-Mechanismus: Diese Packages können nur innerhalb dieses Moduls importiert werden.

## Go für Java-Entwickler

| Java | Go in diesem Projekt |
|---|---|
| `pom.xml` / Maven | `go.mod`, `go.sum`, `go` CLI |
| Klasse | `struct` + Methoden, z. B. `buderus.Client` |
| Konstruktor | Funktion `NewXxx(...)`, z. B. `buderus.NewClient` |
| `private` / `public` | kleiner / großer Anfangsbuchstabe |
| `implements` | implizit: wer die Methoden hat, erfüllt das Interface (`app.Publisher`) |
| Exceptions | Fehler als letzter Rückgabewert: `value, err := f()`; `if err != nil {…}` |
| Exception-Chaining | `fmt.Errorf("context: %w", err)` |
| `finally` / try-with-resources | `defer` |
| Jackson `@JsonProperty` | Struct-Tags `json:"name"` |
| Eigener `JsonDeserializer` | `UnmarshalJSON` (siehe `buderus.EmonValues`) |
| Dependency Injection | Abhängigkeiten im Konstruktor übergeben, Verdrahtung in `main.go` |
| `@Scheduled` | `time.Ticker` in `app.Poller.Run` |
| Thread-Interrupt / Cancel | `context.Context` |
| JUnit `@ParameterizedTest` | Table-driven Tests mit `t.Run` |
| Mockito | Handgeschriebene Fakes, die das Interface erfüllen |
| MockWebServer | `httptest.NewTLSServer` |
| SLF4J | `log/slog` |

## Weitere Dokumentation

- [authenticate.md](authenticate.md) – Access-Token vom Gateway holen
- [energy.md](energy.md) – Energiezähler per `curl` abfragen
- [buderus.yml](buderus.yml) – OpenAPI-Spezifikation der lokalen API

## Lizenz

Der Code dieses Projekts steht unter der [MIT-Lizenz](LICENSE.md).

Ausnahme: [buderus.yml](buderus.yml) ist die OpenAPI-Spezifikation der *K 40 RF Local API* von **Bosch Thermotechnik GmbH** ([bosch-home-comfort/api-docs](https://github.com/bosch-home-comfort/api-docs)) und steht unter der [Apache License 2.0](https://www.apache.org/licenses/LICENSE-2.0). Details siehe [NOTICE](NOTICE).
