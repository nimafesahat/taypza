import { Service } from "./bindings/voxtype/internal/app/index.js";

const $ = (id) => document.getElementById(id);
let recording = false;
let selectedLanguage = "auto";

function setLanguageButtons(language) {
  selectedLanguage = language || "auto";
  document.querySelectorAll("[data-language]").forEach((button) => {
    const selected = button.dataset.language === selectedLanguage;
    button.classList.toggle("selected", selected);
    button.setAttribute("aria-pressed", String(selected));
  });
}

async function refresh() {
  try {
    const snapshot = await Service.Status();
    recording = snapshot.state === "recording" || snapshot.state === "starting";
    const widget = $("widget");
    widget.classList.toggle("is-recording", recording);
    widget.classList.toggle("is-error", snapshot.state === "error");

    const stateLabels = {
      idle: "Ready",
      starting: "Starting…",
      recording: "Listening",
      stopping: "Finishing…",
      error: "Microphone error",
    };
    let stateText = stateLabels[snapshot.state] || "Listening";
    let stateTitle = "";
    if (snapshot.language === "auto") {
      if (snapshot.languageNotice) {
        stateText = "Auto unavailable";
        stateTitle = snapshot.languageNotice;
      } else if (snapshot.detectedLanguage === "fa" || snapshot.detectedLanguage === "en") {
        const detectedName = snapshot.detectedLanguage === "fa" ? "فارسی" : "English";
        stateText = `${stateText} · ${detectedName}`;
        stateTitle = `Auto detected ${detectedName}`;
      }
    }
    if (snapshot.state === "error") {
      stateTitle = snapshot.error || snapshot.inferenceError || "Unknown error";
    }
    $("state").textContent = stateText;
    if (stateTitle) $("state").title = stateTitle;
    else $("state").removeAttribute("title");

    if (snapshot.language && snapshot.language !== selectedLanguage) setLanguageButtons(snapshot.language);
  } catch (error) {
    console.error("Unable to refresh Taypza status", error);
    $("state").textContent = "Unavailable";
  }
}

document.querySelectorAll("[data-language]").forEach((button) => {
  button.addEventListener("click", async () => {
    const language = button.dataset.language;
    try {
      await Service.SetLanguage(language);
      setLanguageButtons(language);
    } catch (error) {
      console.error("Unable to select recognition language", error);
      await refresh();
    }
  });
});

// The primary interaction is the global Ctrl+Shift+Space toggle. This small
// widget intentionally has no oversized record button.
setLanguageButtons("auto");
refresh();
setInterval(refresh, 350);
