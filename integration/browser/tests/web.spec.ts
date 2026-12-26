import { expect, test } from "@playwright/test";

const appUrl = process.env.APP_URL ?? "http://buderus2mqtt:8080/";

// Die Werte stammen aus integration/fixtures/gateway und integration/expected/mqtt.
// Formatierung wie in internal/web/static/app.js (de-DE, eine Nachkommastelle bzw. ganzzahlig).
test("Weboberfläche zeigt die veröffentlichten Werte und Status", async ({ page }) => {
  const problems: string[] = [];
  page.on("pageerror", (err) => problems.push(`pageerror: ${err.message}`));
  page.on("console", (msg) => {
    if (msg.type() === "error") problems.push(`console: ${msg.text()}`);
  });

  await page.goto(appUrl);

  // Status und Version
  await expect(page.locator("#chip-gateway")).toHaveText("Gateway verbunden");
  await expect(page.locator("#chip-gateway")).toHaveClass(/\bok\b/);
  await expect(page.locator("#chip-mqtt")).toHaveText("MQTT verbunden");
  await expect(page.locator("#chip-mqtt")).toHaveClass(/\bok\b/);
  await expect(page.locator("#version")).toHaveText("buderus2mqtt it");
  await expect(page.locator("#live")).toHaveClass(/\bon\b/);

  // Temperaturen: Außentemperatur ist ein Fühlerfehler, Rücklauf unplausibel -> beide fehlen.
  await expect(page.locator('[data-field="temperatures.supply"]')).toHaveText(["38,2", "38,2"]);
  await expect(page.locator('[data-field="temperatures.return"]')).toHaveText("–");
  await expect(page.locator("div.row[data-needs-both]")).toHaveClass(/\bhidden\b/);
  await expect(page.locator('[data-field="temperatures.dhwActual"]')).toHaveText("49,6");
  await expect(page.locator('[data-field="temperatures.dhwSetpoint"]')).toHaveText("55,0");

  // Leistung, Volumenstrom, Druck
  await expect(page.locator('[data-field="power.compressorPower"]')).toHaveText(["1.480", "1.480"]);
  await expect(page.locator('[data-field="power.modulation"]')).toHaveText("46");
  await expect(page.locator('[data-field="flow.heating"]')).toHaveText("20,0");
  await expect(page.locator('[data-field="flow.dhw"]')).toHaveText("8,5");
  await expect(page.locator('[data-field="pressure.system"]')).toHaveText("1,8");

  // Energie und Wartung
  await expect(page.locator('[data-field="heating.electricity"]')).toHaveText("6.266,0");
  await expect(page.locator('[data-field="heating.outputProduced"]')).toHaveText("24.797,1");
  await expect(page.locator('[data-field="dhw.outputProduced"]')).toHaveText("1.520,4");
  await expect(page.locator('[data-field="maintenance.startsTotal"]')).toHaveText("931");
  await expect(page.locator('[data-field="maintenance.workingTimeTotal"]')).toHaveText("930");

  // Heizkreise: hc1 hat Mischer, hc2 nicht (Ring wird entfernt).
  const circuits = page.locator("article.hc");
  await expect(circuits).toHaveCount(2);
  await expect(circuits.nth(0).locator(".hc-title")).toHaveText("Heizkreis 1");
  await expect(circuits.nth(0).locator("[data-mode]")).toHaveText("Winter");
  await expect(circuits.nth(0).locator('[data-field="hc1.mixerPosition"]')).toHaveText("42");
  await expect(circuits.nth(0).locator('[data-field="hc1.flowTemperature"]')).toHaveText("27,4");
  await expect(circuits.nth(0).locator('[data-field="hc1.flowTemperatureSetpoint"]')).toHaveText("30,0");
  await expect(circuits.nth(1).locator(".hc-title")).toHaveText("Heizkreis 2");
  await expect(circuits.nth(1).locator("[data-mode]")).toHaveText("Sommer");
  await expect(circuits.nth(1).locator("[data-ring]")).toHaveCount(0);

  expect(problems).toEqual([]);
});
