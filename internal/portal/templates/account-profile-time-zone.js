const zoneField = document.querySelector("#profile-time-zone");
const zoneList = document.querySelector("#profile-time-zones");
const browserZone = document.querySelector("#profile-browser-time-zone");
const clearZone = document.querySelector("#profile-clear-time-zone");

const browserLocation = Intl.DateTimeFormat().resolvedOptions().timeZone;
if (browserLocation) {
  browserZone.textContent = "Your browser time zone is " + browserLocation + ".";
  browserZone.hidden = false;
}
if (typeof Intl.supportedValuesOf === "function") {
  const existing = new Set(Array.from(zoneList.options, option => option.value));
  for (const zone of Intl.supportedValuesOf("timeZone")) {
    if (!existing.has(zone)) zoneList.append(new Option(zone, zone));
  }
}
clearZone.hidden = false;
clearZone.addEventListener("click", () => {
  zoneField.value = zoneList.options[0].value;
  zoneField.focus();
});
