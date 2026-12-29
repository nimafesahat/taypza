import { Service } from "./bindings/voxtype/internal/app/index.js";

const $ = (id) => document.getElementById(id);
let recording = false;

function showError(message, error) {
  console.error(message, error);
  $("state").textContent = `Status unavailable: ${error}`;
}

async function refresh() {
  try {
    const snapshot = await Service.Status();
    recording = snapshot.state === "recording";
    const active = snapshot.state === "starting" || snapshot.state === "stopping";
    const stateText = {
      idle: "Microphone idle",
      starting: "Starting microphone…",
      recording: "Recording microphone",
      stopping: "Stopping microphone…",
      error: `Microphone error: ${snapshot.error}`,
    };
    $("state").textContent = stateText[snapshot.state] || `Unknown microphone state: ${snapshot.state}`;
    const languageName = (code) => code === "fa" ? "Persian" : "English";
    const detected = snapshot.language === "auto" && snapshot.detectedLanguage ? ` · Detected: ${languageName(snapshot.detectedLanguage)}` : "";
    const inferenceText = {
      idle: "TinyASR idle",
      loading: "Loading local TinyASR model…",
      ready: `TinyASR listening · ${snapshot.sampleRate} Hz mono${detected}`,
      stopping: "Finishing recognition…",
      error: `TinyASR error: ${snapshot.inferenceError || "unknown error"}`,
    };
    $("inference").textContent = inferenceText[snapshot.inferenceState] || `Unknown TinyASR state: ${snapshot.inferenceState}`;
    $("language").value = snapshot.language || "auto";
    $("action").textContent = recording ? "Stop microphone" : snapshot.state === "error" ? "Retry microphone" : "Start microphone";
    $("record").disabled = active;
    $("preview").textContent = snapshot.preview || "Speak to see a temporary hypothesis…";
    $("committed").textContent = snapshot.committed || "Final recognized text will appear here…";
  } catch (error) {
    showError("Unable to refresh Taypza status", error);
  }
}

$("record").onclick = async () => {
  try {
    if (recording) {
      await Service.Stop();
    } else {
      await Service.Start();
    }
    await refresh();
  } catch (error) {
    console.error("Unable to change dictation state", error);
    await refresh();
  }
};

$("language").onchange = async () => {
  try {
    await Service.SetLanguage($("language").value);
    await refresh();
  } catch (error) {
    console.error("Unable to select TinyASR language", error);
    await refresh();
  }
};

$("settings").onclick = () => document.body.classList.toggle("light");

function resetInitialScroll() {
  window.scrollTo(0, 0);
}
document.addEventListener("DOMContentLoaded", resetInitialScroll, { once: true });
window.addEventListener("load", resetInitialScroll, { once: true });
requestAnimationFrame(resetInitialScroll);
refresh();
setInterval(refresh, 700);
